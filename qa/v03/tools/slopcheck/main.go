// Zero-billable AI-slop probe for the H4 metrics harness.
// Reads a JSON array [{id,text}] and writes [{id,blocked,sanitized}] using the
// application's authoritative verifier (internal/verify). It performs no I/O
// other than the two local files named on the command line.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"fanzhesou/internal/verify"
)

type item struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type result struct {
	ID        string `json:"id"`
	Blocked   bool   `json:"blocked"`
	Sanitized string `json:"sanitized"`
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: slopcheck <input.json> <output.json>")
		os.Exit(2)
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "read input:", err)
		os.Exit(2)
	}
	var items []item
	if err := json.Unmarshal(raw, &items); err != nil {
		fmt.Fprintln(os.Stderr, "parse input:", err)
		os.Exit(2)
	}
	out := make([]result, 0, len(items))
	for _, entry := range items {
		blocked := verify.ContainsAISlop(entry.Text)
		out = append(out, result{ID: entry.ID, Blocked: blocked, Sanitized: verify.SanitizeText(entry.Text)})
	}
	data, err := json.MarshalIndent(map[string]any{"results": out}, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "marshal output:", err)
		os.Exit(2)
	}
	if err := os.WriteFile(os.Args[2], append(data, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "write output:", err)
		os.Exit(2)
	}
}
