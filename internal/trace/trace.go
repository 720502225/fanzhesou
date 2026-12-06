// Package trace implements FanZheSou's non-invasive per-decision trace logger.
//
// A Recorder collects the intermediate artefacts of exactly one decision (planner
// output, retrieval funnel, atomic pool, stance gate, generator, verifier, gap round and
// final output) and, on Finalize, writes them as one pretty-printed JSON document under
// <dir>/<YYYYMMDD_HHMMSS>_<endpoint>_<decision_id>.json plus a latest_<endpoint>.json
// mirror. Nothing here fetches, retries, blocks or mutates the decision path: a recorder
// may be nil or disabled and every exported method stays safe to call in that state.
//
// Sections by endpoint:
//
//	search:   request, planner, raw_retrieval, filter_funnel, atomic_pool,
//	          stance_gate, generator, verifier, gap_search, final_output
//	clarify:  request, preprobe, questions, timing
//	simulate: request, cards, history_rounds, raw_reply, retry_triggered,
//	          retry_reason, final_reply, timing
//
// Set replaces one top-level section; Merge deep-merges a patch into one section;
// Append appends to an array section. All three are safe for concurrent use, as is
// Get. Callers may set any section name, but Finalize writes only the documented
// top-level keys for the recorder's endpoint so the on-disk schema stays exact.
//
// The package never reads process environment variables. Before encoding, Finalize
// recursively redacts credential-shaped keys and values (see redact.go), so the JSON
// files never need to be treated as secrets themselves.
//
// Trace files are local development artefacts: the repository ignores logs/ (including
// logs/traces). Nothing is uploaded or sent anywhere.
package trace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultDir is used when New receives an empty or whitespace-only directory.
	DefaultDir = "logs/traces"
	// MaxFiles is the number of timestamped trace files kept per output directory.
	MaxFiles = 50

	// EndpointSearch is the dual-track reverse-search endpoint.
	EndpointSearch = "search"
	// EndpointClarify is the decision-clarification endpoint.
	EndpointClarify = "clarify"
	// EndpointSimulate is the branch-isolated future-self endpoint.
	EndpointSimulate = "simulate"
)

// sectionOrder is the canonical top-level ordering for each endpoint. JSON objects are
// emitted with sorted keys, so this list mainly documents and validates the schema.
var sectionOrder = map[string][]string{
	EndpointSearch: {
		"request",
		"planner",
		"raw_retrieval",
		"filter_funnel",
		"atomic_pool",
		"stance_gate",
		"generator",
		"verifier",
		"gap_search",
		"final_output",
	},
	EndpointClarify: {
		"request",
		"preprobe",
		"questions",
		"timing",
	},
	EndpointSimulate: {
		"request",
		"cards",
		"history_rounds",
		"raw_reply",
		"retry_triggered",
		"retry_reason",
		"final_reply",
		"timing",
	},
}

// Recorder accumulates one trace. The zero value is not usable; call New. A nil
// *Recorder is valid and behaves as a disabled recorder.
type Recorder struct {
	endpoint   string
	decisionID string
	enabled    bool
	dir        string
	traceID    string
	started    time.Time

	mu       sync.Mutex
	sections map[string]any
}

// New builds a recorder for one endpoint/decision pair. endpoint is normalized to one
// of search|clarify|simulate (unknown values fall back to search). decisionID is used
// verbatim inside the JSON request section and sanitized for the file name. An empty
// dir falls back to DefaultDir; the directory is only created on the first Finalize.
//
// A disabled recorder is still returned so callers can wire it unconditionally: Set,
// Append and Finalize become no-ops.
func New(endpoint, decisionID string, enabled bool, dir string) *Recorder {
	ep := normalizeEndpoint(endpoint)
	id := strings.TrimSpace(decisionID)
	if id == "" {
		id = "unknown"
	}
	d := strings.TrimSpace(dir)
	if d == "" {
		d = DefaultDir
	}

	r := &Recorder{
		endpoint:   ep,
		decisionID: id,
		enabled:    enabled,
		dir:        d,
		traceID:    newTraceID(),
		started:    time.Now().UTC(),
		sections:   make(map[string]any, len(sectionOrder[ep])),
	}
	r.sections["request"] = newRequestSection(ep, id, r.traceID, r.started)
	for _, section := range sectionOrder[ep] {
		if _, ok := r.sections[section]; ok {
			continue
		}
		r.sections[section] = zeroSection(ep, section)
	}
	return r
}

// newRequestSection builds the request defaults. Every request carries the trace
// correlation metadata; each endpoint additionally declares its input fields with zero
// values so the JSON schema is stable before handlers fill them in.
func newRequestSection(endpoint, decisionID, traceID string, started time.Time) map[string]any {
	request := map[string]any{
		"trace_id":    traceID,
		"timestamp":   started.Format(time.RFC3339),
		"decision_id": decisionID,
	}
	switch endpoint {
	case EndpointClarify:
		request["decision_text"] = ""
		request["source"] = ""
	case EndpointSimulate:
		request["branch"] = ""
		request["round"] = 0
		request["user_message"] = ""
	default:
		request["decision_text"] = ""
		request["clarify_answers"] = []any{}
		request["cache_hits"] = map[string]any{
			"planner":  false,
			"preprobe": false,
			"search":   false,
		}
		request["degraded"] = false
	}
	return request
}

// zeroSection returns the empty JSON value a section starts with for its endpoint.
// Search sections mirror the audit schema exactly, including nested zero values, so an
// untouched recorder still produces a complete, stable document.
func zeroSection(endpoint, section string) any {
	switch endpoint {
	case EndpointSearch:
		switch section {
		case "planner":
			return map[string]any{
				"used_fallback": false,
				"elapsed_ms":    0,
				"plan": map[string]any{
					"mode":          "",
					"core_entity":   "",
					"options":       []any{},
					"buy_queries":   []any{},
					"global_query":  "",
					"exclude_noise": []any{},
					"clarify_focus": []any{},
				},
				"dispatched_queries": []any{},
			}
		case "raw_retrieval":
			return []any{}
		case "filter_funnel":
			return map[string]any{
				"dropped":              []any{},
				"rescued_comments":     []any{},
				"surviving_candidates": []any{},
			}
		case "atomic_pool":
			return map[string]any{
				"raw_count":               0,
				"dropped_low_value_count": 0,
				"by_source_counts":        map[string]any{},
				"sentences":               []any{},
			}
		case "stance_gate":
			// v0.6: the gate judges in bounded batches, so the section carries the
			// per-call breakdown and the number of sentences that never got a
			// judgment. missing_count must be 0 on a healthy run.
			return map[string]any{
				"elapsed_ms": 0,
				"error":      "",
				"stats": map[string]any{
					"batches":       0,
					"judged":        0,
					"picked":        0,
					"regret":        0,
					"negative":      0,
					"rejected":      0,
					"missing_count": 0,
				},
				"missing_count":  0,
				"kept_by_source": map[string]any{},
				"batches":        []any{},
				"judgments":      []any{},
			}
		case "generator":
			return map[string]any{
				"elapsed_ms":    0,
				"used_fallback": false,
				"error":         "",
				"raw_points":    0,
				"raw_summary":   "",
			}
		case "verifier":
			return map[string]any{
				"level1_rejected":      []any{},
				"level2_elapsed_ms":    0,
				"level2_error":         "",
				"checks":               []any{},
				"verifier_gap_queries": []any{},
			}
		case "gap_search":
			return map[string]any{
				"triggered":     false,
				"trigger_items": []any{},
				"queries":       []any{},
				"raw_count":     0,
				"gate_stats":    map[string]any{},
				"contributed":   false,
			}
		case "final_output":
			return map[string]any{
				"summary":       "",
				"regret_points": []any{},
				"cards":         []any{},
				"timings_ms": map[string]any{
					"planner":     0,
					"retrieval":   0,
					"filter":      0,
					"stance_gate": 0,
					"generator":   0,
					"verifier":    0,
					"gap":         0,
					"total":       0,
				},
			}
		}
	case EndpointClarify:
		switch section {
		case "preprobe":
			return map[string]any{
				"queries":       []any{},
				"raw_titles":    []any{},
				"used_fallback": false,
				"degraded":      false,
			}
		case "questions":
			return []any{}
		case "timing":
			return map[string]any{"elapsed_ms": 0}
		}
	case EndpointSimulate:
		switch section {
		case "cards", "history_rounds":
			return []any{}
		case "raw_reply", "retry_reason", "final_reply":
			return ""
		case "retry_triggered":
			return false
		case "timing":
			return map[string]any{"elapsed_ms": 0}
		}
	}
	return map[string]any{}
}

// WithRecorder stores r in a child context. A nil context is replaced with
// context.Background; a nil recorder is stored as-is and read back as nil.
func WithRecorder(ctx context.Context, r *Recorder) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, recorderContextKey{}, r)
}

// FromContext returns the recorder stored by WithRecorder, or nil when the context is
// nil or carries no recorder. The result is safe to use without a nil check.
func FromContext(ctx context.Context) *Recorder {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(recorderContextKey{}).(*Recorder)
	return r
}

type recorderContextKey struct{}

// Enabled reports whether this recorder writes anything. It is false for nil recorders.
func (r *Recorder) Enabled() bool {
	return r != nil && r.enabled
}

// Set stores value as the whole top-level section. Empty section names are ignored.
// It is a no-op on nil or disabled recorders.
func (r *Recorder) Set(section string, value any) {
	if r == nil || !r.enabled {
		return
	}
	name := strings.TrimSpace(section)
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sections == nil {
		r.sections = make(map[string]any)
	}
	r.sections[name] = value
}

// Append appends value to the top-level section, turning it into an array. Existing
// slices are copied, never mutated in place, so a slice previously passed to Set is not
// modified behind the caller's back. It is a no-op on nil or disabled recorders.
func (r *Recorder) Append(section string, value any) {
	if r == nil || !r.enabled {
		return
	}
	name := strings.TrimSpace(section)
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sections == nil {
		r.sections = make(map[string]any)
	}
	r.sections[name] = appendValue(r.sections[name], value)
}

// Merge deep-merges patch into the top-level section. Nested map[string]any values are
// merged recursively; every other patch value replaces the existing value. The patch is
// copied, so later caller mutations cannot change the recorder. A nil patch is a no-op.
// It is a no-op on nil or disabled recorders.
func (r *Recorder) Merge(section string, patch map[string]any) {
	if r == nil || !r.enabled || patch == nil {
		return
	}
	name := strings.TrimSpace(section)
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sections == nil {
		r.sections = make(map[string]any)
	}
	dst := asObjectMap(r.sections[name])
	applyPatch(dst, patch)
	r.sections[name] = dst
}

// Get returns a snapshot of one top-level section and whether it exists. The returned
// value is detached from the recorder for the common map[string]any / []any shapes.
// It is false for a nil recorder; a disabled recorder still reports its in-memory state.
func (r *Recorder) Get(section string) (any, bool) {
	if r == nil {
		return nil, false
	}
	name := strings.TrimSpace(section)
	if name == "" {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.sections[name]
	if !ok {
		return nil, false
	}
	return cloneValue(value), true
}

// asObjectMap turns an existing section value into a mutable object map. Structs and
// other JSON objects are normalized through the encoder; scalars/arrays are preserved
// under a "value" key rather than being silently discarded by a merge.
func asObjectMap(value any) map[string]any {
	switch v := value.(type) {
	case nil:
		return map[string]any{}
	case map[string]any:
		return cloneMap(v)
	default:
		if m, ok := toJSONValue(value).(map[string]any); ok {
			return m
		}
		return map[string]any{"value": cloneValue(value)}
	}
}

// cloneMap deep-copies the JSON-shaped map values this package creates.
func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneValue(v)
	}
	return out
}

// applyPatch recursively copies patch into dst.
func applyPatch(dst, patch map[string]any) {
	for k, pv := range patch {
		if pm, ok := pv.(map[string]any); ok {
			dm, ok := dst[k].(map[string]any)
			if !ok {
				dm = map[string]any{}
			}
			applyPatch(dm, pm)
			dst[k] = dm
			continue
		}
		dst[k] = cloneValue(pv)
	}
}

// cloneValue detaches map[string]any and []any trees. Other values are immutable
// enough for the recorder's purposes (or are normalized by Finalize).
func cloneValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return cloneMap(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = cloneValue(item)
		}
		return out
	default:
		return v
	}
}

// SafeName converts a decision id into a portable file-name fragment: only
// [A-Za-z0-9._-] survives, every other rune becomes '_', leading/trailing dots and
// spaces are trimmed, and the result is capped at 80 bytes. Empty, "." and ".." map to
// "unknown". It is exported so HTTP/engine callers can build matching helper names.
func SafeName(decisionID string) string {
	name := strings.TrimSpace(decisionID)
	if name == "" {
		return "unknown"
	}
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if isSafeNameRune(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ". ")
	if out == "" || out == "." || out == ".." {
		return "unknown"
	}
	const maxNameLen = 80
	if len(out) > maxNameLen {
		out = strings.TrimRight(out[:maxNameLen], ". ")
		if out == "" {
			return "unknown"
		}
	}
	return out
}

// isSafeNameRune reports whether r is allowed in a trace file name fragment.
func isSafeNameRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	case r == '-', r == '_', r == '.':
		return true
	default:
		return false
	}
}

// normalizeEndpoint maps arbitrary endpoint spellings onto a supported endpoint.
func normalizeEndpoint(endpoint string) string {
	switch strings.ToLower(strings.TrimSpace(endpoint)) {
	case EndpointClarify:
		return EndpointClarify
	case EndpointSimulate:
		return EndpointSimulate
	default:
		return EndpointSearch
	}
}

// newTraceID returns a random 128-bit hex id. crypto/rand failures are effectively
// impossible, but a timestamp-derived id keeps the function panic-free anyway.
func newTraceID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("%032x", time.Now().UnixNano())
}

// appendValue returns existing with value appended. Slices are copied; a non-slice
// existing value is retained as the first element instead of being silently dropped.
func appendValue(existing, value any) any {
	if existing == nil {
		return []any{value}
	}
	if items, ok := existing.([]any); ok {
		out := make([]any, len(items)+1)
		copy(out, items)
		out[len(items)] = value
		return out
	}
	// A section that still holds its empty object placeholder has no content to
	// preserve; the first Append turns it into an array cleanly.
	if object, ok := existing.(map[string]any); ok && len(object) == 0 {
		return []any{value}
	}
	rv := reflect.ValueOf(existing)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		out := make([]any, 0, rv.Len()+1)
		for i := 0; i < rv.Len(); i++ {
			out = append(out, rv.Index(i).Interface())
		}
		return append(out, value)
	}
	return []any{existing, value}
}
