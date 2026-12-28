package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"publisher/internal/activity"
	"publisher/internal/radar"
	"publisher/internal/schedule"
	"publisher/internal/store"
)

func (x *Activities) pending(c activity.Catalog, only string) []activity.Video {
	sc := x.data.store.Schedule()
	byKind := map[store.Kind][]activity.Campaign{}
	for _, kind := range store.Kinds {
		byKind[kind] = activity.CandidatesFor(c, sc.Platforms[kind], kind)
	}
	var pending []activity.Video
	materials := x.data.store.Materials()
	if only == "" {
		materials = schedule.Pending(x.data.store, sc)
	}
	for _, m := range materials {
		if len(byKind[m.Kind]) == 0 || only != "" && m.ID != only || only == "" && !m.ScheduledAt.IsZero() {
			continue
		}
		v := activity.Summary(m)
		if only != "" || c.Matches[v.ID].Fingerprint != activity.Version(v, byKind[m.Kind]) {
			pending = append(pending, v)
		}
	}
	return pending
}

func (x *Activities) analyze(only string) error {
	c := x.catalog.Read()
	pending := x.pending(c, only)
	if len(pending) == 0 {
		return nil
	}
	model := x.radar.Settings().Model("scoring")
	if model == nil {
		return errors.New("未配置选题打分模型，可手动选择活动")
	}
	ask := activity.Analyze(radar.NewAsker(*model))
	sc := x.data.store.Schedule()
	for _, kind := range store.Kinds {
		videos := slices.DeleteFunc(slices.Clone(pending), func(v activity.Video) bool { return v.Kind != kind })
		items := activity.CandidatesFor(c, sc.Platforms[kind], kind)
		if err := x.analyzeKind(ask, kind, activity.Batch{Items: items, Videos: videos}); err != nil {
			return err
		}
	}
	return nil
}

func (x *Activities) analyzeKind(ask activity.Analyze, kind store.Kind, job activity.Batch) error {
	const batchSize = 3
	done := 0
	for batch := range slices.Chunk(job.Videos, batchSize) {
		done += len(batch)
		x.setStage(fmt.Sprintf("AI 匹配%s · %d / %d", schedule.KindName(kind), done, len(job.Videos)))
		result, err := activity.Assess(context.Background(), ask, activity.Batch{Items: job.Items, Videos: batch})
		if err != nil {
			return err
		}
		if err = x.storeRanks(result); err != nil {
			return err
		}
	}
	return nil
}

func (x *Activities) storeRanks(result map[string]activity.Ranking) error {
	return x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Matches = maps.Clone(c.Matches)
		maps.Copy(c.Matches, result)
		return c, nil
	})
}

type activityQueue struct{ x *Activities }

func (q activityQueue) Plans(ctx context.Context, t store.Task) []activity.Plan {
	x := q.x
	m, err := x.data.store.Material(t.MaterialID)
	if err != nil {
		return []activity.Plan{{Required: true, Note: err.Error()}}
	}
	c := x.catalog.Read()
	ids := x.data.store.Schedule().Platforms[m.Kind]
	if !slices.Contains(ids, t.Platform) && m.Activities[t.Platform] == "" {
		return nil
	}
	if c.Policy.Enabled && m.Activities[t.Platform] == "" {
		if !slices.ContainsFunc(activity.CandidatesFor(c, ids, m.Kind), func(a activity.Campaign) bool { return a.Platform == t.Platform }) {
			return nil
		}
		if err := x.ensureMatch(ctx, m, c); err != nil {
			return []activity.Plan{{Note: "活动匹配失败：" + err.Error()}}
		}
		c = x.catalog.Read()
	}
	r := activity.Request{Video: m, Platform: t.Platform, Platforms: ids, Now: time.Now()}
	plans := c.Plans(r)
	for i := range plans {
		p := &plans[i]
		if p.Note == "" && m.Kind == store.KindVideo {
			if err := mediaCheck(ctx, m.VideoPath, p.Offer); err != nil {
				p.Note = err.Error()
			}
		}
	}
	return plans
}

func (x *Activities) ensureMatch(ctx context.Context, m store.Material, c activity.Catalog) error {
	v := activity.Summary(m)
	items := activity.CandidatesFor(c, x.data.store.Schedule().Platforms[m.Kind], m.Kind)
	if len(items) == 0 || c.Matches[m.ID].Fingerprint == activity.Version(v, items) {
		return nil
	}
	model := x.radar.Settings().Model("scoring")
	if model == nil {
		return errors.New("未配置选题打分模型")
	}
	result, err := activity.Assess(ctx, activity.Analyze(radar.NewAsker(*model)), activity.Batch{Items: items, Videos: []activity.Video{v}})
	if err != nil {
		return err
	}
	return x.storeRanks(result)
}

func (q activityQueue) Log(e activity.Entry) error {
	return q.x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		out := slices.DeleteFunc(slices.Clone(c.Entries), func(old activity.Entry) bool { return old.Task == e.Task })
		c.Entries = append(out, e)
		return c, nil
	})
}

func mediaCheck(ctx context.Context, path string, a activity.Campaign) error {
	if a.Aspect == "" && a.MinSeconds == 0 && a.MaxSeconds == 0 {
		return nil
	}
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height:format=duration", "-of", "json", path)
	hideProbe(cmd)
	raw, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("无法核实视频时长和画幅：%w", err)
	}
	var data struct {
		Streams []struct{ Width, Height int }
		Format  struct{ Duration string }
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	if len(data.Streams) == 0 {
		return errors.New("未找到视频轨道")
	}
	d, err := strconv.ParseFloat(data.Format.Duration, 64)
	if err != nil {
		return err
	}
	s := data.Streams[0]
	if d < float64(a.MinSeconds) || a.MaxSeconds > 0 && d > float64(a.MaxSeconds) {
		return errors.New("视频时长不符合活动要求")
	}
	aspect := "方形"
	if s.Width > s.Height {
		aspect = "横屏"
	} else if s.Width < s.Height {
		aspect = "竖屏"
	}
	if a.Aspect != "" && a.Aspect != aspect {
		return errors.New("活动要求" + a.Aspect)
	}
	return nil
}
