package main

import (
	"net/http"
	"testing"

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
