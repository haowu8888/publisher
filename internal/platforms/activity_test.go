package platforms

import (
	"github.com/go-rod/rod/lib/proto"
	"testing"
	"time"

	"publisher/internal/activity"
	"publisher/internal/browser"
)

func TestActivityFeeds(t *testing.T) {
	body := `{"data":{"list":[{"id":"1605745","task_name":"视频挑战","task_subtitle":"分享工具","start_time":1798041600,"remain_time":600,"has_perm":1,"article_type":["video"],"topic_list":[{"title":"知识分享"}]},{"id":"999","task_name":"文章征集","article_type":["news"],"has_perm":1}]}}`
	got, err := parseActivityFeed(ActivitySource("baijiahao"), []string{body})
	if err != nil || len(got) != 2 || got[0].Topic != "知识分享" || got[0].Method != "topic" || got[1].Blocked == "" {
		t.Fatalf("items=%+v err=%v", got, err)
	}
}
func TestCheckActivityForm(t *testing.T) {
	b := browser.NewHeadless(t.TempDir())
	defer b.Close()
	rb, err := b.Get()
	if err != nil {
		t.Fatal(err)
	}
	page, err := rb.Page(proto.TargetCreateTarget{})
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	_, err = page.Eval(`()=>document.body.innerHTML='<p id="editor">#不相关 <span>目标话题扩展</span></p>'`)
	if err != nil {
		t.Fatal(err)
	}
	j := Job{Activity: &activity.Plan{Required: true, Offer: activity.Campaign{Topic: "目标话题", End: time.Now().Add(time.Hour).Unix()}}, Report: func(string) {}}
	if err = j.checkActivity(page, "#editor"); err == nil {
		t.Fatal("similar topic accepted")
	}
	_, err = page.Eval(`()=>document.querySelector('#editor').innerHTML='<span contenteditable="false">#目标话题</span>'`)
	if err != nil {
		t.Fatal(err)
	}
	j.Activity.Note = ""
	if err = j.checkActivity(page, "#editor"); err != nil || !j.Activity.Selected {
		t.Fatalf("exact topic: %v", err)
	}
}
