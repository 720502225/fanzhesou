package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// configEnvKeys is every environment variable Load understands. Tests clear them before
// each case so a developer's real environment (or a previous godotenv.Load) cannot leak
// into assertions.
var configEnvKeys = []string{
	"APP_ENV",
	"APP_ADDR",
	"MYSQL_DSN",
	"REDIS_ADDR",
	"REDIS_PASSWORD",
	"DEEPSEEK_API_KEY",
	"DEEPSEEK_BASE_URL",
	"DEEPSEEK_MODEL",
	"ZHIHU_ACCESS_SECRET",
	"ZHIHU_MAX_CALLS",
	"GLOBAL_MAX_CALLS",
	"HOT_LIST_MAX_CALLS",
	"QUESTION_MAX_CALLS",
	"USER_DATA_MAX_CALLS",
	"FREE_DECISION_QUOTA",
	"DAILY_FREE_GLOBAL_CAP",
	"BYOK_DAILY_SEARCH_LIMIT",
	"BYOK_DAILY_IP_LIMIT",
	"CLARIFY_DAILY_IP_LIMIT",
	"ZHIHU_OAUTH_APP_ID",
	"ZHIHU_OAUTH_APP_KEY",
	"ZHIHU_OAUTH_REDIRECT_URI",
	"OAUTH_STATE_TTL",
	"SESSION_COOKIE_TTL",
	"UID_COOKIE_TTL",
	"COOKIE_SECURE",
	"CORS_ORIGINS",
	"ALLOW_DEMO_FALLBACK",
	"LOG_LEVEL",
	"SCHEMA_PATH",
	"WEB_DIR",
}

// clearConfigEnv empties every config env var for the duration of the test.
// NOTE: godotenv.Load writes to the process environment, so config tests must not run in
// parallel; t.Setenv already enforces that.
func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range configEnvKeys {
		// t.Setenv registers the restore of the developer's original value; unsetting it
		// afterwards is required because godotenv v1.5.1 skips keys that merely exist in
		// the environment (even with an empty value).
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
}

func writeDotEnv(t *testing.T, root string, lines ...string) {
	t.Helper()
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(body), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
}

func TestLoadDefaultsWithoutDotEnv(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()

	cfg, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Root != root {
		t.Errorf("Root = %q, want %q", cfg.Root, root)
	}
	if cfg.Env != DefaultEnv {
		t.Errorf("Env = %q, want %q", cfg.Env, DefaultEnv)
	}
	if cfg.Addr != "127.0.0.1:8080" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.RedisAddr != "127.0.0.1:16379" {
		t.Errorf("RedisAddr = %q", cfg.RedisAddr)
	}
	if !strings.Contains(cfg.MySQLDSN, "127.0.0.1:13306") {
		t.Errorf("MySQLDSN %q must target the compose host port 13306", cfg.MySQLDSN)
	}
	if cfg.DeepSeekBaseURL != "https://api.deepseek.com" {
		t.Errorf("DeepSeekBaseURL = %q", cfg.DeepSeekBaseURL)
	}
	if cfg.DeepSeekModel != "deepseek-chat" {
		t.Errorf("DeepSeekModel = %q", cfg.DeepSeekModel)
	}
	if cfg.ZhihuMaxCalls != DefaultZhihuMaxCalls {
		t.Errorf("ZhihuMaxCalls = %d, want %d", cfg.ZhihuMaxCalls, DefaultZhihuMaxCalls)
	}
	if cfg.GlobalMaxCalls != DefaultGlobalMaxCalls {
		t.Errorf("GlobalMaxCalls = %d, want %d", cfg.GlobalMaxCalls, DefaultGlobalMaxCalls)
	}
	if cfg.HotListMaxCalls != DefaultHotListMaxCalls {
		t.Errorf("HotListMaxCalls = %d, want %d", cfg.HotListMaxCalls, DefaultHotListMaxCalls)
	}
	if cfg.QuestionMaxCalls != DefaultQuestionMaxCalls {
		t.Errorf("QuestionMaxCalls = %d, want %d", cfg.QuestionMaxCalls, DefaultQuestionMaxCalls)
	}
	if cfg.UserDataMaxCalls != DefaultUserDataMaxCalls {
		t.Errorf("UserDataMaxCalls = %d, want %d", cfg.UserDataMaxCalls, DefaultUserDataMaxCalls)
	}
	if cfg.FreeDecisionQuota != DefaultFreeDecisionQuota {
		t.Errorf("FreeDecisionQuota = %d", cfg.FreeDecisionQuota)
	}
	if cfg.DailyFreeGlobalCap != DefaultDailyFreeGlobalCap {
		t.Errorf("DailyFreeGlobalCap = %d", cfg.DailyFreeGlobalCap)
	}
	if cfg.OAuthEnabled() {
		t.Error("OAuthEnabled must be false without an app id/key")
	}
	if cfg.OAuthRedirectURI != DefaultOAuthRedirectURI {
		t.Errorf("OAuthRedirectURI = %q", cfg.OAuthRedirectURI)
	}
	if cfg.CookieSecure {
		t.Error("CookieSecure must default to false for localhost HTTP")
	}
	if len(cfg.CORSOrigins) == 0 {
		t.Error("CORSOrigins must default to the local origins")
	}
	if cfg.SessionCookieTTL != DefaultSessionCookieTTL {
		t.Errorf("SessionCookieTTL = %v", cfg.SessionCookieTTL)
	}
	if !cfg.AllowDemoFallback {
		t.Error("AllowDemoFallback should default to true")
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q", cfg.LogLevel)
	}
	if cfg.SchemaPath != filepath.Join(root, "migrations", "schema.sql") {
		t.Errorf("SchemaPath = %q", cfg.SchemaPath)
	}
	if cfg.WebDir != filepath.Join(root, "web") {
		t.Errorf("WebDir = %q", cfg.WebDir)
	}
	if cfg.DeepSeekConfigured() {
		t.Error("DeepSeekConfigured should be false without a key")
	}
	if cfg.ZhihuConfigured() {
		t.Error("ZhihuConfigured should be false without a secret")
	}
	if !cfg.UsesOfflineEngine() {
		t.Error("UsesOfflineEngine should be true when no key is configured")
	}
	for _, want := range []string{"parseTime=true", "charset=utf8mb4", "/fanzhesou?"} {
		if !strings.Contains(cfg.MySQLDSN, want) {
			t.Errorf("MySQLDSN %q missing %q", cfg.MySQLDSN, want)
		}
	}
}

func TestLoadReadsDotEnv(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	writeDotEnv(t, root,
		"# local demo config",
		"APP_ENV=production",
		"APP_ADDR=127.0.0.1:9090",
		"REDIS_ADDR=127.0.0.1:6380",
		"REDIS_PASSWORD=redis-dotenv-secret",
		"DEEPSEEK_API_KEY=sk-dotenv-secret-value",
		"DEEPSEEK_BASE_URL=https://api.deepseek.com/v1/",
		"DEEPSEEK_MODEL=deepseek-reasoner",
		"ZHIHU_ACCESS_SECRET=zhihu-dotenv-secret",
		"ZHIHU_MAX_CALLS=12",
		"ALLOW_DEMO_FALLBACK=false",
		"LOG_LEVEL=DEBUG",
		"SCHEMA_PATH=db/schema.sql",
		"WEB_DIR=public",
	)

	cfg, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Env != "production" {
		t.Errorf("Env = %q", cfg.Env)
	}
	if cfg.Addr != "127.0.0.1:9090" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.RedisAddr != "127.0.0.1:6380" {
		t.Errorf("RedisAddr = %q", cfg.RedisAddr)
	}
	if cfg.RedisPassword != "redis-dotenv-secret" {
		t.Errorf("RedisPassword = %q", cfg.RedisPassword)
	}
	if cfg.DeepSeekAPIKey != "sk-dotenv-secret-value" {
		t.Errorf("DeepSeekAPIKey = %q", cfg.DeepSeekAPIKey)
	}
	if cfg.DeepSeekBaseURL != "https://api.deepseek.com/v1" {
		t.Errorf("DeepSeekBaseURL = %q (trailing slash must be trimmed)", cfg.DeepSeekBaseURL)
	}
	if cfg.DeepSeekModel != "deepseek-reasoner" {
		t.Errorf("DeepSeekModel = %q", cfg.DeepSeekModel)
	}
	if cfg.ZhihuAccessSecret != "zhihu-dotenv-secret" {
		t.Errorf("ZhihuAccessSecret = %q", cfg.ZhihuAccessSecret)
	}
	if cfg.ZhihuMaxCalls != 12 {
		t.Errorf("ZhihuMaxCalls = %d", cfg.ZhihuMaxCalls)
	}
	if cfg.AllowDemoFallback {
		t.Error("AllowDemoFallback should be false")
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q", cfg.LogLevel)
	}
	if cfg.SchemaPath != filepath.Join(root, "db", "schema.sql") {
		t.Errorf("SchemaPath = %q", cfg.SchemaPath)
	}
	if cfg.WebDir != filepath.Join(root, "public") {
		t.Errorf("WebDir = %q", cfg.WebDir)
	}
	if !cfg.DeepSeekConfigured() || !cfg.ZhihuConfigured() {
		t.Error("credentials from .env must mark the integrations as configured")
	}
	if cfg.UsesOfflineEngine() {
		t.Error("UsesOfflineEngine must be false when a key and demo fallback are available")
	}
}

func TestProcessEnvOverridesDotEnv(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	writeDotEnv(t, root,
		"APP_ADDR=127.0.0.1:9090",
		"DEEPSEEK_API_KEY=from-dotenv",
	)
	t.Setenv("APP_ADDR", "127.0.0.1:7070")
	t.Setenv("DEEPSEEK_API_KEY", "from-process-env")

	cfg, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != "127.0.0.1:7070" {
		t.Errorf("Addr = %q, process env must win over .env", cfg.Addr)
	}
	if cfg.DeepSeekAPIKey != "from-process-env" {
		t.Errorf("DeepSeekAPIKey = %q, process env must win over .env", cfg.DeepSeekAPIKey)
	}
}

func TestDotEnvIsOptional(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	if _, err := os.Stat(filepath.Join(root, ".env")); !os.IsNotExist(err) {
		t.Fatalf("test precondition: .env must not exist")
	}
	if _, err := Load(root); err != nil {
		t.Fatalf("Load without .env must succeed: %v", err)
	}
}

func TestMalformedDotEnvFails(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	// '@' is not legal in a dotenv key, so godotenv must reject the file.
	writeDotEnv(t, root, "BAD@KEY=value")
	if _, err := Load(root); err == nil {
		t.Fatal("Load must reject a malformed .env")
	}
}

func TestMissingRootFails(t *testing.T) {
	clearConfigEnv(t)
	if _, err := Load(filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
		t.Fatal("Load must reject a non-existent project root")
	}
}

func TestQuotaNormalization(t *testing.T) {
	cases := []struct {
		raw     string
		want    int
		wantErr bool
	}{
		{"", DefaultZhihuMaxCalls, false},
		{"500", 500, false},
		{"35", 35, false},
		{"12", 12, false},
		{"100", 100, false},
		{"3999", 3999, false},
		{"4000", 4000, false},
		{"5000", MaxZhihuCalls, false},
		{"5001", MaxZhihuCalls, false}, // v0.6.1 contract: capped at 5000, never rejected
		{"100000", MaxZhihuCalls, false},
		{"0", DefaultZhihuMaxCalls, false},
		{"-5", DefaultZhihuMaxCalls, false},
		{"abc", 0, true},
		{"1.5", 0, true},
		{" 7 ", 7, false},
	}
	for _, tc := range cases {
		t.Run("raw="+tc.raw, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("ZHIHU_MAX_CALLS", tc.raw)
			cfg, err := Load(t.TempDir())
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Load(%q) want error, got cfg.ZhihuMaxCalls=%d", tc.raw, cfg.ZhihuMaxCalls)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load(%q): %v", tc.raw, err)
			}
			if cfg.ZhihuMaxCalls != tc.want {
				t.Errorf("ZhihuMaxCalls = %d, want %d", cfg.ZhihuMaxCalls, tc.want)
			}
			if cfg.ZhihuMaxCalls > MaxZhihuCalls {
				t.Errorf("quota %d exceeds hard cap %d", cfg.ZhihuMaxCalls, MaxZhihuCalls)
			}
		})
	}
}

// TestPerAPICallCaps verifies the four new budgets default correctly and can only be
// lowered: values above the hard ceiling are clamped, never rejected.
func TestPerAPICallCaps(t *testing.T) {
	cases := []struct {
		env string
		raw string
		def int
		max int
		get func(Config) int
	}{
		{"GLOBAL_MAX_CALLS", "99999", DefaultGlobalMaxCalls, MaxGlobalMaxCalls, func(c Config) int { return c.GlobalMaxCalls }},
		{"HOT_LIST_MAX_CALLS", "99999", DefaultHotListMaxCalls, MaxHotListMaxCalls, func(c Config) int { return c.HotListMaxCalls }},
		{"QUESTION_MAX_CALLS", "99999", DefaultQuestionMaxCalls, MaxQuestionMaxCalls, func(c Config) int { return c.QuestionMaxCalls }},
		{"USER_DATA_MAX_CALLS", "99999", DefaultUserDataMaxCalls, MaxUserDataMaxCalls, func(c Config) int { return c.UserDataMaxCalls }},
	}
	for _, tc := range cases {
		t.Run(tc.env+"_default", func(t *testing.T) {
			clearConfigEnv(t)
			cfg, err := Load(t.TempDir())
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := tc.get(cfg); got != tc.def {
				t.Errorf("default = %d, want %d", got, tc.def)
			}
		})
		t.Run(tc.env+"_capped", func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv(tc.env, tc.raw)
			cfg, err := Load(t.TempDir())
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := tc.get(cfg); got != tc.max {
				t.Errorf("capped = %d, want %d", got, tc.max)
			}
		})
		t.Run(tc.env+"_lowered", func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv(tc.env, "3")
			cfg, err := Load(t.TempDir())
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := tc.get(cfg); got != 3 {
				t.Errorf("lowered = %d, want 3", got)
			}
		})
	}
}

// TestOfficialV061QuotaValues pins the exact v0.6.1 official values and the
// BYOK/clarify defaults, so .env.example and config cannot drift apart.
func TestOfficialV061QuotaValues(t *testing.T) {
	clearConfigEnv(t)
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, check := range []struct {
		name string
		got  int
		want int
	}{
		{"ZHIHU_MAX_CALLS", cfg.ZhihuMaxCalls, 5000},
		{"GLOBAL_MAX_CALLS", cfg.GlobalMaxCalls, 5000},
		{"HOT_LIST_MAX_CALLS", cfg.HotListMaxCalls, 100},
		{"QUESTION_MAX_CALLS", cfg.QuestionMaxCalls, 100},
		{"USER_DATA_MAX_CALLS", cfg.UserDataMaxCalls, 10000},
		{"BYOK_DAILY_SEARCH_LIMIT", cfg.ByokDailySearchLimit, 25},
		{"BYOK_DAILY_IP_LIMIT", cfg.ByokDailyIPLimit, 50},
		{"CLARIFY_DAILY_IP_LIMIT", cfg.ClarifyDailyIPLimit, 50},
	} {
		if check.got != check.want {
			t.Errorf("%s = %d, want %d", check.name, check.got, check.want)
		}
	}
	// The startup slog config group is the operator-visible proof that the .env
	// values loaded; it must include all eight numeric caps.
	logFields := cfg.LogFields()
	for key, want := range map[string]string{
		"zhihu_max_calls":         "5000",
		"global_max_calls":        "5000",
		"hot_list_max_calls":      "100",
		"question_max_calls":      "100",
		"user_data_max_calls":     "10000",
		"byok_daily_search_limit": "25",
		"byok_daily_ip_limit":     "50",
		"clarify_daily_ip_limit":  "50",
	} {
		if got := logFields[key]; got != want {
			t.Errorf("LogFields[%s] = %q, want %q", key, got, want)
		}
	}
	// Explicit env overrides are loaded and clamped.
	t.Setenv("BYOK_DAILY_SEARCH_LIMIT", "99999")
	t.Setenv("BYOK_DAILY_IP_LIMIT", "0")
	t.Setenv("CLARIFY_DAILY_IP_LIMIT", "7")
	cfg, err = Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load overrides: %v", err)
	}
	if cfg.ByokDailySearchLimit != MaxByokDailySearchLimit {
		t.Errorf("BYOK cap = %d, want ceiling %d", cfg.ByokDailySearchLimit, MaxByokDailySearchLimit)
	}
	if cfg.ByokDailyIPLimit != DefaultByokDailyIPLimit {
		t.Errorf("zero BYOK IP cap = %d, want default %d", cfg.ByokDailyIPLimit, DefaultByokDailyIPLimit)
	}
	if cfg.ClarifyDailyIPLimit != 7 {
		t.Errorf("clarify cap = %d, want 7", cfg.ClarifyDailyIPLimit)
	}
}

func TestFreeQuotaCaps(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FREE_DECISION_QUOTA", "1000")
	t.Setenv("DAILY_FREE_GLOBAL_CAP", "999999")
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.FreeDecisionQuota != MaxFreeDecisionQuota {
		t.Errorf("FreeDecisionQuota = %d, want cap %d", cfg.FreeDecisionQuota, MaxFreeDecisionQuota)
	}
	if cfg.DailyFreeGlobalCap != MaxDailyFreeGlobalCap {
		t.Errorf("DailyFreeGlobalCap = %d, want cap %d", cfg.DailyFreeGlobalCap, MaxDailyFreeGlobalCap)
	}
}

// TestOAuthEnabled covers the optional-OAuth matrix: only a complete app id + key
// enables the button.
func TestOAuthEnabled(t *testing.T) {
	cases := []struct {
		name string
		id   string
		key  string
		want bool
	}{
		{"absent", "", "", false},
		{"id_only", "app-id", "", false},
		{"key_only", "", "app-key", false},
		{"enabled", "app-id", "app-key", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			if tc.id != "" {
				t.Setenv("ZHIHU_OAUTH_APP_ID", tc.id)
			}
			if tc.key != "" {
				t.Setenv("ZHIHU_OAUTH_APP_KEY", tc.key)
			}
			cfg, err := Load(t.TempDir())
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.OAuthEnabled() != tc.want {
				t.Errorf("OAuthEnabled = %v, want %v", cfg.OAuthEnabled(), tc.want)
			}
		})
	}
}

func TestOAuthConfigFromDotEnv(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	writeDotEnv(t, root,
		"ZHIHU_OAUTH_APP_ID=dotenv-app-id",
		"ZHIHU_OAUTH_APP_KEY=dotenv-app-key-secret",
		"ZHIHU_OAUTH_REDIRECT_URI=https://fzs.example.com/api/v1/auth/zhihu/callback",
		"COOKIE_SECURE=true",
	)
	cfg, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.OAuthEnabled() {
		t.Fatal("OAuthEnabled = false with a complete app id/key")
	}
	if cfg.OAuthAppKey != "dotenv-app-key-secret" {
		t.Errorf("OAuthAppKey = %q", cfg.OAuthAppKey)
	}
	if cfg.OAuthRedirectURI != "https://fzs.example.com/api/v1/auth/zhihu/callback" {
		t.Errorf("OAuthRedirectURI = %q", cfg.OAuthRedirectURI)
	}
	if !cfg.CookieSecure {
		t.Error("CookieSecure should be true from .env")
	}
	rendered := cfg.String()
	if strings.Contains(rendered, "dotenv-app-key-secret") || strings.Contains(rendered, "dotenv-app") {
		t.Errorf("String leaks the OAuth app key: %s", rendered)
	}
}

func TestInvalidOAuthConfigFails(t *testing.T) {
	cases := []struct {
		key   string
		value string
	}{
		{"ZHIHU_OAUTH_REDIRECT_URI", "ftp://127.0.0.1/callback"},
		{"ZHIHU_OAUTH_REDIRECT_URI", "http://user:pw@127.0.0.1/callback"},
		{"ZHIHU_OAUTH_REDIRECT_URI", "not a url"},
		{"CORS_ORIGINS", "*"},
		{"CORS_ORIGINS", "http://127.0.0.1:8080/app"},
		{"SESSION_COOKIE_TTL", "not-a-duration"},
		{"OAUTH_STATE_TTL", "1s"},
	}
	for _, tc := range cases {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv(tc.key, tc.value)
			if _, err := Load(t.TempDir()); err == nil {
				t.Fatalf("Load with %s=%q must fail", tc.key, tc.value)
			}
		})
	}
}

func TestAddrNormalization(t *testing.T) {
	cases := []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{"127.0.0.1:8080", "127.0.0.1:8080", false},
		{"localhost:8081", "localhost:8081", false},
		{":8082", "127.0.0.1:8082", false},
		{"8083", "127.0.0.1:8083", false},
		{"localhost", "localhost:8080", false},
		{"0.0.0.0:9000", "0.0.0.0:9000", false},
		{"127.0.0.1:0", "", true},
		{"127.0.0.1:99999", "", true},
		{"bad:host:port", "", true},
		{"has space:8080", "", true},
	}
	for _, tc := range cases {
		t.Run("raw="+tc.raw, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("APP_ADDR", tc.raw)
			cfg, err := Load(t.TempDir())
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Load with APP_ADDR=%q must fail", tc.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load with APP_ADDR=%q: %v", tc.raw, err)
			}
			if cfg.Addr != tc.want {
				t.Errorf("Addr = %q, want %q", cfg.Addr, tc.want)
			}
		})
	}
}

func TestRedisAddrNormalization(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("REDIS_ADDR", "6379")
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RedisAddr != "127.0.0.1:6379" {
		t.Errorf("RedisAddr = %q, want 127.0.0.1:6379", cfg.RedisAddr)
	}

	// A bare host takes the compose host port as the default.
	clearConfigEnv(t)
	t.Setenv("REDIS_ADDR", "redis.local")
	cfg, err = Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RedisAddr != "redis.local:16379" {
		t.Errorf("RedisAddr = %q, want redis.local:16379", cfg.RedisAddr)
	}
}

func TestMySQLDSNNormalization(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("MYSQL_DSN", "fanzhesou:secret@tcp(127.0.0.1:13306)/fanzhesou")
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	mc, err := mysql.ParseDSN(cfg.MySQLDSN)
	if err != nil {
		t.Fatalf("normalized DSN does not parse: %v", err)
	}
	if !mc.ParseTime {
		t.Error("normalized DSN must enable parseTime")
	}
	if mc.Loc != time.UTC {
		t.Errorf("normalized DSN Loc = %v, want UTC", mc.Loc)
	}
	if mc.Timeout != 3*time.Second || mc.ReadTimeout != 5*time.Second || mc.WriteTimeout != 5*time.Second {
		t.Errorf("timeouts = %v/%v/%v, want 3s/5s/5s", mc.Timeout, mc.ReadTimeout, mc.WriteTimeout)
	}
	if !strings.Contains(cfg.MySQLDSN, "charset=utf8mb4") {
		t.Errorf("normalized DSN %q must include charset=utf8mb4", cfg.MySQLDSN)
	}
	if strings.Count(cfg.MySQLDSN, "charset=") != 1 {
		t.Errorf("normalized DSN %q must contain exactly one charset parameter", cfg.MySQLDSN)
	}
	if mc.Collation != "utf8mb4_unicode_ci" {
		t.Errorf("collation = %q", mc.Collation)
	}
	if mc.DBName != "fanzhesou" {
		t.Errorf("DBName = %q", mc.DBName)
	}
}

func TestInvalidValuesFail(t *testing.T) {
	cases := []struct {
		key   string
		value string
	}{
		{"LOG_LEVEL", "trace"},
		{"ALLOW_DEMO_FALLBACK", "maybe"},
		{"MYSQL_DSN", "definitely-not-a-dsn"},
		{"MYSQL_DSN", "user:pw@tcp(127.0.0.1:13306)/"},
		{"DEEPSEEK_BASE_URL", "ftp://api.deepseek.com"},
		{"DEEPSEEK_BASE_URL", "https://user:pw@api.deepseek.com"},
		{"DEEPSEEK_BASE_URL", "https://api.deepseek.com?x=1"},
		{"DEEPSEEK_MODEL", "two words"},
	}
	for _, tc := range cases {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv(tc.key, tc.value)
			if _, err := Load(t.TempDir()); err == nil {
				t.Fatalf("Load with %s=%q must fail", tc.key, tc.value)
			}
		})
	}
}

func TestSecretRedaction(t *testing.T) {
	clearConfigEnv(t)
	cfg := Config{
		Root:               "/tmp/fanzhesou",
		Env:                "local",
		Addr:               "127.0.0.1:8080",
		MySQLDSN:           "fanzhesou:mysql-super-secret@tcp(127.0.0.1:3306)/fanzhesou?parseTime=true",
		RedisAddr:          "127.0.0.1:6379",
		RedisPassword:      "redis-super-secret",
		DeepSeekAPIKey:     "sk-super-secret-key-value",
		DeepSeekBaseURL:    "https://api.deepseek.com",
		DeepSeekModel:      "deepseek-chat",
		ZhihuAccessSecret:  "zhihu-super-secret",
		ZhihuMaxCalls:      35,
		OAuthAppID:         "oauth-app-id-value",
		OAuthAppKey:        "oauth-app-key-super-secret",
		OAuthRedirectURI:   "http://127.0.0.1:8080/api/v1/auth/zhihu/callback",
		FreeDecisionQuota:  2,
		DailyFreeGlobalCap: 200,
		SessionCookieTTL:   DefaultSessionCookieTTL,
		AllowDemoFallback:  true,
		LogLevel:           "info",
		SchemaPath:         "/tmp/fanzhesou/migrations/schema.sql",
		WebDir:             "/tmp/fanzhesou/web",
	}

	secrets := []string{
		"sk-super-secret-key-value",
		"zhihu-super-secret",
		"redis-super-secret",
		"mysql-super-secret",
		"oauth-app-key-super-secret",
	}
	fragments := []string{"sk-super", "zhihu-sup", "redis-sup", "mysql-sup", "oauth-app-key"}

	renderings := map[string]string{
		"String":    cfg.String(),
		"LogFields": renderFields(cfg.LogFields()),
		"slog":      renderSlog(t, cfg),
	}
	for name, rendered := range renderings {
		for _, secret := range secrets {
			if strings.Contains(rendered, secret) {
				t.Errorf("%s output leaks secret %q: %s", name, secret, rendered)
			}
		}
		for _, fragment := range fragments {
			if strings.Contains(rendered, fragment) {
				t.Errorf("%s output leaks secret fragment %q: %s", name, fragment, rendered)
			}
		}
		if !strings.Contains(rendered, "***redacted***") {
			t.Errorf("%s output must show the redaction marker: %s", name, rendered)
		}
	}
	if got := RedactSecret(""); got != "unset" {
		t.Errorf("RedactSecret(\"\") = %q, want unset", got)
	}
	if got := RedactSecret("value"); got != "***redacted***" {
		t.Errorf("RedactSecret(value) = %q", got)
	}
	if cfg.LogFields()["deepseek_api_key"] != "***redacted***" {
		t.Error("deepseek_api_key must be redacted in LogFields")
	}
	if cfg.LogFields()["zhihu_access_secret"] != "***redacted***" {
		t.Error("zhihu_access_secret must be redacted in LogFields")
	}
	if cfg.LogFields()["oauth_app_key"] != "***redacted***" {
		t.Error("oauth_app_key must be redacted in LogFields")
	}
}

func TestSecretRedactionAfterLoad(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	writeDotEnv(t, root,
		"DEEPSEEK_API_KEY=sk-loaded-secret",
		"ZHIHU_ACCESS_SECRET=zhihu-loaded-secret",
		"REDIS_PASSWORD=redis-loaded-secret",
	)
	cfg, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	rendered := cfg.String()
	for _, secret := range []string{"sk-loaded-secret", "zhihu-loaded-secret", "redis-loaded-secret"} {
		if strings.Contains(rendered, secret) {
			t.Errorf("String leaks %q: %s", secret, rendered)
		}
	}
}

func TestRedactDSN(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   "user:secret@tcp(127.0.0.1:3306)/fanzhesou?parseTime=true",
			want: "user:***redacted***@tcp(127.0.0.1:3306)/fanzhesou?parseTime=true",
		},
		{
			in:   "user@tcp(127.0.0.1:3306)/fanzhesou",
			want: "user@tcp(127.0.0.1:3306)/fanzhesou",
		},
		{in: "", want: ""},
		{in: "no-at-sign", want: "no-at-sign"},
	}
	for _, tc := range cases {
		if got := RedactDSN(tc.in); got != tc.want {
			t.Errorf("RedactDSN(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if redacted := RedactDSN(DefaultMySQLDSN); strings.Contains(redacted, "fanzhesou_local_pw") {
		t.Errorf("RedactDSN leaked the default local password: %s", redacted)
	}
}

func TestPathResolution(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	t.Setenv("SCHEMA_PATH", "/opt/zp/schema.sql")
	t.Setenv("WEB_DIR", "static")

	cfg, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SchemaPath != "/opt/zp/schema.sql" {
		t.Errorf("absolute SCHEMA_PATH must be preserved, got %q", cfg.SchemaPath)
	}
	if cfg.WebDir != filepath.Join(root, "static") {
		t.Errorf("relative WEB_DIR must be anchored at root, got %q", cfg.WebDir)
	}
}

func TestDeepSeekConfigured(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DEEPSEEK_API_KEY", "sk-test")
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.DeepSeekConfigured() {
		t.Error("DeepSeekConfigured = false with a key set")
	}
	if cfg.UsesOfflineEngine() {
		t.Error("UsesOfflineEngine = true with a key set")
	}
}

func renderFields(fields map[string]string) string {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	// Deterministic order for assertions/debug output.
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString("=")
		b.WriteString(fields[k])
		b.WriteString(" ")
	}
	return b.String()
}

func renderSlog(t *testing.T, cfg Config) string {
	t.Helper()
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	logger.Info("config loaded", "config", cfg)
	return buf.String()
}
