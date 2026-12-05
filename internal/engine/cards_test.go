package engine

import (
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/search"
)

func TestCardContentWindowKeepsLateQuote(t *testing.T) {
	quote := "但我也很清楚，这笔交易里承担了风险：没有官方质保，卡是五年旧硬件，维修要自己掏钱。"
	body := strings.Repeat("这是一段与后悔无关的长前文。", 180) + quote + "后文继续。"
	if len([]rune(body)) <= cardContentRunes {
		t.Fatal("test body must exceed the display cap")
	}
	card := cardFromCandidate(search.Candidate{
		ContentID:  "global-late-quote",
		Title:      "闲鱼 900 元 RTX 3060 实测",
		URL:        "https://post.example.test/card",
		SourceKind: "global",
		Body:       body,
		Quote:      quote,
		Author:     "真实用户",
		Votes:      278,
		Year:       2026,
	}, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	if !strings.Contains(card.ContentText, quote) {
		t.Fatalf("content_text must contain the selected quote, got %q", card.ContentText)
	}
	if got := len([]rune(card.ContentText)); got > cardContentRunes {
		t.Fatalf("content_text runes = %d, want <= %d", got, cardContentRunes)
	}
	if !strings.HasPrefix(card.ContentText, "…") {
		t.Error("late-quote window should mark the omitted prefix")
	}
}

func TestCardContentWindowShortBodyUnchanged(t *testing.T) {
	body := "买回来用了几次就闲置，清理还麻烦。"
	card := cardFromCandidate(search.Candidate{
		ContentID:  "short",
		Title:      "短来源",
		URL:        "https://example.test/short",
		SourceKind: "global",
		Body:       body,
		Quote:      body,
	}, time.Now())
	if card.ContentText != body {
		t.Fatalf("content_text = %q, want %q", card.ContentText, body)
	}
}
