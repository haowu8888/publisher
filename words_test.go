package main

import (
	"path/filepath"
	"testing"

	"publisher/internal/store"
	"publisher/internal/wording"
)

// TestWordsSave stores the words in data.json and uses them at once.
func TestWordsSave(t *testing.T) {
	defer wording.Configure(wording.Config{})
	path := filepath.Join(t.TempDir(), "data.json")
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	w := &Words{store: s}
	if _, err := w.Save(wording.Config{Own: []wording.Rule{{Word: "(坏", Regex: true}}}); err == nil {
		t.Fatal("bad regex saved")
	}
	if _, err := w.Save(wording.Config{Own: []wording.Rule{{Word: "x", Platforms: []string{"youtube"}}}}); err == nil {
		t.Fatal("YouTube taken")
	}
	info, err := w.Save(wording.Config{
		Own: []wording.Rule{{Word: "闲鱼", Block: true, Platforms: []string{"xiaohongshu"}, Note: "测试"}},
		Off: []string{"vpn"}, Skipped: []string{wording.Suggested[0].Word},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Suggested) != len(wording.Suggested)-2 { // skipped, and 闲鱼 already own
		t.Errorf("suggested: %d", len(info.Suggested))
	}
	hits := wording.Check(wording.Text{Text: "闲鱼，科学上网"})
	if len(hits) != 1 || hits[0].Word != "闲鱼" || !hits[0].Block || hits[0].Platforms[0] != "xiaohongshu" {
		t.Errorf("hits: %+v", hits)
	}
	s2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s2.Settings().Wording
	if len(got.Own) != 1 || got.Own[0].Word != "闲鱼" || got.Own[0].ID == "" || len(got.Off) != 1 || got.Off[0] != "vpn" || len(got.Skipped) != 1 {
		t.Errorf("reopened: %+v", got)
	}
	// Try uses the draft, not what was saved.
	try := w.Try(wording.Config{Own: []wording.Rule{{Word: "代写"}, {Word: "(坏", Regex: true}}}, wording.Text{Text: "论文代写，科学上网"})
	if len(try.Hits) != 2 || try.Error == "" {
		t.Errorf("try: %+v", try)
	}
}
