// Package gotest is Agent H4's independent v0.3 unit contract suite.
//
// It lives under qa/v03 (QA-owned) and imports only exported application APIs,
// so `go test ./qa/v03/gotest` never writes to or depends on private app code.
// Tests whose names contain "Pending" cover v0.3 requirements owned by H1/H2
// that may not be implemented yet; qa/v03/tests/static-unit.mjs classifies those
// as PENDING rather than product FAIL until FREEZE.
package gotest

import (
	"context"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/preprobe"
	"fanzhesou/internal/search"
	"fanzhesou/internal/store"
	"fanzhesou/internal/verify"
)

func runes(s string) int { return len([]rune(s)) }

// ---------------------------------------------------------------------------
// H1 — review/ad classifier + comment rescue contract
// ---------------------------------------------------------------------------

func TestReviewAdClassifierHardCases(t *testing.T) {
	cases := []struct {
		name  string
		title string
		body  string
		want  bool
	}{
		{"review-horizontal", "2026扫地机器人横评：五款旗舰谁更强", "参数对比和实测数据整理。", true},
		{"review-guide", "双十一扫地机器人选购指南", "从预算到户型一次讲清。", true},
		{"review-rank", "值得买榜单：扫地机器人推荐", "多型号参数对比表在文末。", true},
		{"ad-body", "用了三个月的真实感受", "本文为品牌合作，含优惠券；闭眼入不踩坑。", true},
		{"real-regret", "扫地机器人用了八个月，我为什么后悔", "每天缠毛，清理要十五分钟，后来直接闲置。", false},
	}
	for _, tc := range cases {
		got := search.IsReviewOrAd(tc.title, tc.body)
		if got != tc.want {
			t.Errorf("%s: IsReviewOrAd(%q,%q)=%v want %v", tc.name, tc.title, tc.body, got, tc.want)
		}
	}
}

// TestReviewAdNeutralQuestionFalsePositive is a real H1 finding: a genuine
// decision/answer thread whose title ends in "值得买吗" is classified as a
// review/ad because the word "值得买" is a title marker on its own. Excluding
// the whole answer body for every answer under that question is too broad;
// the marker should require a review/ranking context (值得买榜单/推荐), not the
// question form (值得买吗).
func TestReviewAdNeutralQuestionFalsePositive(t *testing.T) {
	title := "预算4000，租房养猫，扫地机器人值得买吗？"
	body := "买回来八个月，拖布发臭，边角还是要自己补，后来直接闲置了。"
	if search.IsReviewOrAd(title, body) {
		t.Fatalf("neutral decision question classified as review/ad: %q", title)
	}
}

// TestV03PendingCommentRescue checks the comment-rescue contract: a review/ad
// answer must not contribute its body, but its comments may still be rescued as
// zhihu_comment candidates capped at 3, retaining Url/Title/VoteUpCount/date.
func TestV03PendingCommentRescue(t *testing.T) {
	comments := []string{
		"谢邀",
		"同款，养猫家庭拖布发臭是真的，每周都要拆下来洗。",
		"后悔死了",
		"耗材一年花了六百多，比想象中贵。",
		"吸力8000Pa，续航180分钟",
	}
	sentences := search.RescueComments(comments)
	if len(sentences) == 0 || len(sentences) > 6 {
		t.Fatalf("rescued sentences=%d want 1..6: %#v", len(sentences), sentences)
	}
	for index, sentence := range sentences {
		if sentence.ID != "C"+itoa(index+1) {
			t.Errorf("comment sentence[%d].ID=%q want C%d", index, sentence.ID, index+1)
		}
		if strings.Contains(sentence.Text, "谢邀") || strings.Contains(sentence.Text, "后悔死了") || strings.Contains(sentence.Text, "吸力8000Pa") {
			t.Errorf("low-value comment sentence rescued: %q", sentence.Text)
		}
	}
	if got := search.RescueComments([]string{"吸力8000Pa，续航180分钟，尺寸350mm"}); len(got) != 0 {
		t.Errorf("parameter-only comment was rescued: %#v", got)
	}
	// The 3-sample cap is applied by BuildCandidates at the input boundary.
	items := []search.SourceItem{{
		ContentID: "cap-1",
		Title:     "扫地机器人横评：五款旗舰实测",
		URL:       "https://www.zhihu.com/question/5/answer/9",
		Body:      "参数对比和价格表。",
		Comments: []string{
			"养猫家庭拖布发臭是真的，每周都要拆下来洗。",
			"基站边角还是得自己补，噪音也不小。",
			"耗材一年花了六百多，比想象中贵。",
			"第四条评论不该被采样，因为最多只取三条评论。",
		},
		Votes: 10,
		Year:  2025,
	}}
	built := search.BuildCandidates(items)
	if len(built) != 1 {
		t.Fatalf("comment candidate count=%d want 1", len(built))
	}
	for _, sentence := range built[0].Sentences {
		if strings.Contains(sentence.Text, "第四条") {
			t.Errorf("4th comment was sampled beyond the 3-sample cap: %q", sentence.Text)
		}
	}
	if len(built[0].Comments) != 3 {
		t.Errorf("candidate comments=%d want 3", len(built[0].Comments))
	}
}

// TestCommentRescueCandidates covers BuildCandidates: a review/ad item keeps
// only rescued comments (source_kind=zhihu_comment, body empty).
func TestCommentRescueCandidates(t *testing.T) {
	items := []search.SourceItem{
		{
			ContentID: "review-1",
			Title:     "扫地机器人横评：五款旗舰实测",
			URL:       "https://www.zhihu.com/question/5/answer/6",
			Body:      "参数对比和价格表，闭眼入。",
			Comments: []string{
				"同款，养猫家庭拖布发臭是真的，每周都要拆下来洗。",
				"基站边角还是得自己补，噪音也不小。",
				"后悔死了",
			},
			Votes:     10,
			Year:      2025,
		},
		{
			ContentID: "real-1",
			Title:     "扫地机器人用了八个月，我为什么后悔",
			URL:       "https://www.zhihu.com/question/7/answer/8",
			Body:      "每天缠毛，清理要十五分钟。后来干脆闲置了，因为维护太麻烦。",
			Votes:     99,
			Year:      2025,
		},
	}
	got := search.BuildCandidates(items)
	if len(got) != 2 {
		t.Fatalf("candidates=%d want 2: %#v", len(got), got)
	}
	var reviewCand, realCand *search.Candidate
	for index := range got {
		switch got[index].ContentID {
		case "review-1":
			reviewCand = &got[index]
		case "real-1":
			realCand = &got[index]
		}
	}
	if reviewCand == nil || realCand == nil {
		t.Fatalf("candidates missing after BuildCandidates: %#v", got)
	}
	if reviewCand.SourceKind != "zhihu_comment" || reviewCand.Body != "" {
		t.Errorf("review candidate source_kind=%q body=%q want zhihu_comment/empty", reviewCand.SourceKind, reviewCand.Body)
	}
	if len(reviewCand.Sentences) == 0 || reviewCand.Sentences[0].ID != "C1" {
		t.Errorf("review candidate sentences=%#v want C1...", reviewCand.Sentences)
	}
	if realCand.SourceKind != "zhihu_argument" || len(realCand.Sentences) == 0 {
		t.Errorf("real candidate source_kind=%q sentences=%#v", realCand.SourceKind, realCand.Sentences)
	}
	if reviewCand.IsReviewOrAd != true || realCand.IsReviewOrAd != false {
		t.Errorf("review flags wrong: %v / %v", reviewCand.IsReviewOrAd, realCand.IsReviewOrAd)
	}
}

// ---------------------------------------------------------------------------
// H1 — numbered sentences, exact selection, slogan rejection
// ---------------------------------------------------------------------------

func TestSplitNumberedExactIDs(t *testing.T) {
	text := "第一次买扫地机器人的时候，我完全没想到后面这么麻烦。每天缠毛，清理要十五分钟！后来干脆闲置了？"
	got := search.SplitNumbered(text, "S")
	if len(got) != 3 {
		t.Fatalf("sentences=%d want 3: %#v", len(got), got)
	}
	want := []struct{ id, text string }{
		{"S1", "第一次买扫地机器人的时候，我完全没想到后面这么麻烦。"},
		{"S2", "每天缠毛，清理要十五分钟！"},
		{"S3", "后来干脆闲置了？"},
	}
	for i, w := range want {
		if got[i].ID != w.id || got[i].Text != w.text {
			t.Errorf("sentence[%d]=%q/%q want %q/%q", i, got[i].ID, got[i].Text, w.id, w.text)
		}
	}
	comments := search.SplitNumbered("客服说这是正常损耗，让我自己出钱换。三个月换了两次拖布，耗材还要另外买。", "C")
	if len(comments) != 2 || comments[0].ID != "C1" || comments[1].ID != "C2" {
		t.Errorf("comment IDs wrong: %#v", comments)
	}
}

func TestSplitNumberedLongWindow(t *testing.T) {
	// 300 runes without terminal punctuation must be split into 20-68 rune
	// natural windows, with every rune preserved (no silent truncation).
	raw := strings.Repeat("拖布发臭以后我才知道基站自清洁不等于不用管", 12)
	got := search.SplitNumbered(raw, "S")
	if len(got) < 2 {
		t.Fatalf("long paragraph was not windowed: %d sentences", len(got))
	}
	var joined strings.Builder
	for i, s := range got {
		if n := runes(s.Text); n < 20 || n > 68 {
			t.Errorf("window %d has %d runes (want 20-68): %q", i, n, s.Text)
		}
		if s.ID != "S"+itoa(i+1) {
			t.Errorf("window %d id=%q want S%d", i, s.ID, i+1)
		}
		joined.WriteString(s.Text)
	}
	if joined.String() != raw {
		t.Errorf("windowed text lost content: got %d runes want %d", runes(joined.String()), runes(raw))
	}
}

func TestPickByIDExactAndFallback(t *testing.T) {
	sentences := []search.SplitSentence{
		{ID: "S1", Text: "后悔死了。"},
		{ID: "S2", Text: "因为拖布发臭，我每周要洗两次，后来干脆不用了。"},
		{ID: "S3", Text: "买之前觉得基站能自动清洁，实际还是要手洗。"},
	}
	got, ok := search.PickByID(sentences, "S2")
	if !ok || got.ID != "S2" || got.Text != sentences[1].Text {
		t.Fatalf("exact pick failed: ok=%v got=%#v", ok, got)
	}
	// Out-of-range must fall back to a concrete sentence, never a slogan.
	got, ok = search.PickByID(sentences, "S99")
	if !ok || got.Text == "后悔死了。" || strings.TrimSpace(got.Text) == "" {
		t.Fatalf("fallback picked low-value sentence: ok=%v got=%#v", ok, got)
	}
	onlySlogans := []search.SplitSentence{{ID: "S1", Text: "后悔死了。"}, {ID: "S2", Text: "千万别买！"}}
	if _, ok := search.PickByID(onlySlogans, "S99"); ok {
		t.Fatalf("fallback returned a pure slogan")
	}
}

func TestSloganGreetingRejection(t *testing.T) {
	low := []string{"后悔死了", "千万别买", "谢邀", "先说结论，这台不错", "谁买谁后悔"}
	for _, s := range low {
		if !search.IsLowValueSentence(s) {
			t.Errorf("low-value sentence not rejected: %q", s)
		}
	}
	good := []string{
		"因为拖布发臭，我每周要洗两次，后来干脆不用了。",
		"基站自清洁还是要手洗，三个月换了两块拖布。",
	}
	for _, s := range good {
		if search.IsLowValueSentence(s) {
			t.Errorf("concrete regret sentence wrongly rejected: %q", s)
		}
	}
}

// TestV03PendingParameterOnlyRejection covers the v0.3 rule to drop
// parameter-only lines (<12 runes or pure spec lists without a why-regret).
func TestV03PendingParameterOnlyRejection(t *testing.T) {
	parameterOnly := "吸力8000Pa，续航180分钟，噪音65分贝，价格3999元。"
	if !search.IsLowValueSentence(parameterOnly) {
		t.Fatalf("pending H1: parameter-only line was accepted as a quote: %q", parameterOnly)
	}
}

// ---------------------------------------------------------------------------
// H1 — exactly 3 quote cards, zhihu first, global fill
// ---------------------------------------------------------------------------

func cand(title string, votes int, url string, zhihu bool, quote string) search.Candidate {
	return search.Candidate{
		Title:      title,
		URL:        url,
		Votes:      votes,
		FromZhihu:  zhihu,
		Quote:      quote,
		SourceKind: map[bool]string{true: "zhihu_argument", false: "global"}[zhihu],
	}
}

func TestTopThreeZhihuVotes(t *testing.T) {
	quote := "买回来才发现噪音太大，清理也麻烦"
	cands := []search.Candidate{
		cand("a", 10, "https://www.zhihu.com/question/1/answer/1", true, quote),
		cand("b", 30, "https://www.zhihu.com/question/1/answer/2", true, quote),
		cand("c", 20, "https://www.zhihu.com/question/1/answer/3", true, quote),
		cand("d", 40, "https://www.zhihu.com/question/1/answer/4", true, quote),
		cand("global", 999, "https://example.com/post", false, quote),
	}
	got := search.TopThree(cands)
	if len(got) != 3 {
		t.Fatalf("cards=%d want 3", len(got))
	}
	if got[0].Votes != 40 || got[1].Votes != 30 || got[2].Votes != 20 {
		t.Fatalf("vote order wrong: %d,%d,%d", got[0].Votes, got[1].Votes, got[2].Votes)
	}
	for _, c := range got {
		if !c.FromZhihu {
			t.Fatalf("global card displaced a zhihu card: %#v", got)
		}
	}
}

func TestTopThreeGlobalFill(t *testing.T) {
	quote := "买回来才发现噪音太大，清理也麻烦"
	cands := []search.Candidate{
		cand("z1", 5, "https://www.zhihu.com/question/2/answer/1", true, quote),
		cand("g1", 900, "https://example.com/a", false, quote),
		cand("g2", 100, "https://example.com/b", false, quote),
		cand("g3", 50, "https://example.com/c", false, quote),
	}
	got := search.TopThree(cands)
	if len(got) != 3 {
		t.Fatalf("cards=%d want 3", len(got))
	}
	if !got[0].FromZhihu {
		t.Fatalf("zhihu candidate not first: %#v", got)
	}
	if got[1].Votes != 900 || got[2].Votes != 100 {
		t.Fatalf("global fill not vote-ordered at equal pain: %d,%d", got[1].Votes, got[2].Votes)
	}
}

func TestTopThreeDedupAndMissingURL(t *testing.T) {
	url := "https://www.zhihu.com/question/3/answer/1"
	quote := "买回来才发现噪音太大，清理也麻烦"
	cands := []search.Candidate{
		cand("a", 10, url, true, quote),
		cand("a-duplicate", 9, url, true, quote),
		cand("no-url", 8, "", true, quote),
		cand("g", 7, "https://example.com/g", false, quote),
	}
	got := search.TopThree(cands)
	if len(got) != 2 {
		t.Fatalf("cards=%d want 2 after dedupe/missing-url: %#v", len(got), got)
	}
	if got[0].Title != "a" || got[1].Title != "g" {
		t.Fatalf("dedupe/fill wrong: %#v", got)
	}
	// A candidate without a selected quote is never emitted.
	got = search.TopThree([]search.Candidate{cand("no-quote", 10, "https://example.com/x", false, "")})
	if len(got) != 0 {
		t.Fatalf("candidate without quote emitted: %#v", got)
	}
}

// ---------------------------------------------------------------------------
// H0 — preprobe cache reuse contract
// ---------------------------------------------------------------------------

func TestPreprobeKeyNormalized(t *testing.T) {
	a := preprobe.Key("预算4000  家里养猫\n扫地机器人")
	b := preprobe.Key("预算4000 家里养猫 扫地机器人")
	if a != b {
		t.Fatalf("key is not whitespace-normalized:\n%q\n%q", a, b)
	}
	if !strings.HasPrefix(a, preprobe.KeyPrefix) {
		t.Fatalf("key prefix=%q want %q", a, preprobe.KeyPrefix)
	}
	if a == preprobe.Key("预算5000 家里养猫 扫地机器人") {
		t.Fatalf("different decisions share a preprobe key")
	}
	if preprobe.TTL != 6*time.Hour {
		t.Fatalf("TTL=%s want 6h", preprobe.TTL)
	}
}

func TestPreprobeSaveLoad(t *testing.T) {
	ctx := context.Background()
	cache := store.NewMemoryCache()
	if _, ok := preprobe.Load(ctx, cache, "cold-decision"); ok {
		t.Fatalf("unexpected preprobe hit on cold cache")
	}
	payload := []byte(`[{"title":"扫地机器人后悔了"}]`)
	if err := preprobe.Save(ctx, cache, "cold-decision", payload); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, ok := preprobe.Load(ctx, cache, "cold-decision")
	if !ok || string(got) != string(payload) {
		t.Fatalf("load mismatch: ok=%v got=%q", ok, got)
	}
	if err := preprobe.Save(ctx, nil, "x", payload); err != nil {
		t.Fatalf("nil cache save must be a no-op, got %v", err)
	}
	if _, ok := preprobe.Load(ctx, nil, "x"); ok {
		t.Fatalf("nil cache load must miss")
	}
}

// ---------------------------------------------------------------------------
// H2 — AI-therapist slop
// ---------------------------------------------------------------------------

func TestV03PendingTherapistSlopBlocked(t *testing.T) {
	phrases := []string{
		"你真正在意的是预算，不是参数。",
		"先别纠结买不买，我们先把需求拆开。",
		"把预算上限写下来，再决定。",
		"我不替你做决定，只帮你把代价看清楚。",
		"我不替你下结论，你自己判断。",
		"不妨先租一台试试看。",
		"理性权衡之后，你会更清楚。",
		"给自己留出三个月的缓冲。",
		"把止损时间写下来，放在手机里。",
	}
	for _, phrase := range phrases {
		if !verify.ContainsAISlop(phrase) {
			t.Errorf("pending H2: therapist slop not blocked: %q", phrase)
		}
	}
}

func TestAISlopNormalTextPasses(t *testing.T) {
	normal := []string{
		"线上系统稳定性不能全靠 AI 保证。",
		"我半年前也买了扫地机器人，拖布发臭是最大的问题。",
		"预算四千，租房养猫，基站占地方，这些都是真实限制。",
	}
	for _, s := range normal {
		if verify.ContainsAISlop(s) {
			t.Errorf("normal text wrongly blocked as AI slop: %q", s)
		}
	}
}

func TestSanitizeTextRemovesKnownSlop(t *testing.T) {
	// Regression guard for v0.2 list; new therapist phrases are asserted above.
	out := verify.SanitizeText("我记下了，这话稳，你先掂量一下。")
	if verify.ContainsAISlop(out) {
		t.Errorf("sanitize output still contains slop: %q", out)
	}
}

// itoa keeps the test file dependency-free.
func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

var _ = model.EvidenceCard{} // keep the model import explicit for future cases
