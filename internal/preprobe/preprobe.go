// Package preprobe holds the shared cache contract between Clarify (which
// performs one lightweight zhihu_search to learn real regret signals) and Search
// (which must reuse that result instead of spending a second quota call).
package preprobe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"fanzhesou/internal/model"
)

const (
	KeyPrefix = "engine:preprobe:v1:"
	TTL       = 6 * time.Hour
)

// Key is stable for the normalized decision text.
func Key(decisionText string) string {
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(decisionText), " ")))
	return KeyPrefix + hex.EncodeToString(sum[:])
}

// Load returns the cached raw JSON payload (typically []zhihu.Item).
func Load(ctx context.Context, cache model.Cache, decisionText string) ([]byte, bool) {
	if cache == nil {
		return nil, false
	}
	data, ok, err := cache.Get(ctx, Key(decisionText))
	if err != nil || !ok || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// Save stores raw JSON for the following Search call.
func Save(ctx context.Context, cache model.Cache, decisionText string, data []byte) error {
	if cache == nil || len(data) == 0 {
		return nil
	}
	return cache.Set(ctx, Key(decisionText), data, TTL)
}
