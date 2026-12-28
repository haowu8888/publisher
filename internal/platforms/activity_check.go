package platforms

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"publisher/internal/activity"
	"publisher/internal/browser"
)

func verifyBjhActivity(ctx context.Context, b *browser.Browser, a activity.Campaign) error {
	body, err := readBjhActivity(ctx, b, a)
	if err != nil {
		return err
	}
	latest, err := verifiedBjhRules(body, a)
	if err != nil {
		return err
	}
	if latest.Aspect != a.Aspect || latest.MinSeconds != a.MinSeconds || latest.MaxSeconds != a.MaxSeconds {
		return errors.New("活动的画幅或时长要求已更新，刷新后重新匹配")
	}
	return nil
}

func readBjhActivity(ctx context.Context, b *browser.Browser, a activity.Campaign) (string, error) {
	if !EnrollmentURL(a) {
		return "", errors.New("百家号活动地址异常")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	page, err := statsPage(ctx, b, a.Link)
	if err != nil {
		return "", err
	}
	defer page.Close()
	if Get("baijiahao").pageRedirectedToLogin(page) {
		return "", ErrNotLoggedIn
	}
	res, err := page.Eval(`async (topic)=>{
  const end=Date.now()+10000;
  const ruleStart=/活动介绍|参与方式|活动要求|作品要求/;
  while(Date.now()<end){
    const text=document.body.innerText;
    const start=text.search(ruleStart);
    if(start>=0 && text.includes(topic) && /话题|投稿/.test(text.slice(start)))return text.trim();
    await new Promise(r=>setTimeout(r,250));
  }
  return "";
 }`, a.Topic)
	if err != nil {
		return "", err
	}
	body := res.Value.Str()
	if body == "" {
		return "", errors.New("官方活动详情未加载完整")
	}
	return body, nil
}

func readBjhRuleDetails(ctx context.Context, b *browser.Browser, items []activity.Campaign) []activity.Campaign {
	result := slices.Clone(items)
	var workers sync.WaitGroup
	const concurrentDetails = 3
	for batch := range slices.Chunk(result, concurrentDetails) {
		if ctx.Err() != nil {
			break
		}
		for i := range batch {
			a := batch[i]
			if a.Method != "topic" || a.Blocked != "" || !a.Active(time.Now().Unix()) {
				continue
			}
			workers.Go(func() {
				body, err := readBjhActivity(ctx, b, a)
				if err == nil {
					const maxRuleRunes = 4800
					chars := []rune(body)
					a.Rules = string(chars[:min(len(chars), maxRuleRunes)])
					a, err = verifiedBjhRules(body, a)
				}
				if err != nil {
					a.RuleNote = err.Error()
				}
				a.RulesChecked = true
				batch[i] = a
			})
		}
		workers.Wait()
	}
	return result
}

var (
	bjhRuleSpace   = regexp.MustCompile(`\s+`)
	bjhTopicAction = regexp.MustCompile(`(?:携带|添加|带上|带指定|带)(?:该|本|指定|活动|任务|相关)*话题[#＃]([^#＃！。，“”、；:：]{1,40})`)
	bjhExtraRules  = []struct {
		description string
		match       *regexp.Regexp
	}{
		{"活动已关闭", regexp.MustCompile(`(?:活动|征集|投稿|报名)(?:已结束|已截止)|名额已满`)},
		{"需要通过外部表单投稿", regexp.MustCompile(`(?:投稿|报名)(?:链接|表单)[：:]|(?:填写|提交)(?:报名|投稿)表单`)},
		{"账号暂不符合资格", regexp.MustCompile(`无参与资格|不符合参与条件|暂不具备参与资格`)},
		{"要求先报名或领任务", regexp.MustCompile(`(?:必须|需要|需提前|请先)(?:先|提前)?(?:完成)?(?:报名|领取任务)|(?:报名|领取任务)后(?:方可|才能|再)(?:投稿|发布)`)},
		{"指定工具或指定投稿端", regexp.MustCompile(`(?:使用|通过)(?:度加AI|指定工具)制作作品|投稿时选择「[^」]+」活动|(?:百家号电脑端|电脑端投稿)无效`)},
		{"要求独家投稿或授权", regexp.MustCompile(`(?:要求|须为|必须|仅限|需要|需)(?:平台)?独家(?:投稿|发布|授权|合作|签约)|(?:独家授权|转授权|排他授权|签署协议|签订合同)`)},
		{"要求原创或首发", regexp.MustCompile(`(?:仅限|必须|须为|需为)(?:平台)?(?:原创|首发)|(?:须|需|必须)(?:在|于)百家号首发`)},
		{"要求指定画幅或时长", regexp.MustCompile(`(?:仅限|必须|须为|需为)(?:横屏|竖屏)|(?:横屏|竖屏)视频(?:才能|方可)|(?:投稿|参赛)?(?:作品|视频)?时长(?:须|应|必须|为|要求|[：:])*(?:至少|至多|不低于|不少于|不得超过|不超过|[≥≤<>＜＞])`)},
		{"需要付费或保证金", regexp.MustCompile(`(?:报名费为|必须付费|须付费|支付报名费|缴纳押金|缴纳保证金)`)},
	}
)

func checkBjhRules(body string, a activity.Campaign) error {
	_, err := verifiedBjhRules(body, a)
	return err
}

var bjhRuleSectionStart = regexp.MustCompile(`活动介绍|参与方式|活动要求|作品要求`)

func verifiedBjhRules(body string, a activity.Campaign) (activity.Campaign, error) {
	s := bjhRuleSpace.ReplaceAllString(body, "")
	topic := strings.ToLower(strings.ReplaceAll(s, "＃", "#"))
	wantTopic := strings.ToLower(a.Topic)
	if !strings.Contains(strings.ToLower(s), strings.ToLower(bjhRuleSpace.ReplaceAllString(a.Name, ""))) || !strings.Contains(topic, "#"+wantTopic) {
		return a, errors.New("活动详情里的名称或话题与活动库不一致")
	}
	scope := s
	if loc := bjhRuleSectionStart.FindStringIndex(s); loc != nil {
		scope = s[loc[0]:]
	}
	media, remaining, err := bxMediaRules(scope)
	if err != nil {
		return a, err
	}
	a.MinSeconds, a.MaxSeconds, a.Aspect = media.MinSeconds, media.MaxSeconds, media.Aspect
	for _, rule := range bjhExtraRules {
		if hit := rule.match.FindString(remaining); hit != "" {
			return a, fmt.Errorf("%s（官方页面写有「%s」）", rule.description, hit)
		}
	}
	for _, line := range strings.FieldsFunc(body, func(r rune) bool { return strings.ContainsRune("\n。！；", r) }) {
		line = bjhRuleSpace.ReplaceAllString(line, "")
		if strings.Contains(strings.ToLower(strings.ReplaceAll(line, "＃", "#")), "发布时添加活动话题#"+wantTopic+"#") {
			return a, nil
		}
		for _, m := range bjhTopicAction.FindAllStringSubmatch(line, -1) {
			if strings.EqualFold(m[1], a.Topic) {
				return a, nil
			}
		}
	}
	return a, fmt.Errorf("活动详情未写明带 #%s 发布即可投稿", a.Topic)
}
