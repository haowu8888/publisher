package platforms

import (
	"strings"
	"testing"

	"github.com/go-rod/rod/lib/proto"
)

func TestChannelActivitySelectsExactOrganizer(t *testing.T) {
	rb := dayuTestBrowser(t)
	page, err := rb.Page(proto.TargetCreateTarget{})
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	const mount = `()=>{
  const app=document.createElement("wujie-app");
  document.body.append(app);
  const root=app.attachShadow({mode:"open"});
  root.innerHTML='<div class="post-activity-wrap">'+
    '<div class="activity-display"><div class="activity-display-wrap"><span class="activity-name"></span></div></div>'+
    '<div class="activity-filter-wrap" style="display:none"><input placeholder="搜索活动" value="科普">'+
    '<button class="weui-desktop-search__btn"></button>'+
    '<div class="activity-item"><span class="creator-name">另一家 · </span><span class="name">科普</span></div>'+
    '<div class="activity-item"><span class="creator-name">科普协会 · </span><span class="name">科普</span></div></div></div>';
  const picker=root.querySelector(".activity-filter-wrap");
  root.querySelector(".activity-display-wrap").onclick=()=>picker.style.display=picker.style.display==="none"?"":"none";
  for(const item of root.querySelectorAll(".activity-item"))item.onclick=()=>{
    root.querySelector(".activity-name").textContent=item.textContent;
    picker.style.display="none";
  };
 }`
	if _, err := page.Eval(mount); err != nil {
		t.Fatal(err)
	}
	result, err := page.Eval(channelEventsScript, nil, channelEvent{Name: "科普", Organizer: "科普协会"})
	if err != nil || result.Value.Str() != "" {
		t.Fatalf("selection: %v %v", result, err)
	}
	selected, err := page.Eval(`()=>document.querySelector("wujie-app").shadowRoot.querySelector(".activity-name").textContent`)
	if err != nil || !strings.Contains(selected.Value.Str(), "科普协会") {
		t.Fatalf("unexpected selection: %v %v", selected, err)
	}
	// Searching an unmatched term when the list is empty must settle quickly without timing out.
	if _, err := page.Eval(`()=>{
  const root=document.querySelector("wujie-app").shadowRoot;
  root.querySelectorAll(".activity-item").forEach(el=>el.remove());
  root.querySelector("input").value="";
 }`); err != nil {
		t.Fatal(err)
	}
	empty, err := page.Eval(channelEventsScript, []string{"冷门不存在词"}, nil)
	if err != nil || empty.Value.Str() != "[]" {
		t.Fatalf("empty search should return []: got=%v err=%v", empty, err)
	}
}
