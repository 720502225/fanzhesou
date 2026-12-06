package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/auth"
	"fanzhesou/internal/config"
)

// TestCookieSecurityAttributes pins the v0.6 cookie contract:
//   - every cookie is HttpOnly and SameSite=Lax (Lax is required so the browser
//     sends the OAuth state cookie back on the top-level redirect from Zhihu),
//   - COOKIE_SECURE flips the Secure flag for both the anonymous UID cookie and
//     the OAuth session/state cookies, and nothing else about the cookie changes.
func TestCookieSecurityAttributes(t *testing.T) {
	cases := []struct {
		name   string
		secure bool
	}{
		{name: "localhost HTTP", secure: false},
		{name: "HTTPS deployment", secure: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oauth := auth.New(auth.Options{
				AppID:        "app-id",
				AppKey:       "app-key",
				RedirectURI:  "http://127.0.0.1:8080/api/v1/auth/zhihu/callback",
				AuthorizeURL: "https://openapi.zhihu.com/authorize",
			})
			env := newTestEnv(t, func(cfg *config.Config) {
				cfg.OAuthAppID = "app-id"
				cfg.OAuthAppKey = "app-key"
				cfg.CookieSecure = tc.secure
			}, oauth)

			// Anonymous request: the UID cookie is minted on first use.
			anon := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/quota/me"})
			uidCookie := findCookie(anon, config.UIDCookieName)
			if uidCookie == nil || uidCookie.Value == "" {
				t.Fatalf("anonymous request must set %s", config.UIDCookieName)
			}
			assertCookieFlags(t, "uid", uidCookie, tc.secure, "/")

			// OAuth login: the CSRF state cookie is scoped to the auth path.
			login := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/zhihu/login"})
			if login.Code != http.StatusFound {
				t.Fatalf("login status = %d body=%s", login.Code, login.Body.String())
			}
			stateCookie := findCookie(login, config.OAuthStateCookieName)
			if stateCookie == nil || stateCookie.Value == "" {
				t.Fatalf("login must set %s", config.OAuthStateCookieName)
			}
			assertCookieFlags(t, "oauth state", stateCookie, tc.secure, "/api/v1/auth/zhihu")

			// A failed callback still clears the state cookie with the same flags.
			bad := env.do(httpRequest{method: http.MethodGet,
				path:    "/api/v1/auth/zhihu/callback?authorization_code=abc&state=wrong",
				cookies: []*http.Cookie{stateCookie}})
			if bad.Code != http.StatusBadRequest {
				t.Fatalf("wrong state status = %d", bad.Code)
			}
			cleared := findCookie(bad, config.OAuthStateCookieName)
			if cleared == nil {
				t.Fatalf("failed callback must clear %s", config.OAuthStateCookieName)
			}
			if cleared.MaxAge >= 0 {
				t.Fatalf("cleared state cookie MaxAge = %d, want < 0", cleared.MaxAge)
			}
			assertCookieFlags(t, "cleared oauth state", cleared, tc.secure, "/api/v1/auth/zhihu")
		})
	}
}

func assertCookieFlags(t *testing.T, label string, cookie *http.Cookie, secure bool, path string) {
	t.Helper()
	if !cookie.HttpOnly {
		t.Errorf("%s cookie must be HttpOnly", label)
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("%s cookie SameSite = %v, want Lax", label, cookie.SameSite)
	}
	if cookie.Secure != secure {
		t.Errorf("%s cookie Secure = %v, want %v (COOKIE_SECURE)", label, cookie.Secure, secure)
	}
	if cookie.Path != path {
		t.Errorf("%s cookie Path = %q, want %q", label, cookie.Path, path)
	}
}

// TestSessionCookieSecurityAttributes pins the login session cookie itself (not
// just the anonymous UID and OAuth state cookies): HttpOnly, SameSite=Lax (never
// Strict, so the OAuth top-level redirect keeps the cookie), and Secure following
// COOKIE_SECURE. Logout clears it with the same attributes.
func TestSessionCookieSecurityAttributes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, secure := range []bool{false, true} {
		env := newTestEnv(t, func(cfg *config.Config) {
			cfg.CookieSecure = secure
		}, nil)

		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		env.server.setSessionCookie(ctx, "session-id-123")
		session := findCookie(recorder, config.SessionCookieName)
		if session == nil || session.Value != "session-id-123" {
			t.Fatalf("secure=%v: session cookie = %+v", secure, session)
		}
		assertCookieFlags(t, "session", session, secure, "/")
		if session.MaxAge <= 0 {
			t.Errorf("session cookie MaxAge = %d, want > 0", session.MaxAge)
		}

		clearedRecorder := httptest.NewRecorder()
		clearCtx, _ := gin.CreateTestContext(clearedRecorder)
		env.server.clearSessionCookie(clearCtx)
		cleared := findCookie(clearedRecorder, config.SessionCookieName)
		if cleared == nil {
			t.Fatalf("secure=%v: logout must clear the session cookie", secure)
		}
		if cleared.MaxAge >= 0 {
			t.Errorf("cleared session cookie MaxAge = %d, want < 0", cleared.MaxAge)
		}
		assertCookieFlags(t, "cleared session", cleared, secure, "/")
	}
}

// TestOAuthUnconfiguredDegradesSmoothly proves an instance without OAuth app
// credentials answers login/me/callback/logout without a 500. Anonymous use must
// remain fully available.
func TestOAuthUnconfiguredDegradesSmoothly(t *testing.T) {
	env := newTestEnv(t, nil, nil) // auth.New(Options{}) => disabled

	login := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/zhihu/login"})
	if login.Code != http.StatusOK {
		t.Fatalf("login without oauth = %d body=%s, want 200", login.Code, login.Body.String())
	}
	if !strings.Contains(login.Body.String(), `"oauth_enabled":false`) {
		t.Fatalf("login body does not report disabled oauth: %s", login.Body.String())
	}
	if findCookie(login, config.OAuthStateCookieName) != nil {
		t.Fatalf("disabled oauth must not mint a state cookie")
	}

	callback := env.do(httpRequest{method: http.MethodGet,
		path: "/api/v1/auth/zhihu/callback?code=abc&state=def"})
	if callback.Code != http.StatusBadRequest {
		t.Fatalf("callback without oauth = %d, want 400 (not 500)", callback.Code)
	}
	if !strings.Contains(callback.Body.String(), "oauth_disabled") {
		t.Fatalf("callback body = %s, want oauth_disabled", callback.Body.String())
	}

	me := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/me"})
	if me.Code != http.StatusOK {
		t.Fatalf("auth/me without oauth = %d, want 200", me.Code)
	}
	if !strings.Contains(me.Body.String(), `"oauth_enabled":false`) {
		t.Fatalf("auth/me body = %s, want oauth_enabled=false", me.Body.String())
	}

	logout := env.do(httpRequest{method: http.MethodPost, path: "/api/v1/auth/logout"})
	if logout.Code != http.StatusOK {
		t.Fatalf("logout without oauth = %d, want 200", logout.Code)
	}
}
