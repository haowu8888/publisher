package platforms

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"publisher/internal/activity"
	"publisher/internal/browser"
	"publisher/internal/store"
)

//go:embed activities.js
var activityJS string

type activityPage struct{ url, match, note string }

var campaignPages = map[string]activityPage{
	"douyin":          {"https://creator.douyin.com/creator-micro/home", "/web/api/v2/creator/activity/pc/list", "创作首页活动日历"},
	"bilibili":        {"https://member.bilibili.com/platform/home", "", "创作中心热门活动，征稿入口需单独确认"},
	"kuaishou":        {"https://cp.kuaishou.com/creative/activity-calendar", "/rest/v2/creator/activity/pc/list", "活动中心推荐任务，领取条件以详情为准"},
	"xiaohongshu":     {"https://creator.xiaohongshu.com/new/events", "/api/galaxy/v2/creator/activity_center/list", "活动中心推荐，保留官方视频与图文投稿入口"},
	"baijiahao":       {"https://baijiahao.baidu.com/builder/rc/home", "/author/eco/tasksystem/getHomeTaskList", "热门任务，按任务支持的素材类型区分视频与图文"},
	"sohuhao":         {"https://mp.sohu.com/mpfe/v4/activityCenter/activity/center", "", "进行中的活动，按征集内容区分视频与图文"},
	"zhihu":           {"https://www.zhihu.com/creator/activity", "", "创作中心活动，需确认内容类型"},
	"iqiyi":           {"https://creator.iqiyi.com/compose/task", "", "话题活动，指定入口和授权条款需确认"},
	"csdn":            {"https://mp.csdn.net/", "", "创作活动，以征文为主"},
	"yidian":          {"https://mp.yidianzixun.com/#/Home", "", "首页创作打卡任务"},
	"dayu":            {"https://mp.dayu.com/dashboard/collect", "", "活动约稿"},
	"juejin":          {juejinTopicURL, "", "创作灵感中的创作话题与进行中活动，发布文章时自动选择对应创作话题"},
	"weixin-channels": {channelVideoForm, "", "从视频和图文发布页的「活动」搜索读取，发布时选择对应活动"},
	"sohu":            {"https://tv.sohu.com/s/center/index.html#/", "", "创作中心未提供活动列表，可添加指定话题"},
	"youtube":         {"https://studio.youtube.com/", "", "手动查看 Studio 中的定向邀请"},
}

func ActivitySource(id string) activity.Source {
	p := Get(id)
	if p == nil {
		return activity.Source{}
	}
	s, ok := campaignPages[id]
	if !ok {
		s = activityPage{url: p.HomeURL, note: "暂未接入活动列表"}
	}
	return activity.Source{Platform: id, Name: p.Name, URL: s.url, Note: s.note, CanRefresh: ScansActivities(id)}
}

func ScansActivities(id string) bool {
	_, ok := campaignPages[id]
	return ok && id != "sohu" && id != "youtube"
}

func ReadActivities(ctx context.Context, b *browser.Browser, id string) ([]activity.Campaign, error) {
	src := ActivitySource(id)
	if !ScansActivities(id) {
		return nil, fmt.Errorf("%s 需要手动登记", src.Name)
	}
	if id == "juejin" {
		return readJuejinActivities(ctx, b)
	}
	cfg := campaignPages[id]
	if cfg.match != "" {
		captureCtx := context.WithValue(ctx, statsPlatformKey{}, Get(id))
		got, err := capture(captureCtx, b, cfg.url, []string{cfg.match}, "", func(g map[string][]string) bool { return len(g[cfg.match]) > 0 })
		if err != nil {
			return nil, err
		}
		items, err := parseActivityFeed(src, got[cfg.match])
		if err == nil && id == "baijiahao" {
			items = readBjhRuleDetails(ctx, b, items)
		}
		return items, err
	}
	ctx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	page, err := statsPage(ctx, b, src.URL)
	if err != nil {
		return nil, err
	}
	defer page.Close()
	if Get(id).pageRedirectedToLogin(page) {
		return nil, ErrNotLoggedIn
	}
	res, err := page.Eval(activityJS, id)
	if err != nil {
		return nil, err
	}
	var items []activity.Campaign
	if err := json.Unmarshal([]byte(res.Value.Str()), &items); err != nil {
		return nil, err
	}
	return activity.Clean(items, src), nil
}

type feedItem struct {
	ID                                 json.Number
	Title, Name, Brief, DetailURL, URL string
	ActivityID                         json.Number             `json:"activity_id"`
	ActivityName                       string                  `json:"activity_name"`
	ActivityStatus                     int                     `json:"activity_status"`
	ActivityLink                       string                  `json:"activity_link"`
	ActivityReward                     string                  `json:"activity_reward"`
	Publish                            string                  `json:"pc_post_link"`
	Topics                             []struct{ Name string } `json:"topic_infos"`
	Start                              int64                   `json:"start_time"`
	End                                int64                   `json:"end_time"`
	BeginTime, EndTime, Number         int64
	TopGain                            string
	Unclaimed, Participated            bool
	ShowName                           string                   `json:"show_name"`
	ShowStart                          int64                    `json:"show_start_time"`
	ShowEnd                            int64                    `json:"show_end_time"`
	Online                             int64                    `json:"online_datetime"`
	Offline                            int64                    `json:"offline_datetime"`
	TaskName                           string                   `json:"task_name"`
	Subtitle                           string                   `json:"task_subtitle"`
	Reward                             string                   `json:"reward_description"`
	Types                              []string                 `json:"article_type"`
	TaskTopics                         []struct{ Title string } `json:"topic_list"`
	Remaining                          int64                    `json:"remain_time"`
	Permission                         int                      `json:"has_perm"`
	Participants                       int64                    `json:"participant_num"`
}

func parseActivityFeed(src activity.Source, bodies []string) ([]activity.Campaign, error) {
	if len(bodies) == 0 {
		return nil, fmt.Errorf("未读到%s活动列表，请检查登录状态", src.Name)
	}
	var out []activity.Campaign
	for _, body := range bodies {
		list, err := activityList(body, src.Platform)
		if err != nil {
			return nil, err
		}
		for _, item := range list {
			out = append(out, item.campaign(src.Platform))
		}
	}
	return activity.Clean(out, src), nil
}

func activityList(body, platform string) ([]feedItem, error) {
	var r struct {
		Data json.RawMessage
		List []feedItem
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		return nil, err
	}
	list := r.List
	switch platform {
	case "zhihu":
		if err := json.Unmarshal(r.Data, &list); err != nil {
			return nil, err
		}
	case "douyin":
	default:
		var d struct {
			List       []feedItem
			Activities []feedItem `json:"activity_list"`
		}
		if err := json.Unmarshal(r.Data, &d); err != nil {
			return nil, err
		}
		list = d.List
		if platform == "xiaohongshu" {
			list = d.Activities
		}
	}
	if list == nil {
		return nil, fmt.Errorf("活动列表缺失，请核对平台页面")
	}
	return list, nil
}

func (f feedItem) campaign(platform string) activity.Campaign {
	c := activity.Campaign{ID: f.ID.String(), Name: f.Title}
	both := []store.Kind{store.KindVideo, store.KindArticle}
	switch platform {
	case "douyin":
		c.ID, c.Name, c.Start, c.End = f.ActivityID.String(), f.ShowName, f.ShowStart, f.ShowEnd
		c.Rules = "请在活动管理中核对官方话题和投稿条件"
		c.Kinds = both
	case "xiaohongshu":
		c.ID, c.Name, c.Start, c.End = f.ActivityID.String(), f.ActivityName, f.Start/1000, f.End/1000
		c.Link, c.Reward, c.PublishURL = f.ActivityLink, f.ActivityReward, f.Publish
		c.Kinds = both
		if len(f.Topics) > 0 && c.PublishURL != "" {
			c.Topic = f.Topics[0].Name
			c.Method = "link"
			const activeXhsCampaign = 1
			c.OfficialOpen = f.ActivityStatus == activeXhsCampaign
			c.OpenEnded = c.OfficialOpen && c.End == 0
			if !c.OfficialOpen {
				c.Blocked = "平台未开放投稿"
			}
		}
	case "kuaishou":
		c.Start, c.End, c.Participants = f.BeginTime/1000, f.EndTime/1000, f.Number
		c.Reward, c.Link, c.Rules, c.Joined = f.TopGain, f.DetailURL, f.Brief, f.Participated
		c.Kinds = both
		if f.Unclaimed {
			c.Method = "claim"
		}
	case "baijiahao":
		return f.task()
	case "zhihu":
		c.Name, c.Link, c.ID = f.Name, f.URL, f.URL
		c.Start, c.End = f.Online, f.Offline
		c.Kinds = both
	}
	return c
}

func (f feedItem) task() activity.Campaign {
	c := activity.Campaign{ID: f.ID.String(), Name: f.TaskName, Start: f.Start, Participants: f.Participants, Rules: f.Subtitle, Reward: f.Reward}
	c.Link = "https://baijiahao.baidu.com/builder/bjh-activity/articlesTask?taskId=" + c.ID
	if f.Remaining > 0 {
		c.End = (time.Now().Unix() + f.Remaining) / 60 * 60
	}
	hasVideo := slices.ContainsFunc(f.Types, func(s string) bool { return strings.Contains(strings.ToLower(s), "video") })
	hasArticle := slices.ContainsFunc(f.Types, func(s string) bool {
		t := strings.ToLower(s)
		return t == "news" || t == "article" || strings.Contains(t, "image") || strings.Contains(t, "text")
	})
	switch {
	case hasVideo && hasArticle:
		c.Kinds = []store.Kind{store.KindVideo, store.KindArticle}
	case hasVideo:
		c.Kinds = []store.Kind{store.KindVideo}
	case hasArticle:
		c.Kinds = []store.Kind{store.KindArticle}
		c.RuleNote = "百家号图文暂未接入自动带话题"
	default:
		c.Blocked = "不支持当前素材类型"
	}
	if f.Permission != 1 {
		c.Blocked = "账号暂无权限"
	}
	if len(f.TaskTopics) == 1 {
		c.Topic = f.TaskTopics[0].Title
		c.Method = "topic"
	}
	return c
}
