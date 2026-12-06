package trace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// traceFilePattern matches the timestamped trace files this package owns. Retention
// only ever deletes files matching it; unrelated JSON in the same directory is kept.
var traceFilePattern = regexp.MustCompile(`^\d{8}_\d{6}_(?:search|clarify|simulate)_.+\.json$`)

// FallbackDir is used when the configured trace directory cannot be created (for
// example a file occupies the path, or the caller passed an unwritable location).
// Finalize falls back here instead of failing the decision that produced the trace.
func FallbackDir() string {
	return filepath.Join(os.TempDir(), "fanzhesou-traces")
}

// Finalize writes the accumulated trace as pretty-printed JSON and updates the
// endpoint's latest_<endpoint>.json mirror. It is a no-op returning nil for nil or
// disabled recorders.
//
// The primary file is <dir>/<YYYYMMDD_HHMMSS>_<endpoint>_<safe decision id>.json, where
// the timestamp is UTC at write time. After a successful write, at most MaxFiles
// timestamped trace files are kept in the directory (latest_*.json is excluded and
// never counted or deleted). Write, mirror and retention problems are returned as
// joined errors after the parts that can succeed have run; Finalize never panics and
// never blocks the caller beyond local file I/O.
func (r *Recorder) Finalize() error {
	if r == nil || !r.enabled {
		return nil
	}

	// Snapshot the sections and metadata under the lock, then do all encoding and I/O
	// outside it so concurrent Set/Append/Merge calls are not stuck behind the disk.
	r.mu.Lock()
	snapshot := make(map[string]any, len(r.sections))
	for section, value := range r.sections {
		snapshot[section] = value
	}
	endpoint, decisionID, dir := r.endpoint, r.decisionID, r.dir
	traceID, started := r.traceID, r.started
	r.mu.Unlock()

	doc := make(map[string]any, len(sectionOrder[endpoint]))
	for _, section := range sectionOrder[endpoint] {
		value, ok := snapshot[section]
		if !ok || value == nil {
			if section == "request" {
				value = newRequestSection(endpoint, decisionID, traceID, started)
			} else {
				value = zeroSection(endpoint, section)
			}
		}
		doc[section] = toJSONValue(value)
	}
	decorateRequest(doc, endpoint, traceID, decisionID, started)

	payload, err := json.MarshalIndent(sanitize(doc), "", "  ")
	if err != nil {
		return fmt.Errorf("trace: encode %s/%s: %w", endpoint, decisionID, err)
	}
	payload = append(payload, '\n')

	targetDir, err := ensureDir(dir)
	if err != nil {
		return err
	}

	stamp := time.Now().UTC().Format("20060102_150405")
	filename := fmt.Sprintf("%s_%s_%s.json", stamp, endpoint, SafeName(decisionID))
	tracePath := filepath.Join(targetDir, filename)
	if err := writeTraceFile(tracePath, payload); err != nil {
		return fmt.Errorf("trace: write %s: %w", tracePath, err)
	}

	latestPath := filepath.Join(targetDir, "latest_"+endpoint+".json")
	latestErr := writeTraceFile(latestPath, payload)
	if latestErr != nil {
		latestErr = fmt.Errorf("trace: update %s: %w", latestPath, latestErr)
	}

	retentionErr := pruneTraces(targetDir)
	return errors.Join(latestErr, retentionErr)
}

// toJSONValue normalizes an arbitrary Go value into the generic JSON shapes the
// sanitizer understands. Values that cannot be encoded become a fixed marker that
// exposes neither the value nor an error string that could embed it.
func toJSONValue(value any) any {
	if value == nil {
		return nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "[unserializable]"
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out any
	if err := decoder.Decode(&out); err != nil {
		return "[unserializable]"
	}
	return out
}

// decorateRequest makes sure the request section exists and still carries the trace
// metadata plus the endpoint's required input keys after a caller replaced it with Set
// or Merge. Caller-provided values win; only missing keys are filled from the defaults.
func decorateRequest(doc map[string]any, endpoint, traceID, decisionID string, started time.Time) {
	request, ok := doc["request"].(map[string]any)
	if !ok {
		request = make(map[string]any, 8)
		if value, exists := doc["request"]; exists && value != nil {
			request["value"] = value
		}
		doc["request"] = request
	}
	for key, value := range newRequestSection(endpoint, decisionID, traceID, started) {
		if _, exists := request[key]; !exists {
			request[key] = value
		}
	}
	if endpoint != EndpointSearch {
		return
	}
	if request["clarify_answers"] == nil {
		request["clarify_answers"] = []any{}
	}
	cacheHits, ok := request["cache_hits"].(map[string]any)
	if !ok {
		cacheHits = map[string]any{}
		request["cache_hits"] = cacheHits
	}
	for _, lane := range []string{"planner", "preprobe", "search"} {
		if _, exists := cacheHits[lane]; !exists {
			cacheHits[lane] = false
		}
	}
}

// ensureDir creates the configured directory, falling back to FallbackDir when the
// requested location is unusable. It returns an error only when both locations fail.
func ensureDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		dir = DefaultDir
	}
	if err := os.MkdirAll(dir, 0o755); err == nil {
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() && dirWritable(dir) {
			return dir, nil
		}
	}
	fallback := FallbackDir()
	if err := os.MkdirAll(fallback, 0o755); err != nil {
		return "", fmt.Errorf("trace: create log dir %q or fallback %q: %w", dir, fallback, err)
	}
	return fallback, nil
}

// dirWritable proves that a trace file can actually be created. An existing
// read-only directory passes MkdirAll, so probing avoids losing the trace after the
// main write has already failed.
func dirWritable(dir string) bool {
	probe, err := os.CreateTemp(dir, ".trace-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

// writeTraceFile writes through a temporary file in the same directory and renames it
// into place, so readers never observe a half-written trace. If rename cannot replace
// an existing file (some Windows security software), a direct write is attempted.
func writeTraceFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".trace-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// A direct write keeps tracing best-effort on platforms/filesystems where an
		// atomic replace of an existing name is refused.
		if writeErr := os.WriteFile(path, data, 0o600); writeErr != nil {
			return errors.Join(err, writeErr)
		}
	}
	return nil
}

// pruneTraces keeps the newest MaxFiles timestamped trace files in dir. latest_*.json
// and any JSON not produced by this package are ignored. Errors are accumulated so one
// undeletable file does not abort cleanup of the rest.
func pruneTraces(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("trace: retention list %s: %w", dir, err)
	}
	type traceFile struct {
		name    string
		modTime time.Time
	}
	files := make([]traceFile, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, "latest_") || !traceFilePattern.MatchString(name) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, traceFile{name: name, modTime: info.ModTime()})
	}
	if len(files) <= MaxFiles {
		return nil
	}
	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.After(files[j].modTime)
		}
		return files[i].name > files[j].name
	})

	var errs []error
	for _, file := range files[MaxFiles:] {
		if err := os.Remove(filepath.Join(dir, file.name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("trace: remove %s: %w", file.name, err))
		}
	}
	return errors.Join(errs...)
}
