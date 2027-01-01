package activity

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"publisher/internal/store"
)

const Off = "off"

type Plan struct {
	Offer       Campaign
	Required    bool
	Score       int
	Note        string
	Selected    bool
	AddedTopics []string `json:"-"`
}

type Request struct {
	Video     store.Material
	Platform  string
	Platforms []string
	Now       time.Time
}

func (c Catalog) Plans(r Request) []Plan {
	if !slices.Contains(store.Kinds, r.Video.Kind) {
		return nil
	}
	choice := r.Video.Activities[r.Platform]
	if choice == Off || c.Ignored[choice] {
		return nil
	}
	if choice != "" {
		return []Plan{c.requiredPlan(r, choice)}
	}
	if !c.Policy.Enabled || !slices.Contains(r.Platforms, r.Platform) {
		return nil
	}
	rank := c.Matches[r.Video.ID]
	matches, _ := rank.Visible(Summary(r.Video), candidatesAt(c, r.Platforms, r.Video.Kind, r.Now))
	return c.rankedPlans(r, matches)
}

func (c Catalog) requiredPlan(r Request, id string) Plan {
	for _, a := range c.Items {
		if a.ID == id && a.Platform == r.Platform {
			return Plan{Offer: a, Required: true, Note: c.issue(a, r)}
		}
	}
	return Plan{Required: true, Note: "指定活动已下架，请重新选择"}
}

func (c Catalog) rankedPlans(r Request, matches []Match) []Plan {
	plans := []Plan{}
	for _, m := range matches {
		if c.Ignored[m.ID] {
			continue
		}
		i := slices.IndexFunc(c.Items, func(a Campaign) bool { return a.ID == m.ID && a.Platform == r.Platform })
		if i < 0 {
			continue
		}
		a := c.Items[i]
		if note := c.issue(a, r); note == "" {
			plans = append(plans, Plan{Offer: a, Score: m.Score})
		}
	}
	slices.SortStableFunc(plans, func(a, b Plan) int { return b.Score - a.Score })
	return plans
}

func (c Catalog) issue(a Campaign, r Request) string {
	if !a.Accepts(r.Video.Kind) {
		return "活动不接受这个素材类型"
	}
	if !slices.Contains(r.Platforms, a.Platform) {
		return "定时发布未勾选该平台"
	}
	if note := c.AvailabilityFor(a, r.Video.Kind, r.Now); note != "" {
		return note
	}
	if slices.ContainsFunc(c.Entries, func(e Entry) bool {
		return e.Campaign == a.ID && e.Material == r.Video.ID && (e.Status == "confirmed" || e.Status == "submitted" || e.Status == "linked")
	}) {
		if r.Video.Kind == store.KindArticle {
			return "该文章已投过此活动"
		}
		return "该视频已投过此活动"
	}
	if a.Original && (r.Video.Statement == "含AI生成内容" || r.Video.Activities[r.Platform] != a.ID) {
		return "原创要求需人工确认"
	}
	return ""
}

// AvailabilityFor checks campaign restrictions including material-kind support.
func (c Catalog) AvailabilityFor(a Campaign, kind store.Kind, now time.Time) string {
	if kind == store.KindArticle && a.Platform == "baijiahao" {
		return "百家号图文暂未接入自动带话题"
	}
	return c.Availability(a, now)
}

// Availability covers campaign restrictions that are independent of the video.
func (c Catalog) Availability(a Campaign, now time.Time) string {
	if c.Ignored[a.ID] {
		return "活动已隐藏"
	}
	if !a.Active(now.Unix()) {
		return "活动未开始或已截止"
	}
	if a.Blocked != "" {
		return a.Blocked
	}
	if a.Remaining != nil && *a.Remaining <= 0 {
		return "参与名额已用完"
	}
	if a.End == 0 && !a.OpenEnded {
		return "截止日期待核实"
	}
	if !a.PickerMethod() && (a.Topic == "" || !topicName.MatchString(a.Topic)) {
		return "未确认指定话题"
	}
	if a.Method == "link" && a.VideoURL() == "" {
		return "缺少官方投稿链接"
	}
	if a.Custom {
		return ""
	}
	return c.automaticIssue(a, now)
}

func (c Catalog) automaticIssue(a Campaign, now time.Time) string {
	if a.RuleNote != "" {
		return a.RuleNote
	}
	src := c.Sources[a.Platform]
	if src.Error != "" || src.Checked == 0 {
		return "活动信息待刷新"
	}
	if a.Platform == "weixin-channels" && a.Method == ChannelEvent && a.OfficialOpen {
		return ""
	}
	if a.Platform == "juejin" && a.Method == JuejinTheme && a.OfficialOpen {
		return ""
	}
	if a.Platform == "sohuhao" && a.Method == "topic" && a.RulesChecked {
		return ""
	}
	if a.Platform == "baijiahao" && a.Method == "topic" {
		if !a.RulesChecked {
			return "等待读取官方投稿规则"
		}
		return ""
	}
	if a.Platform == "xiaohongshu" && a.Method == "link" {
		if a.OfficialOpen && a.VideoURL() != "" {
			return ""
		}
		return "请先核对活动详情中的投稿要求"
	}
	return "请先确认活动规则及报名要求"
}

func (p Plan) Tags(tags []string) []string {
	if p.Offer.PickerMethod() {
		return slices.Clone(tags)
	}
	out := p.Offer.RequiredTopics()
	for _, tag := range tags {
		if !slices.ContainsFunc(out, func(t string) bool { return strings.EqualFold(strings.Trim(tag, "#"), t) }) {
			out = append(out, tag)
		}
	}
	return out
}

var requiredTopicClause = regexp.MustCompile(`(?:并|需|须|请|必须)带(?:上)?话题[ ：:]*((?:[#＃][\p{L}\p{N}_·-]+[#＃]?[ \t、，]*)+)`)
var hashtag = regexp.MustCompile(`[#＃]([\p{L}\p{N}_·-]+)`)

func (a Campaign) RequiredTopics() []string {
	out := []string{a.Topic}
	if a.Method == "link" && a.VideoURL() != "" {
		if u, err := url.Parse(a.PublishURL); err == nil {
			var official []struct {
				Name string `json:"name"`
			}
			if err = json.Unmarshal([]byte(u.Query().Get("topics")), &official); err == nil {
				for _, topic := range official {
					if topicName.MatchString(topic.Name) && !slices.Contains(out, topic.Name) {
						out = append(out, topic.Name)
					}
				}
			}
		}
	}
	if !a.Custom {
		return out
	}
	for _, clause := range requiredTopicClause.FindAllStringSubmatch(a.Rules, -1) {
		for _, k := range hashtag.FindAllStringSubmatch(clause[1], -1) {
			if topicName.MatchString(k[1]) && !slices.Contains(out, k[1]) {
				out = append(out, k[1])
			}
		}
	}
	return out
}

func (p Plan) Describe() string {
	if p.Note != "" {
		if p.Offer.Name == "" {
			return fmt.Sprintf("活动未关联：%s", p.Note)
		}
		return fmt.Sprintf("活动「%s」未关联：%s", p.Offer.Name, p.Note)
	}
	if p.Required {
		return "指定活动：" + p.Offer.Name
	}
	return "尝试参加活动：" + p.Offer.Name
}
