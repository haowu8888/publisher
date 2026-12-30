package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"publisher/internal/activity"
	"publisher/internal/platforms"
	"publisher/internal/radar"
	"publisher/internal/schedule"
	"publisher/internal/store"

	"github.com/egoist/mygo"
)

// ActivitiesUpdated notifies the UI whenever activity state, stage, or results change.
var ActivitiesUpdated = mygo.NewEvent[ActivityInfo]("activitiesUpdated")

type Activities struct {
	catalog *activity.Store
	data    *Data
	radar   *radar.Radar
	mu      sync.Mutex
	stage   string
	cancel  context.CancelFunc
}

type ActivityInfo struct {
	Policy        activity.Policy             `json:"policy"`
	Sources       []activity.Source           `json:"sources"`
	Items         []activity.Campaign         `json:"items"`
	Matches       map[string][]activity.Match `json:"matches"`
	Entries       []activity.Entry            `json:"entries"`
	Stage         string                      `json:"stage"`
	Error         string                      `json:"error"`
	ErrorPlatform string                      `json:"errorPlatform,omitempty"`
	Updated       int64                       `json:"updated"`
	Ignored           map[string]bool             `json:"ignored"`
	Available         map[string]bool             `json:"available"`
	Unmatched         int                         `json:"unmatched"`
	PlatformUnmatched map[string]int              `json:"platformUnmatched,omitempty"`
}

func newActivities(path string, d *Data, r *radar.Radar) (*Activities, error) {
	c, e := activity.Open(path)
	if e != nil {
		return nil, e
	}
	x := &Activities{catalog: c, data: d, radar: r}
	if err := x.upgradeCatalogKinds(); err != nil {
		return nil, err
	}
	if err := x.upgradeRanks(); err != nil {
		return nil, err
	}
	return x, nil
}

func (x *Activities) ids() []string {
	sc := x.data.store.Schedule()
	ids := slices.Clone(sc.Platforms[store.KindVideo])
	for _, id := range sc.Platforms[store.KindArticle] {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (x *Activities) Info() ActivityInfo {
	c := x.catalog.Read()
	ids := x.ids()
	x.mu.Lock()
	stage := x.stage
	x.mu.Unlock()
	out := ActivityInfo{Policy: c.Policy, Stage: stage, Error: c.Error, ErrorPlatform: c.ErrorPlatform, Updated: c.Updated, Matches: map[string][]activity.Match{}, Items: []activity.Campaign{}, Sources: []activity.Source{}, Entries: []activity.Entry{}, Ignored: map[string]bool{}, Available: map[string]bool{}, PlatformUnmatched: map[string]int{}}
	now := time.Now()
	for _, id := range ids {
		src := platforms.ActivitySource(id)
		src.Checked, src.Error = c.Sources[id].Checked, c.Sources[id].Error
		out.Sources = append(out.Sources, src)
	}
	for _, a := range c.Items {
		if slices.Contains(ids, a.Platform) {
			out.Items = append(out.Items, a)
			if c.Availability(a, now) == "" {
				out.Available[a.ID] = true
			}
			if c.Ignored[a.ID] {
				out.Ignored[a.ID] = true
			}
		}
	}
	for _, e := range c.Entries {
		if slices.Contains(ids, e.Platform) {
			out.Entries = append(out.Entries, e)
		}
	}
	sc := x.data.store.Schedule()
	items := map[store.Kind][]activity.Campaign{}
	byPlatform := map[store.Kind]map[string][]activity.Campaign{}
	for _, kind := range store.Kinds {
		items[kind] = activity.CandidatesFor(c, sc.Platforms[kind], kind)
		byPlatform[kind] = activity.ByPlatform(items[kind])
	}
	for _, v := range x.data.store.Materials() {
		rank, ok := c.Matches[v.ID]
		if matches, known := rank.Visible(activity.Summary(v), items[v.Kind]); ok && known {
			out.Matches[v.ID] = slices.DeleteFunc(slices.Clone(matches), func(m activity.Match) bool { return c.Ignored[m.ID] })
		}
	}
	for _, m := range schedule.Pending(x.data.store, sc) {
		if !m.ScheduledAt.IsZero() || len(items[m.Kind]) == 0 {
			continue
		}
		rank := c.Matches[m.ID]
		if !rank.Matched(items[m.Kind]) {
			out.Unmatched++
		}
		for pid, group := range byPlatform[m.Kind] {
			if !rank.Matched(group) {
				out.PlatformUnmatched[pid]++
			}
		}
	}
	return out
}

func (x *Activities) notify() {
	if x.data == nil || x.data.store == nil || x.catalog == nil {
		return
	}
	ActivitiesUpdated.Broadcast(x.Info())
}

func (x *Activities) pruneMatches(c *activity.Catalog) {
	if len(c.Matches) == 0 || x.data == nil || x.data.store == nil {
		return
	}
	live := map[string]bool{}
	for _, m := range x.data.store.Materials() {
		live[m.ID] = true
	}
	for id := range c.Matches {
		if !live[id] {
			delete(c.Matches, id)
		}
	}
}

func (x *Activities) Ignore(id string, ignored bool) error {
	err := x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		if !slices.ContainsFunc(c.Items, func(a activity.Campaign) bool { return a.ID == id }) {
			return c, errors.New("活动已下架")
		}
		c.Ignored = maps.Clone(c.Ignored)
		if c.Ignored == nil {
			c.Ignored = map[string]bool{}
		}
		if ignored {
			c.Ignored[id] = true
		} else {
			delete(c.Ignored, id)
		}
		return c, nil
	})
	if err == nil {
		x.notify()
	}
	return err
}

func cleanChannelQueries(raw []string) []string {
	const maxCustomQueries = 16
	var out []string
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" || len(out) >= maxCustomQueries || slices.ContainsFunc(out, func(v string) bool { return strings.EqualFold(v, s) }) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func (x *Activities) Configure(p activity.Policy) error {
	p.ChannelQueries = cleanChannelQueries(p.ChannelQueries)
	err := x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Policy = p
		return c, nil
	})
	if err == nil {
		x.notify()
	}
	return err
}

// Cancel stops an active activity refresh or matching job.
func (x *Activities) Cancel() {
	x.mu.Lock()
	cancel := x.cancel
	x.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (x *Activities) Save(a activity.Campaign) error {
	if !slices.Contains(x.ids(), a.Platform) {
		return errors.New("请选择定时发布已勾选的平台")
	}
	if !platforms.TopicSupported(a.Platform) {
		return errors.New("该平台暂无可验证的话题入口")
	}
	for _, kind := range a.Kinds {
		if !platforms.TopicSupportedFor(a.Platform, kind) {
			return errors.New("该平台尚不支持此素材类型的活动投稿")
		}
	}
	a.Name = strings.TrimSpace(a.Name)
	a.Topic = strings.Trim(strings.TrimSpace(a.Topic), "#")
	if a.ID == "" {
		a.ID = "custom/" + store.NewID()
	}
	a.Custom = true
	a.PublishURL = ""
	if a.OpenEnded {
		a.End = 0
	}
	if err := a.Check(); err != nil {
		return err
	}
	if a.Topic == "" {
		return errors.New("请填写活动指定话题")
	}
	if !a.OpenEnded && a.End <= time.Now().Unix() {
		return errors.New("请选择未来的截止时间，或勾选无固定截止时间")
	}
	if !slices.Contains([]string{"topic", "claim", "signup", "link"}, a.Method) {
		return errors.New("参与方式无效")
	}
	if (a.Method == "claim" || a.Method == "signup") && !platforms.EnrollmentURL(a) {
		return errors.New("报名或领取需要该平台官方活动详情链接")
	}
	err := x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		next := slices.Clone(c.Items)
		at := slices.IndexFunc(next, func(v activity.Campaign) bool { return v.ID == a.ID })
		if at < 0 && !strings.HasPrefix(a.ID, "custom/") {
			return c, errors.New("原活动已下架")
		}
		if at >= 0 && (next[at].Platform != a.Platform || next[at].Blocked != "") {
			return c, errors.New("当前活动不符合参与条件")
		}
		if a.Method == "link" {
			if at < 0 || next[at].VideoURL() == "" || next[at].Topic != a.Topic {
				return c, errors.New("请保留官方投稿入口及对应话题")
			}
			a.PublishURL = next[at].PublishURL
		}
		if at >= 0 {
			next[at] = a
		} else {
			next = append(next, a)
		}
		c.Items = next
		return c, nil
	})
	if err == nil {
		x.notify()
	}
	return err
}

func (x *Activities) Remove(id string) error {
	err := x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Items = slices.DeleteFunc(slices.Clone(c.Items), func(a activity.Campaign) bool { return a.Custom && a.ID == id })
		return c, nil
	})
	if err == nil {
		x.notify()
	}
	return err
}

func (x *Activities) Confirm(task string, accepted bool) error {
	err := x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		items := slices.Clone(c.Entries)
		i := slices.IndexFunc(items, func(e activity.Entry) bool { return e.Task == task })
		if i < 0 {
			return c, errors.New("找不到活动投稿记录")
		}
		switch items[i].Status {
		case "review", "submitted", "linked", "confirmed", "rejected":
		default:
			return c, errors.New("当前记录尚未提交")
		}
		if accepted {
			items[i].Status, items[i].Note = "confirmed", "已人工核实平台收录"
		} else {
			items[i].Status, items[i].Note = "rejected", "平台未收录"
		}
		c.Entries = items
		return c, nil
	})
	if err == nil {
		x.notify()
	}
	return err
}
