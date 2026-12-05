package zhihu

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// OpenAPI envelope codes. The platform returns HTTP 200 for most business
// errors and reports the real result in the envelope `Code` field.
const (
	CodeOK             = 0
	CodeInvalidRequest = 10001 // parameter error
	CodeUnauthorized   = 20001 // bad/expired access secret
	CodeRateLimited    = 30001 // per-second/concurrency limit, or daily cap
	CodeQuotaExhausted = 30002 // daily business quota exhausted
	CodeInternal       = 90001 // upstream internal failure
)

// Sentinel errors. Callers should use errors.Is / the helpers below instead of
// matching strings, because upstream message text is not stable.
var (
	ErrNoSecret           = errors.New("zhihu: access secret is not configured")
	ErrInvalidArgument    = errors.New("zhihu: invalid argument")
	ErrBadRequest         = errors.New("zhihu: openapi rejected the request (10001)")
	ErrUnauthorized       = errors.New("zhihu: openapi authorization failed (20001)")
	ErrRateLimited        = errors.New("zhihu: openapi rate limited (30001)")
	ErrQuotaExhausted     = errors.New("zhihu: openapi quota exhausted (30002)")
	ErrServer             = errors.New("zhihu: openapi internal error (90001)")
	ErrBadResponse        = errors.New("zhihu: malformed openapi response")
	ErrBudgetExceeded     = errors.New("zhihu: local call budget exhausted")
	ErrCounterUnavailable = errors.New("zhihu: local quota counter unavailable")
	ErrTransient          = errors.New("zhihu: transient upstream failure")
)

// APIError is returned when the OpenAPI envelope carries a non-zero Code, or
// when an HTTP-level error has no usable envelope.
type APIError struct {
	Op         string
	Code       int
	Message    string
	HTTPStatus int
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.HTTPStatus)
	}
	return fmt.Sprintf("zhihu: %s failed: code=%d http=%d message=%s", e.Op, e.Code, e.HTTPStatus, msg)
}

// Unwrap maps the API code to a stable sentinel. HTTP status codes are used as
// a fallback because some edge paths answer without a JSON envelope.
func (e *APIError) Unwrap() error {
	switch e.Code {
	case CodeInvalidRequest:
		return ErrBadRequest
	case CodeUnauthorized:
		return ErrUnauthorized
	case CodeRateLimited:
		return ErrRateLimited
	case CodeQuotaExhausted:
		return ErrQuotaExhausted
	case CodeInternal:
		return ErrServer
	}
	switch {
	case e.HTTPStatus == http.StatusUnauthorized || e.HTTPStatus == http.StatusForbidden:
		return ErrUnauthorized
	case e.HTTPStatus == http.StatusTooManyRequests:
		return ErrRateLimited
	case e.HTTPStatus >= 500:
		return ErrServer
	case e.HTTPStatus >= 400:
		return ErrBadRequest
	}
	return nil
}

// TransientError marks failures that may succeed on a single retry: transport
// errors and HTTP 5xx. Every attempt still consumes local budget, so the client
// retries at most once.
type TransientError struct {
	Op         string
	HTTPStatus int
	Reason     string
	Err        error
}

func (e *TransientError) Error() string {
	msg := e.Reason
	if e.Err != nil {
		msg = e.Err.Error()
	}
	if e.HTTPStatus > 0 {
		return fmt.Sprintf("zhihu: %s transient failure (http=%d): %s", e.Op, e.HTTPStatus, msg)
	}
	return fmt.Sprintf("zhihu: %s transient failure: %s", e.Op, msg)
}

// Unwrap exposes both the sentinel and the underlying transport error.
func (e *TransientError) Unwrap() []error {
	if e.Err != nil {
		return []error{ErrTransient, e.Err}
	}
	return []error{ErrTransient}
}

// ResponseError is returned when a 2xx response cannot be decoded into the
// expected envelope. It is never retried: retrying malformed JSON would only
// burn business quota.
type ResponseError struct {
	Op     string
	Status int
	Reason string
	Err    error
}

func (e *ResponseError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("zhihu: %s bad response (http=%d): %s: %v", e.Op, e.Status, e.Reason, e.Err)
	}
	return fmt.Sprintf("zhihu: %s bad response (http=%d): %s", e.Op, e.Status, e.Reason)
}

func (e *ResponseError) Unwrap() []error {
	if e.Err != nil {
		return []error{ErrBadResponse, e.Err}
	}
	return []error{ErrBadResponse}
}

// BudgetError means the local hard budget refused to let the call go out. The
// request was never dispatched, so no business quota was consumed upstream.
type BudgetError struct {
	API   string
	Day   string
	Used  int // calls already counted for this API today (including this reservation)
	Total int // calls counted for all data APIs today
	Limit int
}

func (e *BudgetError) Error() string {
	return fmt.Sprintf("zhihu: local budget exhausted for %s on %s (api_used=%d total_used=%d limit=%d); request not sent",
		e.API, e.Day, e.Used, e.Total, e.Limit)
}

func (e *BudgetError) Unwrap() error { return ErrBudgetExceeded }

func sanitizeMessage(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		b.WriteRune(r)
		count++
		if count >= maxAPIMessageRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// IsRateLimited reports a 30001 (frequency limit / daily cap) response.
func IsRateLimited(err error) bool { return errors.Is(err, ErrRateLimited) }

// IsQuotaExhausted reports a 30002 response.
func IsQuotaExhausted(err error) bool { return errors.Is(err, ErrQuotaExhausted) }

// IsThrottled reports either flavour of official throttling (30001/30002).
func IsThrottled(err error) bool { return IsRateLimited(err) || IsQuotaExhausted(err) }

// IsUnauthorized reports a 20001 / HTTP 401 / HTTP 403 response.
func IsUnauthorized(err error) bool { return errors.Is(err, ErrUnauthorized) }

// IsBudgetExceeded reports that the local hard budget refused the call.
func IsBudgetExceeded(err error) bool { return errors.Is(err, ErrBudgetExceeded) }

// IsTransient reports a transport error or HTTP 5xx.
func IsTransient(err error) bool { return errors.Is(err, ErrTransient) }

// IsFatal reports errors that must stop a whole retrieval run: retrying or
// issuing sibling queries cannot help and may burn budget. Transient and
// single-response failures are deliberately not fatal.
func IsFatal(err error) bool {
	if err == nil {
		return false
	}
	targets := []error{
		ErrNoSecret,
		ErrInvalidArgument,
		ErrBadRequest,
		ErrUnauthorized,
		ErrRateLimited,
		ErrQuotaExhausted,
		ErrBudgetExceeded,
		ErrCounterUnavailable,
	}
	for _, target := range targets {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
