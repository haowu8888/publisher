package platforms

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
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
	res, err := page.Timeout(15*time.Second).Eval(`async (topic)=>{
		const deadline=Date.now()+10000;
		const ready=()=>document.body.innerText.includes(topic) &&
			/活动介绍|活动详情|参与方式/.test(document.body.innerText);
		while(!ready() && Date.now()<deadline)await new Promise(r=>setTimeout(r,250));
		return document.body.innerText;
	}`, a.Topic)
	if err != nil {
		return err
	}
	return checkBjhRules(res.Value.Str(), a)
}

var (
	bjhRuleSpace   = regexp.MustCompile(`\s+`)
	bjhTopicAction = regexp.MustCompile(`(?:携带|添加|带上|带指定|带)(?:该|本|指定|活动|任务|相关)*话题[#＃]([^#＃！。，“”、；:：]{1,40})`)
	bjhExtraRules  = []struct {
		description string
		match       *regexp.Regexp
	}{
		{"活动已关闭", regexp.MustCompile(`(?:活动|征集|投稿|报名)(?:已结束|已截止)|名额已满`)},
		{"账号暂不符合资格", regexp.MustCompile(`无参与资格|不符合参与条件|暂不具备参与资格`)},
		{"要求先报名或领任务", regexp.MustCompile(`(?:必须|需要|需提前|请先)(?:先|提前)?(?:完成)?(?:报名|领取任务)|(?:报名|领取任务)后(?:方可|才能|再)(?:投稿|发布)`)},
		{"要求独家投稿或授权", regexp.MustCompile(`(?:要求|须为|必须|仅限|需要|需)(?:平台)?独家(?:投稿|发布|授权|合作|签约)|(?:独家授权|转授权|排他授权|签署协议|签订合同)`)},
		{"要求原创或首发", regexp.MustCompile(`(?:仅限|必须|须为|需为)(?:平台)?(?:原创|首发)|(?:须|需|必须)(?:在|于)百家号首发`)},
		{"要求指定画幅或时长", regexp.MustCompile(`(?:仅限|必须|须为|需为)(?:横屏|竖屏)|(?:横屏|竖屏)视频(?:才能|方可)|(?:投稿|参赛)?(?:作品|视频)?时长(?:至少|至多|不低于|不少于|不得超过|不超过|[≥≤>＜])`)},
		{"需要付费或保证金", regexp.MustCompile(`(?:报名费为|必须付费|须付费|支付报名费|缴纳押金|缴纳保证金)`)},
	}
)

func checkBjhRules(body string, a activity.Campaign) error {
	s := bjhRuleSpace.ReplaceAllString(body, "")
	topic := strings.ReplaceAll(s, "＃", "#")
	if !strings.Contains(s, bjhRuleSpace.ReplaceAllString(a.Name, "")) || !strings.Contains(topic, "#"+a.Topic) {
		return errors.New("活动详情里的名称或话题与活动库不一致")
	}
	for _, rule := range bjhExtraRules {
		if hit := rule.match.FindString(s); hit != "" {
			return fmt.Errorf("%s（官方页面写有「%s」）", rule.description, hit)
		}
	}
	for _, line := range strings.FieldsFunc(body, func(r rune) bool { return strings.ContainsRune("\n。！；", r) }) {
		line = bjhRuleSpace.ReplaceAllString(line, "")
		if strings.Contains(line, "发布时添加活动话题#"+a.Topic+"#") {
			return nil
		}
		for _, m := range bjhTopicAction.FindAllStringSubmatch(line, -1) {
			if m[1] == a.Topic {
				return nil
			}
		}
	}
	return fmt.Errorf("活动详情未写明带 #%s 发布即可投稿", a.Topic)
}
