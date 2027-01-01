package platforms

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"publisher/internal/activity"
	"publisher/internal/store"

	"github.com/go-rod/rod/lib/proto"
)

func TestParseJuejinActivities(t *testing.T) {
	now := time.Now().Unix()
	futureStart := now - 3600
	futureEnd := now + 7*86400
	pastStart := now - 30*86400
	pastEnd := now - 10*86400

	raw := `{
		"themes": [
			{
				"theme": {
					"theme_id": "7722793643764908042",
					"name": "AI写给我的一封信",
					"brief": "写一封年终信。\n活动链接：https://juejin.cn/post/7723059665290739731",
					"is_lottery": true,
					"user_cnt": 341,
					"status": 0,
					"lottery_begin_time": ` + itoa64(futureStart) + `,
					"lottery_end_time": ` + itoa64(futureEnd) + `,
					"has_expiration": false,
					"valid_begin_time": -62135596800,
					"valid_end_time": -62135596800,
					"expired": 0
				}
			},
			{
				"theme": {
					"theme_id": "7509033842892603419",
					"name": "AI 编程",
					"brief": "探索人工智能编程的世界",
					"is_lottery": false,
					"user_cnt": 11069,
					"status": 0,
					"lottery_begin_time": -62135596800,
					"lottery_end_time": -62135596800,
					"has_expiration": false,
					"valid_begin_time": -62135596800,
					"valid_end_time": -62135596800,
					"expired": 0
				}
			},
			{
				"theme": {
					"theme_id": "7104453306876952590",
					"name": "WWDC2023",
					"brief": "已结束的老活动",
					"is_lottery": false,
					"user_cnt": 724,
					"status": 0,
					"lottery_begin_time": ` + itoa64(pastStart) + `,
					"lottery_end_time": ` + itoa64(pastEnd) + `,
					"has_expiration": false,
					"valid_begin_time": -62135596800,
					"valid_end_time": -62135596800,
					"expired": 0
				}
			},
			{
				"theme": {
					"theme_id": "999",
					"name": "已过期标志",
					"status": 0,
					"expired": 1
				}
			}
		],
		"events": [
			{
				"id": 5173,
				"event_id": "7636723358788878362",
				"title": "TRAE 移动端评测征文",
				"url": "https://juejin.cn/post/7636583332298948623",
				"brief": "完成500字文章评测，并带话题 #TRAE移动生产力# 发布",
				"event_start_time": ` + itoa64(futureStart) + `,
				"event_end_time": ` + itoa64(futureEnd) + `
			}
		]
	}`

	src := ActivitySource("juejin")
	if !src.CanRefresh || src.URL != juejinTopicURL {
		t.Fatalf("unexpected juejin source: %+v", src)
	}
	items, err := parseJuejinActivities(raw, src)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("expected 4 parsed items (skipping expired=1), got %d: %+v", len(items), items)
	}

	lottery := items[0]
	if lottery.ID != "juejin/7722793643764908042" || lottery.Name != "AI写给我的一封信" ||
		lottery.Method != activity.JuejinTheme || !lottery.OfficialOpen || lottery.OpenEnded ||
		lottery.Start != futureStart || lottery.End != futureEnd || lottery.Reward != "有奖话题" ||
		lottery.Link != "https://juejin.cn/post/7723059665290739731" ||
		!slices.Equal(lottery.Kinds, []store.Kind{store.KindArticle}) ||
		juejinPublishURL(lottery) != "https://juejin.cn/editor/drafts/new?v=2&theme_id=7722793643764908042" {
		t.Fatalf("unexpected lottery theme: %+v", lottery)
	}

	openTheme := items[1]
	if openTheme.ID != "juejin/7509033842892603419" || openTheme.Name != "AI 编程" ||
		!openTheme.OpenEnded || openTheme.End != 0 || openTheme.Link != juejinTopicURL || !openTheme.OfficialOpen {
		t.Fatalf("unexpected open-ended theme: %+v", openTheme)
	}

	pastTheme := items[2]
	if pastTheme.Active(now) {
		t.Fatalf("past lottery theme should be inactive: %+v", pastTheme)
	}

	ev := items[3]
	if ev.ID != "juejin/event-7636723358788878362" || ev.Method != "manual" ||
		ev.Topic != "TRAE移动生产力" || ev.Link != "https://juejin.cn/post/7636583332298948623" ||
		!slices.Equal(ev.Kinds, []store.Kind{store.KindArticle}) {
		t.Fatalf("unexpected event item: %+v", ev)
	}
}

func TestJuejinTopicSupportAndPublishURL(t *testing.T) {
	if !TopicSupported("juejin") || !TopicSupportedFor("juejin", store.KindArticle) {
		t.Fatal("juejin should support article activities")
	}
	if TopicSupportedFor("juejin", store.KindVideo) {
		t.Fatal("juejin must not claim video activity support")
	}
	valid := activity.Campaign{
		ID:         "juejin/12345",
		Platform:   "juejin",
		PublishURL: "https://juejin.cn/editor/drafts/new?v=2&theme_id=12345",
	}
	if got := juejinPublishURL(valid); got != valid.PublishURL {
		t.Fatalf("valid publish URL rejected: %q", got)
	}
	for _, bad := range []activity.Campaign{
		{ID: "juejin/12345", Platform: "juejin", PublishURL: "https://evil.example/editor/drafts/new?v=2&theme_id=12345"},
		{ID: "juejin/12345", Platform: "juejin", PublishURL: "https://juejin.cn/editor/drafts/new?v=2&theme_id=99999"},
		{ID: "csdn/12345", Platform: "csdn", PublishURL: "https://juejin.cn/editor/drafts/new?v=2&theme_id=12345"},
	} {
		if got := juejinPublishURL(bad); got != "" {
			t.Fatalf("invalid publish URL accepted: %q for %+v", got, bad)
		}
	}
}

func TestJuejinApplyActivityDOM(t *testing.T) {
	rb := dayuTestBrowser(t)
	page, err := rb.Page(proto.TargetCreateTarget{})
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()

	// Case 1: Pre-selected via ?theme_id=
	_, err = page.Eval(`() => {
		document.body.innerHTML = '<div class="publish-popup"><div class="panel">' +
			'<div class="form-item"><div class="label">创作话题：</div><div class="form-item-content">' +
			'<span class="byte-select__tag"><span>AI写给我的一封信</span></span>' +
			'<input class="byte-select__input" /></div></div></div></div>';
	}`)
	if err != nil {
		t.Fatal(err)
	}
	j := Job{
		Activity: &activity.Plan{
			Required: true,
			Offer: activity.Campaign{
				ID:           "juejin/1",
				Platform:     "juejin",
				Name:         "AI写给我的一封信",
				Method:       activity.JuejinTheme,
				OfficialOpen: true,
				OpenEnded:    true,
			},
		},
		Report: func(string) {},
	}
	if err := juejinApplyActivity(context.Background(), page, j); err != nil || !j.Activity.Selected {
		t.Fatalf("preselected theme failed: err=%v selected=%v note=%q", err, j.Activity.Selected, j.Activity.Note)
	}

	// Case 2: Select via dropdown search (name with space)
	_, err = page.Eval(`() => {
		document.body.innerHTML = '<div class="publish-popup"><div class="panel">' +
			'<div class="form-item"><div class="label">创作话题：</div><div class="form-item-content">' +
			'<div class="tags"></div><input class="byte-select__input" /></div></div></div></div>' +
			'<div class="dropdown"></div>';
		const input = document.querySelector("input.byte-select__input");
		const dropdown = document.querySelector(".dropdown");
		const tags = document.querySelector(".tags");
		input.addEventListener("input", () => {
			dropdown.innerHTML = "";
			if (input.value === "AI 编程") {
				const opt = document.createElement("div");
				opt.className = "byte-select-option";
				opt.textContent = "AI 编程";
				opt.onclick = () => {
					const tag = document.createElement("span");
					tag.className = "byte-select__tag";
					tag.innerHTML = "<span>AI 编程</span>";
					tags.appendChild(tag);
				};
				dropdown.appendChild(opt);
			}
		});
	}`)
	if err != nil {
		t.Fatal(err)
	}
	j2 := Job{
		Activity: &activity.Plan{
			Required: true,
			Offer: activity.Campaign{
				ID:           "juejin/2",
				Platform:     "juejin",
				Name:         "AI 编程",
				Method:       activity.JuejinTheme,
				OfficialOpen: true,
				OpenEnded:    true,
			},
		},
		Report: func(string) {},
	}
	if err := juejinApplyActivity(context.Background(), page, j2); err != nil || !j2.Activity.Selected {
		t.Fatalf("dropdown theme select failed: err=%v selected=%v note=%q", err, j2.Activity.Selected, j2.Activity.Note)
	}

	// Case 3: Missing theme fails when required
	j3 := Job{
		Activity: &activity.Plan{
			Required: true,
			Offer: activity.Campaign{
				ID:           "juejin/3",
				Platform:     "juejin",
				Name:         "不存在的话题",
				Method:       activity.JuejinTheme,
				OfficialOpen: true,
				OpenEnded:    true,
			},
		},
		Report: func(string) {},
	}
	if err := juejinApplyActivity(context.Background(), page, j3); err == nil || !strings.Contains(err.Error(), "不存在的话题") {
		t.Fatalf("expected error for missing theme, got %v", err)
	}
}

func itoa64(v int64) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v%10]
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
