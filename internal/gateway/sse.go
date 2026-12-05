package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"time"
)

var errStreamDone = errors.New("gateway: stream done")

// firstByteReader records when the first response body byte arrived, which is
// the TTFT definition used by the product contract ("TTFT first byte").
type firstByteReader struct {
	r     io.Reader
	first atomic.Int64
}

func (f *firstByteReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if n > 0 && f.first.Load() == 0 {
		f.first.CompareAndSwap(0, time.Now().UnixNano())
	}
	return n, err
}

type streamChunk struct {
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usageJSON `json:"usage"`
}

type sseStream struct {
	scanner *bufio.Scanner
	body    io.ReadCloser
	cancel  context.CancelFunc
	parent  context.Context
	timeout context.Context
	start   time.Time
	first   *firstByteReader

	data      strings.Builder
	usage     Usage
	finished  bool
	closed    bool
	valid     int
	badChunks int
}

func newSSEStream(parent, timeout context.Context, body io.ReadCloser, cancel context.CancelFunc, start time.Time) *sseStream {
	first := &firstByteReader{r: body}
	scanner := bufio.NewScanner(first)
	scanner.Buffer(make([]byte, 64*1024), 8<<20)
	return &sseStream{
		scanner: scanner,
		body:    body,
		cancel:  cancel,
		parent:  parent,
		timeout: timeout,
		start:   start,
		first:   first,
	}
}

// Recv returns the next text delta. It returns io.EOF once DeepSeek sends
// [DONE] (or cleanly closes the stream); Usage is then complete.
func (s *sseStream) Recv() (Delta, error) {
	if s.finished {
		return Delta{}, io.EOF
	}
	for s.scanner.Scan() {
		line := strings.TrimRight(s.scanner.Text(), "\r")
		if line == "" {
			delta, ok, err := s.dispatch()
			if err != nil {
				if errors.Is(err, errStreamDone) {
					s.finished = true
					return Delta{}, io.EOF
				}
				return Delta{}, err
			}
			if ok {
				return delta, nil
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			// SSE comment / keep-alive.
			continue
		}
		field, value := splitSSEField(line)
		switch field {
		case "data":
			if s.data.Len() > 0 {
				s.data.WriteByte('\n')
			}
			s.data.WriteString(value)
		case "event":
			// DeepSeek does not use named events; ignored.
		}
	}
	if err := s.scanner.Err(); err != nil {
		if s.parent.Err() != nil {
			return Delta{}, s.parent.Err()
		}
		if s.timeout.Err() != nil {
			return Delta{}, newAPIError(KindTimeout, 0, "timeout", "DeepSeek stream timed out")
		}
		return Delta{}, newAPIError(KindNetwork, 0, "stream_error", err.Error())
	}
	// Underlying body closed without an explicit [DONE]; flush a pending data
	// line, then treat a clean EOF as the end of the stream.
	if s.data.Len() > 0 {
		delta, ok, err := s.dispatch()
		if err != nil && !errors.Is(err, errStreamDone) {
			return Delta{}, err
		}
		if ok {
			return delta, nil
		}
	}
	s.finished = true
	if s.valid == 0 {
		return Delta{}, newAPIError(KindInvalidResponse, 200, "empty_stream", "DeepSeek returned an empty stream")
	}
	return Delta{}, io.EOF
}

func (s *sseStream) dispatch() (Delta, bool, error) {
	payload := strings.TrimSpace(s.data.String())
	s.data.Reset()
	if payload == "" {
		return Delta{}, false, nil
	}
	if payload == "[DONE]" {
		return Delta{}, false, errStreamDone
	}
	var chunk streamChunk
	if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
		s.badChunks++
		return Delta{}, false, nil
	}
	s.valid++
	if chunk.Usage != nil {
		s.usage = usageFromJSON(*chunk.Usage)
	}
	var text strings.Builder
	for _, choice := range chunk.Choices {
		if choice.Delta.Content != "" {
			text.WriteString(choice.Delta.Content)
		}
	}
	if text.Len() == 0 {
		return Delta{}, false, nil
	}
	return Delta{Text: text.String()}, true, nil
}

// Usage returns the accumulated token accounting plus TTFT.
func (s *sseStream) Usage() Usage {
	u := s.usage
	if s.first != nil {
		if ns := s.first.first.Load(); ns > 0 {
			ms := time.Duration(ns - s.start.UnixNano()).Milliseconds()
			if ms < 0 {
				ms = 0
			}
			u.TTFTMS = ms
		}
	}
	return u
}

// Close releases the HTTP response and request timeout context.
func (s *sseStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	if s.body != nil {
		return s.body.Close()
	}
	return nil
}

func splitSSEField(line string) (string, string) {
	idx := strings.IndexByte(line, ':')
	if idx < 0 {
		return strings.TrimSpace(line), ""
	}
	field := strings.TrimSpace(line[:idx])
	value := line[idx+1:]
	if strings.HasPrefix(value, " ") {
		value = value[1:]
	}
	return field, value
}
