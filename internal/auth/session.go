package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"fanzhesou/internal/model"
)

// Session is the server-side record referenced by the fzs_session cookie. The
// access token only ever lives in Redis with a TTL; it is never written to MySQL,
// logged or returned to the browser.
type Session struct {
	AccessToken string    `json:"access_token"`
	UID         string    `json:"uid"`
	Name        string    `json:"name,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	ExpiresAt   time.Time `json:"expires_at"`
	CreatedAt   time.Time `json:"created_at"`
}

// UserKey returns the canonical model key for this session ("zhihu:<uid>").
func (s Session) UserKey() string { return "zhihu:" + s.UID }

// SessionStore persists OAuth sessions in model.Cache (Redis in production,
// memory in tests) under the "session:" namespace.
type SessionStore struct {
	cache model.Cache
	ttl   time.Duration
	now   func() time.Time
}

// NewSessionStore builds a session store. A non-positive ttl defaults to 30 days.
func NewSessionStore(cache model.Cache, ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	return &SessionStore{cache: cache, ttl: ttl, now: time.Now}
}

// SetNow injects a clock for expiry tests.
func (s *SessionStore) SetNow(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Save stores a session with the configured TTL (or the token expiry if sooner).
func (s *SessionStore) Save(ctx context.Context, sessionID string, sess Session) error {
	if s == nil || s.cache == nil {
		return fmt.Errorf("%w: no cache configured", ErrSessionMissing)
	}
	sessionID = strings.TrimSpace(sessionID)
	if !validSessionID(sessionID) {
		return fmt.Errorf("%w: invalid session id", ErrInvalidArgument)
	}
	if strings.TrimSpace(sess.AccessToken) == "" {
		return fmt.Errorf("%w: access token is required", ErrInvalidArgument)
	}
	now := s.now().UTC()
	sess.CreatedAt = now
	ttl := s.ttl
	if !sess.ExpiresAt.IsZero() {
		if until := sess.ExpiresAt.Sub(now); until > 0 && until < ttl {
			ttl = until
		}
	}
	raw, err := json.Marshal(sess)
	if err != nil {
		return fmt.Errorf("auth: encode session: %w", err)
	}
	if err := s.cache.Set(ctx, sessionKey(sessionID), raw, ttl); err != nil {
		return fmt.Errorf("auth: save session: %w", err)
	}
	return nil
}

// Load returns a session, rejecting expired entries even if the cache still holds
// them (belt and braces around Redis TTL).
func (s *SessionStore) Load(ctx context.Context, sessionID string) (Session, bool, error) {
	if s == nil || s.cache == nil {
		return Session{}, false, nil
	}
	sessionID = strings.TrimSpace(sessionID)
	if !validSessionID(sessionID) {
		return Session{}, false, nil
	}
	raw, ok, err := s.cache.Get(ctx, sessionKey(sessionID))
	if err != nil {
		return Session{}, false, fmt.Errorf("auth: load session: %w", err)
	}
	if !ok {
		return Session{}, false, nil
	}
	var sess Session
	if err := json.Unmarshal(raw, &sess); err != nil {
		return Session{}, false, nil
	}
	if sess.AccessToken == "" || sess.UID == "" {
		return Session{}, false, nil
	}
	if !sess.ExpiresAt.IsZero() && !s.now().UTC().Before(sess.ExpiresAt) {
		return Session{}, false, nil
	}
	return sess, true, nil
}

// Delete removes a session (logout). TTL expiry alone would leave the token valid.
func (s *SessionStore) Delete(ctx context.Context, sessionID string) error {
	if s == nil || s.cache == nil {
		return nil
	}
	sessionID = strings.TrimSpace(sessionID)
	if !validSessionID(sessionID) {
		return nil
	}
	return s.cache.Set(ctx, sessionKey(sessionID), []byte("{}"), time.Second)
}

func sessionKey(sessionID string) string { return "session:" + sessionID }

// validSessionID bounds the cookie value so it can never be used to forge a key.
func validSessionID(id string) bool {
	if len(id) < 16 || len(id) > 128 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// SanitizeAvatarURL is exported for the HTTP layer (defense in depth).
func SanitizeAvatarURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return u.String()
}
