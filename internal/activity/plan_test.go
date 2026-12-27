package activity

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"publisher/internal/store"
)

func TestCampaignSelection(t *testing.T) {
	now := time.Now()
	candidates := []Campaign{
		{ID: "a", Name: "影像活动", Platform: "douyin", Topic: "摄影", End: now.Add(time.Hour).Unix(), Method: "topic", Custom: true},
		{ID: "b", Name: "开源", Platform: "douyin", Topic: "开源项目", End: now.Add(time.Hour).Unix(), Method: "topic", Custom: true},
		{ID: "k", Name: "快手开源", Platform: "kuaishou", Topic: "开源项目", End: now.Add(time.Hour).Unix(), Method: "topic", Custom: true},
	}
	material := store.Material{ID: "video", Kind: store.KindVideo, Title: "解析开源项目", Tags: []string{"AI", "开源项目"}}
	catalog := Catalog{Items: candidates, Policy: Policy{Enabled: true, Auto: 90, Suggest: 75}, Matches: map[string]Ranking{}}
	request := Request{Video: material, Platform: "douyin", Platforms: []string{"douyin", "kuaishou"}, Now: now}
	catalog.Matches[material.ID] = Ranking{Version(Summary(material), Candidates(catalog, request.Platforms)), []Match{{"k", 99, "同题"}, {"b", 96, "开源"}, {"a", 74, "不相关"}}}
	p := catalog.Plan(request)
	if p == nil || p.Offer.ID != "b" || p.Required || p.Note != "" {
		t.Fatalf("plan=%+v", p)
	}
	if tags := p.Tags(material.Tags); !slices.Equal(tags, []string{"开源项目", "AI"}) || material.Tags[0] != "AI" {
		t.Fatalf("tags=%v", tags)
	}
	catalog.Ignored = map[string]bool{"b": true}
	if p = catalog.Plan(request); p != nil {
		t.Fatalf("ignored campaign auto-selected: %+v", p)
	}
	request.Video.Activities = map[string]string{"douyin": "b"}
	if p = catalog.Plan(request); p != nil {
		t.Fatalf("ignored required campaign stopped normal publishing: %+v", p)
	}
	request.Video.Activities = nil
	catalog.Ignored = nil
	request.Video.Title = "标题改了"
	if p = catalog.Plan(request); p != nil {
		t.Fatal("used stale model score")
	}
}

func TestRequiredCampaign(t *testing.T) {
	now := time.Now()
	a := Campaign{ID: "a", Name: "开源征集", Platform: "bilibili", Topic: "开源", End: now.Add(time.Hour).Unix(), Method: "topic", Custom: true}
	c := Catalog{Items: []Campaign{a}}
	r := Request{Video: store.Material{ID: "v", Kind: store.KindVideo, Activities: map[string]string{"bilibili": "a"}}, Platform: "bilibili", Platforms: []string{"bilibili"}, Now: now}
	if p := c.Plan(r); p == nil || !p.Required || p.Note != "" {
		t.Fatalf("required=%+v", p)
	}
	c.Entries = []Entry{{Material: "v", Campaign: "a", Status: "submitted"}}
	if p := c.Plan(r); p == nil || p.Note != "该视频已投过此活动" {
		t.Fatalf("duplicate=%+v", p)
	}
	c.Entries = nil
	r.Now = now.Add(2 * time.Hour)
	if p := c.Plan(r); p == nil || p.Note != "活动未开始或已截止" {
		t.Fatalf("expired=%+v", p)
	}
	r.Video.Activities = map[string]string{"bilibili": Off}
	if c.Plan(r) != nil {
		t.Fatal("disabled video enrolled")
	}
}

func TestActivityModelIgnoresUnknownCampaigns(t *testing.T) {
	b := Batch{Videos: []Video{{ID: "v"}}, Items: []Campaign{{ID: "x"}}}
	answer := func(ctx context.Context, system, input string, out any) error {
		return json.Unmarshal([]byte(`{"results":[{"video":"v","matches":[{"id":"invented","score":99,"reason":"bad"}]}]}`), out)
	}
	if _, err := Assess(context.Background(), answer, b); err == nil {
		t.Fatal("invented activity accepted")
	}
}
