package platforms

import (
	"context"
	"errors"
	"time"

	"publisher/internal/activity"
	"publisher/internal/browser"
)

func verifyBjhActivity(ctx context.Context, b *browser.Browser, a activity.Campaign) error {
	if !EnrollmentURL(a) {
		return errors.New("百家号活动地址异常")
	}
	page, err := statsPage(ctx, b, a.Link)
	if err != nil {
		return err
	}
	defer page.Close()
	res, err := page.Timeout(15*time.Second).Eval(`async (name,topic)=>{
  const deadline=Date.now()+10000;
  while(!document.body.innerText.includes("参与方式") && Date.now()<deadline)await new Promise(r=>setTimeout(r,250));
  const s=document.body.innerText.replace(/\s/g,"");
  if(!s.includes(name.replace(/\s/g,""))||!s.includes("#"+topic))return "未核实任务名称或话题";
  if(/已结束|已截止|无参与资格|名额已满|独家|签约|付费|领取任务|需报名|首发|时长|横屏|竖屏|仅限原创|转授权/.test(s))return "活动含额外条件，请人工核实";
  if(!/参与方式.{0,120}(携带|添加|带上|带指定).{0,24}话题/.test(s))return "未确认可以带话题投稿";
  return "";
 }`, a.Name, a.Topic)
	if err != nil {
		return err
	}
	if msg := res.Value.Str(); msg != "" {
		return errors.New(msg)
	}
	return nil
}
