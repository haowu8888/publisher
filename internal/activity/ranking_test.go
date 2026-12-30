package activity

import (
	"testing"
	"time"

	"publisher/internal/store"
)

func TestRefreshPlatformPreservesOtherRanking(t *testing.T) {
	a := Campaign{ID: "source/a", Platform: "source"}
	b := Campaign{ID: "other/b", Platform: "other"}
	v := Video{ID: "v", Kind: store.KindVideo}
	items := []Campaign{a, b}
	old := Ranking{Fingerprint: Version(v, items), Matches: []Match{{a.ID, 95, "旧活动"}, {b.ID, 92, "其他平台"}}}
	old = old.Split(v, items)
	newA := a
	newA.Rules = "仅限开源项目测评"
	items[0] = newA
	matches, ok := old.Visible(v, items)
	if !ok || len(matches) != 1 || matches[0].ID != b.ID || old.Current(v, items) {
		t.Fatalf("refresh matches=%+v", matches)
	}
	recheck := Ranking{Fingerprint: Version(v, items[:1]), Matches: []Match{}}
	next := old.Merge(recheck.Split(v, items[:1]))
	matches, ok = next.Visible(v, items)
	if !ok || len(matches) != 1 || matches[0].ID != b.ID || !next.Current(v, items) {
		t.Fatalf("matching results=%+v", matches)
	}
}

func TestVersionOfIgnoresDeadlineDrift(t *testing.T) {
	a := Campaign{ID: "baijiahao/1", Platform: "baijiahao", Name: "视频任务", Topic: "AI", End: time.Now().Add(time.Hour).Unix()}
	b := a
	b.End += 60
	b.Participants = 42
	if VersionOf([]Campaign{a}) != VersionOf([]Campaign{b}) {
		t.Fatal("deadline or participant drift should not invalidate ranking fingerprint")
	}
	b.Rules = "新增要求"
	if VersionOf([]Campaign{a}) == VersionOf([]Campaign{b}) {
		t.Fatal("rule change should invalidate ranking fingerprint")
	}
}

func TestRankingMatchedDistinguishesUnmatchedFromStale(t *testing.T) {
	a := Campaign{ID: "douyin/1", Platform: "douyin"}
	b := Campaign{ID: "xiaohongshu/1", Platform: "xiaohongshu"}
	v := Video{ID: "v1", Kind: store.KindVideo}
	var empty Ranking
	if empty.Matched([]Campaign{a}) {
		t.Fatal("empty ranking must not report matched")
	}
	if !empty.Matched(nil) {
		t.Fatal("empty campaign list needs no matching")
	}
	legacy := Ranking{Fingerprint: "old-fp"}
	if !legacy.Matched([]Campaign{a, b}) {
		t.Fatal("legacy non-empty fingerprint should count as matched")
	}
	onlyA := Ranking{Platforms: map[string]PlatformRanking{
		"douyin": {Fingerprint: Version(v, []Campaign{a})},
	}}
	if !onlyA.Matched([]Campaign{a}) {
		t.Fatal("evaluated platform should count as matched")
	}
	if onlyA.Matched([]Campaign{b}) || onlyA.Matched([]Campaign{a, b}) {
		t.Fatal("missing platform should report unmatched")
	}
	changedA := a
	changedA.Rules = "新增要求"
	if onlyA.Current(v, []Campaign{changedA}) {
		t.Fatal("changed rules should invalidate Current")
	}
	if !onlyA.Matched([]Campaign{changedA}) {
		t.Fatal("stale platform should still count as previously matched")
	}
}
