package main

import (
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

func (x *Activities) setStage(s string) { x.mu.Lock(); defer x.mu.Unlock(); x.stage = s }

func (x *Activities) watch() {
	const checkEvery = time.Minute
	for range time.Tick(checkEvery) {
		c := x.catalog.Read()
		if !c.Policy.Enabled || x.data.tasksBusy() || len(x.ids()) == 0 {
			continue
		}
		if time.Since(time.Unix(c.Updated, 0)) >= activity.Interval {
			if err := x.Refresh(); err != nil {
				log.Println("activities:", err)
			}
			continue
		}
		if c.Error == "" && x.pending(c, "") != nil {
			if err := x.Match(""); err != nil {
				log.Println("activities:", err)
			}
		}
	}
}

func (x *Activities) Refresh() error {
	if x.data.tasksBusy() {
		return errors.New("发布中，请等待本轮结束")
	}
	return x.launch("准备读取活动", func() error {
		if err := x.scan(); err != nil {
			return err
		}
		return x.analyze("")
	})
}

func (x *Activities) Match(id string) error {
	return x.launch("正在匹配视频", func() error { return x.analyze(id) })
}

func (x *Activities) launch(stage string, run func() error) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.stage != "" {
		return errors.New("活动助手正在处理，请稍候")
	}
	x.stage = stage
	go func() {
		defer x.setStage("")
		err := run()
		if err != nil {
			log.Println("activity:", err)
		}
		save := x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
			c.Error = ""
			if err != nil {
				c.Error = err.Error()
			}
			return c, nil
		})
		if save != nil {
			log.Println("activity save:", save)
		}
	}()
	return nil
}

func (x *Activities) scan() error {
	ctx, cancel, done, ok := x.data.start()
	if !ok {
		return errors.New("正在读取作品数据，请稍后刷新活动")
	}
	opened := !x.data.browser.Running()
	defer func() {
		if opened && !x.data.tasksBusy() && !x.data.store.Settings().KeepBrowser {
			x.data.browser.Close()
		}
		cancel()
		x.data.mu.Lock()
		x.data.running, x.data.cancel, x.data.done = false, nil, nil
		x.data.mu.Unlock()
		close(done)
		StatsUpdated.Broadcast(x.data.Info())
	}()
	for _, id := range x.ids() {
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
	}
	return x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) { c.Updated = time.Now().Unix(); return c, nil })
}

func (x *Activities) channelQueries() map[store.Kind][]string {
	sc := x.data.store.Schedule()
	result := map[store.Kind][]string{}
	pending := schedule.Pending(x.data.store, sc)
	for _, kind := range store.Kinds {
		if !slices.Contains(sc.Platforms[kind], "weixin-channels") {
			continue
		}
		tags := []string{"AI", "人工智能"}
		at := slices.IndexFunc(pending, func(m store.Material) bool { return m.Kind == kind })
		if at >= 0 {
			for _, tag := range pending[at].Tags {
				tag = strings.TrimSpace(tag)
				if tag != "" && !slices.ContainsFunc(tags, func(v string) bool { return strings.EqualFold(v, tag) }) {
					tags = append(tags, tag)
				}
			}
		}
		result[kind] = tags
	}
	return result
}

func (x *Activities) merge(src activity.Source, items []activity.Campaign) error {
	return x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Sources = maps.Clone(c.Sources)
		c.Sources[src.Platform] = src
		if src.Error != "" {
			return c, nil
		}
		kept := []activity.Campaign{}
		seen := map[string]bool{}
		for _, a := range c.Items {
			keepHidden := c.Ignored[a.ID] && !slices.ContainsFunc(items, func(item activity.Campaign) bool { return item.ID == a.ID && item.Active(src.Checked) })
			if a.Custom || a.Platform != src.Platform || keepHidden {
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
		return c, nil
	})
}
