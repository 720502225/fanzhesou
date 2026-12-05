package gateway

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var (
	// ErrNoAPIKey is returned before any network I/O when neither a
	// request-scoped key nor a configured key is available.
	ErrNoAPIKey = errors.New("deepseek: no api key configured")
	// ErrInvalidAPIKey is returned for keys that cannot be safely placed in an
	// HTTP header (oversized/control characters). The key is never echoed.
	ErrInvalidAPIKey = errors.New("deepseek: invalid api key")
	// ErrNoJSON is returned by ExtractJSON when no recoverable JSON object exists.
	ErrNoJSON = errors.New("gateway: no valid json object found")
)

// ErrorKind classifies upstream failures so callers can decide between retrying,
// degrading to deterministic output, or surfacing an auth problem.
type ErrorKind string

const (
	KindAuth            ErrorKind = "auth"
	KindRateLimited     ErrorKind = "rate_limited"
	KindServer          ErrorKind = "server_error"
	KindBadRequest      ErrorKind = "bad_request"
	KindTimeout         ErrorKind = "timeout"
	KindNetwork         ErrorKind = "network"
	KindInvalidResponse ErrorKind = "invalid_response"
)

// APIError is the typed error returned by every gateway operation. Its message
// is always sanitized: request bodies, headers and API keys never appear in it.
type APIError struct {
	Kind       ErrorKind
	StatusCode int
	Code       string
	Message    string
	Retryable  bool
}

func (e *APIError) Error() string {
	if e == nil {
		return "deepseek: <nil>"
	}
	var b strings.Builder
	b.WriteString("deepseek: ")
	if e.Kind == "" {
		b.WriteString("error")
	} else {
		b.WriteString(string(e.Kind))
	}
	if e.StatusCode > 0 {
		fmt.Fprintf(&b, " (status %d)", e.StatusCode)
	}
	if e.Code != "" && e.Code != string(e.Kind) {
		fmt.Fprintf(&b, " [%s]", e.Code)
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	return b.String()
}

// IsKind reports whether err is an *APIError whose kind is one of kinds.
func IsKind(err error, kinds ...ErrorKind) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, kind := range kinds {
		if apiErr.Kind == kind {
			return true
		}
	}
	return false
}

// IsRateLimited reports a DeepSeek 429 response.
func IsRateLimited(err error) bool { return IsKind(err, KindRateLimited) }

// IsServerError reports a 5xx response from DeepSeek.
func IsServerError(err error) bool { return IsKind(err, KindServer) }

// IsAuthError reports an authentication/authorization rejection.
func IsAuthError(err error) bool { return IsKind(err, KindAuth) }

// IsRetryable reports whether retrying the same request could plausibly succeed.
func IsRetryable(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Retryable
}

// redactPatterns removes credential-shaped substrings from error messages.
// Order matters: the "sk-" form is collapsed before the generic bearer form.
var redactPatterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`(?i)\bsk-[a-z0-9_-]{6,}\b`), "[REDACTED]"},
	{regexp.MustCompile(`(?i)(bearer\s+)[a-z0-9._~+/=-]{6,}`), "${1}[REDACTED]"},
	{regexp.MustCompile(`(?i)((?:api[_-]?key|access[_-]?token|secret|password|passwd|pwd)\s*[:=]\s*["']?)[^\s"',;&]{4,}`), "${1}[REDACTED]"},
	{regexp.MustCompile(`(?i)([?&](?:key|api_key|token)=)[^&\s]{4,}`), "${1}[REDACTED]"},
	{regexp.MustCompile(`([a-z][a-z0-9+.-]*://[^:/@\s]+:)[^@\s/]+@`), "${1}[REDACTED]@"},
	{regexp.MustCompile(`([A-Za-z0-9._-]+:)[^@\s/]+@tcp\(`), "${1}[REDACTED]@tcp("},
	{regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`), "[REDACTED]"},
	{regexp.MustCompile(`\b[A-Za-z0-9_-]{48,}\b`), "[REDACTED]"},
}

// Redact removes anything that looks like an API key, bearer token, password or
// long high-entropy secret. It is safe to call on any upstream error text.
func Redact(s string) string {
	if s == "" {
		return ""
	}
	for _, p := range redactPatterns {
		s = p.re.ReplaceAllString(s, p.repl)
	}
	return s
}

// sanitizeMessage makes an upstream error message safe to store or display.
func sanitizeMessage(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	s = Redact(s)
	return truncateRunes(s, maxErrorRunes)
}

const maxErrorRunes = 280

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return string(r[:max-1]) + "…"
}

func normalizeKey(key string) (string, error) {
	k := strings.TrimSpace(key)
	if k == "" {
		return "", ErrNoAPIKey
	}
	if len(k) > 512 {
		return "", ErrInvalidAPIKey
	}
	for _, r := range k {
		if r < 0x21 || r == 0x7f {
			return "", ErrInvalidAPIKey
		}
	}
	return k, nil
}

func newAPIError(kind ErrorKind, status int, code, message string) *APIError {
	return &APIError{
		Kind:       kind,
		StatusCode: status,
		Code:       sanitizeCode(code),
		Message:    sanitizeMessage(message),
		Retryable:  retryableKind(kind),
	}
}

func sanitizeCode(code string) string {
	code = strings.TrimSpace(Redact(code))
	var b strings.Builder
	for _, r := range code {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		}
		if b.Len() >= 48 {
			break
		}
	}
	return b.String()
}

func retryableKind(kind ErrorKind) bool {
	switch kind {
	case KindRateLimited, KindServer, KindTimeout, KindNetwork, KindInvalidResponse:
		return true
	default:
		return false
	}
}

func kindForStatus(status int) ErrorKind {
	switch {
	case status == 401 || status == 403:
		return KindAuth
	case status == 429:
		return KindRateLimited
	case status >= 500:
		return KindServer
	default:
		return KindBadRequest
	}
}
