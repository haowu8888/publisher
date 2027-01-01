package platforms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"publisher/internal/activity"
	"publisher/internal/browser"
	"publisher/internal/store"

	"github.com/go-rod/rod"
)

const (
	juejinTopicURL    = "https://juejin.cn/creator/growth/inspiration/topic"
	juejinActivityURL = "https://juejin.cn/creator/growth/inspiration/activity"
)

type juejinActivitiesPayload struct {
	Themes []juejinThemeItem `json:"themes"`
	Events []juejinEvent     `json:"events"`
}

type juejinThemeItem struct {
	Theme juejinTheme `json:"theme"`
}

type juejinTheme struct {
	ThemeID          string `json:"theme_id"`
	Name             string `json:"name"`
	Brief            string `json:"brief"`
	IsLottery        bool   `json:"is_lottery"`
	UserCnt          int64  `json:"user_cnt"`
	Status           int    `json:"status"`
	LotteryBeginTime int64  `json:"lottery_begin_time"`
	LotteryEndTime   int64  `json:"lottery_end_time"`
	HasExpiration    bool   `json:"has_expiration"`
	ValidBeginTime   int64  `json:"valid_begin_time"`
	ValidEndTime     int64  `json:"valid_end_time"`
	Expired          int    `json:"expired"`
}

type juejinEvent struct {
	ID        json.Number `json:"id"`
	EventID   string      `json:"event_id"`
	Title     string      `json:"title"`
	URL       string      `json:"url"`
	Brief     string      `json:"brief"`
	StartTime int64       `json:"event_start_time"`
	EndTime   int64       `json:"event_end_time"`
}

const juejinActivitiesJS = `async () => {
	const post = async (url, body) => {
		const res = await fetch(url, {
			method: "POST",
			credentials: "include",
			headers: { "content-type": "application/json" },
			body: JSON.stringify(body),
		});
		if (!res.ok) throw new Error("HTTP " + res.status);
		return res.json();
	};
	const themes = [];
	let cursor = "0";
	for (let page = 0; page < 5; page++) {
		const r = await post("https://api.juejin.cn/tag_api/v1/theme/list_by_hot?aid=2608", {
			cursor,
			limit: 100,
			theme_type: 1,
		});
		if (r.err_no !== 0) throw new Error(r.err_msg || "err_no " + r.err_no);
		const list = r.data || [];
		themes.push(...list);
		if (!r.has_more || !r.cursor || r.cursor === cursor) break;
		cursor = String(r.cursor);
	}
	let events = [];
	try {
		const ev = await post("https://api.juejin.cn/study_api/v1/events/get_by_page?aid=2608", {
			category_id: "0",
			event_type: 25,
			page_no: 1,
			page_size: 20,
			status: 1,
		});
		if (ev.err_no === 0 && Array.isArray(ev.data)) events = ev.data;
	} catch {}
	return JSON.stringify({ themes, events });
}`

func readJuejinActivities(ctx context.Context, b *browser.Browser) ([]activity.Campaign, error) {
	src := ActivitySource("juejin")
	ctx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	page, err := statsPage(ctx, b, src.URL)
	if err != nil {
		return nil, err
	}
	defer page.Close()
	if Get("juejin").pageRedirectedToLogin(page) {
		return nil, ErrNotLoggedIn
	}
	res, err := page.Eval(juejinActivitiesJS)
	if err != nil {
		return nil, err
	}
	return parseJuejinActivities(res.Value.Str(), src)
}

var (
	juejinLinkRe  = regexp.MustCompile(`https://juejin\.cn/[A-Za-z0-9_./?=&%-]+`)
	juejinTopicRe = regexp.MustCompile(`[#＃]([^#＃\s，。、；！]{2,40})[#＃]?`)
)

func parseJuejinActivities(raw string, src activity.Source) ([]activity.Campaign, error) {
	var payload juejinActivitiesPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, err
	}
	out := make([]activity.Campaign, 0, len(payload.Themes)+len(payload.Events))
	for _, item := range payload.Themes {
		t := item.Theme
		name := strings.TrimSpace(t.Name)
		if t.ThemeID == "" || name == "" || t.Expired != 0 || t.Status != 0 {
			continue
		}
		brief := strings.TrimSpace(t.Brief)
		link := extractJuejinLink(brief)
		if link == "" {
			link = src.URL
		}
		var start, end int64
		openEnded := false
		switch {
		case t.HasExpiration && t.ValidEndTime > 0:
			start = max(0, t.ValidBeginTime)
			end = t.ValidEndTime
		case t.LotteryEndTime > 0:
			start = max(0, t.LotteryBeginTime)
			end = t.LotteryEndTime
		default:
			openEnded = true
		}
		reward := ""
		if t.IsLottery {
			reward = "有奖话题"
		}
		out = append(out, activity.Campaign{
			ID:           t.ThemeID,
			Name:         name,
			Method:       activity.JuejinTheme,
			Rules:        clipRunes(brief, 3200),
			Reward:       reward,
			Link:         link,
			PublishURL:   juejinEditor + "&theme_id=" + url.QueryEscape(t.ThemeID),
			Start:        start,
			End:          end,
			OpenEnded:    openEnded,
			OfficialOpen: true,
			Participants: t.UserCnt,
			Kinds:        []store.Kind{store.KindArticle},
		})
	}
	for _, ev := range payload.Events {
		id := strings.TrimSpace(ev.EventID)
		if id == "" {
			id = strings.TrimSpace(ev.ID.String())
		}
		title := strings.TrimSpace(ev.Title)
		if id == "" || title == "" {
			continue
		}
		brief := strings.TrimSpace(ev.Brief)
		link := strings.TrimSpace(ev.URL)
		if !activity.ValidURL(link) {
			link = juejinActivityURL
		}
		topic := ""
		if m := juejinTopicRe.FindStringSubmatch(brief); len(m) > 1 {
			topic = m[1]
		}
		out = append(out, activity.Campaign{
			ID:     "event-" + id,
			Name:   title,
			Topic:  topic,
			Method: "manual",
			Rules:  clipRunes(brief, 3200),
			Link:   link,
			Start:  max(0, ev.StartTime),
			End:    max(0, ev.EndTime),
			Kinds:  []store.Kind{store.KindArticle},
		})
	}
	return activity.Clean(out, src), nil
}

func extractJuejinLink(s string) string {
	raw := juejinLinkRe.FindString(s)
	raw = strings.TrimRight(raw, ".,;)")
	if !activity.ValidURL(raw) {
		return ""
	}
	return raw
}

func clipRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}

func juejinPublishURL(c activity.Campaign) string {
	if c.Platform != "juejin" || !activity.ValidURL(c.PublishURL) {
		return ""
	}
	u, err := url.Parse(c.PublishURL)
	if err != nil || u.Host != "juejin.cn" || u.Path != "/editor/drafts/new" {
		return ""
	}
	themeID := strings.TrimSpace(u.Query().Get("theme_id"))
	if themeID == "" || "juejin/"+themeID != c.ID {
		return ""
	}
	return u.String()
}

const juejinSelectThemeJS = `async (target) => {
	const clean = (s) => (s || "").replace(/[\u200b#＃]/g, "").trim().toLowerCase();
	const want = clean(target);
	const item = [...document.querySelectorAll(".publish-popup .panel .form-item")]
		.find((el) => el.querySelector(".label")?.textContent?.includes("创作话题"));
	if (!item) return "未找到掘金发布页的「创作话题」选项";
	const hasSelected = () => [...item.querySelectorAll(".byte-select__tag")]
		.some((tag) => clean(tag.querySelector("span")?.textContent ?? tag.textContent) === want);
	if (hasSelected()) return "";
	const input = item.querySelector("input.byte-select__input");
	if (!input) return "未找到掘金创作话题输入框";
	input.click();
	input.focus();
	const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set;
	if (setter) setter.call(input, target);
	else input.value = target;
	input.dispatchEvent(new Event("input", { bubbles: true }));
	const deadline = Date.now() + 5000;
	let opt = null;
	while (Date.now() < deadline) {
		opt = [...document.querySelectorAll(".byte-select-option")]
			.find((o) => o.getClientRects().length && clean(o.textContent) === want);
		if (opt) break;
		await new Promise((r) => setTimeout(r, 200));
	}
	if (!opt) return "掘金发布页未找到创作话题：" + target;
	opt.click();
	const confirmUntil = Date.now() + 3000;
	while (Date.now() < confirmUntil) {
		if (hasSelected()) return "";
		await new Promise((r) => setTimeout(r, 150));
	}
	return "掘金发布页未确认创作话题：" + target;
}`

func juejinApplyActivity(ctx context.Context, page *rod.Page, j Job) error {
	p := j.Activity
	if p == nil || p.Note != "" {
		return nil
	}
	target := strings.TrimSpace(p.Offer.Topic)
	if p.Offer.Method == activity.JuejinTheme {
		target = strings.TrimSpace(p.Offer.Name)
	}
	if target == "" {
		p.Note = "缺少掘金创作话题名称"
	} else {
		j.Report("选择掘金创作话题：" + target)
		res, err := page.Timeout(evalTimeout).Eval(juejinSelectThemeJS, target)
		if err != nil {
			p.Note = fmt.Sprintf("选择掘金创作话题失败：%v", err)
		} else if msg := res.Value.Str(); msg != "" {
			p.Note = msg
		} else if !p.Offer.Active(time.Now().Unix()) {
			p.Note = "活动已过期"
		} else {
			p.Selected = true
			return nil
		}
	}
	if p.Required {
		return errors.New(p.Describe())
	}
	j.Report(p.Note + "，继续普通发布")
	return nil
}
