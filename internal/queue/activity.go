package queue

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"publisher/internal/activity"
	"publisher/internal/platforms"
	"publisher/internal/promo"
	"publisher/internal/store"
)

type Campaigns interface {
	Plans(context.Context, store.Task) []activity.Plan
	Log(activity.Entry) error
}

func (q *Queue) SetCampaigns(c Campaigns) { q.campaigns = c }

type delivery struct {
	target *platforms.Platform
	note   string
	job    platforms.Job
}

func (q *Queue) post(ctx context.Context, t store.Task, d delivery) (string, error) {
	if q.campaigns == nil {
		return d.note, d.target.Publish(ctx, q.browser, d.job)
	}
	plans := q.campaigns.Plans(ctx, t)
	job, plan := chooseActivity(d.job, plans, func(p activity.Plan, candidate store.Material) error {
		return q.prepareActivity(ctx, d.target, p, candidate, d.job.Mode)
	})
	if plan == nil {
		return d.note, d.target.Publish(ctx, q.browser, job)
	}
	if plan.Required && plan.Note != "" {
		return q.activityResult(t, d, *plan, errors.New(plan.Describe()))
	}
	err := d.target.Publish(ctx, q.browser, job)
	return q.activityResult(t, d, *plan, err)
}

func chooseActivity(j platforms.Job, plans []activity.Plan, check func(activity.Plan, store.Material) error) (platforms.Job, *activity.Plan) {
	var skipped *activity.Plan
	for _, plan := range plans {
		j.Report(plan.Describe())
		candidate := j.Material
		if plan.Note == "" {
			plan.AddedTopics = addedTopics(j.Material.Tags, plan.Offer)
			candidate.Tags = plan.Tags(candidate.Tags)
			if err := check(plan, candidate); err != nil {
				plan.Note = err.Error()
			}
		}
		if plan.Note == "" {
			j.Activity = &plan
			j.Material = candidate
			return j, &plan
		}
		if plan.Required {
			return j, &plan
		}
		j.Report(plan.Describe())
		if skipped == nil {
			skipped = &plan
		}
	}
	return j, skipped
}

func addedTopics(existing []string, a activity.Campaign) []string {
	if a.PickerMethod() {
		return nil
	}
	var added []string
	for _, topic := range a.RequiredTopics() {
		if !slices.ContainsFunc(existing, func(t string) bool { return strings.EqualFold(strings.Trim(t, "#"), topic) }) {
			added = append(added, topic)
		}
	}
	return added
}

func (q *Queue) prepareActivity(ctx context.Context, target *platforms.Platform, p activity.Plan, m store.Material, mode store.Mode) error {
	if target.ID == "baijiahao" && !p.Offer.Custom && promo.Enabled(q.store.Settings().Promo, target.ID) {
		return errors.New("活动要求无营销推广，该平台已启用引流语")
	}
	if err := target.Allow(m, mode); err != nil {
		return err
	}
	return platforms.Enroll(ctx, q.browser, p, m, mode)
}

func (q *Queue) activityResult(t store.Task, d delivery, plan activity.Plan, err error) (string, error) {
	e := outcome(t, plan, err)
	e.Title = d.job.Material.Title
	e.Kind = d.job.Material.Kind
	if saveErr := q.campaigns.Log(e); saveErr != nil {
		log.Println("activity history:", saveErr)
		// A failed log write cannot make an already published task retryable.
		return d.note + "（活动记录保存失败：" + saveErr.Error() + "）", err
	}
	if e.Name == "" {
		return d.note + "（" + e.Note + "）", err
	}
	return d.note + "（" + e.Name + " · " + e.Note + "）", err
}

func outcome(t store.Task, p activity.Plan, err error) activity.Entry {
	e := activity.Entry{Task: t.ID, Material: t.MaterialID, Platform: t.Platform, Campaign: p.Offer.ID, Name: p.Offer.Name, At: time.Now().Unix()}
	e.Kind = t.Kind
	e.Topic = p.Offer.Topic
	switch {
	case err != nil:
		e.Status, e.Note = "failed", err.Error()
	case p.Note != "":
		e.Status, e.Note = "skipped", p.Note
	case t.Mode == store.ModeReview && p.Selected:
		e.Status, e.Note = "review", "等待人工提交"
	case p.Selected:
		e.Status, e.Note = "submitted", "已带活动话题，待平台确认"
		if p.Offer.Method == activity.ChannelEvent {
			e.Note = "发布时已选择活动，待平台确认"
		} else if p.Offer.Method == activity.JuejinTheme {
			e.Note = "发布时已选择创作话题，待平台确认"
		}
	default:
		e.Status, e.Note = "skipped", "未核实活动关联"
	}
	return e
}
