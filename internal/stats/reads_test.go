package stats

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWeiboLegacyReads(t *testing.T) {
	const legacy = `{
		"works":{
			"weibo/v":{"id":"v","platform":"weibo","kind":"video","metrics":{"views":620,"likes":3},"marks":{"1d":{"views":200}},"gains":{"2026-12-14":620}},
			"weibo/a":{"id":"a","platform":"weibo","kind":"article","metrics":{"views":142},"gains":{"2026-12-14":142}}
		},
		"daily":{"weibo":{"2026-12-14":{"views":762,"likes":3}},"other":{"2026-12-14":{"views":25}}}
	}`
	path := filepath.Join(t.TempDir(), "stats.json")
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d := s.Data()
	if g := d.Daily["weibo"]["2026-12-14"]; g != (Gain{Views: 142, Reads: 142, Likes: 3}) {
		t.Fatalf("old daily = %+v", g)
	}
	if g := d.Daily["other"]["2026-12-14"]; g.Views != 25 || !g.Unsplit {
		t.Fatalf("incomplete detail = %+v", g)
	}
	v := *d.Works["weibo/v"]
	if !v.ViewsPending || v.Metrics.Views != 0 || v.Metrics.Likes != 3 || v.Marks != nil || v.Gains != nil {
		t.Fatalf("old video = %+v", v)
	}
	checkWeiboBaseline(t, s, v)
}

func checkWeiboBaseline(t *testing.T, s *Store, v Work) {
	t.Helper()
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.Local)
	for _, views := range []int64{1, 4, 0} {
		w := Work{ID: v.ID, Kind: v.Kind, Metrics: Metrics{Views: views, Likes: 3}}
		if err := s.Record("weibo", []Work{w}, 4, now, nil); err != nil {
			t.Fatal(err)
		}
		next, err := Open(s.path)
		if err != nil {
			t.Fatal(err)
		}
		s = next
	}
	d := s.Data()
	if g := d.Daily["weibo"]["2026-12-27"]; g.Views != 3 || g.Reads != 0 {
		t.Fatalf("expected only post-baseline plays, got %+v", g)
	}
	if w := d.Works["weibo/v"]; w.ViewsPending || w.Metrics.Views != 4 || d.WeiboPlaysFrom != "2026-12-27" {
		t.Fatalf("after reopen: %+v", w)
	}
}
