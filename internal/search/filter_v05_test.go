package search

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// This file pins the v0.5 splitter contract:
//
//  1. One source sentence is at most 500 runes. Commas and semicolons are not
//     sentence boundaries; only 。！？!? (and paragraph breaks) are.
//  2. Text above 500 runes is cut by the >500 fallback alone, never into empty
//     fragments, and every fragment stays within 500 runes.
//  3. One original full sentence never becomes two different sentences or two
//     different cards, and every ID inside one array is unique.
//
// The v0.5 splitter landed in filter.go while these tests were being written,
// so they currently pass. They were designed to fail against the v0.4 splitter
// (68-rune windows, ；/; treated as sentence-final). Repairing the implementation
// is explicitly out of scope for this file.

// v05MaxRunes is the v0.5 contract bound. It is a literal on purpose: the test
// must not inherit the implementation's own window-size constant.
const v05MaxRunes = 500

// v05TerminalFreePattern is loss-bearing prose with commas and semicolons but
// no sentence-final punctuation (35 runes).
const v05TerminalFreePattern = "买回来三个月就闲置了，清洁一次要半小时；耗材一年花了六百多，售后也不管"

// v05ContinuousPattern is the same prose without any punctuation at all, so
// the >500 fallback cannot prefer an inner punctuation boundary (32 runes).
const v05ContinuousPattern = "买回来三个月就闲置了清洁一次要半小时耗材一年花了六百多售后也不管"

// v05WindowCase is one table row for the rune-boundary tests. runes is the
// exact fixture length the table insists on before the splitter is even called.
type v05WindowCase struct {
	name    string
	runes   int
	pattern string
	want    int
}

// v05FitRunes repeats pattern and truncates it to exactly n runes.
func v05FitRunes(t *testing.T, pattern string, n int) string {
	t.Helper()
	patternRunes := utf8.RuneCountInString(pattern)
	if patternRunes == 0 {
		t.Fatalf("v05FitRunes: empty pattern")
	}
	if n <= 0 {
		t.Fatalf("v05FitRunes: n = %d, want > 0", n)
	}
	runes := []rune(strings.Repeat(pattern, n/patternRunes+1))
	text := string(runes[:n])
	if got := utf8.RuneCountInString(text); got != n {
		t.Fatalf("v05FitRunes: fixture has %d runes, want exactly %d", got, n)
	}
	return text
}

func v05RuneCount(s string) int {
	return utf8.RuneCountInString(s)
}

func v05Texts(sentences []SplitSentence) []string {
	texts := make([]string, 0, len(sentences))
	for _, sentence := range sentences {
		texts = append(texts, sentence.Text)
	}
	return texts
}

func v05CountSentenceFinal(text string) int {
	count := 0
	for _, r := range text {
		switch r {
		case '。', '！', '？', '!', '?':
			count++
		}
	}
	return count
}

func v05EndsWithSentenceFinal(s string) bool {
	runes := []rune(s)
	if len(runes) == 0 {
		return false
	}
	switch runes[len(runes)-1] {
	case '。', '！', '？', '!', '?':
		return true
	}
	return false
}

func v05AssertUniqueSentences(t *testing.T, sentences []SplitSentence) {
	t.Helper()
	ids := make(map[string]bool, len(sentences))
	texts := make(map[string]bool, len(sentences))
	for index, sentence := range sentences {
		if strings.TrimSpace(sentence.Text) == "" {
			t.Errorf("sentence[%d] (ID %q) is empty", index, sentence.ID)
		}
		if ids[sentence.ID] {
			t.Errorf("duplicate sentence ID %q", sentence.ID)
		}
		ids[sentence.ID] = true
		if texts[sentence.Text] {
			t.Errorf("the same full sentence was emitted twice under different IDs: %q", sentence.Text)
		}
		texts[sentence.Text] = true
	}
}

func v05AssertSequentialIDs(t *testing.T, sentences []SplitSentence, prefix string) {
	t.Helper()
	for index, sentence := range sentences {
		if want := prefix + strconv.Itoa(index+1); sentence.ID != want {
			t.Errorf("sentence[%d].ID = %q, want %q", index, sentence.ID, want)
		}
	}
}

// TestV05UpTo500RunesStaysOneSentence covers the first contract rule: a
// sentence that is at most 500 runes must survive as exactly one SplitSentence
// even when it is full of commas and semicolons and has no final punctuation.
func TestV05UpTo500RunesStaysOneSentence(t *testing.T) {
	cases := []v05WindowCase{
		{name: "exactly 500 runes with commas and semicolons", runes: 500, pattern: v05TerminalFreePattern, want: 1},
		{name: "499 runes just under the bound", runes: 499, pattern: v05TerminalFreePattern, want: 1},
		{name: "120 comma-heavy runes beyond the old 68-rune window", runes: 120, pattern: v05TerminalFreePattern, want: 1},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			text := v05FitRunes(t, testCase.pattern, testCase.runes)
			if got := v05RuneCount(text); got != testCase.runes {
				t.Fatalf("fixture has %d runes, want exactly %d", got, testCase.runes)
			}
			if got := v05CountSentenceFinal(text); got != 0 {
				t.Fatalf("fixture has %d sentence-final marks, want 0", got)
			}

			sentences := SplitNumbered(text, "S")
			if len(sentences) != testCase.want {
				t.Fatalf("SplitNumbered(%d runes) = %d sentences, want %d (commas and semicolons must not split): %q",
					testCase.runes, len(sentences), testCase.want, v05Texts(sentences))
			}
			if sentences[0].ID != "S1" {
				t.Errorf("sentence[0].ID = %q, want S1", sentences[0].ID)
			}
			if sentences[0].Text != text {
				t.Errorf("sentence text was rewritten:\n got: %q\nwant: %q", sentences[0].Text, text)
			}
			v05AssertUniqueSentences(t, sentences)
			v05AssertSequentialIDs(t, sentences, "S")
		})
	}
}

// TestV05FiveHundredRuneSentenceIsOneCard checks the same 500-rune sentence
// through comment rescue and through BuildCandidates: it must produce exactly
// one SplitSentence (C1/S1) and exactly one card, never comma/semicolon shards.
func TestV05FiveHundredRuneSentenceIsOneCard(t *testing.T) {
	text := v05FitRunes(t, v05TerminalFreePattern, 500)
	if got := v05RuneCount(text); got != 500 {
		t.Fatalf("fixture has %d runes, want exactly 500", got)
	}
	if got := v05CountSentenceFinal(text); got != 0 {
		t.Fatalf("fixture has %d sentence-final marks, want 0", got)
	}

	t.Run("RescueComments keeps one C1", func(t *testing.T) {
		rescued := RescueComments([]string{text})
		if len(rescued) != 1 {
			t.Fatalf("RescueComments(500 runes) = %d sentences, want 1: %q", len(rescued), v05Texts(rescued))
		}
		if rescued[0].ID != "C1" {
			t.Errorf("rescued[0].ID = %q, want C1", rescued[0].ID)
		}
		if rescued[0].Text != text {
			t.Errorf("RescueComments rewrote the sentence:\n got: %q\nwant: %q", rescued[0].Text, text)
		}
	})

	t.Run("review comment becomes one card", func(t *testing.T) {
		cards := BuildCandidates([]SourceItem{{
			ContentID: "v05-review-comment-card",
			Title:     "扫地机器人横评：五款机型实测对比",
			URL:       "https://www.zhihu.com/question/900/answer/1",
			Body:      "五款机型参数对比，附选购指南，实测噪音和吸力。",
			Comments:  []string{text},
			Votes:     6000,
			Year:      2025,
		}})
		if len(cards) != 1 {
			t.Fatalf("BuildCandidates = %d cards, want exactly 1: %+v", len(cards), cards)
		}
		card := cards[0]
		if card.SourceKind != "zhihu_comment" || card.Body != "" {
			t.Errorf("review card kind/body = %q/%q, want zhihu_comment and an empty body", card.SourceKind, card.Body)
		}
		if len(card.Sentences) != 1 {
			t.Fatalf("review card has %d sentences, want 1: %q", len(card.Sentences), v05Texts(card.Sentences))
		}
		if card.Sentences[0].ID != "C1" || card.Sentences[0].Text != text {
			t.Errorf("review card sentence = %+v, want C1 with the original 500-rune text", card.Sentences[0])
		}
	})

	t.Run("answer body becomes one card sentence", func(t *testing.T) {
		cards := BuildCandidates([]SourceItem{{
			ContentID: "v05-answer-card",
			Title:     "扫地机器人买后一年，我后悔了",
			URL:       "https://www.zhihu.com/question/901/answer/1",
			Body:      text,
			Votes:     100,
			Year:      2025,
		}})
		if len(cards) != 1 {
			t.Fatalf("BuildCandidates = %d cards, want exactly 1: %+v", len(cards), cards)
		}
		if len(cards[0].Sentences) != 1 {
			t.Fatalf("answer card has %d sentences, want 1: %q", len(cards[0].Sentences), v05Texts(cards[0].Sentences))
		}
		if cards[0].Sentences[0].Text != text {
			t.Errorf("answer card sentence was rewritten:\n got: %q\nwant: %q", cards[0].Sentences[0].Text, text)
		}
		if cards[0].Body != text {
			t.Errorf("answer card body = %q, want the original text", cards[0].Body)
		}
	})
}

// TestV05Over500RunesUsesOnlyTheFallback covers the second contract rule. The
// fixtures contain no punctuation at all, so the only possible cut point is the
// >500 fallback and the fragment count must be ceil(runes/500). Every fragment
// must be non-empty, at most 500 runes, and the fragments must reconstruct the
// original text exactly (no dropped or duplicated runes).
func TestV05Over500RunesUsesOnlyTheFallback(t *testing.T) {
	cases := []v05WindowCase{
		{name: "500 runes stays whole", runes: 500, pattern: v05ContinuousPattern, want: 1},
		{name: "501 runes needs one fallback cut", runes: 501, pattern: v05ContinuousPattern, want: 2},
		{name: "502 runes", runes: 502, pattern: v05ContinuousPattern, want: 2},
		{name: "999 runes", runes: 999, pattern: v05ContinuousPattern, want: 2},
		{name: "1000 runes", runes: 1000, pattern: v05ContinuousPattern, want: 2},
		{name: "1001 runes", runes: 1001, pattern: v05ContinuousPattern, want: 3},
		{name: "1100 runes", runes: 1100, pattern: v05ContinuousPattern, want: 3},
		{name: "1501 runes", runes: 1501, pattern: v05ContinuousPattern, want: 4},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			text := v05FitRunes(t, testCase.pattern, testCase.runes)
			if got := v05RuneCount(text); got != testCase.runes {
				t.Fatalf("fixture has %d runes, want exactly %d", got, testCase.runes)
			}
			if got := v05CountSentenceFinal(text); got != 0 {
				t.Fatalf("fixture has %d sentence-final marks, want 0", got)
			}

			sentences := SplitNumbered(text, "S")
			if len(sentences) != testCase.want {
				t.Fatalf("SplitNumbered(%d continuous runes) = %d fragments, want %d (only the >500 fallback may cut): %q",
					testCase.runes, len(sentences), testCase.want, v05Texts(sentences))
			}

			var joined strings.Builder
			for index, sentence := range sentences {
				length := v05RuneCount(sentence.Text)
				if length == 0 {
					t.Errorf("fragment[%d] is empty", index)
				}
				if length > v05MaxRunes {
					t.Errorf("fragment[%d] has %d runes, want <= %d: %q", index, length, v05MaxRunes, sentence.Text)
				}
				joined.WriteString(sentence.Text)
			}
			if got := joined.String(); got != text {
				t.Errorf("fallback dropped or duplicated runes: joined has %d runes, original has %d",
					v05RuneCount(got), v05RuneCount(text))
			}
			v05AssertUniqueSentences(t, sentences)
			v05AssertSequentialIDs(t, sentences, "S")
		})
	}

	t.Run("501 runes with commas and semicolons still cuts once", func(t *testing.T) {
		text := v05FitRunes(t, v05TerminalFreePattern, 501)
		if got := v05RuneCount(text); got != 501 {
			t.Fatalf("fixture has %d runes, want exactly 501", got)
		}
		if got := v05CountSentenceFinal(text); got != 0 {
			t.Fatalf("fixture has %d sentence-final marks, want 0", got)
		}
		sentences := SplitNumbered(text, "S")
		if len(sentences) != 2 {
			t.Fatalf("SplitNumbered(501 runes) = %d fragments, want 2: %q", len(sentences), v05Texts(sentences))
		}
		for index, sentence := range sentences {
			length := v05RuneCount(sentence.Text)
			if length == 0 {
				t.Errorf("fragment[%d] is empty", index)
			}
			if length > v05MaxRunes {
				t.Errorf("fragment[%d] has %d runes, want <= %d", index, length, v05MaxRunes)
			}
		}
		v05AssertUniqueSentences(t, sentences)
		v05AssertSequentialIDs(t, sentences, "S")
	})
}

// TestV05SentenceFinalPunctuationDrivesSplit covers the third contract rule:
// one split per 。！？!? (newlines may separate lines, not commas), and each
// sentence keeps its terminal mark. The exact expected strings also prove the
// splitter never introduces comma-level shards.
func TestV05SentenceFinalPunctuationDrivesSplit(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "chinese period, exclamation and question with commas",
			text: "买回来三个月就闲置了，清洁一次要半小时。耗材一年花了六百多，售后也不管！后来只能吃灰，搬家时又占地方。现在挂在二手平台，折价一半还没人问？想想就后悔，维修花了八百多元。",
			want: []string{
				"买回来三个月就闲置了，清洁一次要半小时。",
				"耗材一年花了六百多，售后也不管！",
				"后来只能吃灰，搬家时又占地方。",
				"现在挂在二手平台，折价一半还没人问？",
				"想想就后悔，维修花了八百多元。",
			},
		},
		{
			name: "newlines separate lines after sentence-final punctuation",
			text: "买回来三个月就闲置了，清洁一次要半小时。\n耗材一年花了六百多，售后也不管！\n后来只能吃灰，搬家时又占地方。",
			want: []string{
				"买回来三个月就闲置了，清洁一次要半小时。",
				"耗材一年花了六百多，售后也不管！",
				"后来只能吃灰，搬家时又占地方。",
			},
		},
		{
			name: "ascii bang and question",
			text: "耗材一年花了六百多，售后也不管!后来只能吃灰，搬家时又占地方?现在挂在二手平台，折价一半还没人问。",
			want: []string{
				"耗材一年花了六百多，售后也不管!",
				"后来只能吃灰，搬家时又占地方?",
				"现在挂在二手平台，折价一半还没人问。",
			},
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			if got := v05CountSentenceFinal(testCase.text); got != len(testCase.want) {
				t.Fatalf("fixture has %d sentence-final marks and %d want sentences", got, len(testCase.want))
			}

			sentences := SplitNumbered(testCase.text, "S")
			if len(sentences) != len(testCase.want) {
				t.Fatalf("SplitNumbered = %d sentences, want %d (commas are not boundaries): %q",
					len(sentences), len(testCase.want), v05Texts(sentences))
			}
			for index, want := range testCase.want {
				got := sentences[index].Text
				if got != want {
					t.Errorf("sentence[%d] = %q, want %q", index, got, want)
				}
				if !v05EndsWithSentenceFinal(got) {
					t.Errorf("sentence[%d] does not end with a sentence-final mark: %q", index, got)
				}
				if strings.HasSuffix(got, "，") || strings.HasSuffix(got, ",") ||
					strings.HasSuffix(got, "；") || strings.HasSuffix(got, ";") {
					t.Errorf("sentence[%d] was split at a comma/semicolon: %q", index, got)
				}
			}
			v05AssertUniqueSentences(t, sentences)
			v05AssertSequentialIDs(t, sentences, "S")
		})
	}
}

// TestV05SameFullSentenceNeverBecomesTwo covers the fourth contract rule: the
// same original full sentence must not be emitted twice under different IDs, and
// one source item must not yield two cards for it.
func TestV05SameFullSentenceNeverBecomesTwo(t *testing.T) {
	first := "买回来三个月就闲置了，清洁一次要半小时。"
	second := "耗材一年花了六百多，售后也不管。"

	t.Run("repeated short sentences collapse to unique IDs", func(t *testing.T) {
		repeated := first + second + first + second
		sentences := SplitNumbered(repeated, "S")
		if len(sentences) != 2 {
			t.Fatalf("SplitNumbered(duplicated pair) = %d sentences, want 2: %q", len(sentences), v05Texts(sentences))
		}
		if sentences[0].Text != first || sentences[1].Text != second {
			t.Fatalf("sentences = %q, want [%q %q]", v05Texts(sentences), first, second)
		}
		v05AssertUniqueSentences(t, sentences)
		v05AssertSequentialIDs(t, sentences, "S")
	})

	// 480 runes + 。 is one 481-rune sentence, i.e. still inside the v0.5 bound.
	long := v05FitRunes(t, v05TerminalFreePattern, 480) + "。"
	if got := v05RuneCount(long); got != 481 {
		t.Fatalf("long fixture has %d runes, want exactly 481", got)
	}

	t.Run("duplicate long sentence yields one sentence and one card", func(t *testing.T) {
		body := long + "\n" + long
		cards := BuildCandidates([]SourceItem{{
			ContentID: "v05-duplicate-long",
			Title:     "扫地机器人买后一年，我后悔了",
			URL:       "https://www.zhihu.com/question/902/answer/1",
			Body:      body,
			Votes:     10,
			Year:      2025,
		}})
		if len(cards) != 1 {
			t.Fatalf("BuildCandidates = %d cards, want exactly 1: %+v", len(cards), cards)
		}
		if len(cards[0].Sentences) != 1 {
			t.Fatalf("duplicated full sentence produced %d sentences, want 1: %q",
				len(cards[0].Sentences), v05Texts(cards[0].Sentences))
		}
		if cards[0].Sentences[0].Text != long {
			t.Errorf("sentence text:\n got: %q\nwant: %q", cards[0].Sentences[0].Text, long)
		}
		v05AssertUniqueSentences(t, cards[0].Sentences)

		pool := BuildAtomicPool(cards)
		if len(pool) != 1 {
			t.Fatalf("BuildAtomicPool = %d atomic sentences, want 1", len(pool))
		}
		if pool[0].ID != "P1_S1" {
			t.Errorf("atomic ID = %q, want P1_S1", pool[0].ID)
		}
	})

	t.Run("duplicate source item produces one card", func(t *testing.T) {
		item := SourceItem{
			ContentID: "v05-duplicate-source",
			Title:     "扫地机器人买后一年，我后悔了",
			URL:       "https://www.zhihu.com/question/903/answer/1",
			Body:      first,
			Votes:     10,
			Year:      2025,
		}
		cards := BuildCandidates([]SourceItem{item, item})
		if len(cards) != 1 {
			t.Fatalf("BuildCandidates(duplicate item) = %d cards, want exactly 1", len(cards))
		}
	})
}

// TestV05NewlineBoundariesAndStackedPunctuation pins two splitter details the
// v0.5 contract calls out explicitly:
//
//  1. cleanSourceText keeps "\n" (paragraph breaks are not collapsed into a
//     space), so a bare newline is a sentence boundary even without punctuation;
//  2. stacked terminal marks ("！！", "？！") stay attached to their sentence and
//     are never trimmed away or split into empty fragments.
func TestV05NewlineBoundariesAndStackedPunctuation(t *testing.T) {
	t.Run("cleanSourceText keeps newline boundaries", func(t *testing.T) {
		got := cleanSourceText("第一行有具体损失。\r\n\r\n  第二行 也有具体损失。  ")
		want := "第一行有具体损失。\n第二行 也有具体损失。"
		if got != want {
			t.Fatalf("cleanSourceText = %q, want %q", got, want)
		}
		if !strings.Contains(got, "\n") {
			t.Fatalf("cleanSourceText collapsed the paragraph break: %q", got)
		}
	})

	t.Run("bare newline splits two lines without punctuation", func(t *testing.T) {
		text := "买回来三个月就闲置了，清洁一次要半小时\n耗材一年花了六百多，售后也不管"
		want := []string{
			"买回来三个月就闲置了，清洁一次要半小时",
			"耗材一年花了六百多，售后也不管",
		}
		sentences := SplitNumbered(text, "S")
		if len(sentences) != len(want) {
			t.Fatalf("SplitNumbered = %d sentences, want %d: %q", len(sentences), len(want), v05Texts(sentences))
		}
		for index := range want {
			if sentences[index].Text != want[index] {
				t.Errorf("sentence[%d] = %q, want %q", index, sentences[index].Text, want[index])
			}
		}
		v05AssertUniqueSentences(t, sentences)
		v05AssertSequentialIDs(t, sentences, "S")
	})

	t.Run("CRLF and blank lines never merge or emit empty cards", func(t *testing.T) {
		text := "买回来三个月就闲置了\r\n\r\n耗材一年花了六百多\r\n"
		sentences := SplitNumbered(text, "S")
		want := []string{"买回来三个月就闲置了", "耗材一年花了六百多"}
		if len(sentences) != len(want) {
			t.Fatalf("SplitNumbered = %d sentences, want %d: %q", len(sentences), len(want), v05Texts(sentences))
		}
		for index := range want {
			if sentences[index].Text != want[index] {
				t.Errorf("sentence[%d] = %q, want %q", index, sentences[index].Text, want[index])
			}
		}
		v05AssertUniqueSentences(t, sentences)
	})

	t.Run("stacked punctuation stays attached", func(t *testing.T) {
		text := "买回来三个月就闲置了，肠子都悔青了！！耗材一年花了六百多，售后也不管？！"
		want := []string{
			"买回来三个月就闲置了，肠子都悔青了！！",
			"耗材一年花了六百多，售后也不管？！",
		}
		sentences := SplitNumbered(text, "S")
		if len(sentences) != len(want) {
			t.Fatalf("SplitNumbered = %d sentences, want %d: %q", len(sentences), len(want), v05Texts(sentences))
		}
		for index := range want {
			if sentences[index].Text != want[index] {
				t.Errorf("sentence[%d] = %q, want %q", index, sentences[index].Text, want[index])
			}
		}
		v05AssertUniqueSentences(t, sentences)
		v05AssertSequentialIDs(t, sentences, "S")
	})

	t.Run("stacked punctuation survives comment rescue", func(t *testing.T) {
		text := "买回来三个月就闲置了，肠子都悔青了！！耗材一年花了六百多，售后也不管？！"
		rescued := RescueComments([]string{text})
		if len(rescued) != 2 {
			t.Fatalf("RescueComments = %d sentences, want 2: %q", len(rescued), v05Texts(rescued))
		}
		if !strings.HasSuffix(rescued[0].Text, "！！") || !strings.HasSuffix(rescued[1].Text, "？！") {
			t.Errorf("stacked punctuation was not preserved: %q", v05Texts(rescued))
		}
	})

	t.Run("stacked punctuation inside a 500-rune line stays whole", func(t *testing.T) {
		line := v05FitRunes(t, v05TerminalFreePattern, 497) + "！！"
		if got := v05RuneCount(line); got != 499 {
			t.Fatalf("fixture has %d runes, want 499", got)
		}
		sentences := SplitNumbered(line, "S")
		if len(sentences) != 1 || sentences[0].Text != line {
			t.Fatalf("SplitNumbered(499 runes with stacked marks) = %q, want the whole line", v05Texts(sentences))
		}
	})
}

// TestV05SemicolonsAloneDoNotSplitShortSentence covers the fifth contract rule:
// a normal short sentence keeps its semicolons and stays a single SplitSentence
// and a single rescued comment sentence.
func TestV05SemicolonsAloneDoNotSplitShortSentence(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "full-width semicolons",
			text: "买回来三个月就闲置了；清理一次要半小时；耗材一年花了六百多。",
		},
		{
			name: "ascii semicolons",
			text: "买回来三个月就闲置了;清理一次要半小时;耗材一年花了六百多。",
		},
		{
			name: "semicolons without any final mark",
			text: "买回来三个月就闲置了；清理一次要半小时；耗材一年花了六百多",
		},
		{
			name: "mixed semicolons and commas",
			text: "买回来三个月就闲置了，清洁一次要半小时；耗材一年花了六百多，售后也不管；最后只能吃灰，搬家时又占地方。",
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			if got := v05RuneCount(testCase.text); got >= v05MaxRunes {
				t.Fatalf("fixture has %d runes, want < %d so the >500 fallback cannot split it", got, v05MaxRunes)
			}

			sentences := SplitNumbered(testCase.text, "S")
			if len(sentences) != 1 {
				t.Fatalf("SplitNumbered = %d sentences, want 1 (semicolons are not boundaries): %q",
					len(sentences), v05Texts(sentences))
			}
			if sentences[0].ID != "S1" || sentences[0].Text != testCase.text {
				t.Errorf("sentence = %q (ID %q), want S1 with the original text %q",
					sentences[0].Text, sentences[0].ID, testCase.text)
			}

			rescued := RescueComments([]string{testCase.text})
			if len(rescued) != 1 {
				t.Fatalf("RescueComments = %d sentences, want 1 (semicolons are not boundaries): %q",
					len(rescued), v05Texts(rescued))
			}
			if rescued[0].ID != "C1" || rescued[0].Text != testCase.text {
				t.Errorf("rescued sentence = %q (ID %q), want C1 with the original text %q",
					rescued[0].Text, rescued[0].ID, testCase.text)
			}
		})
	}
}
