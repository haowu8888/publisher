package promo

import (
	"strings"
	"testing"

	"publisher/internal/platforms"
	"publisher/internal/store"
)

func TestLineTurnsAndCodes(t *testing.T) {
	cfg := store.Promo{On: true, Codes: map[string]string{"douyin": "抖音粉丝"}}
	a, err := Line(cfg, store.KindVideo, "xiaohongshu", 0)
	if err != nil || !strings.Contains(a, "「XHS」") {
		t.Fatalf("xhs = %q %v", a, err)
	}
	b, _ := Line(cfg, store.KindVideo, "xiaohongshu", 1)
	c, _ := Line(cfg, store.KindVideo, "xiaohongshu", 2)
	if a == b || a != c {
		t.Fatalf("lines do not take turns: %q %q %q", a, b, c)
	}
	if d, _ := Line(cfg, store.KindArticle, "douyin", 0); !strings.Contains(d, "抖音粉丝") || !strings.Contains(d, "文章") {
		t.Fatalf("douyin article = %q", d)
	}
}

func TestEnabled(t *testing.T) {
	if Enabled(store.Promo{}, "douyin") {
		t.Fatal("on by default")
	}
	on := store.Promo{On: true}
	if !Enabled(on, "douyin") || Enabled(on, "youtube") {
		t.Fatal("default platforms")
	}
	on.Platforms = map[string]bool{"youtube": true, "xiaohongshu": false}
	if !Enabled(on, "youtube") || Enabled(on, "xiaohongshu") || !Enabled(on, "douyin") {
		t.Fatal("platform switch")
	}
}

// TestApply adds the line once, leaves out the platforms switched off,
// and refuses a line with a red-line word.
func TestApply(t *testing.T) {
	cfg := store.Promo{On: true, Platforms: map[string]bool{"kuaishou": false}}
	m := store.Material{ID: "m", Kind: store.KindVideo, Title: "t", Description: "简介。"}
	dy := platforms.Get("douyin")
	got, note := Apply(cfg, m, dy, 0)
	if strings.Count(got.Description, "「DY」") != 1 || !strings.Contains(note, "DY") {
		t.Fatalf("douyin = %q (%s)", got.Description, note)
	}
	// A material that already carries the line (written in by hand, or
	// put through twice) keeps one.
	again, _ := Apply(cfg, got, dy, 0)
	if again.Description != got.Description {
		t.Fatalf("added twice: %q", again.Description)
	}
	if got, note := Apply(cfg, m, platforms.Get("kuaishou"), 0); got.Description != m.Description || note != "" {
		t.Fatal("platform switched off got a line")
	}
	if got, _ := Apply(store.Promo{}, m, dy, 0); got.Description != m.Description {
		t.Fatal("added while off")
	}
	bad := store.Promo{On: true, Video: []string{"想要资料加微信 abc，口令 {口令}"}}
	got, note = Apply(bad, m, dy, 0)
	if got.Description != m.Description || !strings.Contains(note, "违禁") || !strings.Contains(note, "加微信") {
		t.Fatalf("red line = %q (%s)", got.Description, note)
	}
	if got, note := Apply(cfg, m, platforms.Get("baijiahao"), 0); got.Description != m.Description || !strings.Contains(note, "没有放引流语") {
		t.Fatalf("baijiahao = %q (%s)", got.Description, note)
	}
}

func TestClean(t *testing.T) {
	old := store.Promo{PassToken: "secret"}
	p, err := Clean(store.Promo{On: true, Video: append([]string{}, DefaultVideo...), Article: []string{"  自己的 {口令} ", ""}, Codes: map[string]string{"douyin": "DY", "xiaohongshu": "红薯"}, PassURL: "https://pass.haowu.fun/"}, old)
	if err != nil {
		t.Fatal(err)
	}
	if p.PassToken != "secret" || p.Video != nil || len(p.Article) != 1 || p.Article[0] != "自己的 {口令}" || p.PassURL != "" || len(p.Codes) != 1 || p.Codes["xiaohongshu"] != "红薯" {
		t.Fatalf("clean = %+v", p)
	}
	if Public(p).PassToken != "" || !Public(p).HasToken {
		t.Fatal("token goes to the page")
	}
	for _, in := range []store.Promo{
		{Codes: map[string]string{"douyin": "XHS"}},
		{Codes: map[string]string{"douyin": "a b"}},
		{Codes: map[string]string{"douyin": "x"}},
		{Video: []string{"翻墙教程看口令 {口令}"}},
		{PassURL: "ftp://x"},
	} {
		if _, err := Clean(in, old); err == nil {
			t.Errorf("took %+v", in)
		}
	}
	if p, _ := Clean(store.Promo{Platforms: map[string]bool{"douyin": true, "kuaishou": false, "youtube": false, "nope": false}}, old); len(p.Platforms) != 1 || p.Platforms["kuaishou"] {
		t.Fatalf("switches = %v", p.Platforms)
	}
	if p, _ := Clean(store.Promo{PassToken: " new "}, old); p.PassToken != "new" {
		t.Fatal("new token")
	}
}
