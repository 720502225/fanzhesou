package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(baseURL string) *Client {
	return NewClient(Options{
		BaseURL:        baseURL,
		Model:          "deepseek-chat",
		RequestTimeout: 5 * time.Second,
		ConnectTimeout: time.Second,
		HeaderTimeout:  2 * time.Second,
	})
}

func decodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	return body
}

func TestAnalyzeSuccess(t *testing.T) {
	var gotAuth, gotPath, gotAccept string
	var gotStream bool
	var gotModel string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotAccept = r.Header.Get("Accept")
		body := decodeBody(t, r)
		gotStream, _ = body["stream"].(bool)
		gotModel, _ = body["model"].(string)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"deepseek-chat","choices":[{"index":0,"message":{"content":"{\"route\":\"logic_debate\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"prompt_cache_hit_tokens":4}}`)
	}))
	defer server.Close()

	client := newTestClient(server.URL)
	resp, usage, err := client.Analyze(context.Background(), "sk-test-unit-key", "system", "user")
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if gotAuth != "Bearer sk-test-unit-key" {
		t.Fatalf("auth header = %q", gotAuth)
	}
	if gotPath != "/chat/completions" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAccept != "application/json" {
		t.Fatalf("accept = %q", gotAccept)
	}
	if gotStream {
		t.Fatal("non-stream Analyze must send stream=false")
	}
	if gotModel != "deepseek-chat" {
		t.Fatalf("model = %q", gotModel)
	}
	if resp.Content != `{"route":"logic_debate"}` || resp.FinishReason != "stop" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if usage.PromptTokens != 10 || usage.CompletionTokens != 5 || usage.CachedTokens != 4 || !usage.CacheHit {
		t.Fatalf("unexpected usage: %+v", usage)
	}
}

func TestAnalyzeNoKeyMakesNoRequest(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := newTestClient(server.URL)
	if _, _, err := client.Analyze(context.Background(), "   ", "s", "u"); !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("expected ErrNoAPIKey, got %v", err)
	}
	if _, err := client.Stream(context.Background(), "", "s", "u"); !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("expected ErrNoAPIKey from Stream, got %v", err)
	}
	if _, _, err := client.Analyze(context.Background(), "bad\nkey", "s", "u"); !errors.Is(err, ErrInvalidAPIKey) {
		t.Fatalf("expected ErrInvalidAPIKey, got %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("no HTTP request expected, got %d", calls.Load())
	}
}

func TestAnalyzeTypedErrors(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		kind      ErrorKind
		retryable bool
	}{
		{"rate_limited", http.StatusTooManyRequests, `{"error":{"message":"rate limit","type":"rate_limit"}}`, KindRateLimited, true},
		{"server_error", http.StatusBadGateway, `{"error":{"message":"bad gateway"}}`, KindServer, true},
		{"bad_request", http.StatusBadRequest, `{"error":{"message":"invalid parameter","type":"invalid_request_error"}}`, KindBadRequest, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			client := newTestClient(server.URL)
			_, _, err := client.Analyze(context.Background(), "sk-test-unit-key", "s", "u")
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected *APIError, got %T %v", err, err)
			}
			if apiErr.Kind != tc.kind || apiErr.StatusCode != tc.status || apiErr.Retryable != tc.retryable {
				t.Fatalf("unexpected APIError: %+v", apiErr)
			}
			if !IsKind(err, tc.kind) {
				t.Fatalf("IsKind failed for %s", tc.name)
			}
		})
	}
}

func TestAnalyzeRedactsKeyFromUpstreamError(t *testing.T) {
	const key = "sk-super-secret-unit-test-key"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprintf(w, `{"error":{"message":"invalid credential %s","type":"authentication_error"}}`, key)
	}))
	defer server.Close()

	client := newTestClient(server.URL)
	_, _, err := client.Analyze(context.Background(), key, "s", "u")
	if err == nil {
		t.Fatal("expected auth error")
	}
	if !IsAuthError(err) {
		t.Fatalf("expected auth error, got %v", err)
	}
	if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "sk-") {
		t.Fatalf("error leaked key: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redaction marker, got %q", err.Error())
	}
}

func writeSSEData(t *testing.T, w io.Writer, payload string) {
	t.Helper()
	if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
		t.Fatalf("write sse: %v", err)
	}
}

func TestStreamParsesSSEUsageAndTTFT(t *testing.T) {
	var gotAuth, gotAccept string
	var gotStream bool
	var gotIncludeUsage bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		body := decodeBody(t, r)
		gotStream, _ = body["stream"].(bool)
		if options, ok := body["stream_options"].(map[string]any); ok {
			gotIncludeUsage, _ = options["include_usage"].(bool)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		if flusher != nil {
			flusher.Flush()
		}
		time.Sleep(30 * time.Millisecond)
		for _, chunk := range []string{"你好", "，世界"} {
			payload, _ := json.Marshal(map[string]any{
				"choices": []any{map[string]any{"delta": map[string]any{"content": chunk}}},
			})
			writeSSEData(t, w, string(payload))
			if flusher != nil {
				flusher.Flush()
			}
		}
		writeSSEData(t, w, `{"choices":[{"delta":{},"finish_reason":"stop"}]}`)
		writeSSEData(t, w, `{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":7,"prompt_cache_hit_tokens":3}}`)
		writeSSEData(t, w, "[DONE]")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer server.Close()

	client := newTestClient(server.URL)
	stream, err := client.Stream(context.Background(), "sk-test-unit-key", "system", "user")
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer func() { _ = stream.Close() }()

	var text strings.Builder
	for {
		delta, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		if recvErr != nil {
			t.Fatalf("Recv: %v", recvErr)
		}
		text.WriteString(delta.Text)
	}
	if text.String() != "你好，世界" {
		t.Fatalf("streamed text = %q", text.String())
	}
	usage := stream.Usage()
	if usage.PromptTokens != 12 || usage.CompletionTokens != 7 || usage.CachedTokens != 3 || !usage.CacheHit {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	if usage.TTFTMS < 10 {
		t.Fatalf("TTFT should reflect the first-byte delay, got %dms", usage.TTFTMS)
	}
	if gotAuth != "Bearer sk-test-unit-key" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotAccept != "text/event-stream" {
		t.Fatalf("accept = %q", gotAccept)
	}
	if !gotStream || !gotIncludeUsage {
		t.Fatalf("stream=%v include_usage=%v", gotStream, gotIncludeUsage)
	}
}

func TestStreamHTTPErrorTyped(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"message":"busy"}}`)
	}))
	defer server.Close()
	client := newTestClient(server.URL)
	_, err := client.Stream(context.Background(), "sk-test-unit-key", "s", "u")
	if !IsServerError(err) {
		t.Fatalf("expected typed server error, got %v", err)
	}
}

func TestAnalyzeInvalidJSONTyped(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `<html>not json</html>`)
	}))
	defer server.Close()
	client := newTestClient(server.URL)
	_, _, err := client.Analyze(context.Background(), "sk-test-unit-key", "s", "u")
	if !IsKind(err, KindInvalidResponse) {
		t.Fatalf("expected invalid response, got %v", err)
	}
}

func TestTransportHasNoProxy(t *testing.T) {
	tr := newTransport(time.Second, 2*time.Second)
	if tr.Proxy != nil {
		t.Fatal("transport must explicitly disable environment proxies")
	}
	if tr.ResponseHeaderTimeout != 2*time.Second {
		t.Fatalf("ResponseHeaderTimeout = %v", tr.ResponseHeaderTimeout)
	}
	if tr.TLSHandshakeTimeout != time.Second {
		t.Fatalf("TLSHandshakeTimeout = %v", tr.TLSHandshakeTimeout)
	}
}

func TestContextCancelReturnsContextError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	client := newTestClient(server.URL)
	stream, err := client.Stream(ctx, "sk-test-unit-key", "s", "u")
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	done := make(chan error, 1)
	go func() {
		for {
			_, recvErr := stream.Recv()
			if recvErr != nil {
				done <- recvErr
				return
			}
		}
	}()
	select {
	case recvErr := <-done:
		if !errors.Is(recvErr, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", recvErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Recv did not observe cancellation")
	}
	_ = stream.Close()
}
