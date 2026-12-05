package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
)

// maxJSONInput caps how much model output is scanned for a JSON object.
const maxJSONInput = 8 << 20

// ExtractJSON extracts the first JSON object from raw model output without any
// additional LLM call. It handles the failure modes DeepSeek actually produces:
//
//  1. leading prose or a Markdown fence (```json ... ```);
//  2. trailing commentary after the object;
//  3. trailing commas before a closing brace/bracket;
//  4. a truncated response, where a dangling string and open containers are
//     closed deterministically;
//  5. curly/full-width quote and brace lookalikes as a last resort.
//
// The returned bytes are always valid JSON beginning with '{'. When nothing
// usable exists it returns ErrNoJSON.
func ExtractJSON(raw string) ([]byte, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, ErrNoJSON
	}
	if len(raw) > maxJSONInput {
		raw = raw[:maxJSONInput]
	}
	cleaned := strings.TrimSpace(strings.TrimPrefix(stripFences(raw), "\ufeff"))
	if cleaned == "" {
		return nil, ErrNoJSON
	}

	if obj, ok := balancedObject(cleaned); ok {
		if out, ok := finalizeJSON([]byte(obj)); ok {
			return out, nil
		}
	}
	if obj, ok := completeTruncated(cleaned); ok {
		if out, ok := finalizeJSON([]byte(obj)); ok {
			return out, nil
		}
	}
	if repaired := repairLookalikes(cleaned); repaired != cleaned {
		if obj, ok := balancedObject(repaired); ok {
			if out, ok := finalizeJSON([]byte(obj)); ok {
				return out, nil
			}
		}
		if obj, ok := completeTruncated(repaired); ok {
			if out, ok := finalizeJSON([]byte(obj)); ok {
				return out, nil
			}
		}
	}
	return nil, ErrNoJSON
}

// stripFences removes one Markdown code-fence wrapper while preserving prose
// outside the fence as a fallback.
func stripFences(s string) string {
	idx := strings.Index(s, "```")
	if idx < 0 {
		return s
	}
	rest := s[idx+3:]
	rest = strings.TrimLeft(rest, " \t")
	for len(rest) > 0 {
		c := rest[0]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			rest = rest[1:]
			continue
		}
		break
	}
	rest = strings.TrimLeft(rest, " \t\r\n")
	if end := strings.LastIndex(rest, "```"); end >= 0 {
		rest = rest[:end]
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return s
	}
	return rest
}

// balancedObject returns the first balanced {...} region, string-aware so braces
// and escaped quotes inside strings do not confuse the depth counter.
func balancedObject(s string) (string, bool) {
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			switch c {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth < 0 {
				return "", false
			}
			if depth == 0 {
				if c != '}' {
					return "", false
				}
				return s[start : i+1], true
			}
		}
	}
	return "", false
}

// hasJSONContent rejects the meaningless "{}" that truncation can manufacture
// from a lone opening brace.
func hasJSONContent(b []byte) bool {
	return len(bytes.TrimSpace(b)) > 2
}

func finalizeJSON(candidate []byte) ([]byte, bool) {
	b := trimTrailingCommas(candidate)
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' || !json.Valid(b) {
		return nil, false
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out, true
}

// trimTrailingCommas removes commas that are immediately followed (modulo
// whitespace and further commas) by '}' or ']', string-aware.
func trimTrailingCommas(b []byte) []byte {
	out := make([]byte, 0, len(b))
	inString := false
	escaped := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inString {
			out = append(out, c)
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(b) && (isSpaceByte(b[j]) || b[j] == ',') {
				j++
			}
			if j < len(b) && (b[j] == '}' || b[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func isSpaceByte(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}

// completeTruncated closes a response cut off mid-generation. It first closes an
// unterminated string, then tries to close the open containers; if the tail is
// an incomplete key/value it backs off to the previous comma and retries.
func completeTruncated(s string) (string, bool) {
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return "", false
	}
	current := []byte(s[start:])
	if inString, escaped := stringState(current); inString {
		if len(current) > 0 && current[len(current)-1] == '\\' && !escaped {
			// dangling escape would escape our closing quote; drop it.
			current = current[:len(current)-1]
		}
		current = append(current, '"')
	}
	current = dropDanglingKey(current)
	for attempt := 0; attempt < 8; attempt++ {
		cand := append([]byte(nil), current...)
		cand = bytes.TrimSpace(cand)
		cand = append(cand, closerBytes(containerStack(cand))...)
		cand = trimTrailingCommas(cand)
		if json.Valid(cand) && hasJSONContent(cand) {
			return string(cand), true
		}
		idx := lastCommaOutsideString(current)
		if idx < 0 {
			break
		}
		prefix := append([]byte(nil), current[:idx]...)
		prefix = bytes.TrimSpace(prefix)
		prefix = dropDanglingKey(prefix)
		if len(prefix) == 0 {
			break
		}
		current = prefix
	}
	return "", false
}

func stringState(b []byte) (inString, escaped bool) {
	for _, c := range b {
		if inString {
			if escaped {
				escaped = false
				continue
			}
			switch c {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
		}
	}
	return inString, escaped
}

func containerStack(b []byte) []byte {
	stack := make([]byte, 0, 8)
	inString := false
	escaped := false
	for _, c := range b {
		if inString {
			if escaped {
				escaped = false
				continue
			}
			switch c {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			stack = append(stack, '}')
		case '[':
			stack = append(stack, ']')
		case '}', ']':
			if len(stack) > 0 && stack[len(stack)-1] == c {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return stack
}

func closerBytes(stack []byte) []byte {
	out := make([]byte, 0, len(stack))
	for i := len(stack) - 1; i >= 0; i-- {
		out = append(out, stack[i])
	}
	return out
}

func lastCommaOutsideString(b []byte) int {
	inString := false
	escaped := false
	last := -1
	for i, c := range b {
		if inString {
			if escaped {
				escaped = false
				continue
			}
			switch c {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case ',':
			last = i
		}
	}
	return last
}

// dropDanglingKey removes a trailing `"key":` / `"key" : ` fragment so the
// remaining object can be closed and remain valid.
func dropDanglingKey(b []byte) []byte {
	b = bytes.TrimSpace(b)
	colon := bytes.LastIndexByte(b, ':')
	if colon < 0 || len(bytes.TrimSpace(b[colon+1:])) != 0 {
		return b
	}
	i := colon - 1
	for i >= 0 && isSpaceByte(b[i]) {
		i--
	}
	if i < 0 || b[i] != '"' {
		return b
	}
	j := i - 1
	for j >= 0 {
		if b[j] == '"' && (j == 0 || b[j-1] != '\\') {
			break
		}
		j--
	}
	if j < 0 {
		return b
	}
	return bytes.TrimSpace(b[:j])
}

// repairLookalikes maps full-width/curly quotes and braces that models sometimes
// emit as structural JSON characters. Only used after normal parsing failed.
func repairLookalikes(s string) string {
	if !strings.ContainsAny(s, "“”｛｝") {
		return s
	}
	r := strings.NewReplacer(
		"“", "\"",
		"”", "\"",
		"｛", "{",
		"｝", "}",
	)
	return r.Replace(s)
}
