package queue

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"publisher/internal/activity"
	"publisher/internal/platforms"
	"publisher/internal/store"
)

func TestChooseActivityChecksNextCandidate(t *testing.T) {
	job := platforms.Job{Material: store.Material{Kind: store.KindVideo, Tags: []string{"AI"}}, Report: func(string) {}}
	options := []activity.Plan{
		{Offer: activity.Campaign{ID: "top", Topic: "失效话题"}, Score: 98},
		{Offer: activity.Campaign{ID: "next", Topic: "可投话题"}, Score: 80},
	}
	var checked []string
	check := func(p activity.Plan, m store.Material) error {
		checked = append(checked, p.Offer.ID)
		if p.Offer.ID == "top" {
			return errors.New("报名已关闭")
		}
		return nil
	}
	result, plan := chooseActivity(job, options, check)
	if plan == nil || plan.Offer.ID != "next" || !slices.Equal(checked, []string{"top", "next"}) {
		t.Fatalf("checks=%v plan=%+v", checked, plan)
	}
	if !slices.Equal(result.Material.Tags, []string{"可投话题", "AI"}) || !slices.Equal(job.Material.Tags, []string{"AI"}) {
		t.Fatalf("prepared=%v original=%v", result.Material.Tags, job.Material.Tags)
	}
	checked = nil
	options[0].Required = true
	result, plan = chooseActivity(job, options, check)
	if plan == nil || plan.Note != "报名已关闭" || result.Activity != nil || !slices.Equal(checked, []string{"top"}) {
		t.Fatalf("required plan checks=%v plan=%+v", checked, plan)
	}
}

func TestPrepareActivityBaijiahaoPromo(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	q := &Queue{store: s}
	target := platforms.Get("baijiahao")
	plan := activity.Plan{Offer: activity.Campaign{ID: "baijiahao/1", Platform: "baijiahao", Method: "manual"}}
	m := store.Material{ID: "m1", Kind: store.KindVideo, Title: "测试视频"}

	// Global promo ON with default platform map (nil) enables Baijiahao promo and must block official activity.
	if _, err := s.UpdateSettings(func(st *store.Settings) {
		st.Promo = store.Promo{On: true}
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.prepareActivity(context.Background(), target, plan, m, store.ModeAuto); err == nil || !strings.Contains(err.Error(), "引流语") {
		t.Fatalf("expected promo block with default-on platform, got %v", err)
	}

	// Global promo OFF with stale Platforms["baijiahao"]=true must NOT block.
	if _, err := s.UpdateSettings(func(st *store.Settings) {
		st.Promo = store.Promo{On: false, Platforms: map[string]bool{"baijiahao": true}}
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.prepareActivity(context.Background(), target, plan, m, store.ModeAuto); err != nil {
		t.Fatalf("expected no block when promo is globally off, got %v", err)
	}

	// Global promo ON with Baijiahao explicitly off must NOT block.
	if _, err := s.UpdateSettings(func(st *store.Settings) {
		st.Promo = store.Promo{On: true, Platforms: map[string]bool{"baijiahao": false}}
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.prepareActivity(context.Background(), target, plan, m, store.ModeAuto); err != nil {
		t.Fatalf("expected no block when baijiahao promo is disabled, got %v", err)
	}
}

func TestOutcomeReviewRequiresSelectedAndEmptyName(t *testing.T) {
	task := store.Task{ID: "t1", MaterialID: "m1", Platform: "douyin", Mode: store.ModeReview, Kind: store.KindVideo}
	unselected := outcome(task, activity.Plan{Offer: activity.Campaign{ID: "a1", Name: "活动A"}}, nil)
	if unselected.Status != "skipped" {
		t.Fatalf("unselected review task should be skipped, got %+v", unselected)
	}
	selected := outcome(task, activity.Plan{Offer: activity.Campaign{ID: "a1", Name: "活动A"}, Selected: true}, nil)
	if selected.Status != "review" {
		t.Fatalf("selected review task should be review, got %+v", selected)
	}
	missing := activity.Plan{Required: true, Note: "指定活动已下架，请重新选择"}
	if strings.Contains(missing.Describe(), "「」") {
		t.Fatalf("empty offer name should not produce empty quotes: %q", missing.Describe())
	}
}
