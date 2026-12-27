package platforms

import (
	"strings"
	"testing"
	"time"

	"publisher/internal/activity"

	"github.com/go-rod/rod/lib/proto"
)

func TestBjhActivityExtraConditions(t *testing.T) {
	a := activity.Campaign{Name: "热爆趣创赛", Topic: "热爆趣创赛"}
	const intro = "热爆趣创赛\n带话题#热爆趣创赛#发表你对热点内容的独家解读，就有机会赢取奖励！"
	if err := checkBjhRules(intro, a); err != nil {
		t.Fatalf("editorial wording blocked ordinary entry: %v", err)
	}
	for rule, want := range map[string]string{
		"视频必须独家投稿":                              "独家投稿",
		"报名后方可投稿":                               "报名",
		"作品时长至少30秒":                             "时长至少",
		"仅限原创视频":                                "原创",
		"投稿链接：https://docs.qq.com/form/example": "外部表单",
	} {
		if err := checkBjhRules(intro+"\n"+rule, a); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", rule, err)
		}
	}
	if err := checkBjhRules("热爆趣创赛\n#热爆趣创赛", a); err == nil {
		t.Fatal("topic listed without a submission instruction")
	}
}

func TestActivityFeeds(t *testing.T) {
	body := `{"data":{"list":[{"id":"1605745","task_name":"视频挑战","task_subtitle":"分享工具","start_time":1798041600,"remain_time":600,"has_perm":1,"article_type":["video"],"topic_list":[{"title":"知识分享"}]},{"id":"999","task_name":"文章征集","article_type":["news"],"has_perm":1}]}}`
	got, err := parseActivityFeed(ActivitySource("baijiahao"), []string{body})
	if err != nil || len(got) != 2 || got[0].Topic != "知识分享" || got[0].Method != "topic" || got[1].Blocked == "" {
		t.Fatalf("items=%+v err=%v", got, err)
	}
}
func TestCheckActivityForm(t *testing.T) {
	rb := dayuTestBrowser(t)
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
