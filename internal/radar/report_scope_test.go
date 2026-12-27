package radar

import (
	"testing"

	"publisher/internal/stats"
)

func TestReportScope(t *testing.T) {
	r := newRadar(t, nil, nil)
	const from = "2026-12-14"
	saved := &Report{Week: from, Stats: WeekStats{
		From: from, Until: "2026-12-20", TotalViews: 773,
		Platforms: []PlatformWeek{{ID: "weibo", Views: 762}, {ID: "netease", Views: 11}},
	}, Review: &Review{Summary: "old totals"}}
	saved.Stats.Topics.Done = 2
	r.st.s.Reports[from] = saved
	d := WeekData{
		Names: map[string]string{"weibo": "微博"},
		Daily: map[string]map[string]stats.Gain{"weibo": {
			from: {Views: 142, Reads: 142}, "2026-12-10": {Views: 12, Reads: 12},
		}},
		WeiboPlaysFrom: "2026-12-27",
	}
	got := r.ReportsFor(d)[0]
	s := got.Stats
	if !got.Adjusted || got.Review != nil || s.Topics.Done != 2 || s.TotalViews != 142 || *s.TotalViewsWeekBefore != 12 {
		t.Fatalf("adjusted review: %+v", got)
	}
	if len(s.Platforms) != 1 || !s.Platforms[0].PlaysIncomplete || s.Platforms[0].Reads != 142 {
		t.Fatalf("platforms: %+v", s.Platforms)
	}
	if saved.Stats.TotalViews != 773 || saved.Review == nil {
		t.Fatal("filter changed stored review")
	}
	saved.SplitViews = true
	if got := r.ReportsFor(d)[0]; got.Stats.TotalViews != 142 {
		t.Fatal("schedule change did not filter a new report")
	}
	d.Names["netease"] = "网易号"
	if r.ReportsFor(d)[0] != saved {
		t.Fatal("unchanged scope should show original snapshot")
	}
}
