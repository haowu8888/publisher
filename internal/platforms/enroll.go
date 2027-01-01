package platforms

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"publisher/internal/activity"
	"publisher/internal/browser"
	"publisher/internal/store"

	"github.com/go-rod/rod"
)

// Enrollment is enabled only for an individually approved, free task on
// the platform's own site. Never follow a payment or terms dialog.
func Enroll(ctx context.Context, b *browser.Browser, plan activity.Plan, m store.Material, mode store.Mode) error {
	a := plan.Offer
	if a.Method == "link" && a.Platform == "xiaohongshu" {
		return verifyXhsActivity(ctx, b, a, xhsTarget(m))
	}
	if !a.Custom && a.Platform == "baijiahao" && a.Method == "topic" {
		return verifyBjhActivity(ctx, b, a)
	}
	if a.Method != "claim" && a.Method != "signup" {
		return nil
	}
	if !a.Custom || mode != store.ModeAuto {
		return errors.New("请在平台手动确认报名")
	}
	if !EnrollmentURL(a) {
		return errors.New("未确认的活动详情地址")
	}
	page, err := statsPage(ctx, b, a.Link)
	if err != nil {
		return err
	}
	defer page.Close()
	if err := sleep(ctx, 2*time.Second); err != nil {
		return err
	}
	action, done := "免费报名", "已报名"
	if a.Method == "claim" {
		action, done = "领取任务", "已领取"
	}
	res, err := page.Timeout(evalTimeout).Eval(enrollJS, a.Name, []string{action, done}, a.Link)
	if err != nil {
		return err
	}
	if msg := res.Value.Str(); msg != "" {
		return errors.New(msg)
	}
	return nil
}

func TopicSupported(platform string) bool {
	switch platform {
	case "bilibili", "douyin", "kuaishou", "xiaohongshu", "weixin-channels", "sohu", "sohuhao", "csdn", "baijiahao", "zhihu", "juejin":
		return true
	}
	return false
}

func TopicSupportedFor(platform string, kind store.Kind) bool {
	if kind == store.KindArticle {
		switch platform {
		case "xiaohongshu", "douyin", "kuaishou", "weixin-channels", "sohu", "sohuhao", "zhihu", "csdn", "juejin":
			return true
		}
		return false
	}
	if platform == "juejin" {
		return false
	}
	return kind == store.KindVideo && TopicSupported(platform)
}

func EnrollmentURL(a activity.Campaign) bool {
	if !activity.ValidURL(a.Link) {
		return false
	}
	u, _ := url.Parse(a.Link)
	origin, _ := url.Parse(ActivitySource(a.Platform).URL)
	return u.Host == origin.Host || a.Platform == "kuaishou" && u.Host == "cp.m.kuaishou.com"
}

const enrollJS = `async (name,[action,done],url) => {
 if(location.href!==new URL(url).href||!document.body.innerText.includes(name)) return "活动详情页与所选活动不一致";
 const has = word => document.body.innerText.split("\n").some(s=>s.trim()===word);
 if(has(done))return "";
 if(/签约|独家|付费|支付|保证金|[转再]授权|同意.*协议|商业合作|已截止|名额已满|无资格/.test(document.body.innerText))return "存在额外条款或资格要求，请手动核实";
 const buttons=[...document.querySelectorAll("button,[role=button]")].filter(b=>b.offsetWidth&&!b.disabled&&b.innerText.trim()===action);
 if(buttons.length!==1)return "没有找到唯一的"+action+"按钮";
 buttons[0].click();
 for(let i=0;i<20;i++){
  await new Promise(resolve=>setTimeout(resolve,250));
  if(has(done))return "";
 }
 return "未收到平台报名确认，请到活动详情核实";
}`

// Verify the selected topic inside the editor before its irreversible submit.
// This only proves the form selection. The activity center records acceptance separately.
func (j Job) checkActivity(page *rod.Page, selector string) error {
	p := j.Activity
	if p == nil || p.Note != "" {
		return nil
	}
	j.Report("核对活动话题：" + p.Offer.Topic)
	result, err := page.Timeout(evalTimeout).Eval(`(selector,tags)=>tags.filter(tag=>!(`+checkTopicJS+`)(selector,tag)).join("、")`, selector, p.Offer.RequiredTopics())
	if err == nil && result.Value.Str() == "" && p.Offer.Active(time.Now().Unix()) {
		p.Selected = true
		return nil
	}
	p.Note = "发布页未确认指定话题或活动已过期"
	if err == nil && result.Value.Str() != "" {
		p.Note = "发布页未确认话题：" + result.Value.Str()
	}
	if err != nil {
		p.Note = fmt.Sprintf("核对活动失败：%v", err)
	}
	if p.Required {
		return errors.New(p.Describe())
	}
	j.Report(p.Note + "，继续普通发布")
	return nil
}

const checkTopicJS = `(selector,tag)=>{
 const clean=s=>s.replace(/[\u200b#＃]/g,"").trim().toLowerCase();
 const target=clean(tag);
 const nodes=[document,` + chRoot + `].filter(Boolean).flatMap(root=>[...root.querySelectorAll(selector)]).filter(x=>x.getClientRects().length);
 return nodes.some(el=>[el,...el.querySelectorAll("span,a,[contenteditable=false]")].some(x=>
  clean(x.textContent)===target));
}`

func (j Job) activityTopic(tag string) bool {
	return j.Activity != nil && slices.ContainsFunc(j.Activity.Offer.RequiredTopics(), func(t string) bool { return strings.EqualFold(t, tag) })
}
