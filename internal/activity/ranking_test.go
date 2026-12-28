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
	newA.End = time.Now().Add(24 * time.Hour).Unix()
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
