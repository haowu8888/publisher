package main

import (
	"path/filepath"
	"testing"
	"time"

	"publisher/internal/stats"
	"publisher/internal/store"
)

func TestStatsScheduleUnion(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := stats.Open(filepath.Join(dir, "stats.json"))
	if err != nil {
		t.Fatal(err)
	}
	d := &Data{store: s, stats: st, activeIDs: []string{"weibo", "netease"}}
	now := time.Now()
	for _, id := range []string{"weibo", "douyin", "bilibili", "netease"} {
		w := stats.Work{ID: "a", Kind: "article", Title: "相同文章", PublishedAt: now}
		for _, n := range []int64{1, 3} {
			w.Metrics.Views = n
			if err := st.Record(id, []stats.Work{w}, 100, now, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.UpdateSchedule(func(sc *store.Schedule) {
		sc.Platforms = map[store.Kind][]string{
			store.KindVideo:   {"weibo", "douyin"},
			store.KindArticle: {"weibo", "bilibili"},
		}
	}); err != nil {
		t.Fatal(err)
	}
	info := d.Info()
	if len(info.Platforms) != 3 || len(info.Daily) != 3 || info.Platform != "微博" || len(info.Groups[0].Works) != 3 {
		t.Fatalf("unexpected visible platforms: %+v", info)
	}
	week := d.weekData()
	if len(week.Names) != 3 || week.Daily["netease"] != nil || week.Followers["netease"] != nil || week.Works[0].Views != 9 {
		t.Fatalf("unexpected report: %+v", week)
	}
	checkEmptySchedule(t, d)
}

func checkEmptySchedule(t *testing.T, d *Data) {
	t.Helper()
	if _, err := d.store.UpdateSchedule(func(sc *store.Schedule) { sc.Platforms = nil }); err != nil {
		t.Fatal(err)
	}
	info := d.Info()
	if info.Platforms == nil || len(info.Platforms)+len(info.Groups)+len(info.Daily)+len(d.weekData().Works) != 0 {
		t.Fatalf("empty schedule: %+v", info)
	}
	if len(d.stats.Data().Works) != 4 {
		t.Fatal("filter changed stored works")
	}
}
