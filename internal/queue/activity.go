package queue

import (
	"context"
	"errors"
	"log"
	"time"

	"publisher/internal/activity"
	"publisher/internal/platforms"
	"publisher/internal/store"
)

type Campaigns interface {
	Plan(context.Context, store.Task) *activity.Plan
	Log(activity.Entry) error
}

func (q *Queue) SetCampaigns(c Campaigns) { q.campaigns = c }

type delivery struct {
	target *platforms.Platform
	note   string
	job    platforms.Job
}

func (q *Queue) post(ctx context.Context, t store.Task, d delivery) (string, error) {
	if q.campaigns == nil || d.job.Material.Kind != store.KindVideo {
		return d.note, d.target.Publish(ctx, q.browser, d.job)
	}
	plan := q.campaigns.Plan(ctx, t)
	if plan == nil {
		return d.note, d.target.Publish(ctx, q.browser, d.job)
	}
	j := d.job
	j.Report(plan.Describe())
	candidate := j.Material
	candidate.Tags = plan.Tags(j.Material.Tags)
	if plan.Note == "" {
		promo := q.store.Settings().Promo
		if promo.Platforms[t.Platform] && t.Platform == "baijiahao" && !plan.Offer.Custom {
			plan.Note = "活动要求无营销推广，该平台已启用引流语"
		}
	}
	if plan.Note == "" {
		if err := d.target.Allow(candidate, t.Mode); err != nil {
			plan.Note = err.Error()
		}
	}
	if plan.Note == "" {
		if err := platforms.Enroll(ctx, q.browser, *plan, t.Mode); err != nil {
			plan.Note = err.Error()
		}
	}
	if plan.Note != "" && plan.Required {
		return q.activityResult(t, d, *plan, errors.New(plan.Describe()))
	}
	if plan.Note == "" {
		j.Activity = plan
		j.Material = candidate
	}
	err := d.target.Publish(ctx, q.browser, j)
	return q.activityResult(t, d, *plan, err)
}

func (q *Queue) activityResult(t store.Task, d delivery, plan activity.Plan, err error) (string, error) {
	e := outcome(t, plan, err)
	e.Title = d.job.Material.Title
	if saveErr := q.campaigns.Log(e); saveErr != nil {
		log.Println("activity history:", saveErr)
		// A failed log write cannot make an already published task retryable.
		return d.note + "（活动记录保存失败：" + saveErr.Error() + "）", err
	}
	return d.note + "（" + e.Name + " · " + e.Note + "）", err
}

func outcome(t store.Task, p activity.Plan, err error) activity.Entry {
	e := activity.Entry{Task: t.ID, Material: t.MaterialID, Platform: t.Platform, Campaign: p.Offer.ID, Name: p.Offer.Name, At: time.Now().Unix()}
	e.Topic = p.Offer.Topic
	switch {
	case err != nil:
		e.Status, e.Note = "failed", err.Error()
	case p.Note != "":
		e.Status, e.Note = "skipped", p.Note
	case t.Mode == store.ModeReview:
		e.Status, e.Note = "review", "等待人工提交"
	case p.Selected:
		e.Status, e.Note = "submitted", "已带活动话题，待平台确认"
	default:
		e.Status, e.Note = "skipped", "未核实活动关联"
	}
	return e
}
