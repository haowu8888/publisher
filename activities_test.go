package main

import (
	"errors"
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

func TestAutoRefreshBackoff(t *testing.T) {
	x := &Activities{}
	if !x.canAutoRefresh(time.Now()) {
		t.Fatal("initial auto refresh should be allowed")
	}
	x.noteRefreshResult(errors.New("network"))
	if x.canAutoRefresh(time.Now()) {
		t.Fatal("failed refresh should activate backoff")
	}
	x.noteRefreshResult(nil)
	if !x.canAutoRefresh(time.Now()) {
		t.Fatal("successful refresh should clear backoff")
	}
}

func TestChannelQueriesCollectsAcrossPending(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "data.json"))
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
	x := &Activities{data: &Data{store: s}}
	got := x.channelQueries()[store.KindVideo]
	for _, want := range []string{"开源", "机器人", "编程", "AI", "人工智能"} {
		if !slices.Contains(got, want) {
			t.Fatalf("missing query %q in %v", want, got)
		}
	}
}

func TestStartBrowserIsolatedFromStatsRunning(t *testing.T) {
	d := &Data{}
	ctx, release, ok := d.startBrowser()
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
