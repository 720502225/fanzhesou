package search

import (
	"reflect"
	"strings"
	"testing"
)

// This file pins the v0.6 retrieval-order contract and the funnel observation
// that explains it: native Answer content ranks before Zhihu Articles/专栏 and
// before rescued comment samples, a rescued comment never inherits the excluded
// review/ad item's VoteUpCount, and the trace keeps naming the exact stage and
// reason of every drop after that reorder.

// v06Answer builds a normal Zhihu Answer source.
func v06Answer(id string, votes, year int) SourceItem {
	return SourceItem{
		ContentID:   id,
		Title:       "扫地机器人用了一年，我后悔了 " + id,
		URL:         "https://www.zhihu.com/question/" + id + "/answer/1",
		Body:        "买回来三个月就闲置了，清洁一次要半小时。",
		Votes:       votes,
		Year:        year,
		ContentType: "answer",
	}
}

// v06Article builds a Zhihu 专栏 Article source (a genuine regret column, not a
// review item) so it is a normal article body candidate.
func v06Article(id string, votes, year int) SourceItem {
	return SourceItem{
		ContentID:   id,
		Title:       "扫地机器人自动上下水这些坑，你踩了吗？ " + id,
		URL:         "https://zhuanlan.zhihu.com/p/" + id,
		Body:        "污水箱封闭在里面，清洗困难，只能洗滤网，里面太臭了。",
		Votes:       votes,
		Year:        year,
		ContentType: "article",
	}
}

// v06Review builds the advertorial that leaked in the v0.6 trace: a commercial
// article whose high VoteUpCount belongs to the excluded body, never to the
// rescued comments.
func v06Review(id string, votes, year int, comments ...string) SourceItem {
	return SourceItem{
		ContentID:   id,
		Title:       "【2026年双十一看完再选不踩坑!】告别“伺候机器”的烦恼，真正的“管家式”扫地机器人，到底长什么样？",
		URL:         "https://zhuanlan.zhihu.com/p/" + id,
		Body:        "多型号参数对比，附选购指南和推荐榜。",
		Comments:    comments,
		Votes:       votes,
		Year:        year,
		ContentType: "article",
	}
}

// v06ConcreteComment is a rescued comment that carries a real loss, so it
// survives the stricter comment filter.
const v06ConcreteComment = "买回来三个月就闲置了，清洁一次要半小时。"

// TestCandidateOrderAnswersBeforeArticlesBeforeComments is the core v0.6
// ordering fix: two rescued comment samples with much higher source votes must
// not become P1/P2, and the article must stay behind the native answers.
func TestCandidateOrderAnswersBeforeArticlesBeforeComments(t *testing.T) {
	items := []SourceItem{
		v06Review("review-comment", 860, 2026, v06ConcreteComment),
		v06Article("article-209", 209, 2024),
		v06Answer("answer-119", 119, 2026),
		v06Answer("answer-60", 60, 2026),
		v06Answer("answer-22", 22, 2026),
	}
	candidates := BuildCandidates(items)
	wantContentIDs := []string{"answer-119", "answer-60", "answer-22", "article-209", "review-comment"}
	if len(candidates) != len(wantContentIDs) {
		t.Fatalf("candidates = %d, want %d: %+v", len(candidates), len(wantContentIDs), candidates)
	}
	for index, want := range wantContentIDs {
		if candidates[index].ContentID != want {
			t.Errorf("candidate[%d] = %q, want %q (order: %s)", index, candidates[index].ContentID, want, v06ContentIDs(candidates))
		}
		if wantKey := "k" + itoa(index+1); candidates[index].Key != wantKey {
			t.Errorf("candidate[%d].Key = %q, want %q", index, candidates[index].Key, wantKey)
		}
	}
	// Source types: answers (0), article (1), comment (2).
	wantRanks := []int{0, 0, 0, 1, 2}
	for index, want := range wantRanks {
		if got := candidateSourceRank(candidates[index]); got != want {
			t.Errorf("candidate[%d] rank = %d, want %d (%+v)", index, got, want, candidates[index])
		}
	}
	comment := candidates[len(candidates)-1]
	if comment.SourceKind != "zhihu_comment" {
		t.Fatalf("last candidate kind = %q, want zhihu_comment", comment.SourceKind)
	}
	if comment.Votes != 0 {
		t.Errorf("comment candidate inherited the excluded advertorial's votes: %d, want 0", comment.Votes)
	}
	if comment.Body != "" {
		t.Errorf("comment candidate kept the advertorial body: %q", comment.Body)
	}
	if comment.ContentType != "article" {
		t.Errorf("comment candidate content type = %q, want the raw article type", comment.ContentType)
	}

	// Same input twice must give byte-identical candidates and keys.
	if again := BuildCandidates(items); !reflect.DeepEqual(candidates, again) {
		t.Fatalf("BuildCandidates is not stable:\n first: %+v\nsecond: %+v", candidates, again)
	}
}

// TestCandidateCommentVotesAreNotRankingKeys proves the ordering no longer uses
// the advertorial's vote count: a newer comment outranks an older comment whose
// source had 9000 votes, and an article with zero votes still ranks ahead of
// every comment.
func TestCandidateCommentVotesAreNotRankingKeys(t *testing.T) {
	items := []SourceItem{
		v06Review("review-old", 9000, 2024, v06ConcreteComment),
		v06Review("review-new", 5, 2025, "基站边角还是要自己补，噪音也不小。"),
		v06Article("article-zero", 0, 2025),
	}
	candidates := BuildCandidates(items)
	want := []string{"article-zero", "review-new", "review-old"}
	if got := v06ContentIDs(candidates); !reflect.DeepEqual(got, want) {
		t.Fatalf("candidate order = %v, want %v", got, want)
	}
	for _, candidate := range candidates {
		if candidate.SourceKind == "zhihu_comment" && candidate.Votes != 0 {
			t.Errorf("comment %q votes = %d, want 0", candidate.ContentID, candidate.Votes)
		}
	}
}

// TestCandidateOrderPreservesSameTypeKeys keeps the existing deterministic
// behavior inside one source type: votes desc, then year desc, then ContentID,
// then URL, and the same keys on every build.
func TestCandidateOrderPreservesSameTypeKeys(t *testing.T) {
	items := []SourceItem{
		v06Answer("z-old", 50, 2024),
		v06Answer("a-same", 50, 2025),
		v06Answer("b-same", 50, 2025),
		v06Answer("low", 3, 2026),
	}
	candidates := BuildCandidates(items)
	want := []string{"a-same", "b-same", "z-old", "low"}
	if got := v06ContentIDs(candidates); !reflect.DeepEqual(got, want) {
		t.Fatalf("same-type order = %v, want %v", got, want)
	}
	for index := range candidates {
		if candidates[index].Key != "k"+itoa(index+1) {
			t.Errorf("candidate[%d].Key = %q", index, candidates[index].Key)
		}
	}

	// Global candidates are a separate family: they stay after every Zhihu
	// candidate and keep their votes/year order.
	items = append(items, SourceItem{
		ContentID: "global-high",
		Title:     "扫地机器人真实吐槽，买完就后悔",
		URL:       "https://news.example.com/high",
		Body:      "用了一个月就闲置，售后也不管。",
		Votes:     9999,
		Year:      2026,
		IsGlobal:  true,
	})
	candidates = BuildCandidates(items)
	if len(candidates) != 5 {
		t.Fatalf("candidates = %d, want 5: %+v", len(candidates), candidates)
	}
	if candidates[3].ContentID != "low" || !candidates[3].FromZhihu {
		t.Fatalf("global item jumped ahead of Zhihu candidates: %s", v06ContentIDs(candidates))
	}
	if last := candidates[4]; last.ContentID != "global-high" || last.FromZhihu {
		t.Fatalf("global candidate order changed: %s", v06ContentIDs(candidates))
	}
}

// TestCandidateObservationKeepsPKeysAligned proves the traced surviving list
// and the atomic pool use the same post-reorder keys.
func TestCandidateObservationKeepsPKeysAligned(t *testing.T) {
	items := []SourceItem{
		v06Review("review-comment", 860, 2026, v06ConcreteComment),
		v06Article("article-209", 209, 2024),
		v06Answer("answer-119", 119, 2026),
	}
	want := []string{"answer-119", "article-209", "review-comment"}

	plain := BuildCandidates(items)
	var obs CandidateObservation
	observed := BuildCandidatesObserved(items, &obs)
	if !reflect.DeepEqual(plain, observed) {
		t.Fatalf("observation changed the candidates:\n plain: %+v\n observ: %+v", plain, observed)
	}
	if got := v06ContentIDs(observed); !reflect.DeepEqual(got, want) {
		t.Fatalf("candidate order = %v, want %v", got, want)
	}
	if len(obs.Surviving) != len(observed) {
		t.Fatalf("surviving = %d, candidates = %d", len(obs.Surviving), len(observed))
	}
	for index, surviving := range obs.Surviving {
		if surviving.Key != observed[index].Key {
			t.Errorf("surviving[%d].Key = %q, candidate key = %q", index, surviving.Key, observed[index].Key)
		}
		if wantSourceKey := "P" + itoa(index+1); surviving.SourceKey != wantSourceKey {
			t.Errorf("surviving[%d].SourceKey = %q, want %q", index, surviving.SourceKey, wantSourceKey)
		}
		if surviving.Title != observed[index].Title || surviving.Title == "" {
			t.Errorf("surviving[%d].Title = %q, candidate title = %q", index, surviving.Title, observed[index].Title)
		}
		if surviving.ContentType == "" {
			t.Errorf("surviving[%d] lost content_type", index)
		}
	}
	pool := BuildAtomicPool(observed)
	if len(pool) == 0 {
		t.Fatal("empty atomic pool")
	}
	if pool[0].SourceKey != "P1" || pool[0].Source.ContentType != "answer" {
		t.Errorf("pool[0] = %s / %q, want P1 answer", pool[0].SourceKey, pool[0].Source.ContentType)
	}
	last := pool[len(pool)-1]
	if last.SourceKey != "P3" || last.Source.SourceKind != "zhihu_comment" || last.ID != "P3_C1" {
		t.Errorf("last atomic sentence = %s (%s), want P3_C1 zhihu_comment", last.ID, last.SourceKey)
	}
}

// TestCandidateObservationReportsV06FunnelStages proves the trace still names
// every stage accurately after the reorder: the new body marker is an
// IsReviewOrAd drop, the garbage-comment-only advertorial is an IsReviewOrAd
// drop, the duplicate is a dedupe drop, and the comment that now sorts last is
// dropped by candidate_cap instead of silently promoted.
func TestCandidateObservationReportsV06FunnelStages(t *testing.T) {
	items := []SourceItem{
		{
			ContentID:   "marker-body",
			Title:       "扫地机器人 真实使用记录",
			URL:         "https://www.zhihu.com/question/marker/answer/1",
			Body:        "作为深耕家电领域多年的资深体验官，我接触过上万份真实返修记录与用户反馈。",
			ContentType: "answer",
		},
		{
			ContentID: "garbage-comments",
			Title:     "扫地机器人横评：五款机型实测对比",
			URL:       "https://www.zhihu.com/question/garbage/answer/1",
			Body:      "五款机型横评，多型号参数对比。",
			Comments: []string{
				"[感谢][感谢][红心][红心][赞同][赞同]",
				"我看还有那种滚筒的拖布，推荐哪种？",
				"@知乎直答",
			},
			ContentType: "answer",
		},
		v06Answer("dup", 10, 2025),
		v06Answer("dup", 100, 2025),
	}
	for index := 0; index < 10; index++ {
		items = append(items, v06Answer("cap-"+itoa(index), index+1, 2025))
	}
	items = append(items, v06Review("comment-capped", 9000, 2026, v06ConcreteComment))

	var obs CandidateObservation
	candidates := BuildCandidatesObserved(items, &obs)

	dropsByStage := map[string][]CandidateDrop{}
	for _, drop := range obs.Dropped {
		dropsByStage[drop.Stage] = append(dropsByStage[drop.Stage], drop)
	}
	for _, stage := range []string{"dedupe", "IsReviewOrAd", "candidate_cap"} {
		if len(dropsByStage[stage]) == 0 {
			t.Fatalf("no %q drops recorded: %+v", stage, obs.Dropped)
		}
	}

	reviewDrops := map[string]string{}
	for _, drop := range dropsByStage["IsReviewOrAd"] {
		reviewDrops[drop.ContentID] = drop.Reason
	}
	markerReason, ok := reviewDrops["marker-body"]
	if !ok || !strings.Contains(markerReason, "资深体验官") {
		t.Errorf("marker-body IsReviewOrAd reason = %q, want the marker name", markerReason)
	}
	garbageReason, ok := reviewDrops["garbage-comments"]
	if !ok || !strings.Contains(garbageReason, "no usable comment sample rescued") {
		t.Errorf("garbage-comments IsReviewOrAd reason = %q, want no-usable-comment", garbageReason)
	}

	dedupeFound := false
	for _, drop := range dropsByStage["dedupe"] {
		if drop.ContentID == "dup" && strings.Contains(drop.Reason, "duplicate of dup") {
			dedupeFound = true
		}
	}
	if !dedupeFound {
		t.Errorf("dedupe drop for dup missing: %+v", dropsByStage["dedupe"])
	}

	// 10 answers + the 9000-vote advertorial comment = 11 Zhihu candidates, so
	// the cap keeps 9. The comment is last (source-type rank) and is capped.
	if len(obs.Surviving) != maxZhihuCandidates {
		t.Fatalf("surviving = %d, want %d: %+v", len(obs.Surviving), maxZhihuCandidates, obs.Surviving)
	}
	for _, surviving := range obs.Surviving {
		if surviving.SourceKind == "zhihu_comment" {
			t.Fatalf("high-vote comment survived the cap by jumping the order: %+v", surviving)
		}
	}
	cappedComment := false
	for _, drop := range dropsByStage["candidate_cap"] {
		if drop.ContentID == "comment-capped" {
			cappedComment = true
			if drop.Reason != "zhihu candidate cap 9 exceeded" {
				t.Errorf("comment cap reason = %q", drop.Reason)
			}
		}
	}
	if !cappedComment {
		t.Errorf("comment-capped missing from candidate_cap drops: %+v", dropsByStage["candidate_cap"])
	}
	if len(obs.RescuedComments) != 1 || obs.RescuedComments[0].ContentID != "comment-capped" {
		t.Errorf("rescued comment observation = %+v, want comment-capped", obs.RescuedComments)
	}
	for index, candidate := range candidates {
		if candidate.Key != "k"+itoa(index+1) {
			t.Errorf("candidate[%d].Key = %q", index, candidate.Key)
		}
	}
}

// TestGlobalAdvertorialMarkersAreExcludedWithoutRescue covers the global half
// of the marketing-marker fix: a non-Zhihu advertorial body (the v0.6 trace had
// two smzdm pages full of marketing copy) is excluded outright, never comment
// rescued, and the trace names the global IsReviewOrAd stage.
func TestGlobalAdvertorialMarkersAreExcludedWithoutRescue(t *testing.T) {
	items := []SourceItem{
		{
			ContentID: "global-experience-officer",
			Title:     "扫地机器人不推荐盲目跟风?2026款核心避坑指南与选购建议_宠物_毛发_功能",
			URL:       "https://post.smzdm.com/p/one",
			Body:      "作为深耕家电领域多年的资深体验官，我接触过成千上万份真实返修记录与用户反馈。",
			IsGlobal:  true,
		},
		{
			ContentID: "global-preferred-work",
			Title:     "扫地机器人有哪些坑?追觅X50Pro机械臂实测",
			URL:       "https://post.smzdm.com/p/two",
			Body:      "综合来看，它是追求高效、省心、长周期使用的家庭用户的优选之作。",
			IsGlobal:  true,
		},
	}
	var obs CandidateObservation
	if candidates := BuildCandidatesObserved(items, &obs); len(candidates) != 0 {
		t.Fatalf("global advertorials became candidates: %+v", candidates)
	}
	if len(obs.Dropped) != len(items) {
		t.Fatalf("drops = %d, want %d: %+v", len(obs.Dropped), len(items), obs.Dropped)
	}
	for _, drop := range obs.Dropped {
		if drop.Stage != "IsReviewOrAd" {
			t.Errorf("global advertorial drop stage = %q, want IsReviewOrAd", drop.Stage)
		}
		if drop.Source != "global" {
			t.Errorf("global advertorial drop source = %q", drop.Source)
		}
		if !strings.Contains(drop.Reason, "global review/ad page excluded") {
			t.Errorf("global advertorial drop reason = %q", drop.Reason)
		}
	}
	if obs.RescuedComments != nil {
		t.Errorf("global advertorial comments must never be rescued: %+v", obs.RescuedComments)
	}
}

// TestCandidateSourceRankArticleDetection keeps the rank honest for the raw
// content types the engine passes: explicit answer, explicit article (any
// casing), a missing type on a zhuanlan URL, and a rescued comment.
func TestCandidateSourceRankArticleDetection(t *testing.T) {
	cases := []struct {
		name      string
		candidate Candidate
		want      int
	}{
		{"answer", Candidate{FromZhihu: true, ContentType: "answer"}, 0},
		{"answer upper case", Candidate{FromZhihu: true, ContentType: "Answer"}, 0},
		{"missing type legacy item", Candidate{FromZhihu: true}, 0},
		{"article", Candidate{FromZhihu: true, ContentType: "article"}, 1},
		{"article upper case", Candidate{FromZhihu: true, ContentType: "Article"}, 1},
		{"missing type on zhuanlan url", Candidate{FromZhihu: true, URL: "https://zhuanlan.zhihu.com/p/1"}, 1},
		{"question content", Candidate{FromZhihu: true, ContentType: "question"}, 1},
		{"rescued comment", Candidate{FromZhihu: true, SourceKind: "zhihu_comment", ContentType: "answer"}, 2},
		{"review flag", Candidate{FromZhihu: true, IsReviewOrAd: true, ContentType: "answer"}, 2},
		{"global", Candidate{ContentType: "answer"}, 0},
	}
	for _, testCase := range cases {
		if got := candidateSourceRank(testCase.candidate); got != testCase.want {
			t.Errorf("%s: rank = %d, want %d", testCase.name, got, testCase.want)
		}
	}
}

// TestTopThreeUsesSourceRank keeps the deterministic fallback consistent with
// the candidate order: even with a selected quote, a comment candidate cannot
// displace an answer card.
func TestTopThreeUsesSourceRank(t *testing.T) {
	quote := v06ConcreteComment
	candidates := []Candidate{
		{ContentID: "comment", URL: "https://www.zhihu.com/question/c/answer/1", SourceKind: "zhihu_comment", ContentType: "article", Votes: 0, Quote: quote, FromZhihu: true},
		{ContentID: "article", URL: "https://zhuanlan.zhihu.com/p/1", SourceKind: "zhihu_argument", ContentType: "article", Votes: 209, Quote: quote, FromZhihu: true},
		{ContentID: "answer", URL: "https://www.zhihu.com/question/a/answer/1", SourceKind: "zhihu_argument", ContentType: "answer", Votes: 22, Quote: quote, FromZhihu: true},
	}
	top := TopThree(candidates)
	if len(top) != 3 {
		t.Fatalf("top = %d, want 3: %+v", len(top), top)
	}
	want := []string{"answer", "article", "comment"}
	for index, candidate := range top {
		if candidate.ContentID != want[index] {
			t.Errorf("top[%d] = %q, want %q", index, candidate.ContentID, want[index])
		}
	}
}

func v06ContentIDs(candidates []Candidate) []string {
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		out = append(out, candidate.ContentID)
	}
	return out
}
