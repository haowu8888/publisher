package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"publisher/internal/activity"
	"publisher/internal/stats"
	"publisher/internal/store"
)

func TestSaveOpenEndedCampaign(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSchedule(func(sc *store.Schedule) { sc.Platforms = map[store.Kind][]string{store.KindVideo: {"douyin"}} }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "activities.json")
	catalog, err := activity.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	x := Activities{data: &Data{store: s}, catalog: catalog}
	item := activity.Campaign{Platform: "douyin", Name: "技术分享", Topic: "技术", Method: "topic"}
	if err := x.Save(item); err == nil {
		t.Fatal("missing deadline should require explicit opt-in")
	}
	item.OpenEnded = true
	if err := x.Save(item); err != nil {
		t.Fatal(err)
	}
	reopened, err := activity.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := reopened.Read()
	if len(saved.Items) != 1 || !saved.Items[0].OpenEnded || saved.Items[0].End != 0 {
		t.Fatalf("persisted items=%+v", saved.Items)
	}
	if reason := saved.Availability(saved.Items[0], time.Now().AddDate(0, 1, 0)); reason != "" {
		t.Fatal(reason)
	}
}

func TestMatchesPostVideoAndArticle(t *testing.T) {
	now := time.Now()
	works := map[string]*stats.Work{
		"a1": {Platform: "sohuhao", MaterialID: "m-art", Kind: "article", Title: "AI 测评", Text: "正文内容＃开源项目！", PublishedAt: now},
		"v1": {Platform: "douyin", MaterialID: "m-vid", Kind: "video", Title: "视频标题#ai_news", PublishedAt: now},
	}
	if !matchesPost(works, activity.Entry{Platform: "sohuhao", Material: "m-art", Kind: store.KindArticle, Topic: "开源项目", At: now.Unix()}) {
		t.Fatal("article hashtag with full-width hash and adjacent punctuation should match")
	}
	if !matchesPost(works, activity.Entry{Platform: "douyin", Material: "m-vid", Kind: store.KindVideo, Topic: "AI_News", At: now.Unix()}) {
		t.Fatal("case-insensitive hashtag adjacent to title should match")
	}
	if matchesPost(works, activity.Entry{Platform: "sohuhao", Material: "m-art", Kind: store.KindVideo, Topic: "开源项目", At: now.Unix()}) {
		t.Fatal("mismatched kind should not match")
	}
}

func TestCheckMediaJSONRotation(t *testing.T) {
	// Phone portrait video encoded as 1920x1080 with -90 display matrix rotation.
	raw := []byte(`{"streams":[{"width":1920,"height":1080,"side_data_list":[{"rotation":-90}]}],"format":{"duration":"45.2"}}`)
	if err := checkMediaJSON(raw, activity.Campaign{Aspect: "竖屏", MinSeconds: 30, MaxSeconds: 60}); err != nil {
		t.Fatalf("rotated portrait video rejected: %v", err)
	}
	if err := checkMediaJSON(raw, activity.Campaign{Aspect: "横屏"}); err == nil {
		t.Fatal("rotated portrait video accepted as landscape")
	}
	// Legacy tags.rotate=90 metadata.
	rawTag := []byte(`{"streams":[{"width":1920,"height":1080,"tags":{"rotate":"90"}}],"format":{"duration":"20"}}`)
	if err := checkMediaJSON(rawTag, activity.Campaign{Aspect: "竖屏"}); err != nil {
		t.Fatalf("tags.rotate portrait video rejected: %v", err)
	}
}

func TestMergeSyncsEditedOfficialCampaign(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := activity.Open(filepath.Join(dir, "activities.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	x := &Activities{data: &Data{store: s}, catalog: catalog}
	if err := catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Items = []activity.Campaign{{
			ID: "douyin/100", Platform: "douyin", Name: "科技活动", Topic: "开源", Method: "topic", Custom: true, End: now + 3600,
		}}
		return c, nil
	}); err != nil {
		t.Fatal(err)
	}
	rem := 0
	src := activity.Source{Platform: "douyin", Checked: now}
	err = x.merge(src, []activity.Campaign{{
		ID: "douyin/100", Platform: "douyin", Name: "科技活动", End: now + 7200, Remaining: &rem, Blocked: "名额已满",
	}})
	if err != nil {
		t.Fatal(err)
	}
	got := catalog.Read().Items[0]
	if got.Topic != "开源" || !got.Custom || got.Blocked != "名额已满" || got.Remaining == nil || *got.Remaining != 0 || got.End != now+7200 {
		t.Fatalf("synced campaign=%+v", got)
	}
}

func TestPlansUsesCacheWithoutCallingModel(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSchedule(func(sc *store.Schedule) {
		sc.Platforms = map[store.Kind][]string{store.KindVideo: {"baijiahao"}}
	}); err != nil {
		t.Fatal(err)
	}
	ms, err := s.AddMaterials(store.Material{Kind: store.KindVideo, Title: "测试视频"})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := activity.Open(filepath.Join(dir, "activities.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Policy.Enabled = true
		c.Sources["baijiahao"] = activity.Source{Platform: "baijiahao", Checked: now.Add(-72 * time.Hour).Unix()}
		c.Items = []activity.Campaign{{
			ID: "baijiahao/1", Platform: "baijiahao", Name: "视频任务", Topic: "AI",
			Method: "topic", RulesChecked: true, End: now.Add(48 * time.Hour).Unix(),
		}}
		return c, nil
	}); err != nil {
		t.Fatal(err)
	}
	// radar is nil: if Plans tried to call the scoring model, it would panic.
	q := activityQueue{x: &Activities{data: &Data{store: s}, catalog: catalog}}
	plans := q.Plans(context.Background(), store.Task{MaterialID: ms[0].ID, Platform: "baijiahao", Kind: store.KindVideo})
	if len(plans) != 0 {
		t.Fatalf("uncached material should not invoke model or fabricate plans, got %+v", plans)
	}
	// Cached campaign checked > 24h ago must still remain available until its deadline.
	if reason := catalog.Read().Availability(catalog.Read().Items[0], now); reason != "" {
		t.Fatalf("cached campaign older than 24h should stay valid before deadline: %s", reason)
	}
}

func TestChannelQueriesCollectsAcrossPending(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := activity.Open(filepath.Join(dir, "activities.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSchedule(func(sc *store.Schedule) {
		sc.Platforms = map[store.Kind][]string{store.KindVideo: {"weixin-channels"}}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMaterials(
		store.Material{Kind: store.KindVideo, Title: "一", Tags: []string{"开源", "机器人"}},
		store.Material{Kind: store.KindVideo, Title: "二", Tags: []string{"编程", "开源"}},
	); err != nil {
		t.Fatal(err)
	}
	x := &Activities{data: &Data{store: s}, catalog: catalog}
	got := x.channelQueries()[store.KindVideo]
	for _, want := range []string{"开源", "机器人", "编程", "AI", "人工智能"} {
		if !slices.Contains(got, want) {
			t.Fatalf("missing query %q in %v", want, got)
		}
	}
	// Custom queries take priority and disable the hardcoded AI fallback.
	if err := x.Configure(activity.Policy{Enabled: true, ChannelQueries: []string{"独立开发", "独立开发", "科技"}}); err != nil {
		t.Fatal(err)
	}
	custom := x.channelQueries()[store.KindVideo]
	if len(custom) < 2 || custom[0] != "独立开发" || custom[1] != "科技" || slices.Contains(custom, "人工智能") {
		t.Fatalf("custom queries=%v", custom)
	}
}

func TestMatchPlatformUsesCacheUnlessRecheck(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSchedule(func(sc *store.Schedule) {
		sc.Platforms = map[store.Kind][]string{store.KindVideo: {"douyin"}}
	}); err != nil {
		t.Fatal(err)
	}
	ms, err := s.AddMaterials(store.Material{Kind: store.KindVideo, Title: "缓存测试"})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := activity.Open(filepath.Join(dir, "activities.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	item := activity.Campaign{ID: "custom/1", Platform: "douyin", Name: "活动1", Topic: "开源", Method: "topic", Custom: true, End: now.Add(time.Hour).Unix()}
	v := activity.Summary(ms[0])
	rank := (activity.Ranking{Fingerprint: activity.Version(v, []activity.Campaign{item}), Matches: []activity.Match{}}).Split(v, []activity.Campaign{item})
	if err := catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Items = []activity.Campaign{item}
		c.Matches[ms[0].ID] = rank
		return c, nil
	}); err != nil {
		t.Fatal(err)
	}
	x := &Activities{data: &Data{store: s}, catalog: catalog}
	c := catalog.Read()
	if got := x.pending(c, matchScope{platform: "douyin"}); len(got) != 0 {
		t.Fatalf("cached material should be skipped by MatchPlatform, got %+v", got)
	}
	if got := x.pending(c, matchScope{platform: "douyin", recheck: true}); len(got) != 1 {
		t.Fatalf("RematchPlatform should force recheck, got %+v", got)
	}
}

func TestCancelStopsRunningActivityJob(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := activity.Open(filepath.Join(dir, "activities.json"))
	if err != nil {
		t.Fatal(err)
	}
	x := &Activities{data: &Data{store: s}, catalog: catalog}
	started := make(chan struct{})
	done := make(chan error, 1)
	if err := x.launch("测试任务", "douyin", func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		done <- ctx.Err()
		return ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	<-started
	x.Cancel()
	if err := <-done; err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	for range 50 {
		if x.Info().Stage == "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	info := x.Info()
	if info.Stage != "" || info.Error != "" {
		t.Fatalf("after cancel expected clean state, got stage=%q error=%q", info.Stage, info.Error)
	}
}

func TestStartBrowserIsolatedFromStatsRunning(t *testing.T) {
	d := &Data{}
	ctx, release, ok := d.startBrowser(context.Background())
	if !ok {
		t.Fatal("startBrowser failed")
	}
	if d.running {
		t.Fatal("startBrowser must not mark stats as running")
	}
	d.CancelCollect()
	if ctx.Err() != nil {
		t.Fatal("CancelCollect must not cancel non-stats browser scan")
	}
	if _, _, _, statsOK := d.start(); statsOK {
		t.Fatal("stats start should be blocked while activity scan holds browser")
	}
	go func() {
		<-ctx.Done()
		release()
	}()
	d.yieldToTasks()
	if d.bgBusy {
		t.Fatal("bgBusy should be cleared after yieldToTasks")
	}
}

func TestUpgradeCatalogKindsPreservesVideoCacheAndEnablesArticles(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSchedule(func(sc *store.Schedule) {
		sc.Platforms = map[store.Kind][]string{
			store.KindVideo:   {"xiaohongshu"},
			store.KindArticle: {"xiaohongshu", "csdn"},
		}
	}); err != nil {
		t.Fatal(err)
	}
	ms, err := s.AddMaterials(
		store.Material{Kind: store.KindVideo, Title: "已有视频"},
		store.Material{Kind: store.KindArticle, Title: "待发图文", Body: "正文"},
	)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "activities.json")
	catalog, err := activity.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	legacyXhs := activity.Campaign{
		ID: "xiaohongshu/42", Platform: "xiaohongshu", Name: "AI新生", Topic: "AI新生",
		Method: "link", OfficialOpen: true, OpenEnded: true,
		PublishURL: "https://creator.xiaohongshu.com/publish/publish?activity_id=42",
	}
	legacyCSDN := activity.Campaign{
		ID: "csdn/writing/1", Platform: "csdn", Name: "技术征文", Method: "manual", Blocked: "征文活动",
	}
	v := activity.Summary(ms[0])
	rank := (activity.Ranking{
		Fingerprint: activity.Version(v, []activity.Campaign{legacyXhs}),
		Matches:     []activity.Match{{ID: legacyXhs.ID, Score: 90, Reason: "适合"}},
	}).Split(v, []activity.Campaign{legacyXhs})
	if err := catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Sources["xiaohongshu"] = activity.Source{Platform: "xiaohongshu", Checked: now.Unix()}
		c.Items = []activity.Campaign{legacyXhs, legacyCSDN}
		c.Matches[ms[0].ID] = rank
		return c, nil
	}); err != nil {
		t.Fatal(err)
	}
	x, err := newActivities(path, &Data{store: s}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := x.catalog.Read()
	if !got.Items[0].Accepts(store.KindArticle) || !got.Items[0].Accepts(store.KindVideo) {
		t.Fatalf("xhs campaign should be upgraded to accept both kinds: %+v", got.Items[0])
	}
	if got.Items[1].Blocked != "" || !slices.Equal(got.Items[1].Kinds, []store.Kind{store.KindArticle}) {
		t.Fatalf("csdn writing campaign should be unblocked as article: %+v", got.Items[1])
	}
	pending := x.pending(got, matchScope{})
	if len(pending) != 1 || pending[0].ID != ms[1].ID {
		t.Fatalf("expected only article pending (video cache preserved), got %+v", pending)
	}
}

func TestMatchUnmatchedSkipsPreviouslyMatchedAndTracksCounts(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSchedule(func(sc *store.Schedule) {
		sc.Platforms = map[store.Kind][]string{store.KindVideo: {"douyin", "xiaohongshu"}}
	}); err != nil {
		t.Fatal(err)
	}
	ms, err := s.AddMaterials(
		store.Material{ID: "m0", Kind: store.KindVideo, Title: "已匹配但活动变化"},
		store.Material{ID: "m1", Kind: store.KindVideo, Title: "仅匹配过抖音"},
		store.Material{ID: "m2", Kind: store.KindVideo, Title: "从未匹配过"},
	)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := activity.Open(filepath.Join(dir, "activities.json"))
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Hour).Unix()
	dyOld := activity.Campaign{ID: "custom/dy", Platform: "douyin", Name: "抖音活动", Topic: "开源", Method: "topic", Custom: true, End: end}
	dyNew := dyOld
	dyNew.Rules = "更新后的规则"
	xhs := activity.Campaign{ID: "custom/xhs", Platform: "xiaohongshu", Name: "小红书活动", Topic: "AI", Method: "topic", Custom: true, End: end}

	v0 := activity.Summary(ms[0])
	v1 := activity.Summary(ms[1])
	rank0 := (activity.Ranking{
		Fingerprint: activity.Version(v0, []activity.Campaign{dyOld, xhs}),
		Matches:     []activity.Match{},
	}).Split(v0, []activity.Campaign{dyOld, xhs})
	rank1 := (activity.Ranking{
		Fingerprint: activity.Version(v1, []activity.Campaign{dyNew}),
		Matches:     []activity.Match{},
	}).Split(v1, []activity.Campaign{dyNew})

	if err := catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Items = []activity.Campaign{dyNew, xhs}
		c.Matches[ms[0].ID] = rank0
		c.Matches[ms[1].ID] = rank1
		return c, nil
	}); err != nil {
		t.Fatal(err)
	}

	x := &Activities{data: &Data{store: s}, catalog: catalog}
	c := catalog.Read()

	// Normal incremental match includes stale ms[0], partially matched ms[1], and brand-new ms[2].
	if got := x.pending(c, matchScope{}); len(got) != 3 {
		t.Fatalf("incremental pending expected 3, got %+v", got)
	}
	// Unmatched-only skips stale ms[0], includes ms[1] (missing xiaohongshu) and ms[2].
	gotAll := x.pending(c, matchScope{unmatchedOnly: true})
	if len(gotAll) != 2 || slices.ContainsFunc(gotAll, func(v activity.Video) bool { return v.ID == ms[0].ID }) {
		t.Fatalf("unmatched global pending expected ms[1] & ms[2], got %+v", gotAll)
	}
	// On douyin, both ms[0] (stale) and ms[1] (matched) were matched before; only ms[2] is unmatched.
	gotDY := x.pending(c, matchScope{platform: "douyin", unmatchedOnly: true})
	if len(gotDY) != 1 || gotDY[0].ID != ms[2].ID {
		t.Fatalf("unmatched douyin pending expected only ms[2], got %+v", gotDY)
	}
	// On xiaohongshu, ms[1] and ms[2] were never matched.
	gotXHS := x.pending(c, matchScope{platform: "xiaohongshu", unmatchedOnly: true})
	if len(gotXHS) != 2 {
		t.Fatalf("unmatched xiaohongshu pending expected 2, got %+v", gotXHS)
	}
	// When analyzing only ms[1] in unmatchedOnly mode, staleCampaigns must only include xiaohongshu.
	run := activityAnalysis{catalog: c, scope: matchScope{unmatchedOnly: true}}
	items := run.staleCampaigns([]activity.Campaign{dyNew, xhs}, []activity.Video{v1})
	if len(items) != 1 || items[0].Platform != "xiaohongshu" {
		t.Fatalf("unmatched staleCampaigns expected only xiaohongshu, got %+v", items)
	}
	// Info counts must match pending counts.
	info := x.Info()
	if info.Unmatched != 2 || info.PlatformUnmatched["douyin"] != 1 || info.PlatformUnmatched["xiaohongshu"] != 2 {
		t.Fatalf("info unmatched=%d platformUnmatched=%+v", info.Unmatched, info.PlatformUnmatched)
	}
}
