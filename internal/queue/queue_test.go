package queue

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"publisher/internal/store"
)

func TestDailyLimitEnforced(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []store.Material{
		{ID: "v1", Kind: store.KindVideo, Title: "测试视频标题一"},
		{ID: "a1", Kind: store.KindArticle, Title: "测试文章标题一"},
		{ID: "a2", Kind: store.KindArticle, Title: "测试文章标题二"},
	} {
		if err := s.PutMaterial(m); err != nil {
			t.Fatal(err)
		}
	}
	// Unconfigured (default): unlimited.
	q := &Queue{store: s, onUpdate: func(store.Task) {}, wake: make(chan struct{}, 1)}
	if _, err := q.Add("v1", []string{"qie"}, store.ModeAuto); err != nil {
		t.Fatalf("unlimited add 1: %v", err)
	}
	if _, err := q.Add("a1", []string{"qie"}, store.ModeAuto); err != nil {
		t.Fatalf("unlimited add 2: %v", err)
	}
	// Cancel those two so we start fresh with daily limit = 1.
	for _, task := range s.Tasks() {
		if _, err := s.UpdateTask(task.ID, func(t *store.Task) { t.Status = store.StatusCanceled }); err != nil {
			t.Fatal(err)
		}
	}
	st := s.Settings()
	st.DailyLimits = map[string]int{"qie": 1}
	if err := s.SetSettings(st); err != nil {
		t.Fatal(err)
	}

	// First publish (video) succeeds in queueing.
	tasks, err := q.Add("v1", []string{"qie"}, store.ModeAuto)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("first add within limit: tasks=%d err=%v", len(tasks), err)
	}
	// Second publish (article) is blocked because video + article share the limit.
	if _, err := q.Add("a1", []string{"qie", "kuaishou"}, store.ModeAuto); err == nil || !strings.Contains(err.Error(), "企鹅号已达今日发布上限") {
		t.Fatalf("second add over limit = %v, want daily limit error", err)
	}
	// Other platforms without a limit still work.
	if _, err := q.Add("a1", []string{"weixin-mp"}, store.ModeAuto); err != nil {
		t.Fatalf("unlimited platform blocked: %v", err)
	}

	// Running head task (t1) sees includePending=false and excludes itself -> allowed.
	if err := q.checkDailyLimit("qie", false, tasks[0].ID); err != nil {
		t.Fatalf("head task self-check failed: %v", err)
	}

	// Mark t1 failed -> quota freed -> retry succeeds.
	if _, err := s.UpdateTask(tasks[0].ID, func(t *store.Task) { t.Status = store.StatusFailed }); err != nil {
		t.Fatal(err)
	}
	if err := q.Retry(tasks[0].ID); err != nil {
		t.Fatalf("retry after failure: %v", err)
	}

	// Mark t1 succeeded -> retrying another failed qie task is blocked.
	if _, err := s.UpdateTask(tasks[0].ID, func(t *store.Task) { t.Status = store.StatusSuccess }); err != nil {
		t.Fatal(err)
	}
	failed := store.Task{ID: "failed-a2", MaterialID: "a2", Platform: "qie", Mode: store.ModeAuto, Status: store.StatusFailed, UpdatedAt: time.Now()}
	if err := s.AddTask(failed); err != nil {
		t.Fatal(err)
	}
	if err := q.Retry(failed.ID); err == nil || !strings.Contains(err.Error(), "企鹅号已达今日发布上限") {
		t.Fatalf("retry over limit = %v, want daily limit error", err)
	}
}
