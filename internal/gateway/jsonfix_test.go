package gateway

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestExtractJSON(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantKey string
		wantVal any
	}{
		{"plain", `{"a":1}`, "a", float64(1)},
		{"fenced", "```json\n{\"a\":2}\n```", "a", float64(2)},
		{"fenced_no_lang", "```\n{\"a\":3}\n```", "a", float64(3)},
		{"prose_around", "Here is the JSON you asked for:\n{\"a\":4}\nHope it helps.", "a", float64(4)},
		{"trailing_commas", `{"a":1,"b":[1,2,],"c":{"d":4,},}`, "a", float64(1)},
		{"braces_in_string", `{"a":"}{ and \"quoted\"","b":2}`, "a", `}{ and "quoted"`},
		{"truncated_string", `{"route":"logic_debate","flaws":[{"title":"x"`, "route", "logic_debate"},
		{"truncated_dangling_key", `{"a":1,"b":`, "a", float64(1)},
		{"multiple_objects", `{"a":9} trailing {"b":2}`, "a", float64(9)},
		{"smart_quotes", `{“a”: 7}`, "a", float64(7)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := ExtractJSON(tc.raw)
			if err != nil {
				t.Fatalf("ExtractJSON: %v", err)
			}
			if !json.Valid(out) {
				t.Fatalf("output is not valid JSON: %s", out)
			}
			var decoded map[string]any
			if err := json.Unmarshal(out, &decoded); err != nil {
				t.Fatalf("unmarshal output: %v", err)
			}
			got, ok := decoded[tc.wantKey]
			if !ok {
				t.Fatalf("missing key %q in %s", tc.wantKey, out)
			}
			if got != tc.wantVal {
				t.Fatalf("key %q = %#v, want %#v", tc.wantKey, got, tc.wantVal)
			}
		})
	}
}

func TestExtractJSONNestedTrailingCommas(t *testing.T) {
	out, err := ExtractJSON(`{"a":1,"b":[1,2,],"c":{"d":4,},}`)
	if err != nil {
		t.Fatalf("ExtractJSON: %v", err)
	}
	var decoded struct {
		C struct {
			D int `json:"d"`
		} `json:"c"`
	}
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.C.D != 4 {
		t.Fatalf("nested d = %d, want 4 (raw %s)", decoded.C.D, out)
	}
}

func TestExtractJSONRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"", "   ", "not json at all", "{", "[1,2,3]", "```json\n```"} {
		if _, err := ExtractJSON(raw); !errors.Is(err, ErrNoJSON) {
			t.Fatalf("ExtractJSON(%q) err = %v, want ErrNoJSON", raw, err)
		}
	}
}

func TestExtractJSONTruncatedNestedArray(t *testing.T) {
	out, err := ExtractJSON(`{"cards":[{"flaw":"a","approach":"b"},{"flaw":"c"`)
	if err != nil {
		t.Fatalf("ExtractJSON: %v", err)
	}
	var decoded struct {
		Cards []struct {
			Flaw string `json:"flaw"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(decoded.Cards) != 2 || decoded.Cards[0].Flaw != "a" || decoded.Cards[1].Flaw != "c" {
		t.Fatalf("unexpected cards: %+v", decoded.Cards)
	}
}

func TestRedact(t *testing.T) {
	secrets := []string{
		"sk-abcdef1234567890",
		"Bearer abcdefghijklmnop",
		"password=hunter2",
		"api_key=supersecretvalue",
		"mysql://fanzhesou:localpw@127.0.0.1:3306/fanzhesou",
		"fanzhesou:fanzhesou_local_pw@tcp(127.0.0.1:3306)/fanzhesou",
		strings.Repeat("a", 50),
		"0123456789abcdef0123456789abcdef",
	}
	for _, secret := range secrets {
		msg := "request failed: " + secret
		out := Redact(msg)
		if strings.Contains(out, secret) {
			t.Fatalf("Redact leaked %q in %q", secret, out)
		}
		if !strings.Contains(out, "[REDACTED]") {
			t.Fatalf("Redact did not mark %q: %q", secret, out)
		}
	}
	if got := Redact("normal upstream message"); got != "normal upstream message" {
		t.Fatalf("Redact changed benign text: %q", got)
	}
	mysqlDSN := Redact("fanzhesou:fanzhesou_local_pw@tcp(127.0.0.1:3306)/fanzhesou")
	if strings.Contains(mysqlDSN, "fanzhesou_local_pw") {
		t.Fatalf("Redact leaked MySQL DSN password: %q", mysqlDSN)
	}
}

func TestSanitizeMessageStripsControlChars(t *testing.T) {
	got := sanitizeMessage("line one\nline two\t\x00end")
	if strings.ContainsAny(got, "\n\t\x00") {
		t.Fatalf("control characters remained: %q", got)
	}
	if !strings.Contains(got, "line one line two") {
		t.Fatalf("unexpected sanitize result: %q", got)
	}
}
