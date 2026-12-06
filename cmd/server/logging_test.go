package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewLoggerAppendsToConfiguredFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("FZS_LOG_FILE", filepath.Join("logs", "run-test.log"))

	first, closeFirst := newLogger(root, "debug")
	first.Debug("first marker", "n", 1)
	if err := closeFirst(); err != nil {
		t.Fatalf("close first logger: %v", err)
	}

	second, closeSecond := newLogger(root, "debug")
	second.Info("second marker")
	if err := closeSecond(); err != nil {
		t.Fatalf("close second logger: %v", err)
	}

	path := filepath.Join(root, "logs", "run-test.log")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read runtime log: %v", err)
	}
	text := string(raw)
	for _, want := range []string{"runtime log file active", "first marker", "second marker", path} {
		if !strings.Contains(text, want) {
			t.Fatalf("runtime log missing %q: %s", want, text)
		}
	}
	// Append mode: the second run must not truncate the first run's lines.
	if got := strings.Count(text, "runtime log file active"); got != 2 {
		t.Fatalf("startup lines = %d, want 2 (append mode): %s", got, text)
	}
}

func TestRequestLogInfoForAPIAndDebugForHealth(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	logs := &bytes.Buffer{}
	env.server.logger = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))

	env.do(httpRequest{method: http.MethodGet, path: "/healthz"})
	env.do(httpRequest{method: http.MethodGet, path: "/api/v1/quota/me?access_token=must-not-be-logged"})

	text := logs.String()
	if !strings.Contains(text, `msg="http request"`) {
		t.Fatalf("missing request log line: %s", text)
	}
	for _, want := range []string{"method=GET", "path=/api/v1/quota/me", "status=200", "latency_ms=", "bytes="} {
		if !strings.Contains(text, want) {
			t.Fatalf("request log missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "/healthz") {
		t.Fatalf("health check must stay at debug: %s", text)
	}
	if strings.Contains(text, "access_token") || strings.Contains(text, "must-not-be-logged") {
		t.Fatalf("request log leaked the query string: %s", text)
	}
}

func TestSearchAndSimulateLogMetadataOnly(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	env.logs.Reset()
	d, cookies := env.createDecision()
	if w := env.search(d, cookies, nil); w.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", w.Code, w.Body.String())
	}
	text := env.logs.String()
	for _, want := range []string{
		`msg="search done"`, "decision_id=" + d, "evidence_count=1", "regret_count=1",
		"llm_calls=1", "zhihu_calls=2", "cache_hit=false", "degraded=false",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("search log missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "要不要买一台扫地机器人") {
		t.Fatalf("search log leaked decision text: %s", text)
	}

	env.logs.Reset()
	w := env.do(httpRequest{
		method:  http.MethodPost,
		path:    "/api/v1/decisions/" + d + "/simulate",
		body:    `{"message":"我该退吗","round":1}`,
		cookies: cookies,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("simulate status = %d body=%s", w.Code, w.Body.String())
	}
	text = env.logs.String()
	for _, want := range []string{`msg="simulate done"`, "branch=default", "round=1", "citations_count=1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("simulate log missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "我该退吗") {
		t.Fatalf("simulate log leaked the user message: %s", text)
	}
}
