package activity

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"publisher/internal/store"
)

const Off = "off"

type Plan struct {
	Offer    Campaign
	Required bool
	Score    int
	Note     string
	Selected bool
}

type Request struct {
	Video     store.Material
	Platform  string
	Platforms []string
	Now       time.Time
}

func (c Catalog) Plan(r Request) *Plan {
	if r.Video.Kind != store.KindVideo {
		return nil
	}
	choice := r.Video.Activities[r.Platform]
	if choice == Off || c.Ignored[choice] {
		return nil
	}
	if choice != "" {
		for _, a := range c.Items {
			if a.ID == choice && a.Platform == r.Platform {
				return &Plan{Offer: a, Required: true, Note: c.issue(a, r)}
			}
		}
		return &Plan{Required: true, Note: "指定活动已下架，请重新选择"}
	}
	if !c.Policy.Enabled || !slices.Contains(r.Platforms, r.Platform) {
		return nil
	}
	items := candidatesAt(c, r.Platforms, r.Now.Unix())
	rank := c.Matches[r.Video.ID]
	if rank.Fingerprint != Version(Summary(r.Video), items) {
		return nil
	}
	return c.best(r, rank.Matches)
}

func (c Catalog) best(r Request, matches []Match) *Plan {
	var skip *Plan
	for _, m := range matches {
		if m.Score < c.Policy.Auto || c.Ignored[m.ID] {
			continue
		}
		i := slices.IndexFunc(c.Items, func(a Campaign) bool { return a.ID == m.ID && a.Platform == r.Platform })
		if i < 0 {
			continue
		}
		a := c.Items[i]
		p := &Plan{Offer: a, Score: m.Score, Note: c.issue(a, r)}
		if p.Note == "" {
			return p
		}
		if skip == nil {
			skip = p
		}
	}
	return skip
}

func (c Catalog) issue(a Campaign, r Request) string {
	if slices.ContainsFunc(c.Entries, func(e Entry) bool {
		return e.Campaign == a.ID && e.Material == r.Video.ID && (e.Status == "confirmed" || e.Status == "submitted" || e.Status == "linked")
	}) {
		return "该视频已投过此活动"
	}
	if !slices.Contains(r.Platforms, r.Platform) {
		return "定时发布未勾选该平台"
	}
	if !a.Active(r.Now.Unix()) {
		return "活动未开始或已截止"
	}
	if a.Blocked != "" {
		return a.Blocked
	}
	if a.Remaining != nil && *a.Remaining <= 0 {
		return "参与名额已用完"
	}
	if !a.Custom {
		src := c.Sources[r.Platform]
		if src.Error != "" || r.Now.Sub(time.Unix(src.Checked, 0)) > Day {
			return "活动信息待刷新"
		}
	}
	if a.End == 0 {
		return "截止日期待核实"
	}
	if a.Method == "link" && a.VideoURL() == "" {
		return "缺少官方投稿链接"
	}
	if a.Platform == "xiaohongshu" && a.Method == "link" && !a.Custom {
		return "请先核对活动详情中的视频投稿要求"
	}
	if a.Method != "link" && !(a.Platform == "baijiahao" && a.Method == "topic") && !a.Custom {
		return "请先确认活动规则及报名要求"
	}
	if a.Topic == "" || !topicName.MatchString(a.Topic) {
		return "未确认指定话题"
	}
	if a.Original && (r.Video.Statement == "含AI生成内容" || r.Video.Activities[r.Platform] != a.ID) {
		return "原创要求需人工确认"
	}
	return ""
}

func (p Plan) Tags(tags []string) []string {
	out := []string{p.Offer.Topic}
	for _, tag := range tags {
		if !strings.EqualFold(strings.Trim(tag, "#"), p.Offer.Topic) {
			out = append(out, tag)
		}
	}
	return out
}

func (p Plan) Describe() string {
	if p.Note != "" {
		return fmt.Sprintf("活动「%s」未关联：%s", p.Offer.Name, p.Note)
	}
	if p.Required {
		return "指定活动：" + p.Offer.Name
	}
	return fmt.Sprintf("活动匹配 %d%%：%s", p.Score, p.Offer.Name)
}
