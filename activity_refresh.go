package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"publisher/internal/activity"
	"publisher/internal/platforms"
	"publisher/internal/schedule"
	"publisher/internal/store"
)

func (x *Activities) setStage(s string) {
	x.mu.Lock()
	x.stage = s
	x.mu.Unlock()
	x.notify()
}

func (x *Activities) Refresh() error {
	if x.data.tasksBusy() {
		return errors.New("发布中，请等待本轮结束")
	}
	return x.launch("准备读取活动", "", func(ctx context.Context) error { return x.scan(ctx, x.ids(), true) })
}

func (x *Activities) Match(id string) error {
	return x.launch("正在匹配素材", "", func(ctx context.Context) error { return x.analyze(ctx, matchScope{material: id}) })
}

func (x *Activities) MatchUnmatched() error {
	return x.launch("匹配未匹配素材", "", func(ctx context.Context) error { return x.analyze(ctx, matchScope{unmatchedOnly: true}) })
}

func (x *Activities) RefreshPlatform(id string) error {
	if err := x.checkActivityPlatform(id); err != nil {
		return err
	}
	src := platforms.ActivitySource(id)
	if !src.CanRefresh {
		return fmt.Errorf("%s 尚未接入活动读取入口", src.Name)
	}
	if x.data.tasksBusy() {
		return errors.New("发布中，请等待本轮结束")
	}
	return x.launch("读取活动 · "+src.Name, id, func(ctx context.Context) error { return x.scan(ctx, []string{id}, false) })
}

func (x *Activities) MatchPlatform(id string) error {
	if err := x.checkActivityPlatform(id); err != nil {
		return err
	}
	return x.launch("匹配活动 · "+platforms.ActivitySource(id).Name, id,
		func(ctx context.Context) error { return x.analyze(ctx, matchScope{platform: id}) })
}

func (x *Activities) MatchUnmatchedPlatform(id string) error {
	if err := x.checkActivityPlatform(id); err != nil {
		return err
	}
	return x.launch("匹配未匹配素材 · "+platforms.ActivitySource(id).Name, id,
		func(ctx context.Context) error { return x.analyze(ctx, matchScope{platform: id, unmatchedOnly: true}) })
}

func (x *Activities) RematchPlatform(id string) error {
	if err := x.checkActivityPlatform(id); err != nil {
		return err
	}
	return x.launch("重新匹配 · "+platforms.ActivitySource(id).Name, id,
		func(ctx context.Context) error { return x.analyze(ctx, matchScope{platform: id, recheck: true}) })
}

func (x *Activities) checkActivityPlatform(id string) error {
	if id == "" || !slices.Contains(x.ids(), id) {
		return errors.New("该平台未在定时发布中勾选")
	}
	return nil
}

func (x *Activities) launch(stage, platform string, run func(context.Context) error) error {
	x.mu.Lock()
	if x.stage != "" {
		x.mu.Unlock()
		return errors.New("活动助手正在处理，请稍候")
	}
	ctx, cancel := context.WithCancel(context.Background())
	x.stage = stage
	x.cancel = cancel
	x.mu.Unlock()
	x.notify()
	go func() {
		err := run(ctx)
		cancel()
		x.mu.Lock()
		x.cancel = nil
		x.mu.Unlock()
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Println("activity:", err)
		}
		save := x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
			c.Error = ""
			c.ErrorPlatform = ""
			if err != nil && !errors.Is(err, context.Canceled) {
				c.Error = err.Error()
				c.ErrorPlatform = platform
			}
			return c, nil
		})
		if save != nil {
			log.Println("activity save:", save)
		}
		x.setStage("")
	}()
	return nil
}

func (x *Activities) scan(parent context.Context, ids []string, full bool) error {
	ctx, release, ok := x.data.startBrowser(parent)
	if !ok {
		return errors.New("正在读取作品数据，请稍后刷新活动")
	}
	opened := !x.data.browser.Running()
	defer func() {
		if opened && !x.data.tasksBusy() && !x.data.store.Settings().KeepBrowser {
			x.data.browser.Close()
		}
		release()
	}()
	for _, id := range ids {
		if !platforms.ScansActivities(id) {
			continue
		}
		if x.data.tasksBusy() {
			return errors.New("活动读取已为发布任务让出浏览器")
		}
		src := platforms.ActivitySource(id)
		x.setStage("读取活动 · " + src.Name)
		var items []activity.Campaign
		var err error
		if id == "weixin-channels" {
			items, err = platforms.ReadChannelActivities(ctx, x.data.browser, x.channelQueries())
		} else {
			items, err = platforms.ReadActivities(ctx, x.data.browser, id)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		src.Checked = time.Now().Unix()
		if err != nil {
			src.Error = fmt.Sprint(err)
		}
		if err := x.merge(src, items); err != nil {
			return err
		}
		if !full && src.Error != "" {
			return fmt.Errorf("读取%s活动：%s", src.Name, src.Error)
		}
	}
	if !full {
		return nil
	}
	return x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) { c.Updated = time.Now().Unix(); return c, nil })
}

func (x *Activities) channelQueries() map[store.Kind][]string {
	custom := cleanChannelQueries(x.catalog.Read().Policy.ChannelQueries)
	maxQueries := min(max(8, len(custom)), 16)
	sc := x.data.store.Schedule()
	result := map[store.Kind][]string{}
	pending := schedule.Pending(x.data.store, sc)
	add := func(tags []string, tag string) []string {
		tag = strings.TrimSpace(tag)
		if tag == "" || len(tags) >= maxQueries || slices.ContainsFunc(tags, func(v string) bool { return strings.EqualFold(v, tag) }) {
			return tags
		}
		return append(tags, tag)
	}
	for _, kind := range store.Kinds {
		if !slices.Contains(sc.Platforms[kind], "weixin-channels") {
			continue
		}
		var tags []string
		for _, q := range custom {
			tags = add(tags, q)
		}
		for _, m := range pending {
			if m.Kind != kind {
				continue
			}
			for _, tag := range m.Tags {
				tags = add(tags, tag)
			}
		}
		if len(custom) == 0 {
			for _, fallback := range []string{"AI", "人工智能"} {
				tags = add(tags, fallback)
			}
		}
		result[kind] = tags
	}
	return result
}

func syncCustomOfficial(saved, fresh activity.Campaign) activity.Campaign {
	saved.Participants = fresh.Participants
	saved.Remaining = fresh.Remaining
	saved.Joined = fresh.Joined
	saved.Blocked = fresh.Blocked
	saved.OfficialOpen = fresh.OfficialOpen
	if fresh.PublishURL != "" {
		saved.PublishURL = fresh.PublishURL
	}
	if !saved.OpenEnded && fresh.End > 0 {
		saved.End = fresh.End
	}
	return saved
}

func (x *Activities) merge(src activity.Source, items []activity.Campaign) error {
	return x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Sources = maps.Clone(c.Sources)
		c.Sources[src.Platform] = src
		if src.Error != "" {
			return c, nil
		}
		freshByID := make(map[string]activity.Campaign, len(items))
		for _, item := range items {
			freshByID[item.ID] = item
		}
		kept := []activity.Campaign{}
		seen := map[string]bool{}
		for _, a := range c.Items {
			if a.Platform != src.Platform {
				kept = append(kept, a)
				seen[a.ID] = true
				continue
			}
			if a.Custom {
				if fresh, ok := freshByID[a.ID]; ok && !strings.HasPrefix(a.ID, "custom/") {
					a = syncCustomOfficial(a, fresh)
				}
				kept = append(kept, a)
				seen[a.ID] = true
				continue
			}
			if fresh, ok := freshByID[a.ID]; c.Ignored[a.ID] && (!ok || !fresh.Active(src.Checked)) {
				kept = append(kept, a)
				seen[a.ID] = true
			}
		}
		for _, a := range items {
			if !seen[a.ID] && a.Active(src.Checked) {
				kept = append(kept, a)
			}
		}
		c.Items = kept
		c.Matches = maps.Clone(c.Matches)
		x.pruneMatches(&c)
		return c, nil
	})
}
