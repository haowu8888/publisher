package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"publisher/internal/stats"
	"publisher/internal/store"
)

func TestMatcher(t *testing.T) {
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.Local)
	materials := []store.Material{
		{ID: "news", Title: "AI 日报：黄仁勋 138 次「不记得」，ChatGPT 广告 30 亿只算一天！", Published: map[string]time.Time{"xiaohongshu": at, "douyin": at}},
		{ID: "art", Title: "谷歌实时语音大升级：0.39秒就开口", Published: map[string]time.Time{"douyin": at.Add(-4 * time.Hour)}},
		{ID: "unsent", Title: "英国 AI 安全研究所：AI 已经比人类专家更会说服人！"},
	}
	match := matcher(materials)
	for _, c := range []struct {
		w    stats.Work
		want string
	}{
		// A platform's title cut short.
		{stats.Work{Platform: "xiaohongshu", Title: "AI 日报：黄仁勋 138 次「不记得」", PublishedAt: at.Add(2 * time.Minute)}, "news"},
		// No title: the text starts with it.
		{stats.Work{Platform: "douyin", Title: "谷歌实时语音大升级：0.39秒就开口。12月2日…", Text: "谷歌实时语音大升级：0.39秒就开口。12月2日", PublishedAt: at.Add(-4 * time.Hour)}, "art"},
		// Not published to that platform.
		{stats.Work{Platform: "kuaishou", Title: "AI 日报：黄仁勋 138 次「不记得」", PublishedAt: at}, ""},
		// Published too long before.
		{stats.Work{Platform: "xiaohongshu", Title: "AI 日报：黄仁勋 138 次「不记得」", PublishedAt: at.AddDate(0, 0, -10)}, ""},
		{stats.Work{Platform: "douyin", Title: "英国 AI 安全研究所：AI 已经比人类专家更会说服人！", PublishedAt: at}, ""},
	} {
		if got := match(c.w); got != c.want {
			t.Errorf("match(%q on %s) = %q, want %q", c.w.Title, c.w.Platform, got, c.want)
		}
	}
}

func TestGroupWorks(t *testing.T) {
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.Local)
	w := func(platform, title string, d time.Duration) *stats.Work {
		return &stats.Work{Platform: platform, ID: platform + title, Title: title, Kind: "video", PublishedAt: at.Add(d)}
	}
	groups := groupWorks([]*stats.Work{
		w("bilibili", "AI 日报：黄仁勋 138 次「不记得」", 0),
		w("kuaishou", "AI 日报：黄仁勋 138 次「不记得」，ChatGPT 广告 30 亿只算一天！", time.Minute),
		w("weixin-channels", "AI 日报：黄仁勋 138", 2*time.Minute),
		// Another day's 日报 starts alike only in its first letters.
		w("bilibili", "AI 日报：加州拟立法管失控模型", -24*time.Hour),
		// The same title, a week before, is another video.
		w("kuaishou", "AI 日报：黄仁勋 138 次「不记得」", -7*24*time.Hour),
	}, nil)
	if len(groups) != 3 {
		t.Fatalf("got %d groups: %+v", len(groups), groups)
	}
	if g := groups[0]; len(g.Works) != 3 || g.Title != "AI 日报：黄仁勋 138 次「不记得」，ChatGPT 广告 30 亿只算一天！" {
		t.Fatalf("first group = %+v", g)
	}
}

func TestPush(t *testing.T) {
	var got struct {
		Platforms []PlatformStats `json:"platforms"`
		Groups    []WorkGroup     `json:"groups"`
	}
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/api/push" || auth != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"推送令牌不对"}`))
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
	}))
	defer srv.Close()
	info := StatsInfo{Platforms: []PlatformStats{{ID: "douyin", Name: "抖音"}}, Groups: []WorkGroup{{Title: "t", Works: map[string]stats.Work{}}}}

	if err := push(store.Radar{URL: srv.URL + "/", Token: "tok"}, info); err != nil {
		t.Fatal(err)
	}
	if len(got.Platforms) != 1 || got.Platforms[0].Name != "抖音" || len(got.Groups) != 1 {
		t.Fatalf("pushed %+v", got)
	}
	if err := push(store.Radar{URL: srv.URL, Token: "bad"}, info); err == nil || !strings.Contains(err.Error(), "推送令牌不对") {
		t.Fatalf("bad token: %v", err)
	}
	// No site set: nothing to do.
	if err := push(store.Radar{}, info); err != nil {
		t.Fatal(err)
	}
}
