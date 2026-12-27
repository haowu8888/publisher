package platforms

import (
	"encoding/json"
	"testing"
)

func TestSohuhaoViews(t *testing.T) {
	const body = `{
 "works":[
 {"newsId":11,"user":7,"time":1798351554,"title":"视频","type":4,"pv":42,"pvValid":0,"likeCount":3},
 {"newsId":12,"user":7,"time":1798337064,"title":"图文","type":2,"pv":12,"pvValid":3,"shareCount":2}
 ],
 "articles":[{"date":"2026-12-26","pv":140,"pvValid":34,"likeCount":4}],
 "videos":[{"date":"2026-12-26","pv":273,"pvValid":26,"commentCount":6}],
 "fans":[{"date":"2026-12-26","totalFans":0}]
 }`
	var raw shResults
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	got, err := raw.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Works) != 2 || len(got.Fans) != 1 || got.Followers != -1 {
		t.Fatalf("snapshot=%+v", got)
	}
	v, a := got.Works[0], got.Works[1]
	if v.Kind != "video" || v.Metrics.Views != 0 || v.Metrics.Likes != 3 || v.ID != "11" {
		t.Fatalf("video=%+v", v)
	}
	if a.Kind != "article" || a.Metrics.Views != 12 || a.Metrics.Shares != 2 {
		t.Fatalf("article=%+v", a)
	}
	g := got.Daily["2026-12-26"]
	if g.Views != 166 || g.Reads != 140 || g.Likes != 4 || g.Comments != 6 {
		t.Fatalf("daily=%+v", g)
	}
	raw.Works[0].PVValid = nil
	if _, err := raw.snapshot(); err == nil {
		t.Fatal("missing plays treated as zero")
	}
}

func TestStatsRegistration(t *testing.T) {
	for _, p := range All {
		if p.Stats == nil {
			t.Errorf("%s has no stats reader", p.Name)
		}
	}
}
