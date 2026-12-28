package main

import (
	"path/filepath"
	"testing"
	"time"

	"publisher/internal/activity"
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
