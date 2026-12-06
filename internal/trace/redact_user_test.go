package trace

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSanitizeUserPastedCredentials(t *testing.T) {
	secrets := []string{
		"zhihu-opaque-env-42",
		"redis-opaque-42",
		"basic-credential-42",
		"refresh-opaque-42",
		"query-token-42",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLTQyIn0.signature-42",
		"mysql-opaque-42",
		"oauth-app-key-42",
	}
	input := map[string]any{
		"request": map[string]any{
			"decision_text": "配置是 ZHIHU_ACCESS_SECRET=zhihu-opaque-env-42 REDIS_PASSWORD=redis-opaque-42 Authorization: Basic basic-credential-42 refresh_token=refresh-opaque-42 https://x.test/?access_token=query-token-42&x=1 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLTQyIn0.signature-42 mysql://u:mysql-opaque-42@tcp(db:3306)/x OAUTH_APP_KEY=oauth-app-key-42",
		},
	}
	out := sanitize(input)
	encoded := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(toString(out), " ", "")))
	for _, secret := range secrets {
		if strings.Contains(encoded, strings.ToLower(secret)) {
			t.Fatalf("credential survived sanitize: %q in %s", secret, encoded)
		}
	}
	if !strings.Contains(encoded, "[redacted]") {
		t.Fatal("sanitized text has no redaction marker")
	}
}

func toString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
