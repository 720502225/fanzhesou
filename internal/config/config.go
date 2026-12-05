// Package config loads the fanzhesou runtime configuration.
//
// Sources, in priority order:
//  1. the process environment (explicit overrides, used by tests and CI),
//  2. the project-root `.env` file, loaded with godotenv when present (NEVER required),
//  3. the sane local-demo defaults documented in `.env.example`.
//
// The loader validates and normalizes every value so that the rest of the program can
// trust the Config struct: addresses are canonical `host:port`, the MySQL DSN always
// enables UTF-8 + parseTime + UTC + connection timeouts, and the Zhihu call budget can
// never exceed MaxZhihuCalls for this demo.
//
// Secrets (DEEPSEEK_API_KEY, ZHIHU_ACCESS_SECRET, REDIS_PASSWORD and the MySQL password
// embedded in MYSQL_DSN) are read here and must never be logged. Config implements
// slog.LogValuer and provides String/LogFields helpers that only ever print a redacted
// marker, never a key value or fragment.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/joho/godotenv"
)

// Defaults mirrored from .env.example / docs/api_contract.md. They target a single
// local demo machine and are intentionally unprivileged. The default host ports are
// 13306/16379 because docker-compose.yml publishes the containers' 3306/6379 there
// (the host already runs unrelated MySQL/Redis services on the standard ports).
const (
	DefaultEnv             = "local"
	DefaultAddr            = "127.0.0.1:8080"
	DefaultMySQLDSN        = "fanzhesou:fanzhesou_local_pw@tcp(127.0.0.1:13306)/fanzhesou?parseTime=true&charset=utf8mb4&collation=utf8mb4_unicode_ci&timeout=3s&readTimeout=5s&writeTimeout=5s"
	DefaultRedisAddr       = "127.0.0.1:16379"
	DefaultDeepSeekBaseURL = "https://api.deepseek.com"
	DefaultDeepSeekModel   = "deepseek-chat"
	DefaultZhihuMaxCalls   = 500
	DefaultLogLevel        = "info"
	DefaultSchemaFile      = "migrations/schema.sql"
	DefaultWebDir          = "web"
	DefaultRedisPort       = "16379"
	DefaultHTTPPort        = "8080"
)

// MaxZhihuCalls is the hard nightly budget across the whole project. Values above it
// are capped; there is no way to raise it through configuration.
const MaxZhihuCalls = 4000

// Config is the fully validated runtime configuration. All fields are safe to use as-is.
type Config struct {
	// Root is the absolute project root the other paths are anchored at.
	Root string
	// Env is the deployment flavour (APP_ENV), default "local".
	Env string
	// Addr is the canonical HTTP listen address, e.g. "127.0.0.1:8080".
	Addr string
	// MySQLDSN is a go-sql-driver DSN with parseTime, utf8mb4, UTC and timeouts ensured.
	MySQLDSN string
	// RedisAddr is the canonical Redis address; empty disables the Redis cache.
	RedisAddr string
	// RedisPassword is optional. Never log it.
	RedisPassword string
	// DeepSeekAPIKey is optional; empty means deterministic fallback only. Never log it.
	DeepSeekAPIKey string
	// DeepSeekBaseURL is the OpenAI-compatible base URL without a trailing slash.
	DeepSeekBaseURL string
	// DeepSeekModel is the chat model name, default "deepseek-chat".
	DeepSeekModel string
	// ZhihuAccessSecret is optional. Never log it.
	ZhihuAccessSecret string
	// ZhihuMaxCalls is the local hard budget, 1..MaxZhihuCalls (default 500).
	ZhihuMaxCalls int
	// AllowDemoFallback enables the deterministic offline engine when no key is set.
	AllowDemoFallback bool
	// LogLevel is one of debug|info|warn|error.
	LogLevel string
	// SchemaPath is the absolute path of migrations/schema.sql.
	SchemaPath string
	// WebDir is the absolute path of the static web directory.
	WebDir string
}

// Load reads <root>/.env (optional), applies process-environment overrides, normalizes
// everything and returns the configuration. root may be relative; it is resolved to an
// absolute path. A root that is not an existing directory is an error.
func Load(root string) (Config, error) {
	root, err := resolveRoot(root)
	if err != nil {
		return Config{}, err
	}
	if err := loadDotEnv(root); err != nil {
		return Config{}, err
	}

	cfg := Config{
		Root: root,
		Env:  normalizeEnv(envOr("APP_ENV", DefaultEnv)),
	}
	cfg.DeepSeekModel = strings.TrimSpace(envOr("DEEPSEEK_MODEL", DefaultDeepSeekModel))
	if cfg.DeepSeekModel == "" {
		return Config{}, fmt.Errorf("config: DEEPSEEK_MODEL must not be empty")
	}
	if strings.ContainsAny(cfg.DeepSeekModel, " \t\r\n") {
		return Config{}, fmt.Errorf("config: DEEPSEEK_MODEL must not contain whitespace")
	}

	cfg.Addr, err = normalizeListenAddr(envOr("APP_ADDR", DefaultAddr))
	if err != nil {
		return Config{}, err
	}

	cfg.MySQLDSN, err = normalizeMySQLDSN(envOr("MYSQL_DSN", DefaultMySQLDSN))
	if err != nil {
		return Config{}, err
	}

	cfg.RedisAddr, err = normalizeHostPort(envOr("REDIS_ADDR", DefaultRedisAddr), DefaultRedisPort, true)
	if err != nil {
		return Config{}, fmt.Errorf("config: REDIS_ADDR: %w", err)
	}

	cfg.RedisPassword = strings.TrimSpace(os.Getenv("REDIS_PASSWORD"))
	cfg.DeepSeekAPIKey = strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
	cfg.ZhihuAccessSecret = strings.TrimSpace(os.Getenv("ZHIHU_ACCESS_SECRET"))

	cfg.DeepSeekBaseURL, err = normalizeBaseURL(envOr("DEEPSEEK_BASE_URL", DefaultDeepSeekBaseURL))
	if err != nil {
		return Config{}, err
	}

	cfg.ZhihuMaxCalls, err = normalizeQuota(envOr("ZHIHU_MAX_CALLS", strconv.Itoa(DefaultZhihuMaxCalls)))
	if err != nil {
		return Config{}, err
	}

	cfg.AllowDemoFallback, err = envBool("ALLOW_DEMO_FALLBACK", true)
	if err != nil {
		return Config{}, err
	}

	cfg.LogLevel, err = normalizeLogLevel(envOr("LOG_LEVEL", DefaultLogLevel))
	if err != nil {
		return Config{}, err
	}

	cfg.SchemaPath, err = resolveProjectPath(root, envOr("SCHEMA_PATH", DefaultSchemaFile))
	if err != nil {
		return Config{}, fmt.Errorf("config: SCHEMA_PATH: %w", err)
	}
	cfg.WebDir, err = resolveProjectPath(root, envOr("WEB_DIR", DefaultWebDir))
	if err != nil {
		return Config{}, fmt.Errorf("config: WEB_DIR: %w", err)
	}

	return cfg, nil
}

// DeepSeekConfigured reports whether a server-side DeepSeek key is available. The value
// itself is never exposed.
func (c Config) DeepSeekConfigured() bool { return c.DeepSeekAPIKey != "" }

// ZhihuConfigured reports whether a Zhihu access secret is available.
func (c Config) ZhihuConfigured() bool { return c.ZhihuAccessSecret != "" }

// UsesOfflineEngine reports whether a run must use the deterministic fallback engine.
func (c Config) UsesOfflineEngine() bool { return !c.DeepSeekConfigured() && c.AllowDemoFallback }

// String renders the configuration with every secret redacted. It is safe for logs,
// health endpoints and QA transcripts.
func (c Config) String() string {
	fields := c.orderedFields()
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		parts = append(parts, f.k+"="+f.v)
	}
	return "config{" + strings.Join(parts, " ") + "}"
}

// LogFields returns the redacted key/value pairs used for structured logging.
func (c Config) LogFields() map[string]string {
	out := make(map[string]string, 14)
	for _, f := range c.orderedFields() {
		out[f.k] = f.v
	}
	return out
}

// LogValue implements slog.LogValuer so `slog.Any("config", cfg)` can never leak a key.
func (c Config) LogValue() slog.Value {
	fields := c.orderedFields()
	attrs := make([]slog.Attr, 0, len(fields))
	for _, f := range fields {
		attrs = append(attrs, slog.String(f.k, f.v))
	}
	return slog.GroupValue(attrs...)
}

type field struct{ k, v string }

func (c Config) orderedFields() []field {
	return []field{
		{"env", c.Env},
		{"addr", c.Addr},
		{"root", c.Root},
		{"mysql_dsn", RedactDSN(c.MySQLDSN)},
		{"redis_addr", c.RedisAddr},
		{"redis_password", RedactSecret(c.RedisPassword)},
		{"deepseek_base_url", c.DeepSeekBaseURL},
		{"deepseek_model", c.DeepSeekModel},
		{"deepseek_api_key", RedactSecret(c.DeepSeekAPIKey)},
		{"zhihu_access_secret", RedactSecret(c.ZhihuAccessSecret)},
		{"zhihu_max_calls", strconv.Itoa(c.ZhihuMaxCalls)},
		{"allow_demo_fallback", strconv.FormatBool(c.AllowDemoFallback)},
		{"log_level", c.LogLevel},
		{"schema_path", c.SchemaPath},
		{"web_dir", c.WebDir},
	}
}

// RedactSecret replaces a secret with a presence marker. It never exposes a fragment,
// prefix or length of the value.
func RedactSecret(secret string) string {
	if strings.TrimSpace(secret) == "" {
		return "unset"
	}
	return "***redacted***"
}

// RedactDSN hides the password inside a MySQL DSN while keeping user, address and
// database visible for debugging. Invalid or password-less DSNs pass through unchanged.
func RedactDSN(dsn string) string {
	at := strings.LastIndex(dsn, "@")
	if at <= 0 {
		return dsn
	}
	userinfo := dsn[:at]
	colon := strings.Index(userinfo, ":")
	if colon < 0 {
		return dsn // no password present
	}
	return userinfo[:colon] + ":***redacted***" + dsn[at:]
}

// resolveRoot normalizes the project root to an absolute, existing directory.
func resolveRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		root = "."
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("config: resolve root %q: %w", root, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("config: project root %q is not accessible: %w", abs, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("config: project root %q is not a directory", abs)
	}
	return abs, nil
}

// loadDotEnv loads <root>/.env when it exists. A missing file is not an error; a
// malformed one is, because silently ignoring a broken .env would hide missing keys.
func loadDotEnv(root string) error {
	path := filepath.Join(root, ".env")
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("config: stat %s: %w", path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("config: %s is a directory, expected a file", path)
	}
	if err := godotenv.Load(path); err != nil {
		return fmt.Errorf("config: load %s: %w", path, err)
	}
	return nil
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		v = strings.TrimSpace(v)
		if v != "" {
			return v
		}
	}
	return def
}

func envBool(key string, def bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def, nil
	}
	switch strings.ToLower(raw) {
	case "1", "true", "t", "yes", "y", "on":
		return true, nil
	case "0", "false", "f", "no", "n", "off":
		return false, nil
	}
	return false, fmt.Errorf("config: %s must be a boolean (true/false), got %q", key, raw)
}

func normalizeEnv(raw string) string {
	env := strings.ToLower(strings.TrimSpace(raw))
	if env == "" {
		return DefaultEnv
	}
	return env
}

// normalizeListenAddr canonicalizes APP_ADDR. Bare ports ("8081"), schemeless hosts
// ("localhost") and ":port" forms are accepted for developer convenience.
func normalizeListenAddr(raw string) (string, error) {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return "", fmt.Errorf("config: APP_ADDR must not be empty")
	}
	if isAllDigits(addr) {
		addr = DefaultAddr[:strings.LastIndex(DefaultAddr, ":")] + ":" + addr
	}
	return normalizeHostPort(addr, DefaultHTTPPort, true)
}

// normalizeHostPort canonicalizes a host:port pair, filling the default port when it is
// omitted. requirePort=false allows a bare host to use defPort.
func normalizeHostPort(raw, defPort string, allowBarePort bool) (string, error) {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return "", errors.New("address must not be empty")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		switch {
		case allowBarePort && isAllDigits(addr):
			host, port = "127.0.0.1", addr
		case !strings.Contains(addr, ":") && addr != "":
			host, port = addr, defPort
		default:
			return "", fmt.Errorf("invalid address %q: %w", raw, err)
		}
	}
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = defPort
	}
	if strings.ContainsAny(host, " \t\r\n/\\") {
		return "", fmt.Errorf("invalid host %q", host)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("invalid port %q", port)
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), nil
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// normalizeQuota parses ZHIHU_MAX_CALLS and enforces the demo-wide hard ceiling.
func normalizeQuota(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultZhihuMaxCalls, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("config: ZHIHU_MAX_CALLS must be an integer, got %q", raw)
	}
	if n <= 0 {
		return DefaultZhihuMaxCalls, nil
	}
	if n > MaxZhihuCalls {
		return MaxZhihuCalls, nil
	}
	return n, nil
}

// normalizeMySQLDSN validates the DSN with the real driver parser and enforces the
// parameters the store depends on (UTF-8, parseTime, UTC, bounded timeouts).
func normalizeMySQLDSN(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = DefaultMySQLDSN
	}
	mc, err := mysql.ParseDSN(raw)
	if err != nil {
		return "", fmt.Errorf("config: MYSQL_DSN is invalid: %w", err)
	}
	if strings.TrimSpace(mc.DBName) == "" {
		return "", errors.New("config: MYSQL_DSN must include a database name")
	}
	mc.ParseTime = true
	mc.Loc = time.UTC
	if mc.Timeout == 0 {
		mc.Timeout = 3 * time.Second
	}
	if mc.ReadTimeout == 0 {
		mc.ReadTimeout = 5 * time.Second
	}
	if mc.WriteTimeout == 0 {
		mc.WriteTimeout = 5 * time.Second
	}
	if mc.Collation == "" {
		mc.Collation = "utf8mb4_unicode_ci"
	}

	// The driver keeps "charset" in an unexported field, so round-trip through FormatDSN
	// and append it only when the caller did not already provide one. Appending through
	// Config.Params would emit a duplicate charset parameter.
	dsn := mc.FormatDSN()
	if !dsnHasParam(dsn, "charset") {
		if strings.Contains(dsn, "?") {
			dsn += "&charset=utf8mb4"
		} else {
			dsn += "?charset=utf8mb4"
		}
	}
	return dsn, nil
}

// dsnHasParam reports whether the DSN parameter section already defines name.
func dsnHasParam(dsn, name string) bool {
	i := strings.LastIndexByte(dsn, '?')
	if i < 0 || i+1 >= len(dsn) {
		return false
	}
	for _, part := range strings.Split(dsn[i+1:], "&") {
		key := part
		if eq := strings.IndexByte(part, '='); eq >= 0 {
			key = part[:eq]
		}
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// normalizeBaseURL validates the DeepSeek base URL and removes a trailing slash.
func normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = DefaultDeepSeekBaseURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("config: DEEPSEEK_BASE_URL is invalid: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("config: DEEPSEEK_BASE_URL must use http or https, got %q", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("config: DEEPSEEK_BASE_URL must include a host")
	}
	if u.User != nil {
		return "", errors.New("config: DEEPSEEK_BASE_URL must not embed credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("config: DEEPSEEK_BASE_URL must not include query or fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func normalizeLogLevel(raw string) (string, error) {
	level := strings.ToLower(strings.TrimSpace(raw))
	if level == "" {
		return DefaultLogLevel, nil
	}
	switch level {
	case "debug", "info", "warn", "error":
		return level, nil
	case "warning":
		return "warn", nil
	}
	return "", fmt.Errorf("config: LOG_LEVEL must be one of debug|info|warn|error, got %q", raw)
}

// resolveProjectPath anchors a relative config path at the project root.
func resolveProjectPath(root, raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("path must not be empty")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", raw, err)
	}
	return abs, nil
}
