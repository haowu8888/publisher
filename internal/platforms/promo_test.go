package platforms

import (
	"strings"
	"testing"
	"unicode/utf8"

	"publisher/internal/store"
)

const promoLine = "视频里提到的 AI 工具，可以在 Haowu 通行证里试用，输入口令 DY 领免费额度。"

// TestAddPromoVideo puts the line after a video's description, cutting a
// description too long for the platform so the line stays whole.
func TestAddPromoVideo(t *testing.T) {
	m := store.Material{Kind: store.KindVideo, Title: "标题", Description: "简介第一句。", Tags: []string{"AI"}}
	got, ok := Get("bilibili").AddPromo(m, promoLine)
	if !ok || got.Description != "简介第一句。\n\n"+promoLine {
		t.Fatalf("bilibili = %v %q", ok, got.Description)
	}
	if m.Description != "简介第一句。" {
		t.Fatal("changed the caller's material")
	}
	// Douyin keeps 1000 characters, less its tags'.
	m.Description = strings.Repeat("长", 1200)
	got, ok = Get("douyin").AddPromo(m, promoLine)
	if !ok || !strings.HasSuffix(got.Description, promoLine) {
		t.Fatalf("douyin = %v", ok)
	}
	if n := utf8.RuneCountInString(douyinLimits.fitText(got.Description, m.Tags)); !strings.HasSuffix(douyinLimits.fitText(got.Description, m.Tags), promoLine) || n > 1000 {
		t.Fatalf("douyin's own cut drops the line (%d)", n)
	}
	// Kuaishou puts the title in the text too.
	got, _ = Get("kuaishou").AddPromo(m, promoLine)
	if n := utf8.RuneCountInString(m.Title + "\n" + got.Description); n > kuaishouLimits.textRoom(m.Tags) {
		t.Fatalf("kuaishou text %d over", n)
	}
	// Baijiahao's and NetEase's videos have no description.
	for _, id := range []string{"baijiahao", "netease"} {
		if _, ok := Get(id).AddPromo(m, promoLine); ok {
			t.Errorf("%s took a line", id)
		}
	}
	// A line longer than the room is left out, not cut.
	if _, ok := Get("dayu").AddPromo(m, strings.Repeat("字", 300)); ok {
		t.Fatal("dayu took a line longer than its description")
	}
}

// TestAddPromoArticle ends an article's body with the line, or, on a
// picture post whose text would be cut, makes the text a cut description
// ending with it.
func TestAddPromoArticle(t *testing.T) {
	m := store.Material{Kind: store.KindArticle, Title: "文章", Body: "第一段。\n\n第二段。\n"}
	got, ok := Get("zhihu").AddPromo(m, promoLine)
	if !ok || got.Body != "第一段。\n\n第二段。\n\n"+promoLine+"\n" || got.Description != "" {
		t.Fatalf("zhihu = %q / %q", got.Body, got.Description)
	}
	got, _ = Get("xiaohongshu").AddPromo(m, promoLine)
	if !strings.HasSuffix(strings.TrimSpace(got.Body), promoLine) {
		t.Fatalf("short note body = %q", got.Body)
	}
	m.Body = strings.Repeat("很长的一段正文。", 200)
	got, ok = Get("xiaohongshu").AddPromo(m, promoLine)
	if !ok || got.Body != m.Body || !strings.HasSuffix(got.Description, "\n"+promoLine) {
		t.Fatalf("long note = %v body changed %v desc %q", ok, got.Body != m.Body, got.Description[max(0, len(got.Description)-80):])
	}
	if n := utf8.RuneCountInString(xhsLimits.fitText(got.Description, m.Tags)); !strings.HasSuffix(xhsLimits.fitText(got.Description, m.Tags), promoLine) {
		t.Fatalf("xhs cut drops the line (%d)", n)
	}
}
