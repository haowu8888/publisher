package stats

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHistoryReplacesDailyEstimates(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "stats.json"))
	if err != nil {
		t.Fatal(err)
	}
	const date = "2026-12-26"
	now := time.Date(2026, 12, 27, 14, 0, 0, 0, time.Local)
	result := Snapshot{Followers: -1, Fans: map[string]int64{date: 0}, Daily: map[string]Gain{date: {Views: 166, Reads: 140}}}
	for _, n := range []int64{30, 34, 34} {
		result.Works = []Work{{ID: "video", Kind: "video", Metrics: Metrics{Views: n}, PublishedAt: now}}
		if err := s.RecordSnapshot("sohuhao", result, ReadOptions{Now: now}); err != nil {
			t.Fatal(err)
		}
	}
	d := s.Data()
	days := d.Daily["sohuhao"]
	if days[date].Views != 166 || days["2026-12-27"].Views != 4 || len(d.Followers["sohuhao"]) != 1 {
		t.Fatalf("days=%v fans=%v", days, d.Followers)
	}
}

func TestRecheckMislabelledCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	const legacy = `{"splitViews":true,"works":{
 "toutiao/t":{"id":"t","platform":"toutiao","kind":"article","metrics":{"views":500},"gains":{"2026-12-26":500}},
 "zhihu/z":{"id":"z","platform":"zhihu","kind":"video","metrics":{"views":20},"gains":{"2026-12-26":20}}},
 "daily":{"toutiao":{"2026-12-26":{"views":550,"reads":515}},"zhihu":{"2026-12-26":{"views":24,"reads":4}}}}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 27, 14, 0, 0, 0, time.Local)
	for _, w := range []Work{{ID: "t", Kind: "article", Platform: "toutiao"}, {ID: "z", Kind: "video", Platform: "zhihu"}} {
		if !s.NeedsBaseline(w.Platform) {
			t.Fatal("no recheck")
		}
		for _, n := range []int64{0, 3, 0} {
			w.Metrics.Views = n
			if err := s.Record(w.Platform, []Work{w}, -1, now, nil); err != nil {
				t.Fatal(err)
			}
		}
		if s.NeedsBaseline(w.Platform) || s.Data().Works[w.Key()].Metrics.Views != 3 {
			t.Fatal("recheck was not one-time")
		}
	}
	d := s.Data().Daily
	if g := d["toutiao"]["2026-12-26"]; g.Views != 50 || g.Reads != 15 {
		t.Fatalf("article correction=%v", g)
	}
	if g := d["zhihu"]["2026-12-26"]; g.Views != 4 || g.Reads != 4 {
		t.Fatalf("video correction=%v", g)
	}
}
