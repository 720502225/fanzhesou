package trace

import "regexp"

// redacted replaces every credential-shaped key or value before a trace is encoded.
const redacted = "[redacted]"

// sensitiveKeyPattern matches the key names whose values must never reach disk. It is
// intentionally broad (and unanchored) because trace sections come from several
// packages and a false positive only costs a debugging field, while a false negative
// could persist a live credential.
var sensitiveKeyPattern = regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?secret|authorization|cookie|token|password|secret|deepseek|zhihu_access|dsn|oauth_app|fzs_uid|fzs_session)`)

// secretValuePattern matches credential shapes that can appear inside otherwise
// innocuous strings: DeepSeek-style keys, bearer/basic headers, identity cookies,
// OAuth tokens, env assignments a user may paste into a decision/message, DSNs and
// JWTs. The sk- branch is word-anchored so ordinary prose such as "risk-management"
// is not mangled.
var secretValuePattern = regexp.MustCompile(`(?i)(\bsk-[a-z0-9][a-z0-9_-]{7,}|\bbearer\s+[^\s"',;]+|\bbasic\s+[a-z0-9+/=._-]{8,}|\bfzs_uid=[^\s;&"',]+|\bfzs_session=[^\s;&"',]+|\bfzs_oauth_state=[^\s;&"',]+|\b(?:access|refresh|id)_token=[^\s;&"',]+|[?&](?:key|api_key|token|access_token|refresh_token|id_token)=[^\s&"',]+|\b(?:DEEPSEEK_API_KEY|ZHIHU_ACCESS_SECRET|X-DeepSeek-Key|REDIS_PASSWORD|MYSQL_DSN|MYSQL_ROOT_PASSWORD|OAUTH_APP_KEY|ZHIHU_OAUTH_APP_KEY|Authorization)\s*[:=]\s*(?:(?:Basic|Bearer)\s+)?[^\s"',;&]+|\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}|[a-z0-9_.-]+:[^\s@/]+@tcp\(|\bz-secret\S*)`)

// sanitize recursively strips credentials from a JSON-shaped value. It is applied to
// the whole document immediately before encoding, so no caller has to remember which
// fields are sensitive and no environment value is ever read.
func sanitize(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if sensitiveKeyPattern.MatchString(key) {
				out[key] = redacted
				continue
			}
			out[key] = sanitize(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = sanitize(item)
		}
		return out
	case string:
		return redactString(v)
	default:
		return v
	}
}

// redactString replaces every credential-shaped substring in s.
func redactString(s string) string {
	if s == "" || !secretValuePattern.MatchString(s) {
		return s
	}
	return secretValuePattern.ReplaceAllString(s, redacted)
}
