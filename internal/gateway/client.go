// Package gateway is the only module that talks to the DeepSeek
// OpenAI-compatible endpoint. It never logs request bodies, headers or API keys,
// and every error message is credential-redacted.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the official DeepSeek OpenAI-compatible endpoint root.
	DefaultBaseURL = "https://api.deepseek.com"
	// DefaultModel is the model used by fanzhesou.
	DefaultModel = "deepseek-chat"

	defaultConnectTimeout  = 5 * time.Second
	defaultHeaderTimeout   = 30 * time.Second
	defaultRequestTimeout  = 90 * time.Second
	maxNonStreamBody       = 8 << 20
	maxErrorBody           = 16 << 10
	chatCompletionsSuffix  = "/chat/completions"
	defaultTemperatureChat = 0.6
)

// Usage mirrors the token accounting DeepSeek returns. CachedTokens is
// prompt_cache_hit_tokens; CacheHit is true only when that value is positive.
// TTFTMS is the time to the first response body byte for streaming calls.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
	CacheHit         bool
	TTFTMS           int64
}

// AnalysisResponse is the non-streaming chat result. Content is the raw model
// text (JSON extraction is the caller's job so the gateway stays generic).
type AnalysisResponse struct {
	Content      string
	Model        string
	FinishReason string
}

// Delta is one incremental text fragment from a streaming completion.
type Delta struct {
	Text string
}

// StreamReader is a small, fakeable interface over an SSE completion. Recv
// returns io.EOF after the final chunk; Usage is valid at that point.
type StreamReader interface {
	Recv() (Delta, error)
	Usage() Usage
	Close() error
}

// Provider is the narrow DeepSeek contract consumed by the agent state machine.
// Tests inject a fake; production injects *Client.
type Provider interface {
	Analyze(ctx context.Context, key, system, user string) (AnalysisResponse, Usage, error)
	Stream(ctx context.Context, key, system, user string) (StreamReader, error)
}

// Options configures a Client. The zero value is production-ready.
type Options struct {
	BaseURL        string
	Model          string
	HTTPClient     *http.Client
	ConnectTimeout time.Duration
	HeaderTimeout  time.Duration
	RequestTimeout time.Duration
}

// Client implements Provider against DeepSeek's OpenAI-compatible API.
type Client struct {
	endpoint       string
	model          string
	http           *http.Client
	requestTimeout time.Duration
}

// NewClient builds a client with an explicit no-proxy transport and sane
// timeouts (5s connect, 30s response headers, 90s overall).
func NewClient(opts Options) *Client {
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	base = strings.TrimRight(base, "/")
	endpoint := base
	if !strings.HasSuffix(endpoint, chatCompletionsSuffix) {
		endpoint += chatCompletionsSuffix
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = DefaultModel
	}
	connectTimeout := opts.ConnectTimeout
	if connectTimeout <= 0 {
		connectTimeout = defaultConnectTimeout
	}
	headerTimeout := opts.HeaderTimeout
	if headerTimeout <= 0 {
		headerTimeout = defaultHeaderTimeout
	}
	requestTimeout := opts.RequestTimeout
	if requestTimeout <= 0 {
		requestTimeout = defaultRequestTimeout
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Transport: newTransport(connectTimeout, headerTimeout)}
	}
	return &Client{
		endpoint:       endpoint,
		model:          model,
		http:           httpClient,
		requestTimeout: requestTimeout,
	}
}

// newTransport returns an explicit no-proxy transport. Proxy is nil on purpose:
// fanzhesou must not depend on ambient HTTP_PROXY configuration.
func newTransport(connectTimeout, headerTimeout time.Duration) *http.Transport {
	dialer := &net.Dialer{Timeout: connectTimeout, KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   connectTimeout,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: headerTimeout,
	}
}

// Model returns the configured model name.
func (c *Client) Model() string { return c.model }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatPayload struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Stream         bool            `json:"stream"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	StreamOptions  *streamOptions  `json:"stream_options,omitempty"`
}

type chatCompletion struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int `json:"index"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage usageJSON `json:"usage"`
}

type usageJSON struct {
	PromptTokens          int `json:"prompt_tokens"`
	CompletionTokens      int `json:"completion_tokens"`
	TotalTokens           int `json:"total_tokens"`
	PromptCacheHitTokens  int `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens int `json:"prompt_cache_miss_tokens"`
}

func usageFromJSON(u usageJSON) Usage {
	cached := u.PromptCacheHitTokens
	if cached < 0 {
		cached = 0
	}
	return Usage{
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		CachedTokens:     cached,
		CacheHit:         cached > 0,
	}
}

func (c *Client) newRequest(ctx context.Context, key string, payload chatPayload, accept string) (*http.Request, context.CancelFunc, error) {
	normalized, err := normalizeKey(key)
	if err != nil {
		return nil, nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, fmt.Errorf("deepseek: encode request: %w", err)
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, c.requestTimeout)
	req, err := http.NewRequestWithContext(timeoutCtx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("deepseek: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", accept)
	req.Header.Set("Authorization", "Bearer "+normalized)
	req.Header.Set("User-Agent", "fanzhesou/1.0")
	return req, cancel, nil
}

// Analyze performs one non-streaming JSON completion. The caller supplies the
// request-scoped key; an empty key fails fast with ErrNoAPIKey and no network
// request is made.
func (c *Client) Analyze(ctx context.Context, key, system, user string) (AnalysisResponse, Usage, error) {
	start := time.Now()
	payload := chatPayload{
		Model:       c.model,
		Messages:    []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}},
		Stream:      false,
		Temperature: 0.2,
		MaxTokens:   1400,
		ResponseFormat: &responseFormat{
			Type: "json_object",
		},
	}
	req, cancel, err := c.newRequest(ctx, key, payload, "application/json")
	if err != nil {
		return AnalysisResponse{}, Usage{}, err
	}
	defer cancel()

	resp, err := c.http.Do(req)
	if err != nil {
		return AnalysisResponse{}, Usage{}, classifyTransportError(ctx, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return AnalysisResponse{}, Usage{}, errorFromResponse(resp)
	}
	body, err := io.ReadAll(io.LimitReader(&firstByteReader{r: resp.Body}, maxNonStreamBody))
	if err != nil {
		return AnalysisResponse{}, Usage{}, classifyTransportError(ctx, err)
	}
	var completion chatCompletion
	if err := json.Unmarshal(body, &completion); err != nil {
		return AnalysisResponse{}, Usage{}, newAPIError(KindInvalidResponse, resp.StatusCode, "invalid_json", "DeepSeek returned malformed JSON")
	}
	if len(completion.Choices) == 0 {
		return AnalysisResponse{}, Usage{}, newAPIError(KindInvalidResponse, resp.StatusCode, "empty_choices", "DeepSeek returned no choices")
	}
	content := strings.TrimSpace(completion.Choices[0].Message.Content)
	if content == "" {
		return AnalysisResponse{}, Usage{}, newAPIError(KindInvalidResponse, resp.StatusCode, "empty_content", "DeepSeek returned an empty completion")
	}
	model := completion.Model
	if strings.TrimSpace(model) == "" {
		model = c.model
	}
	usage := usageFromJSON(completion.Usage)
	if elapsed := time.Since(start).Milliseconds(); elapsed > 0 {
		usage.TTFTMS = elapsed
	}
	return AnalysisResponse{
		Content:      content,
		Model:        model,
		FinishReason: completion.Choices[0].FinishReason,
	}, usage, nil
}

// Stream opens a streaming SSE completion. The returned reader owns the HTTP
// response body and its request context; callers must Close it.
func (c *Client) Stream(ctx context.Context, key, system, user string) (StreamReader, error) {
	payload := chatPayload{
		Model:       c.model,
		Messages:    []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}},
		Stream:      true,
		Temperature: defaultTemperatureChat,
		// Compose only writes 2 openers (thin JSON). Keeping the cap small is
		// what makes the v2 ~3s target achievable.
		MaxTokens: 400,
		ResponseFormat: &responseFormat{
			Type: "json_object",
		},
		StreamOptions: &streamOptions{IncludeUsage: true},
	}
	req, cancel, err := c.newRequest(ctx, key, payload, "text/event-stream")
	if err != nil {
		return nil, err
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		cancel()
		return nil, classifyTransportError(ctx, err)
	}
	if resp.StatusCode != http.StatusOK {
		apiErr := errorFromResponse(resp)
		_ = resp.Body.Close()
		cancel()
		return nil, apiErr
	}
	return newSSEStream(ctx, req.Context(), resp.Body, cancel, start), nil
}

func errorFromResponse(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var payload struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    any    `json:"code"`
		} `json:"error"`
	}
	message := ""
	code := ""
	if err := json.Unmarshal(data, &payload); err == nil {
		message = payload.Error.Message
		if payload.Error.Code != nil {
			code = fmt.Sprint(payload.Error.Code)
		}
		if code == "" {
			code = payload.Error.Type
		}
	} else {
		message = strings.TrimSpace(string(data))
	}
	if strings.TrimSpace(message) == "" {
		message = http.StatusText(resp.StatusCode)
	}
	return newAPIError(kindForStatus(resp.StatusCode), resp.StatusCode, code, message)
}

func classifyTransportError(parent context.Context, err error) error {
	if parent.Err() != nil {
		return parent.Err()
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newAPIError(KindTimeout, 0, "timeout", "DeepSeek request timed out")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return newAPIError(KindTimeout, 0, "timeout", "DeepSeek request timed out")
	}
	return newAPIError(KindNetwork, 0, "network", err.Error())
}
