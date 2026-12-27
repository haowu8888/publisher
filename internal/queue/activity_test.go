package queue

import (
	"errors"
	"slices"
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
