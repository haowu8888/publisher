package platforms

import (
	"strings"
	"testing"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

func TestBjhTopicHandling(t *testing.T) {
	rb := dayuTestBrowser(t)
	t.Run("removes only unmatched topic", func(t *testing.T) { checkBjhTopicRemoval(t, rb) })
	t.Run("handles only the expected dialog", func(t *testing.T) { checkBjhDialog(t, rb) })
}

func checkBjhTopicRemoval(t *testing.T, rb *rod.Browser) {
	t.Helper()
	page, err := rb.Page(proto.TargetCreateTarget{})
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	const mount = `()=>{
  document.body.innerHTML='<div id=editor contenteditable=true>AI 新闻日报 <span contenteditable=false>\u200b#周榜挑战赛</span><span>\u200b\u00a0#AI日报</span></div>';
 }`
	if _, err := page.Eval(mount); err != nil {
		t.Fatal(err)
	}
	editor, err := page.Element("#editor")
	if err != nil {
		t.Fatal(err)
	}
	const before = "AI 新闻日报 #周榜挑战赛"
	if err := removeBjhUnmatched(page, editor, before, " #AI日报"); err != nil {
		t.Fatal(err)
	}
	final, err := editor.Eval(`()=>this.innerHTML`)
	if err != nil || strings.Contains(final.Value.Str(), "#AI日报") || !strings.Contains(final.Value.Str(), "#周榜挑战赛") {
		t.Fatalf("editor=%v error=%v", final, err)
	}
}

func checkBjhDialog(t *testing.T, rb *rod.Browser) {
	t.Helper()
	page, err := rb.Page(proto.TargetCreateTarget{})
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	if _, err := page.Eval(`()=>{
 document.body.innerHTML='<button id=other>不处理</button><section id=warning>作品描述中存在未匹配的话题/@内容'+
 '<button id=keep>不处理</button><button>自动匹配</button></section>';
 window.clicks=[];
 document.querySelectorAll("button").forEach(b=>b.onclick=()=>window.clicks.push(b.id));
 }`); err != nil {
		t.Fatal(err)
	}
	handled := false
	for range 2 {
		if err := bjhTopicWarning(page, &handled); err != nil {
			t.Fatal(err)
		}
	}
	got, err := page.Eval(`()=>window.clicks.join(",")`)
	if err != nil || !handled || got.Value.Str() != "keep" {
		t.Fatalf("clicks=%v handled=%t err=%v", got, handled, err)
	}
}
