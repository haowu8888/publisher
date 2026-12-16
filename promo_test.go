package main

import (
	"testing"
	"time"

	"publisher/internal/pass"
	"publisher/internal/platforms"
	"publisher/internal/stats"
	"publisher/internal/store"
)

func TestMatchCodes(t *testing.T) {
	cfg := store.Promo{Codes: map[string]string{"douyin": "DouYin"}}
	list := []*platforms.Platform{platforms.Get("douyin"), platforms.Get("xiaohongshu"), platforms.Get("kuaishou")}
	got := matchCodes(cfg, list, []pass.Promo{{Code: "douyin", Channel: "dy", Uses: 4, Active: true}, {Code: "XHS", Channel: "other", Uses: 1}})
	if len(got) != 3 || !got[0].Found || got[0].Uses != 4 || got[0].Error != "" {
		t.Fatalf("douyin = %+v", got[0])
	}
	if !got[1].Found || got[1].Active || got[1].Error == "" {
		t.Fatalf("xhs = %+v", got[1])
	}
	if got[2].Found || got[2].Code != "KS" {
		t.Fatalf("kuaishou = %+v", got[2])
	}
}

// TestWorkPerf sums a group's platforms that have views at 7 days.
func TestWorkPerf(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)
	g := WorkGroup{Title: "t", Kind: "video", PublishedAt: at, Works: map[string]stats.Work{
		"douyin":   {Marks: map[string]stats.Metrics{"7d": {Views: 300}}},
		"bilibili": {Marks: map[string]stats.Metrics{"7d": {Views: 200}, "1d": {Views: 50}}},
		"kuaishou": {Metrics: stats.Metrics{Views: 999}},
	}}
	p := workPerf(g)
	if !p.Has7d || p.Views7d != 500 || !p.Video || !p.PublishedAt.Equal(at) {
		t.Fatalf("perf = %+v", p)
	}
	g.Works = map[string]stats.Work{"douyin": {Metrics: stats.Metrics{Views: 9}}}
	if workPerf(g).Has7d {
		t.Fatal("no 7-day views")
	}
}
