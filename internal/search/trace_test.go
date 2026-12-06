package search

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// traceTestItem builds a normal, topic-matching Zhihu argument item.
func traceTestItem(id string, votes int) SourceItem {
	return SourceItem{
		ContentID:   id,
		Title:       "扫地机器人 后悔 踩坑 " + id,
		URL:         "https://www.zhihu.com/question/" + id + "/answer/1",
		Body:        "买回来用不了几次就闲置，清理和耗材更换也麻烦。",
		Votes:       votes,
		Year:        2025,
		ContentType: "answer",
	}
}

// TestBuildCandidatesObservedMatchesBuildCandidates proves the observation path
// is behaviour-neutral: same candidates, order and keys with and without a
// CandidateObservation.
func TestBuildCandidatesObservedMatchesBuildCandidates(t *testing.T) {
	items := []SourceItem{
		traceTestItem("dup", 10),
		traceTestItem("dup", 100), // same key, higher votes: dedupe keeps this one
		{
			ContentID:   "review",
			Title:       "扫地机器人横评：五款机型实测对比",
			URL:         "https://www.zhihu.com/question/review/answer/1",
			Body:        "五款机型横评，多型号参数对比，附选购指南和推荐榜。",
			Comments:    []string{"买回来三个月就闲置了，清洁一次要半小时。"},
			Votes:       8000,
			ContentType: "answer",
		},
		{
			ContentID:   "review-no-comment",
			Title:       "扫地机器人选购指南",
			URL:         "https://www.zhihu.com/question/guide/answer/1",
			Body:        "这是一篇选购指南。",
			ContentType: "answer",
		},
		{
			ContentID: "global-review",
			Title:     "扫地机器人排行榜",
			URL:       "https://news.example.com/rank",
			Body:      "排行榜内容。",
			IsGlobal:  true,
		},
		{
			ContentID:   "empty-body",
			Title:       "扫地机器人 后悔 记录",
			URL:         "https://www.zhihu.com/question/empty/answer/1",
			Body:        "   ",
			ContentType: "answer",
		},
	}
	for index := 0; index < 11; index++ {
		items = append(items, traceTestItem(fmt.Sprintf("z-%d", index), 1000-index))
	}

	want := BuildCandidates(items)
	var obs CandidateObservation
	got := BuildCandidatesObserved(items, &obs)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildCandidatesObserved changed the candidates:\n got: %+v\nwant: %+v", got, want)
	}

	stages := map[string][]CandidateDrop{}
	for _, drop := range obs.Dropped {
		stages[drop.Stage] = append(stages[drop.Stage], drop)
	}
	for _, stage := range []string{"dedupe", "IsReviewOrAd", "candidate_cap", "sentenceSplit"} {
		if len(stages[stage]) == 0 {
			t.Errorf("no %q drop recorded; drops=%+v", stage, obs.Dropped)
		}
	}
	reasons := make([]string, 0, len(obs.Dropped))
	for _, drop := range obs.Dropped {
		reasons = append(reasons, drop.Stage+": "+drop.Reason)
	}
	joined := strings.Join(reasons, "\n")
	for _, wantReason := range []string{
		"duplicate of dup",
		"title hit: 选购指南",
		"title hit: 排行榜",
		"zhihu candidate cap 9 exceeded",
		"no usable sentence",
		"duplicate of dup (kept richer copy)",
	} {
		if !strings.Contains(joined, wantReason) {
			t.Errorf("drop reasons missing %q:\n%s", wantReason, joined)
		}
	}

	if len(obs.RescuedComments) != 1 {
		t.Fatalf("rescued comments = %d, want 1: %+v", len(obs.RescuedComments), obs.RescuedComments)
	}
	rescued := obs.RescuedComments[0]
	if rescued.ContentID != "review" || rescued.CommentCount != 1 || rescued.SentenceCount != 1 {
		t.Fatalf("rescued comment = %+v, want review/1/1", rescued)
	}
	if len(obs.Surviving) != len(got) || len(obs.Surviving) != 9 {
		t.Fatalf("surviving = %d, candidates = %d, want 9", len(obs.Surviving), len(got))
	}
	for index, surviving := range obs.Surviving {
		if surviving.Key != got[index].Key {
			t.Fatalf("surviving[%d].Key = %q, candidate key = %q", index, surviving.Key, got[index].Key)
		}
		if wantKey := "k" + itoa(index+1); surviving.Key != wantKey {
			t.Fatalf("surviving[%d].Key = %q, want %q", index, surviving.Key, wantKey)
		}
		if wantKey := "P" + itoa(index+1); surviving.SourceKey != wantKey {
			t.Fatalf("surviving[%d].SourceKey = %q, want %q", index, surviving.SourceKey, wantKey)
		}
		if surviving.ContentType == "" {
			t.Fatalf("surviving[%d] lost content_type", index)
		}
		if surviving.SentenceCount != len(got[index].Sentences) {
			t.Fatalf("surviving[%d].SentenceCount = %d, want %d", index, surviving.SentenceCount, len(got[index].Sentences))
		}
	}
	if obs.SurvivingSentences == 0 || obs.SurvivingSentences != len(BuildAtomicPool(got)) {
		t.Fatalf("SurvivingSentences = %d, pool = %d", obs.SurvivingSentences, len(BuildAtomicPool(got)))
	}
}

// TestIsReviewOrAdReasonMatchesClassifier keeps the diagnostic text honest: a
// reason exists exactly when the classifier rejects, and the boolean path never
// changes because of it.
func TestIsReviewOrAdReasonMatchesClassifier(t *testing.T) {
	cases := []struct {
		title  string
		body   string
		want   bool
		reason string
	}{
		{title: "扫地机器人横评：五款机型实测对比", body: "正文", want: true, reason: "title hit: 横评"},
		{title: "扫地机器人 买后后悔", body: "本文为广告，点击购买", want: true, reason: "ad phrase: 本文为广告"},
		{title: "扫地机器人 选购指南", body: "正文", want: true, reason: "title hit: 选购指南"},
		{title: "扫地机器人 后悔", body: "买回来就闲置，维修也麻烦。", want: false, reason: ""},
	}
	for _, testCase := range cases {
		if got := IsReviewOrAd(testCase.title, testCase.body); got != testCase.want {
			t.Fatalf("IsReviewOrAd(%q) = %v, want %v", testCase.title, got, testCase.want)
		}
		reason := ReviewOrAdReason(testCase.title, testCase.body)
		if (reason != "") != testCase.want {
			t.Fatalf("ReviewOrAdReason(%q) = %q, classifier = %v", testCase.title, reason, testCase.want)
		}
		if reason != testCase.reason {
			t.Fatalf("ReviewOrAdReason(%q) = %q, want %q", testCase.title, reason, testCase.reason)
		}
	}
}

// TestSplitNumberedWithStatsCountsLowValue keeps the split result identical and
// only adds the discarded-fragment counter.
func TestSplitNumberedWithStatsCountsLowValue(t *testing.T) {
	body := "后悔死了。\n买回来三个月就闲置了，清洁一次要半小时。"
	plain := SplitNumbered(body, "S")
	stats := &SplitStats{}
	observed := SplitNumberedWithStats(body, "S", stats)
	if !reflect.DeepEqual(plain, observed) {
		t.Fatalf("SplitNumberedWithStats changed sentences:\n got: %+v\nwant: %+v", observed, plain)
	}
	if stats.LowValue != 1 {
		t.Fatalf("LowValue = %d, want 1", stats.LowValue)
	}
	commentStats := &SplitStats{}
	plainComments := RescueComments([]string{"后悔死了。"})
	observedComments := RescueCommentsWithStats([]string{"后悔死了。"}, commentStats)
	if !reflect.DeepEqual(plainComments, observedComments) {
		t.Fatalf("RescueCommentsWithStats changed sentences")
	}
	if commentStats.LowValue != 1 {
		t.Fatalf("comment LowValue = %d, want 1", commentStats.LowValue)
	}
}
