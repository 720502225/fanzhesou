package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/store"
)

func TestBuildAuthorizeURL(t *testing.T) {
	o := New(Options{AppID: "app-123", AppKey: "key-secret", RedirectURI: "http://127.0.0.1:8080/api/v1/auth/zhihu/callback"})
	if !o.Enabled() {
		t.Fatal("Enabled = false with complete config")
	}
	url := o.BuildAuthorizeURL("state-xyz")
	for _, want := range []string{
		"app_id=app-123",
		"redirect_uri=http%3A%2F%2F127.0.0.1%3A8080%2Fapi%2Fv1%2Fauth%2Fzhihu%2Fcallback",
		"response_type=code",
		"state=state-xyz",
		"openapi.zhihu.com/authorize",
	} {
		if !strings.Contains(url, want) {
			t.Errorf("authorize URL %q missing %q", url, want)
		}
	}
	if strings.Contains(url, "key-secret") {
		t.Fatal("authorize URL leaked the app key")
	}
	if New(Options{}).Enabled() {
		t.Fatal("Enabled = true without config")
	}
}

func TestExchangeCodeFormAndToken(t *testing.T) {
	var gotForm map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); !strings.Contains(ct, "application/x-www-form-urlencoded") {
			t.Errorf("content-type = %q", ct)
		}
		_ = r.ParseForm()
		gotForm = map[string]string{}
		for k := range r.PostForm {
			gotForm[k] = r.PostForm.Get(k)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"tok-abc","token_type":"Bearer","expires_in":7200,"scope":"user"}`)
	}))
	defer srv.Close()

	o := New(Options{AppID: "id", AppKey: "key", RedirectURI: "http://localhost/cb", TokenURL: srv.URL, Now: func() time.Time {
		return time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	}})
	token, err := o.ExchangeCode(context.Background(), "auth-code-1")
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if token.AccessToken != "tok-abc" || token.TokenType != "Bearer" || token.Scope != "user" {
		t.Fatalf("token = %+v", token)
	}
	if token.ExpiresAt.IsZero() {
		t.Fatal("ExpiresAt must be derived from expires_in")
	}
	for k, want := range map[string]string{
		"app_id": "id", "app_key": "key", "grant_type": "authorization_code",
		"redirect_uri": "http://localhost/cb", "code": "auth-code-1",
	} {
		if gotForm[k] != want {
			t.Errorf("form[%s] = %q, want %q", k, gotForm[k], want)
		}
	}
}

func TestExchangeCodeBusinessErrorOnHTTP200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `{"code":20001,"message":"invalid code"}`)
	}))
	defer srv.Close()
	o := New(Options{AppID: "id", AppKey: "key", RedirectURI: "http://localhost/cb", TokenURL: srv.URL})
	if _, err := o.ExchangeCode(context.Background(), "bad"); err == nil {
		t.Fatal("HTTP 200 business error must fail")
	}
}

func TestFetchUserBigUIDAndBusinessError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer access-token-xyz" {
			t.Errorf("authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"data":{"uid":1234567890123456789,"name":"大数字用户","avatar_url":"https://pic1.zhimg.com/a.jpg"}}`)
	}))
	defer srv.Close()
	o := New(Options{AppID: "id", AppKey: "key", RedirectURI: "http://localhost/cb", UserURL: srv.URL})
	user, err := o.FetchUser(context.Background(), "access-token-xyz")
	if err != nil {
		t.Fatalf("FetchUser: %v", err)
	}
	if user.UID != "1234567890123456789" {
		t.Fatalf("uid = %q, want exact decimal string", user.UID)
	}
	if user.Name != "大数字用户" || user.AvatarURL == "" {
		t.Fatalf("user = %+v", user)
	}

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `{"code":20001,"message":"token expired"}`)
	}))
	defer badSrv.Close()
	bad := New(Options{AppID: "id", AppKey: "key", RedirectURI: "http://localhost/cb", UserURL: badSrv.URL})
	if _, err := bad.FetchUser(context.Background(), "expired"); err == nil {
		t.Fatal("HTTP 200 business error must fail for /user")
	}
	if _, err := bad.FetchUser(context.Background(), " "); err == nil {
		t.Fatal("empty access token must fail")
	}
}

func TestOAuthDisabled(t *testing.T) {
	o := New(Options{})
	if _, err := o.ExchangeCode(context.Background(), "code"); err != ErrOAuthDisabled {
		t.Fatalf("ExchangeCode error = %v, want ErrOAuthDisabled", err)
	}
	if _, err := o.FetchUser(context.Background(), "token"); err != ErrOAuthDisabled {
		t.Fatalf("FetchUser error = %v, want ErrOAuthDisabled", err)
	}
	if got := o.BuildAuthorizeURL("s"); got != "" {
		t.Fatalf("BuildAuthorizeURL = %q, want empty when disabled", got)
	}
}

func TestSessionStoreExpiryAndLogout(t *testing.T) {
	ctx := context.Background()
	cache := store.NewMemoryCache()
	sessions := NewSessionStore(cache, time.Hour)
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	sessions.SetNow(func() time.Time { return now })

	sid, err := NewSessionID()
	if err != nil {
		t.Fatalf("NewSessionID: %v", err)
	}
	expires := now.Add(30 * time.Minute)
	if err := sessions.Save(ctx, sid, Session{
		AccessToken: "token-value", UID: "1234567890123456789", Name: "用户",
		ExpiresAt: expires,
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, ok, err := sessions.Load(ctx, sid)
	if err != nil || !ok {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	if got.UserKey() != "zhihu:1234567890123456789" {
		t.Fatalf("UserKey = %q", got.UserKey())
	}

	// Advance past the token expiry: the session must be rejected even though the
	// cache TTL has not elapsed yet.
	sessions.SetNow(func() time.Time { return expires.Add(time.Second) })
	if _, ok, _ := sessions.Load(ctx, sid); ok {
		t.Fatal("expired session must not load")
	}

	// Logout invalidates immediately.
	sessions.SetNow(func() time.Time { return now })
	if err := sessions.Delete(ctx, sid); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, _ := sessions.Load(ctx, sid); ok {
		t.Fatal("deleted session must not load")
	}
	if _, ok, _ := sessions.Load(ctx, "not-a-valid-id"); ok {
		t.Fatal("invalid session id must not load")
	}
}
