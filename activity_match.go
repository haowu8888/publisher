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
	"publisher/internal/platforms"
	"publisher/internal/radar"
	"publisher/internal/schedule"
	"publisher/internal/store"
)

type matchScope struct {
	material      string
	platform      string
	recheck       bool
	unmatchedOnly bool
}

func (s matchScope) force() bool { return s.material != "" || s.recheck }

func (s matchScope) needs(rank activity.Ranking, v activity.Video, items []activity.Campaign) bool {
	if s.force() {
		return true
	}
	if s.unmatchedOnly {
		return !rank.Matched(items)
	}
	return !rank.Current(v, items)
}

func (s matchScope) filters(ids []string) []string {
	if s.platform == "" {
		return ids
	}
	if slices.Contains(ids, s.platform) {
		return []string{s.platform}
	}
	return nil
}

func (x *Activities) pending(c activity.Catalog, scope matchScope) []activity.Video {
	sc := x.data.store.Schedule()
	byKind := map[store.Kind][]activity.Campaign{}
	for _, kind := range store.Kinds {
		byKind[kind] = activity.CandidatesFor(c, scope.filters(sc.Platforms[kind]), kind)
	}
	var pending []activity.Video
	materials := x.data.store.Materials()
	if scope.material == "" {
		materials = schedule.Pending(x.data.store, sc)
	}
	for _, m := range materials {
		if len(byKind[m.Kind]) == 0 || scope.material != "" && m.ID != scope.material || scope.material == "" && !m.ScheduledAt.IsZero() {
			continue
		}
		v := activity.Summary(m)
		if scope.needs(c.Matches[v.ID], v, byKind[m.Kind]) {
			pending = append(pending, v)
		}
	}
	return pending
}

func (x *Activities) analyze(ctx context.Context, scope matchScope) error {
	c := x.catalog.Read()
	pending := x.pending(c, scope)
	if len(pending) == 0 {
		if scope.platform != "" && !x.hasPlatformWork(c, scope) {
			return fmt.Errorf("%s 暂无可匹配活动或待发素材", platforms.ActivitySource(scope.platform).Name)
		}
		return nil
	}
	model := x.radar.Settings().Model("scoring")
	if model == nil {
		return errors.New("未配置选题打分模型，可手动选择活动")
	}
	ask := activity.Analyze(radar.NewAsker(*model))
	sc := x.data.store.Schedule()
	var errs []error
	for _, kind := range store.Kinds {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		videos := slices.DeleteFunc(slices.Clone(pending), func(v activity.Video) bool { return v.Kind != kind })
		items := activity.CandidatesFor(c, scope.filters(sc.Platforms[kind]), kind)
		run := activityAnalysis{catalog: c, scope: scope, ask: ask}
		if err := x.analyzeKind(ctx, run, kind, activity.Batch{Items: items, Videos: videos}); err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (x *Activities) hasPlatformWork(c activity.Catalog, scope matchScope) bool {
	sc := x.data.store.Schedule()
	materials := schedule.Pending(x.data.store, sc)
	for _, kind := range store.Kinds {
		if len(activity.CandidatesFor(c, scope.filters(sc.Platforms[kind]), kind)) == 0 {
			continue
		}
		if slices.ContainsFunc(materials, func(m store.Material) bool { return m.Kind == kind && m.ScheduledAt.IsZero() }) {
			return true
		}
	}
	return false
}

type activityAnalysis struct {
	catalog activity.Catalog
	scope   matchScope
	ask     activity.Analyze
}

func (x *Activities) analyzeKind(ctx context.Context, run activityAnalysis, kind store.Kind, job activity.Batch) error {
	const batchSize = 3
	done := 0
	var errs []error
	for batch := range slices.Chunk(job.Videos, batchSize) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		done += len(batch)
		label := schedule.KindName(kind)
		if run.scope.platform != "" {
			label = platforms.ActivitySource(run.scope.platform).Name + " · " + label
		}
		x.setStage(fmt.Sprintf("AI 匹配%s · %d / %d", label, done, len(job.Videos)))
		items := run.staleCampaigns(job.Items, batch)
		if len(items) == 0 {
			continue
		}
		batchCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		result, err := activity.Assess(batchCtx, run.ask, activity.Batch{Items: items, Videos: batch})
		cancel()
		if len(result) > 0 {
			if saveErr := x.storeRanks(result); saveErr != nil {
				return saveErr
			}
		}
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (run activityAnalysis) staleCampaigns(items []activity.Campaign, videos []activity.Video) []activity.Campaign {
	if run.scope.force() {
		return items
	}
	groups := activity.ByPlatform(items)
	stale := map[string]bool{}
	for id, group := range groups {
		stale[id] = slices.ContainsFunc(videos, func(v activity.Video) bool {
			return run.scope.needs(run.catalog.Matches[v.ID], v, group)
		})
	}
	out := []activity.Campaign{}
	for _, a := range items {
		if stale[a.Platform] {
			out = append(out, a)
		}
	}
	return out
}

func (x *Activities) storeRanks(result map[string]activity.Ranking) error {
	return x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Matches = maps.Clone(c.Matches)
		for id, rank := range result {
			c.Matches[id] = c.Matches[id].Merge(rank)
		}
		x.pruneMatches(&c)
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

const maxActivityEntries = 500

func (q activityQueue) Log(e activity.Entry) error {
	err := q.x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		out := slices.DeleteFunc(slices.Clone(c.Entries), func(old activity.Entry) bool { return old.Task == e.Task })
		out = append(out, e)
		if len(out) > maxActivityEntries {
			out = pruneEntries(out, maxActivityEntries)
		}
		c.Entries = out
		return c, nil
	})
	if err == nil {
		q.x.notify()
	}
	return err
}

func pruneEntries(entries []activity.Entry, limit int) []activity.Entry {
	drop := len(entries) - limit
	if drop <= 0 {
		return entries
	}
	out := make([]activity.Entry, 0, limit)
	for _, e := range entries {
		pending := e.Status == "submitted" || e.Status == "linked" || e.Status == "review"
		if drop > 0 && !pending {
			drop--
			continue
		}
		out = append(out, e)
	}
	return out
}

func mediaCheck(ctx context.Context, path string, a activity.Campaign) error {
	if a.Aspect == "" && a.MinSeconds == 0 && a.MaxSeconds == 0 {
		return nil
	}
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height:stream_tags=rotate:stream_side_data=rotation:format=duration",
		"-of", "json", path)
	hideProbe(cmd)
	raw, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("无法核实视频时长和画幅：%w", err)
	}
	return checkMediaJSON(raw, a)
}

func checkMediaJSON(raw []byte, a activity.Campaign) error {
	var data struct {
		Streams []struct {
			Width        int
			Height       int
			Tags         struct{ Rotate string }
			SideDataList []struct{ Rotation int } `json:"side_data_list"`
		}
		Format struct{ Duration string }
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
	if d < float64(a.MinSeconds) || a.MaxSeconds > 0 && d > float64(a.MaxSeconds) {
		return errors.New("视频时长不符合活动要求")
	}
	s := data.Streams[0]
	rot := 0
	if s.Tags.Rotate != "" {
		rot, _ = strconv.Atoi(s.Tags.Rotate)
	}
	if rot == 0 {
		for _, sd := range s.SideDataList {
			if sd.Rotation != 0 {
				rot = sd.Rotation
				break
			}
		}
	}
	aspect := videoAspect(s.Width, s.Height, rot)
	if a.Aspect != "" && a.Aspect != aspect {
		return errors.New("活动要求" + a.Aspect)
	}
	return nil
}

func videoAspect(width, height, rotation int) string {
	if rotation < 0 {
		rotation = -rotation
	}
	if rotation%180 == 90 {
		width, height = height, width
	}
	if width > height {
		return "横屏"
	}
	if width < height {
		return "竖屏"
	}
	return "方形"
}
