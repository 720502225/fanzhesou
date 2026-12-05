package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// sseStream owns one text/event-stream response: serialized writes, 10s heartbeat
// comments and a clean shutdown. The contract requires X-Accel-Buffering:no.
//
// The request context is captured at construction time because gin recycles its
// *gin.Context through a pool once ServeHTTP returns; the heartbeat goroutine must
// never touch the gin context. close() waits for the heartbeat to exit so no write
// can happen after the handler returns.
type sseStream struct {
	c       *gin.Context
	ctx     context.Context
	flusher http.Flusher
	mu      sync.Mutex
	stop    chan struct{}
	hbDone  chan struct{}
	once    sync.Once
	closed  bool
}

const sseHeartbeatInterval = 10 * time.Second

func (s *Server) newSSE(c *gin.Context) *sseStream {
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	stream := &sseStream{
		c:      c,
		ctx:    c.Request.Context(),
		stop:   make(chan struct{}),
		hbDone: make(chan struct{}),
	}
	if f, ok := c.Writer.(http.Flusher); ok {
		stream.flusher = f
	}
	if stream.flusher != nil {
		stream.flusher.Flush()
	}
	go stream.heartbeat()
	return stream
}

func (w *sseStream) heartbeat() {
	defer close(w.hbDone)
	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-w.ctx.Done():
			return
		case <-ticker.C:
			_ = w.sendComment("ping")
		}
	}
}

func (w *sseStream) send(event string, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("sse: encode %s: %w", event, err)
	}
	return w.sendRaw(fmt.Sprintf("event: %s\ndata: %s\n\n", event, payload))
}

func (w *sseStream) sendComment(text string) error {
	return w.sendRaw(": " + text + "\n\n")
}

func (w *sseStream) sendRaw(frame string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return fmt.Errorf("sse: stream closed")
	}
	if _, err := w.c.Writer.WriteString(frame); err != nil {
		return err
	}
	if w.flusher != nil {
		w.flusher.Flush()
	}
	return nil
}

func (w *sseStream) close() {
	w.once.Do(func() {
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
		close(w.stop)
		<-w.hbDone
	})
}

// errorEvent is the contract's SSE error payload.
type errorEvent struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	Retryable      bool   `json:"retryable"`
	QuotaRemaining *int   `json:"quota_remaining,omitempty"`
}

func intPtr(v int) *int { return &v }
