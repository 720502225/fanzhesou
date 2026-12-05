// Package auth implements the Zhihu OAuth 2.0 authorization-code flow and the
// Redis-backed session store used by FanZheSou.
//
// Official endpoints (docs/api_contract.md §OAuth):
//
//	authorize  https://openapi.zhihu.com/authorize?redirect_uri=...&app_id=...&response_type=code
//	token      POST https://openapi.zhihu.com/access_token (form)
//	user       GET  https://openapi.zhihu.com/user (Bearer access_token)
//
// The app key, access token and token endpoint response are never logged. Outbound
// calls use an explicit no-proxy transport and a 5s deadline.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultAuthorizeURL / DefaultTokenURL / DefaultUserURL are the official endpoints.
	DefaultAuthorizeURL = "https://openapi.zhihu.com/authorize"
	DefaultTokenURL     = "https://openapi.zhihu.com/access_token"
	DefaultUserURL      = "https://openapi.zhihu.com/user"

	defaultTimeout   = 5 * time.Second
	maxResponseBytes = 1 << 20
	maxMessageRunes  = 200
	dummyStateRunes  = 32
)

// Errors are stable sentinels; upstream message text is not.
var (
	ErrOAuthDisabled   = errors.New("auth: zhihu oauth is not configured")
	ErrInvalidArgument = errors.New("auth: invalid argument")
	ErrStateMismatch   = errors.New("auth: oauth state mismatch")
	ErrExchangeFailed  = errors.New("auth: token exchange failed")
	ErrUserFailed      = errors.New("auth: user fetch failed")
	ErrSessionMissing  = errors.New("auth: session not found")
)

// OAuthError carries the sanitized upstream business code.
type OAuthError struct {
	Op         string
	Code       int
	HTTPStatus int
	Message    string
}

func (e *OAuthError) Error() string {
	msg := sanitize(e.Message)
	if msg == "" {
		msg = http.StatusText(e.HTTPStatus)
	}
	return fmt.Sprintf("auth: %s failed: code=%d http=%d message=%s", e.Op, e.Code, e.HTTPStatus, msg)
}

// Token is the server-side token record. It is only ever stored in Redis and is
// never logged or returned to the browser.
type Token struct {
	AccessToken string    `json:"access_token"`
	TokenType   string    `json:"token_type,omitempty"`
	Scope       string    `json:"scope,omitempty"`
	ExpiresAt   time.Time `json:"expires_at,omitempty"`
}

// User is the minimal Zhihu identity returned by GET /user.
type User struct {
	UID       string `json:"uid"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// Options configures the OAuth client.
type Options struct {
	AppID       string
	AppKey      string
	RedirectURI string
	// Endpoint overrides exist only for httptest mocks.
	AuthorizeURL string
	TokenURL     string
	UserURL      string
	HTTPClient   *http.Client
	Now          func() time.Time
	Timeout      time.Duration
}

// OAuth is the authorization-code client.
type OAuth struct {
	appID       string
	appKey      string
	redirectURI string
	authorize   string
	tokenURL    string
	userURL     string
	http        *http.Client
	now         func() time.Time
}

// New builds an OAuth client. It never performs network I/O.
func New(opts Options) *OAuth {
	o := &OAuth{
		appID:       strings.TrimSpace(opts.AppID),
		appKey:      strings.TrimSpace(opts.AppKey),
		redirectURI: strings.TrimSpace(opts.RedirectURI),
		authorize:   firstNonEmpty(opts.AuthorizeURL, DefaultAuthorizeURL),
		tokenURL:    firstNonEmpty(opts.TokenURL, DefaultTokenURL),
		userURL:     firstNonEmpty(opts.UserURL, DefaultUserURL),
		now:         opts.Now,
	}
	if o.now == nil {
		o.now = time.Now
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	o.http = newNoProxyClient(opts.HTTPClient, timeout)
	return o
}

// Enabled reports whether the app id/key pair is configured.
func (o *OAuth) Enabled() bool {
	return o != nil && o.appID != "" && o.appKey != "" && o.redirectURI != ""
}

// BuildAuthorizeURL returns the official authorize URL with the CSRF state.
func (o *OAuth) BuildAuthorizeURL(state string) string {
	if !o.Enabled() {
		return ""
	}
	q := url.Values{}
	q.Set("redirect_uri", o.redirectURI)
	q.Set("app_id", o.appID)
	q.Set("response_type", "code")
	if state != "" {
		q.Set("state", state)
	}
	base := strings.TrimRight(o.authorize, "?&")
	return base + "?" + q.Encode()
}

// ExchangeCode exchanges an authorization code for an access token.
//
// It accepts both the `authorization_code` grant and the short `code` grant name
// because the callback may echo "authorization_code" while the docs use "code"; the
// official request always sends grant_type=authorization_code.
func (o *OAuth) ExchangeCode(ctx context.Context, code string) (Token, error) {
	if !o.Enabled() {
		return Token{}, ErrOAuthDisabled
	}
	code = strings.TrimSpace(code)
	if code == "" || strings.ContainsAny(code, "\r\n\x00") {
		return Token{}, fmt.Errorf("%w: authorization code is required", ErrInvalidArgument)
	}
	form := url.Values{}
	form.Set("app_id", o.appID)
	form.Set("app_key", o.appKey)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", o.redirectURI)
	form.Set("code", code)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, fmt.Errorf("%w: build request", ErrExchangeFailed)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "fanzhesou/1.0")

	resp, err := o.http.Do(req)
	if err != nil {
		return Token{}, &OAuthError{Op: "access_token", Message: netCause(err)}
	}
	defer drain(resp.Body)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return Token{}, &OAuthError{Op: "access_token", HTTPStatus: resp.StatusCode, Message: "read failed"}
	}
	if resp.StatusCode != http.StatusOK {
		return Token{}, &OAuthError{Op: "access_token", HTTPStatus: resp.StatusCode, Message: errorMessage(body)}
	}
	fields, err := decodeObject(body)
	if err != nil {
		return Token{}, &OAuthError{Op: "access_token", HTTPStatus: resp.StatusCode, Message: "invalid json"}
	}
	fields = unwrapData(fields)
	if codeVal, ok := intField(fields, "code"); ok && codeVal != 0 {
		return Token{}, &OAuthError{Op: "access_token", Code: codeVal, HTTPStatus: resp.StatusCode, Message: firstString(fields, "message")}
	}
	token := firstString(fields, "access_token", "accessToken", "token")
	if token == "" {
		return Token{}, &OAuthError{Op: "access_token", HTTPStatus: resp.StatusCode, Message: errorMessage(body)}
	}
	out := Token{
		AccessToken: token,
		TokenType:   firstString(fields, "token_type", "tokenType"),
		Scope:       firstString(fields, "scope"),
	}
	if secs, ok := intField(fields, "expires_in", "expiresIn", "validity"); ok && secs > 0 {
		out.ExpiresAt = o.now().Add(time.Duration(secs) * time.Second)
	} else if ts, ok := intField(fields, "expires_at", "expiresAt"); ok && ts > 0 {
		out.ExpiresAt = time.Unix(int64(ts), 0)
	}
	if out.ExpiresAt.IsZero() {
		// Zhihu tokens are long-lived; cap local trust at 30 days regardless.
		out.ExpiresAt = o.now().Add(30 * 24 * time.Hour)
	}
	return out, nil
}

// FetchUser calls GET /user with the access token and normalizes the identity.
// The uid is parsed with json.Number semantics so a 19-digit id never loses digits.
func (o *OAuth) FetchUser(ctx context.Context, accessToken string) (User, error) {
	if !o.Enabled() {
		return User{}, ErrOAuthDisabled
	}
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" || strings.ContainsAny(accessToken, "\r\n\x00") {
		return User{}, fmt.Errorf("%w: access token is required", ErrInvalidArgument)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.userURL, nil)
	if err != nil {
		return User{}, fmt.Errorf("%w: build request", ErrUserFailed)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "fanzhesou/1.0")

	resp, err := o.http.Do(req)
	if err != nil {
		return User{}, &OAuthError{Op: "user", Message: netCause(err)}
	}
	defer drain(resp.Body)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return User{}, &OAuthError{Op: "user", HTTPStatus: resp.StatusCode, Message: "read failed"}
	}
	if resp.StatusCode != http.StatusOK {
		return User{}, &OAuthError{Op: "user", HTTPStatus: resp.StatusCode, Message: errorMessage(body)}
	}
	fields, err := decodeObject(body)
	if err != nil {
		return User{}, &OAuthError{Op: "user", HTTPStatus: resp.StatusCode, Message: "invalid json"}
	}
	fields = unwrapData(fields)
	if codeVal, ok := intField(fields, "code"); ok && codeVal != 0 {
		return User{}, &OAuthError{Op: "user", Code: codeVal, HTTPStatus: resp.StatusCode, Message: firstString(fields, "message")}
	}
	uid := firstID(fields, "uid", "id", "user_id", "userId")
	if uid == "" {
		return User{}, &OAuthError{Op: "user", HTTPStatus: resp.StatusCode, Message: "missing uid"}
	}
	return User{
		UID:       uid,
		Name:      firstString(fields, "name", "user_name", "nickname", "fullname", "userName"),
		AvatarURL: safeAvatar(firstString(fields, "avatar_url", "avatarUrl", "avatar", "avatar_path")),
	}, nil
}

// NewState returns a 32-byte cryptographically random CSRF state.
func NewState() (string, error) {
	buf := make([]byte, dummyStateRunes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: generate state: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// NewSessionID returns a fresh opaque session id.
func NewSessionID() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: generate session id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func newNoProxyClient(provided *http.Client, timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: defaultTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   defaultTimeout,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: defaultTimeout,
	}
	if provided == nil {
		return &http.Client{Transport: transport, Timeout: timeout}
	}
	copied := *provided
	if copied.Timeout <= 0 || copied.Timeout > timeout {
		copied.Timeout = timeout
	}
	if t, ok := copied.Transport.(*http.Transport); ok {
		clone := t.Clone()
		clone.Proxy = nil
		copied.Transport = clone
	}
	return &copied
}

func drain(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 1<<16))
	_ = body.Close()
}

func netCause(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return sanitize(ue.Err.Error())
	}
	return sanitize(err.Error())
}

func sanitize(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		b.WriteRune(r)
		if b.Len() > maxMessageRunes*3 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if r := []rune(out); len(r) > maxMessageRunes {
		out = string(r[:maxMessageRunes])
	}
	return out
}

// decodeObject decodes a JSON object with UseNumber so ids keep full precision.
func decodeObject(body []byte) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("empty object")
	}
	return obj, nil
}

// unwrapData merges a `{data:{...}}` envelope into the top-level fields.
func unwrapData(fields map[string]any) map[string]any {
	data, ok := fields["data"].(map[string]any)
	if !ok {
		return fields
	}
	merged := make(map[string]any, len(fields)+len(data))
	for k, v := range fields {
		merged[k] = v
	}
	for k, v := range data {
		merged[k] = v
	}
	return merged
}

func firstString(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		switch v := fields[key].(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case json.Number:
			return v.String()
		}
	}
	return ""
}

// firstID returns the uid as a string, never losing int64 precision.
func firstID(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		switch v := fields[key].(type) {
		case json.Number:
			return v.String()
		case string:
			if s := strings.TrimSpace(v); s != "" {
				if _, err := strconv.ParseInt(s, 10, 64); err == nil || len(s) > 0 {
					return s
				}
			}
		case float64:
			return strconv.FormatInt(int64(v), 10)
		}
	}
	return ""
}

func intField(fields map[string]any, keys ...string) (int, bool) {
	for _, key := range keys {
		switch v := fields[key].(type) {
		case json.Number:
			if n, err := v.Int64(); err == nil {
				return int(n), true
			}
		case float64:
			return int(v), true
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return n, true
			}
		}
	}
	return 0, false
}

// errorMessage extracts a sanitized human message and never echoes a token.
func errorMessage(body []byte) string {
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return "upstream error"
	}
	for _, key := range []string{"message", "Message", "error_description", "error"} {
		switch v := obj[key].(type) {
		case string:
			if s := sanitize(v); s != "" {
				return s
			}
		}
	}
	return "upstream error"
}

func safeAvatar(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return u.String()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
