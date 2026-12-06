package trace

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

var traceIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// readDoc parses one trace file as a generic JSON object.
func readDoc(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read trace %s: %v", path, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse trace %s: %v", path, err)
	}
	return doc
}

// traceFiles lists the timestamped trace files in dir (latest_*.json excluded).
func traceFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !traceFilePattern.MatchString(entry.Name()) {
			continue
		}
		names = append(names, entry.Name())
	}
	return names
}

// requireSingleTrace asserts exactly one timestamped trace exists and returns it.
func requireSingleTrace(t *testing.T, dir string) string {
	t.Helper()
	names := traceFiles(t, dir)
	if len(names) != 1 {
		t.Fatalf("trace files = %v, want exactly 1", names)
	}
	return filepath.Join(dir, names[0])
}

func requireMap(t *testing.T, value any, label string) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s = %T, want a JSON object", label, value)
	}
	return object
}

func requireSlice(t *testing.T, value any, label string) []any {
	t.Helper()
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("%s = %T, want a JSON array", label, value)
	}
	return items
}

func requireExactKeys(t *testing.T, object map[string]any, label string, keys ...string) {
	t.Helper()
	if len(object) != len(keys) {
		t.Fatalf("%s has keys %v, want exactly %v", label, objectKeys(object), keys)
	}
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			t.Fatalf("%s missing key %q (has %v)", label, key, objectKeys(object))
		}
	}
}

func objectKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	return keys
}

func TestSearchTraceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-roundtrip", true, dir)

	// New must already expose all ten search sections.
	for _, section := range sectionOrder[EndpointSearch] {
		if _, ok := rec.Get(section); !ok {
			t.Fatalf("section %q missing after New", section)
		}
	}

	values := map[string]any{
		"request":       map[string]any{"query": "买一台降噪耳机", "budget": 1500},
		"planner":       map[string]any{"buy_or_not": "buy", "queries": []any{"q1", "q2"}},
		"raw_retrieval": []any{map[string]any{"title": "t1", "url": "https://example.com"}},
		"filter_funnel": map[string]any{"input": 10, "kept": 4},
		"atomic_pool":   []any{map[string]any{"id": "a1"}},
		"stance_gate":   map[string]any{"passed": true},
		"generator":     map[string]any{"cards": 4},
		"verifier":      map[string]any{"supported": 1},
		"gap_search":    map[string]any{"rounds": 1},
		"final_output":  map[string]any{"result_id": "r1"},
	}
	for section, value := range values {
		rec.Set(section, value)
	}
	rec.Merge("request", map[string]any{
		"cache_hits": map[string]any{"planner": true},
		"degraded":   true,
	})

	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	path := requireSingleTrace(t, dir)
	if !strings.HasSuffix(path, "_search_dec-roundtrip.json") {
		t.Fatalf("trace path %q does not follow the filename contract", path)
	}

	doc := readDoc(t, path)
	if len(doc) != len(sectionOrder[EndpointSearch]) {
		t.Fatalf("top-level sections = %d (%v), want exactly %d", len(doc), doc, len(sectionOrder[EndpointSearch]))
	}
	for _, section := range sectionOrder[EndpointSearch] {
		if _, ok := doc[section]; !ok {
			t.Fatalf("top-level section %q missing: %v", section, doc)
		}
	}

	request := requireMap(t, doc["request"], "request")
	traceID, _ := request["trace_id"].(string)
	if !traceIDPattern.MatchString(traceID) {
		t.Fatalf("trace_id = %q, want 32 lowercase hex chars", traceID)
	}
	stamp, _ := request["timestamp"].(string)
	if _, err := time.Parse(time.RFC3339, stamp); err != nil {
		t.Fatalf("timestamp %q is not RFC3339: %v", stamp, err)
	}
	if request["decision_id"] != "dec-roundtrip" {
		t.Fatalf("decision_id = %v", request["decision_id"])
	}
	if request["query"] != "买一台降噪耳机" {
		t.Fatalf("request query = %v", request["query"])
	}
	if request["budget"] != float64(1500) {
		t.Fatalf("request budget = %v", request["budget"])
	}
	cacheHits := requireMap(t, request["cache_hits"], "request.cache_hits")
	if cacheHits["planner"] != true || cacheHits["search"] != false {
		t.Fatalf("request cache_hits = %v", cacheHits)
	}
	if request["degraded"] != true {
		t.Fatalf("request degraded = %v", request["degraded"])
	}

	planner := requireMap(t, doc["planner"], "planner")
	if planner["buy_or_not"] != "buy" {
		t.Fatalf("planner = %v", planner)
	}
	if got := len(requireSlice(t, planner["queries"], "planner.queries")); got != 2 {
		t.Fatalf("planner queries = %d, want 2", got)
	}
	if got := len(requireSlice(t, doc["raw_retrieval"], "raw_retrieval")); got != 1 {
		t.Fatalf("raw_retrieval = %d, want 1", got)
	}
	funnel := requireMap(t, doc["filter_funnel"], "filter_funnel")
	if funnel["input"] != float64(10) || funnel["kept"] != float64(4) {
		t.Fatalf("filter_funnel = %v", funnel)
	}
	if got := len(requireSlice(t, doc["atomic_pool"], "atomic_pool")); got != 1 {
		t.Fatalf("atomic_pool = %d, want 1", got)
	}
	if stance := requireMap(t, doc["stance_gate"], "stance_gate"); stance["passed"] != true {
		t.Fatalf("stance_gate = %v", stance)
	}
	if generator := requireMap(t, doc["generator"], "generator"); generator["cards"] != float64(4) {
		t.Fatalf("generator = %v", generator)
	}
	if verifier := requireMap(t, doc["verifier"], "verifier"); verifier["supported"] != float64(1) {
		t.Fatalf("verifier = %v", verifier)
	}
	if gap := requireMap(t, doc["gap_search"], "gap_search"); gap["rounds"] != float64(1) {
		t.Fatalf("gap_search = %v", gap)
	}
	if final := requireMap(t, doc["final_output"], "final_output"); final["result_id"] != "r1" {
		t.Fatalf("final_output = %v", final)
	}
}

func TestUntouchedSearchTraceHasRequiredSchema(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-schema", true, dir)
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	doc := readDoc(t, requireSingleTrace(t, dir))
	requireExactKeys(t, doc, "search trace", sectionOrder[EndpointSearch]...)

	request := requireMap(t, doc["request"], "request")
	requireExactKeys(t, request, "request",
		"trace_id", "timestamp", "decision_id", "decision_text",
		"clarify_answers", "cache_hits", "degraded")
	if got := len(requireSlice(t, request["clarify_answers"], "request.clarify_answers")); got != 0 {
		t.Fatalf("request.clarify_answers = %d, want 0", got)
	}
	cacheHits := requireMap(t, request["cache_hits"], "request.cache_hits")
	requireExactKeys(t, cacheHits, "request.cache_hits", "planner", "preprobe", "search")
	for lane, hit := range cacheHits {
		if hit != false {
			t.Fatalf("request.cache_hits.%s = %v, want false", lane, hit)
		}
	}
	if request["degraded"] != false || request["decision_text"] != "" {
		t.Fatalf("request zero values = %v/%v", request["degraded"], request["decision_text"])
	}

	planner := requireMap(t, doc["planner"], "planner")
	requireExactKeys(t, planner, "planner", "used_fallback", "elapsed_ms", "plan", "dispatched_queries")
	plan := requireMap(t, planner["plan"], "planner.plan")
	requireExactKeys(t, plan, "planner.plan",
		"mode", "core_entity", "options", "buy_queries", "global_query",
		"exclude_noise", "clarify_focus")
	for _, key := range []string{"options", "buy_queries", "exclude_noise", "clarify_focus"} {
		if got := len(requireSlice(t, plan[key], "planner.plan."+key)); got != 0 {
			t.Fatalf("planner.plan.%s = %d, want 0", key, got)
		}
	}
	if got := len(requireSlice(t, planner["dispatched_queries"], "planner.dispatched_queries")); got != 0 {
		t.Fatalf("planner.dispatched_queries = %d, want 0", got)
	}

	if got := len(requireSlice(t, doc["raw_retrieval"], "raw_retrieval")); got != 0 {
		t.Fatalf("raw_retrieval = %d, want 0", got)
	}

	funnel := requireMap(t, doc["filter_funnel"], "filter_funnel")
	requireExactKeys(t, funnel, "filter_funnel", "dropped", "rescued_comments", "surviving_candidates")
	for _, key := range []string{"dropped", "rescued_comments", "surviving_candidates"} {
		if got := len(requireSlice(t, funnel[key], "filter_funnel."+key)); got != 0 {
			t.Fatalf("filter_funnel.%s = %d, want 0", key, got)
		}
	}

	atomic := requireMap(t, doc["atomic_pool"], "atomic_pool")
	requireExactKeys(t, atomic, "atomic_pool", "raw_count", "dropped_low_value_count", "by_source_counts", "sentences")
	if atomic["raw_count"] != float64(0) || atomic["dropped_low_value_count"] != float64(0) {
		t.Fatalf("atomic_pool counts = %v/%v", atomic["raw_count"], atomic["dropped_low_value_count"])
	}
	if got := len(requireMap(t, atomic["by_source_counts"], "atomic_pool.by_source_counts")); got != 0 {
		t.Fatalf("atomic_pool.by_source_counts = %d, want 0", got)
	}
	if got := len(requireSlice(t, atomic["sentences"], "atomic_pool.sentences")); got != 0 {
		t.Fatalf("atomic_pool.sentences = %d, want 0", got)
	}

	stance := requireMap(t, doc["stance_gate"], "stance_gate")
	requireExactKeys(t, stance, "stance_gate",
		"elapsed_ms", "error", "stats", "missing_count", "kept_by_source", "batches", "judgments")
	stats := requireMap(t, stance["stats"], "stance_gate.stats")
	requireExactKeys(t, stats, "stance_gate.stats",
		"batches", "judged", "picked", "regret", "negative", "rejected", "missing_count")
	if got := len(requireMap(t, stance["kept_by_source"], "stance_gate.kept_by_source")); got != 0 {
		t.Fatalf("stance_gate.kept_by_source = %d, want 0", got)
	}
	if got := len(requireSlice(t, stance["batches"], "stance_gate.batches")); got != 0 {
		t.Fatalf("stance_gate.batches = %d, want 0", got)
	}
	if got := len(requireSlice(t, stance["judgments"], "stance_gate.judgments")); got != 0 {
		t.Fatalf("stance_gate.judgments = %d, want 0", got)
	}

	generator := requireMap(t, doc["generator"], "generator")
	requireExactKeys(t, generator, "generator", "elapsed_ms", "used_fallback", "error", "raw_points", "raw_summary")
	if generator["used_fallback"] != false || generator["raw_points"] != float64(0) || generator["raw_summary"] != "" {
		t.Fatalf("generator zero values = %v", generator)
	}

	verifier := requireMap(t, doc["verifier"], "verifier")
	requireExactKeys(t, verifier, "verifier",
		"level1_rejected", "level2_elapsed_ms", "level2_error", "checks", "verifier_gap_queries")
	for _, key := range []string{"level1_rejected", "checks", "verifier_gap_queries"} {
		if got := len(requireSlice(t, verifier[key], "verifier."+key)); got != 0 {
			t.Fatalf("verifier.%s = %d, want 0", key, got)
		}
	}

	gap := requireMap(t, doc["gap_search"], "gap_search")
	requireExactKeys(t, gap, "gap_search", "triggered", "trigger_items", "queries", "raw_count", "gate_stats", "contributed")
	if gap["triggered"] != false || gap["contributed"] != false || gap["raw_count"] != float64(0) {
		t.Fatalf("gap_search zero values = %v", gap)
	}
	if got := len(requireMap(t, gap["gate_stats"], "gap_search.gate_stats")); got != 0 {
		t.Fatalf("gap_search.gate_stats = %d, want 0", got)
	}

	final := requireMap(t, doc["final_output"], "final_output")
	requireExactKeys(t, final, "final_output", "summary", "regret_points", "cards", "timings_ms")
	if got := len(requireSlice(t, final["regret_points"], "final_output.regret_points")); got != 0 {
		t.Fatalf("final_output.regret_points = %d, want 0", got)
	}
	if got := len(requireSlice(t, final["cards"], "final_output.cards")); got != 0 {
		t.Fatalf("final_output.cards = %d, want 0", got)
	}
	timings := requireMap(t, final["timings_ms"], "final_output.timings_ms")
	requireExactKeys(t, timings, "final_output.timings_ms",
		"planner", "retrieval", "filter", "stance_gate", "generator", "verifier", "gap", "total")
}

func TestUntouchedClarifyAndSimulateSchema(t *testing.T) {
	clarifyDir := t.TempDir()
	clarify := New(EndpointClarify, "dec-clarify-schema", true, clarifyDir)
	if err := clarify.Finalize(); err != nil {
		t.Fatalf("clarify Finalize: %v", err)
	}
	clarifyDoc := readDoc(t, requireSingleTrace(t, clarifyDir))
	requireExactKeys(t, clarifyDoc, "clarify trace", sectionOrder[EndpointClarify]...)
	clarifyRequest := requireMap(t, clarifyDoc["request"], "clarify.request")
	if clarifyRequest["decision_text"] != "" || clarifyRequest["source"] != "" {
		t.Fatalf("clarify request zero values = %v", clarifyRequest)
	}
	preprobe := requireMap(t, clarifyDoc["preprobe"], "clarify.preprobe")
	requireExactKeys(t, preprobe, "clarify.preprobe", "queries", "raw_titles", "used_fallback", "degraded")
	if got := len(requireSlice(t, preprobe["queries"], "clarify.preprobe.queries")); got != 0 {
		t.Fatalf("clarify.preprobe.queries = %d, want 0", got)
	}
	if got := len(requireSlice(t, clarifyDoc["questions"], "clarify.questions")); got != 0 {
		t.Fatalf("clarify.questions = %d, want 0", got)
	}
	clarifyTiming := requireMap(t, clarifyDoc["timing"], "clarify.timing")
	requireExactKeys(t, clarifyTiming, "clarify.timing", "elapsed_ms")

	simulateDir := t.TempDir()
	simulate := New(EndpointSimulate, "dec-sim-schema", true, simulateDir)
	if err := simulate.Finalize(); err != nil {
		t.Fatalf("simulate Finalize: %v", err)
	}
	simulateDoc := readDoc(t, requireSingleTrace(t, simulateDir))
	requireExactKeys(t, simulateDoc, "simulate trace", sectionOrder[EndpointSimulate]...)
	simulateRequest := requireMap(t, simulateDoc["request"], "simulate.request")
	if simulateRequest["branch"] != "" || simulateRequest["round"] != float64(0) || simulateRequest["user_message"] != "" {
		t.Fatalf("simulate request zero values = %v", simulateRequest)
	}
	if got := len(requireSlice(t, simulateDoc["cards"], "simulate.cards")); got != 0 {
		t.Fatalf("simulate.cards = %d, want 0", got)
	}
	if got := len(requireSlice(t, simulateDoc["history_rounds"], "simulate.history_rounds")); got != 0 {
		t.Fatalf("simulate.history_rounds = %d, want 0", got)
	}
	if simulateDoc["raw_reply"] != "" || simulateDoc["retry_triggered"] != false ||
		simulateDoc["retry_reason"] != "" || simulateDoc["final_reply"] != "" {
		t.Fatalf("simulate reply zero values = %v", simulateDoc)
	}
}

func TestFinalizeDropsUnknownSections(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-unknown", true, dir)
	rec.Set("debug_extra", map[string]any{"leak": true})
	rec.Merge("another_extra", map[string]any{"x": 1})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	doc := readDoc(t, requireSingleTrace(t, dir))
	requireExactKeys(t, doc, "search trace", sectionOrder[EndpointSearch]...)
}

func TestPrettyPrintedJSON(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-pretty", true, dir)
	rec.Set("planner", map[string]any{"queries": []any{"q1"}, "nested": map[string]any{"n": 1}})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	raw, err := os.ReadFile(requireSingleTrace(t, dir))
	if err != nil {
		t.Fatalf("read trace: %v", err)
	}
	if !json.Valid(raw) {
		t.Fatal("trace is not valid JSON")
	}
	if !bytes.HasSuffix(raw, []byte("\n")) {
		t.Fatal("trace must end with a newline")
	}
	if bytes.Contains(raw, []byte("\t")) {
		t.Fatal("trace must not contain tab indentation")
	}
	if !strings.Contains(string(raw), "\n  \"planner\"") {
		t.Fatal("trace is not 2-space indented")
	}

	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		t.Fatalf("compact trace: %v", err)
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, compact.Bytes(), "", "  "); err != nil {
		t.Fatalf("indent trace: %v", err)
	}
	if got, want := string(raw), indented.String()+"\n"; got != want {
		t.Fatalf("trace formatting differs from canonical 2-space JSON")
	}
}

func TestLatestMirrorTracksNewestFinalize(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-latest", true, dir)
	rec.Set("generator", map[string]any{"cards": 1})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("first Finalize: %v", err)
	}
	firstPath := requireSingleTrace(t, dir)
	firstRaw, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatalf("read first trace: %v", err)
	}
	latestPath := filepath.Join(dir, "latest_search.json")
	latestRaw, err := os.ReadFile(latestPath)
	if err != nil {
		t.Fatalf("read latest mirror: %v", err)
	}
	if !bytes.Equal(firstRaw, latestRaw) {
		t.Fatal("latest_search.json must mirror the first trace byte-for-byte")
	}

	rec.Set("generator", map[string]any{"cards": 2})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("second Finalize: %v", err)
	}
	latest := readDoc(t, latestPath)
	generator := requireMap(t, latest["generator"], "latest.generator")
	if generator["cards"] != float64(2) {
		t.Fatalf("latest mirror cards = %v, want the newest trace", generator["cards"])
	}
}

func TestRetentionKeepsNewest50(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-2 * time.Hour).UTC()
	for i := 0; i < 55; i++ {
		mod := base.Add(time.Duration(i) * time.Second)
		name := fmt.Sprintf("%s_search_rot%02d.json", mod.Format("20060102_150405"), i)
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatalf("touch fixture %s: %v", name, err)
		}
	}
	notes := filepath.Join(dir, "notes.json")
	if err := os.WriteFile(notes, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("write notes.json: %v", err)
	}
	latest := filepath.Join(dir, "latest_search.json")
	if err := os.WriteFile(latest, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("write latest fixture: %v", err)
	}

	rec := New(EndpointSearch, "dec-rotation", true, dir)
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	names := traceFiles(t, dir)
	if len(names) != MaxFiles {
		t.Fatalf("retained trace files = %d, want %d", len(names), MaxFiles)
	}
	kept := make(map[string]bool, len(names))
	for _, name := range names {
		kept[name] = true
	}
	for i := 0; i < 6; i++ {
		victim := fmt.Sprintf("%s_search_rot%02d.json", base.Add(time.Duration(i)*time.Second).Format("20060102_150405"), i)
		if kept[victim] {
			t.Fatalf("oldest trace %s must be pruned", victim)
		}
	}
	for i := 6; i < 55; i++ {
		survivor := fmt.Sprintf("%s_search_rot%02d.json", base.Add(time.Duration(i)*time.Second).Format("20060102_150405"), i)
		if !kept[survivor] {
			t.Fatalf("newer trace %s must be retained", survivor)
		}
	}
	var newTrace string
	for name := range kept {
		if strings.HasSuffix(name, "_search_dec-rotation.json") {
			newTrace = name
			break
		}
	}
	if newTrace == "" {
		t.Fatal("the freshly finalized trace is missing")
	}
	if _, err := os.Stat(notes); err != nil {
		t.Fatalf("non-trace JSON must not be pruned: %v", err)
	}
	if _, err := os.Stat(latest); err != nil {
		t.Fatalf("latest_*.json must not be pruned: %v", err)
	}
}

func TestDisabledRecorderDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-disabled", false, dir)
	if rec.Enabled() {
		t.Fatal("disabled recorder reports Enabled")
	}
	rec.Set("generator", map[string]any{"cards": 1})
	rec.Append("atomic_pool", "a")
	rec.Merge("request", map[string]any{"query": "ignored"})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("disabled Finalize = %v, want nil", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("disabled recorder wrote %d files", len(entries))
	}

	var nilRecorder *Recorder
	if nilRecorder.Enabled() {
		t.Fatal("nil recorder reports Enabled")
	}
	nilRecorder.Set("generator", 1)
	nilRecorder.Append("atomic_pool", 1)
	nilRecorder.Merge("request", map[string]any{"query": "ignored"})
	if err := nilRecorder.Finalize(); err != nil {
		t.Fatalf("nil Finalize = %v, want nil", err)
	}
	if _, ok := nilRecorder.Get("request"); ok {
		t.Fatal("nil recorder Get must report a miss")
	}
}

func TestFinalizeRedactsSecrets(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "sk-env-sentinel-12345678")
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-redact", true, dir)
	rec.Set("generator", map[string]any{
		"api_key":          "sk-abcdefgh12345678",
		"deepseek_api_key": "deepseek-secret-value",
		"authorization":    "Bearer auth-token-value",
		"cookie":           "fzs_uid=uid-42; fzs_session=session-secret",
		"token_count":      42,
		"keep":             "keep me",
		"nested": map[string]any{
			"access_token": "token-value-42",
			"query":        "https://api.example.com/x?access_token=query-token-value&x=1",
			"auth_note":    "sent Bearer note-token-value onward",
			"uid_note":     "cookie fzs_uid=note-uid-42; Path=/",
			"fixture":      "z-secret-fixture-value",
			"risk":         "risk-management stays readable",
			"raw":          "prefix sk-12345678abcdef suffix",
		},
	})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	raw, err := os.ReadFile(requireSingleTrace(t, dir))
	if err != nil {
		t.Fatalf("read trace: %v", err)
	}
	forbidden := []string{
		"sk-abcdefgh12345678",
		"deepseek-secret-value",
		"auth-token-value",
		"uid-42",
		"session-secret",
		"token-value-42",
		"query-token-value",
		"note-token-value",
		"note-uid-42",
		"z-secret-fixture-value",
		"sk-12345678abcdef",
		"sk-env-sentinel-12345678",
	}
	text := string(raw)
	for _, secret := range forbidden {
		if strings.Contains(text, secret) {
			t.Errorf("trace leaked a credential shard (%d bytes)", len(secret))
		}
	}
	if !strings.Contains(text, redacted) {
		t.Fatal("trace must contain the [redacted] marker")
	}
	if !strings.Contains(text, "risk-management stays readable") {
		t.Fatal("benign prose must not be over-redacted")
	}

	doc := readDoc(t, requireSingleTrace(t, dir))
	generator := requireMap(t, doc["generator"], "generator")
	if generator["keep"] != "keep me" {
		t.Fatalf("benign field = %v", generator["keep"])
	}
	if generator["token_count"] != redacted {
		t.Fatalf("token_count = %v, want redacted", generator["token_count"])
	}
	nested := requireMap(t, generator["nested"], "generator.nested")
	if nested["access_token"] != redacted {
		t.Fatalf("nested access_token = %v", nested["access_token"])
	}
}

func TestRedactString(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"deepseek key", "sk-12345678", redacted},
		{"bearer", "Bearer abc.def", redacted},
		{"uid cookie", "fzs_uid=uid-1; Path=/", redacted + "; Path=/"},
		{"session cookie", "fzs_session=session-1; Path=/", redacted + "; Path=/"},
		{"oauth state", "fzs_oauth_state=state-1; Path=/", redacted + "; Path=/"},
		{"query token", "access_token=tok&x=1", redacted + "&x=1"},
		{"fixture", "z-secret-fixture", redacted},
		{"benign", "risk-management stays", "risk-management stays"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := redactString(tc.in); got != tc.want {
				t.Fatalf("redactString(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSafeName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"dec-123", "dec-123"},
		{"dec/../weird:*?", "dec_.._weird___"},
		{"", "unknown"},
		{"   ", "unknown"},
		{"..", "unknown"},
		{"trail.", "trail"},
		{"my decision", "my_decision"},
		{strings.Repeat("x", 100), strings.Repeat("x", 80)},
	}
	for _, tc := range cases {
		if got := SafeName(tc.in); got != tc.want {
			t.Errorf("SafeName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFilenameFormat(t *testing.T) {
	dir := t.TempDir()
	rec := New("SEARCH", "Dec/../ID:*?", true, dir)
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	names := traceFiles(t, dir)
	if len(names) != 1 {
		t.Fatalf("trace files = %v, want 1", names)
	}
	name := names[0]
	pattern := regexp.MustCompile(`^\d{8}_\d{6}_search_[A-Za-z0-9._-]+\.json$`)
	if !pattern.MatchString(name) {
		t.Fatalf("filename %q does not match the contract", name)
	}
	if strings.ContainsAny(name, `/\`) {
		t.Fatalf("filename %q contains a path separator", name)
	}
	if !strings.Contains(name, SafeName("Dec/../ID:*?")) {
		t.Fatalf("filename %q does not embed the sanitized decision id", name)
	}

	// Unknown endpoints normalize to search so the latest_* family stays predictable.
	other := t.TempDir()
	unknown := New("bogus", "dec-endpoint", true, other)
	if err := unknown.Finalize(); err != nil {
		t.Fatalf("Finalize unknown endpoint: %v", err)
	}
	unknownName := traceFiles(t, other)[0]
	if !strings.Contains(unknownName, "_search_") {
		t.Fatalf("unknown endpoint filename = %q, want search fallback", unknownName)
	}
}

func TestInvalidDirFallsBack(t *testing.T) {
	base := t.TempDir()
	blocked := filepath.Join(base, "blocked")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("prepare blocked path: %v", err)
	}

	fallback := FallbackDir()
	_, statErr := os.Stat(fallback)
	fallbackExisted := statErr == nil
	id := fmt.Sprintf("dec-fallback-%d", time.Now().UnixNano())
	rec := New(EndpointSearch, id, true, blocked)
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize with an unusable dir = %v, want fallback", err)
	}
	matches, err := filepath.Glob(filepath.Join(fallback, "*_search_"+id+".json"))
	if err != nil {
		t.Fatalf("glob fallback: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("fallback trace files = %d, want 1", len(matches))
	}
	if _, err := os.Stat(filepath.Join(fallback, "latest_search.json")); err != nil {
		t.Fatalf("fallback latest mirror missing: %v", err)
	}
	t.Cleanup(func() {
		if !fallbackExisted {
			_ = os.RemoveAll(fallback)
			return
		}
		for _, match := range matches {
			_ = os.Remove(match)
		}
	})
}

func TestEmptyDirUsesDefault(t *testing.T) {
	origin, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	work := t.TempDir()
	if err := os.Chdir(work); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() {
		if err := os.Chdir(origin); err != nil {
			t.Fatalf("restore cwd: %v", err)
		}
	}()

	rec := New(EndpointClarify, "dec-default-dir", true, "")
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(work, "logs", "traces", "*_clarify_dec-default-dir.json"))
	if err != nil {
		t.Fatalf("glob default dir: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("default-dir trace files = %d, want 1", len(matches))
	}
}

func TestClarifyTraceSchema(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointClarify, "dec-clarify", true, dir)
	for _, section := range sectionOrder[EndpointClarify] {
		if _, ok := rec.Get(section); !ok {
			t.Fatalf("clarify section %q missing after New", section)
		}
	}
	rec.Merge("request", map[string]any{"decision_text": "要不要读研", "source": "preprobe"})
	rec.Merge("preprobe", map[string]any{"queries": []any{"后悔 读研"}, "used_fallback": true})
	rec.Append("questions", map[string]any{"id": "q1", "text": "预算?"})
	rec.Merge("timing", map[string]any{"elapsed_ms": 42})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	doc := readDoc(t, requireSingleTrace(t, dir))
	if len(doc) != len(sectionOrder[EndpointClarify]) {
		t.Fatalf("clarify sections = %v, want %v", doc, sectionOrder[EndpointClarify])
	}
	request := requireMap(t, doc["request"], "request")
	if request["decision_id"] != "dec-clarify" || request["decision_text"] != "要不要读研" || request["source"] != "preprobe" {
		t.Fatalf("clarify request = %v", request)
	}
	if _, ok := request["trace_id"]; !ok {
		t.Fatal("clarify request lost trace_id")
	}
	preprobe := requireMap(t, doc["preprobe"], "preprobe")
	if preprobe["used_fallback"] != true || preprobe["degraded"] != false {
		t.Fatalf("clarify preprobe = %v", preprobe)
	}
	if got := len(requireSlice(t, preprobe["queries"], "preprobe.queries")); got != 1 {
		t.Fatalf("preprobe queries = %d", got)
	}
	if got := len(requireSlice(t, preprobe["raw_titles"], "preprobe.raw_titles")); got != 0 {
		t.Fatalf("preprobe raw_titles = %d, want 0", got)
	}
	if questions := requireSlice(t, doc["questions"], "questions"); len(questions) != 1 {
		t.Fatalf("questions = %d, want 1", len(questions))
	}
	timing := requireMap(t, doc["timing"], "timing")
	if timing["elapsed_ms"] != float64(42) {
		t.Fatalf("timing = %v", timing)
	}
}

func TestSimulateTraceSchema(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSimulate, "dec-sim", true, dir)
	for _, section := range sectionOrder[EndpointSimulate] {
		if _, ok := rec.Get(section); !ok {
			t.Fatalf("simulate section %q missing after New", section)
		}
	}
	rec.Merge("request", map[string]any{"branch": "A卡", "round": 1, "user_message": "预算已经定了"})
	rec.Append("cards", map[string]any{"n": 1})
	rec.Append("history_rounds", map[string]any{"round": 1})
	rec.Set("raw_reply", "第一次模型输出")
	rec.Set("retry_triggered", true)
	rec.Set("retry_reason", "AI 味")
	rec.Set("final_reply", "改写后的回复")
	rec.Merge("timing", map[string]any{"elapsed_ms": 88})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	doc := readDoc(t, requireSingleTrace(t, dir))
	if len(doc) != len(sectionOrder[EndpointSimulate]) {
		t.Fatalf("simulate sections = %v, want %v", doc, sectionOrder[EndpointSimulate])
	}
	request := requireMap(t, doc["request"], "request")
	if request["decision_id"] != "dec-sim" || request["branch"] != "A卡" || request["round"] != float64(1) || request["user_message"] != "预算已经定了" {
		t.Fatalf("simulate request = %v", request)
	}
	if got := len(requireSlice(t, doc["cards"], "cards")); got != 1 {
		t.Fatalf("cards = %d, want 1", got)
	}
	if got := len(requireSlice(t, doc["history_rounds"], "history_rounds")); got != 1 {
		t.Fatalf("history_rounds = %d, want 1", got)
	}
	if doc["raw_reply"] != "第一次模型输出" || doc["final_reply"] != "改写后的回复" {
		t.Fatalf("simulate replies = %v / %v", doc["raw_reply"], doc["final_reply"])
	}
	if doc["retry_triggered"] != true || doc["retry_reason"] != "AI 味" {
		t.Fatalf("simulate retry = %v / %v", doc["retry_triggered"], doc["retry_reason"])
	}
	timing := requireMap(t, doc["timing"], "timing")
	if timing["elapsed_ms"] != float64(88) {
		t.Fatalf("timing = %v", timing)
	}
}

func TestMergeAndGet(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-merge", true, dir)
	patch := map[string]any{
		"cache_hits": 3,
		"nested":     map[string]any{"a": 1},
	}
	rec.Merge("request", patch)
	rec.Merge("request", map[string]any{
		"nested":   map[string]any{"b": 2},
		"degraded": true,
	})
	// Mutating the caller's patch after Merge must not change the recorder.
	patch["cache_hits"] = 99
	patch["nested"].(map[string]any)["a"] = 99

	value, ok := rec.Get("request")
	if !ok {
		t.Fatal("Get(request) missed")
	}
	request := requireMap(t, value, "request")
	if request["cache_hits"] != 3 {
		t.Fatalf("cache_hits = %v, want 3", request["cache_hits"])
	}
	nested := requireMap(t, request["nested"], "request.nested")
	if nested["a"] != 1 || nested["b"] != 2 {
		t.Fatalf("nested merge = %v", nested)
	}
	if request["degraded"] != true {
		t.Fatalf("degraded = %v", request["degraded"])
	}
	if id, _ := request["trace_id"].(string); id == "" {
		t.Fatal("Merge lost the request trace_id")
	}

	// Get returns a detached snapshot.
	request["cache_hits"] = 123
	again, _ := rec.Get("request")
	if requireMap(t, again, "request")["cache_hits"] != 3 {
		t.Fatal("Get returned a live reference")
	}
	if _, ok := rec.Get("missing"); ok {
		t.Fatal("Get(missing) must report a miss")
	}
	var nilRecorder *Recorder
	if _, ok := nilRecorder.Get("request"); ok {
		t.Fatal("nil recorder Get must report a miss")
	}
}

func TestAppendToTypedSlice(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-append", true, dir)
	rec.Set("atomic_pool", []string{"a", "b"})
	rec.Append("atomic_pool", "c")
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	doc := readDoc(t, requireSingleTrace(t, dir))
	pool := requireSlice(t, doc["atomic_pool"], "atomic_pool")
	if len(pool) != 3 || pool[2] != "c" {
		t.Fatalf("atomic_pool = %v, want [a b c]", pool)
	}
}

func TestUnserializableSectionDoesNotBreakFinalize(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-bad", true, dir)
	rec.Set("generator", func() {})
	rec.Set("verifier", map[string]any{"bad": make(chan int)})
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	doc := readDoc(t, requireSingleTrace(t, dir))
	if doc["generator"] != "[unserializable]" || doc["verifier"] != "[unserializable]" {
		t.Fatalf("unserializable sections = %v / %v", doc["generator"], doc["verifier"])
	}
}

func TestRecorderContext(t *testing.T) {
	if got := FromContext(nil); got != nil {
		t.Fatalf("FromContext(nil) = %v, want nil", got)
	}
	if got := FromContext(context.Background()); got != nil {
		t.Fatalf("FromContext(empty) = %v, want nil", got)
	}
	ctx := WithRecorder(context.Background(), nil)
	if got := FromContext(ctx); got != nil {
		t.Fatalf("FromContext(nil recorder) = %v, want nil", got)
	}
	rec := New(EndpointSearch, "dec-context", false, t.TempDir())
	ctx = WithRecorder(nil, rec)
	if got := FromContext(ctx); got != rec {
		t.Fatal("FromContext did not return the stored recorder")
	}
	ctx = WithRecorder(context.Background(), rec)
	if got := FromContext(ctx); got != rec {
		t.Fatal("FromContext did not return the stored recorder")
	}
}

func TestConcurrentSetAppendMerge(t *testing.T) {
	dir := t.TempDir()
	rec := New(EndpointSearch, "dec-concurrent", true, dir)
	var wg sync.WaitGroup
	for i := 0; i < 25; i++ {
		i := i
		wg.Add(3)
		go func() {
			defer wg.Done()
			rec.Append("raw_retrieval", i)
		}()
		go func() {
			defer wg.Done()
			rec.Merge("request", map[string]any{fmt.Sprintf("k_%d", i): i})
		}()
		go func() {
			defer wg.Done()
			rec.Set("generator", map[string]any{"last": i})
		}()
	}
	wg.Wait()
	if err := rec.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	doc := readDoc(t, requireSingleTrace(t, dir))
	if got := len(requireSlice(t, doc["raw_retrieval"], "raw_retrieval")); got != 25 {
		t.Fatalf("raw_retrieval = %d, want 25", got)
	}
	request := requireMap(t, doc["request"], "request")
	for i := 0; i < 25; i++ {
		if _, ok := request[fmt.Sprintf("k_%d", i)]; !ok {
			t.Fatalf("merged request key k_%d missing", i)
		}
	}
	if generator := requireMap(t, doc["generator"], "generator"); generator["last"] == nil {
		t.Fatal("concurrent Set lost generator")
	}
}
