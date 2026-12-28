package platforms

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"

	"publisher/internal/activity"
	"publisher/internal/browser"
	"publisher/internal/store"

	"github.com/go-rod/rod"
)

//go:embed channel_events.js
var channelEventsScript string

const channelVideoForm = "https://channels.weixin.qq.com/platform/post/create"
const channelArticleForm = "https://channels.weixin.qq.com/platform/post/finderNewLifeCreate"

type channelEvent struct {
	Name      string `json:"name"`
	Organizer string `json:"organizer"`
}

func ReadChannelActivities(ctx context.Context, b *browser.Browser, queries map[store.Kind][]string) ([]activity.Campaign, error) {
	result := []activity.Campaign{}
	index := map[channelEvent]int{}
	for _, kind := range store.Kinds {
		if len(queries[kind]) == 0 {
			continue
		}
		events, err := channelReadForm(ctx, b, kind, queries[kind])
		if err != nil {
			return nil, fmt.Errorf("视频号%s活动：%w", kind, err)
		}
		for _, e := range events {
			if i, ok := index[e]; ok {
				result[i].Kinds = append(result[i].Kinds, kind)
				continue
			}
			index[e] = len(result)
			id := fmt.Sprintf("%x", sha256.Sum256([]byte(e.Organizer+"\n"+e.Name)))
			result = append(result, activity.Campaign{ID: id, Name: e.Name, Organizer: e.Organizer, Method: activity.ChannelEvent,
				Link: channelForm(kind), OpenEnded: true, OfficialOpen: true, Kinds: []store.Kind{kind}})
		}
	}
	return activity.Clean(result, ActivitySource("weixin-channels")), nil
}

func channelForm(kind store.Kind) string {
	if kind == store.KindArticle {
		return channelArticleForm
	}
	return channelVideoForm
}

func channelReadForm(ctx context.Context, b *browser.Browser, kind store.Kind, keywords []string) ([]channelEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	page, err := statsPage(ctx, b, channelForm(kind))
	if err != nil {
		return nil, err
	}
	defer page.Close()
	if Get("weixin-channels").pageRedirectedToLogin(page) {
		return nil, ErrNotLoggedIn
	}
	result, err := page.Eval(channelEventsScript, keywords, nil)
	if err != nil {
		return nil, err
	}
	var events []channelEvent
	if err := json.Unmarshal([]byte(result.Value.Str()), &events); err != nil {
		return nil, err
	}
	return events, nil
}

func chApplyActivity(page *rod.Page, j Job) error {
	p := j.Activity
	if p == nil || p.Offer.Method != activity.ChannelEvent {
		return j.checkActivity(page, `.input-editor[contenteditable]`)
	}
	j.Report("在视频号发布页选择活动：" + p.Offer.Name)
	result, err := page.Timeout(statsTimeout).Eval(channelEventsScript, nil, channelEvent{p.Offer.Name, p.Offer.Organizer})
	if err == nil && result.Value.Str() == "" {
		p.Selected = true
		return nil
	}
	if err != nil {
		p.Note = err.Error()
	} else {
		p.Note = result.Value.Str()
	}
	if p.Required {
		return fmt.Errorf("%s", p.Describe())
	}
	j.Report(p.Describe())
	return nil
}
