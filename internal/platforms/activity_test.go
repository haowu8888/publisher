package platforms

import (
	"slices"
	"strings"
	"testing"
	"time"

	"publisher/internal/activity"
	"publisher/internal/store"

	"github.com/go-rod/rod/lib/proto"
)

func TestBjhActivityExtraConditions(t *testing.T) {
	a := activity.Campaign{Name: "热爆趣创赛", Topic: "热爆趣创赛"}
	const intro = "热爆趣创赛\n带话题#热爆趣创赛#发表你对热点内容的独家解读，就有机会赢取奖励！"
	if err := checkBjhRules(intro, a); err != nil {
		t.Fatalf("editorial wording blocked ordinary entry: %v", err)
	}
	for rule, want := range map[string]string{
		"视频必须独家投稿": "独家投稿",
		"报名后方可投稿":  "报名",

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
	// Header/navigation text before the rule section should not falsely block, and English topic case should match.
	b := activity.Campaign{Name: "AI创作赛", Topic: "AI_Tech"}
	if err := checkBjhRules("首页 热门活动已结束\nAI创作赛\n活动介绍\n发布时添加活动话题 #ai_tech# 即可参与。", b); err != nil {
		t.Fatalf("header wording or topic case falsely blocked campaign: %v", err)
	}
}

func TestFitTitleZeroOrNegativeLimit(t *testing.T) {
	if got := fitTitle("测试标题", 0); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := fitTitle("测试标题", -5); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestActivityFeeds(t *testing.T) {
	body := `{"data":{"list":[
		{"id":"1605745","task_name":"视频挑战","task_subtitle":"分享工具","start_time":1798041600,"remain_time":600,"has_perm":1,"article_type":["video"],"topic_list":[{"title":"知识分享"}]},
		{"id":"999","task_name":"文章征集","article_type":["news"],"has_perm":1},
		{"id":"1000","task_name":"图文视频通吃","article_type":["video","news"],"has_perm":1},
		{"id":"1001","task_name":"纯动态","article_type":["dynamic"],"has_perm":1}
	]}}`
	got, err := parseActivityFeed(ActivitySource("baijiahao"), []string{body})
	if err != nil || len(got) != 4 {
		t.Fatalf("items=%+v err=%v", got, err)
	}
	if got[0].Topic != "知识分享" || got[0].Method != "topic" || !slices.Equal(got[0].Kinds, []store.Kind{store.KindVideo}) {
		t.Fatalf("video task=%+v", got[0])
	}
	if got[1].Blocked != "" || got[1].RuleNote == "" || !slices.Equal(got[1].Kinds, []store.Kind{store.KindArticle}) {
		t.Fatalf("article task=%+v", got[1])
	}
	if got[2].Blocked != "" || !got[2].Accepts(store.KindVideo) || !got[2].Accepts(store.KindArticle) {
		t.Fatalf("mixed task=%+v", got[2])
	}
	if got[3].Blocked == "" {
		t.Fatalf("unsupported task should be blocked: %+v", got[3])
	}
}

func TestBjhCampaignMediaRequirements(t *testing.T) {
	a := activity.Campaign{Name: "科技分享", Topic: "科技分享"}
	const intro = "科技分享\n发布时添加活动话题 #科技分享# 即可参与。"
	got, err := verifiedBjhRules(intro+"\n仅限竖屏视频，作品时长至少30秒，作品时长至多3分钟", a)
	if err != nil || got.MinSeconds != 30 || got.MaxSeconds != 180 || got.Aspect != "竖屏" {
		t.Fatalf("campaign=%+v, err=%v", got, err)
	}
	if _, err := verifiedBjhRules(intro+"\n使用度加AI制作作品，视频时长≥20秒", a); err == nil {
		t.Fatal("failed to enforce separate creation-tool requirement")
	}
}

func TestXhsOfficialOpenCampaign(t *testing.T) {
	const body = `{"data":{"activity_list":[{"activity_id":123,"activity_name":"技术分享","activity_status":1,"topic_infos":[{"name":"技术分享"}],"pc_post_link":"https://creator.xiaohongshu.com/publish/publish?activity_id=123"},{"activity_id":456,"activity_name":"已经结束","activity_status":2,"topic_infos":[{"name":"技术旧帖"}],"pc_post_link":"https://creator.xiaohongshu.com/publish/publish?activity_id=456"}]}}`
	items, err := parseActivityFeed(ActivitySource("xiaohongshu"), []string{body})
	if err != nil || len(items) != 2 {
		t.Fatalf("campaigns=%v err=%v", items, err)
	}
	if !items[0].OfficialOpen || !items[0].OpenEnded || items[0].VideoURL() == "" || items[1].Blocked == "" {
		t.Fatal(items)
	}
	if !items[0].Accepts(store.KindVideo) || !items[0].Accepts(store.KindArticle) {
		t.Fatalf("xiaohongshu official campaign should accept both video and article: %+v", items[0])
	}
	if !strings.Contains(items[0].PublishTargetURL("image"), "target=image") || !strings.Contains(items[0].PublishTargetURL("article"), "target=article") {
		t.Fatalf("unexpected publish target urls: image=%q article=%q", items[0].PublishTargetURL("image"), items[0].PublishTargetURL("article"))
	}
}

func TestXhsTargetAndArticleSupport(t *testing.T) {
	if got := xhsTarget(store.Material{Kind: store.KindVideo}); got != "video" {
		t.Fatalf("video target=%q", got)
	}
	if got := xhsTarget(store.Material{Kind: store.KindArticle, Images: []string{"a.png"}}); got != "image" {
		t.Fatalf("image target=%q", got)
	}
	if got := xhsTarget(store.Material{Kind: store.KindArticle}); got != "article" {
		t.Fatalf("article target=%q", got)
	}
	for _, p := range []string{"xiaohongshu", "douyin", "kuaishou", "weixin-channels", "sohu", "sohuhao", "zhihu", "csdn"} {
		if !TopicSupportedFor(p, store.KindArticle) {
			t.Fatalf("%s should support article campaigns", p)
		}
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
	_, err = page.Eval(`()=>document.querySelector('#editor').innerHTML='<span contenteditable="false">＃ai_tech</span>'`)
	if err != nil {
		t.Fatal(err)
	}
	j.Activity = &activity.Plan{Required: true, Offer: activity.Campaign{Topic: "AI_Tech", End: time.Now().Add(time.Hour).Unix()}}
	if err = j.checkActivity(page, "#editor"); err != nil || !j.Activity.Selected {
		t.Fatalf("case-insensitive full-width topic: %v", err)
	}
}
