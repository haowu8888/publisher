package stats

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRecordMarks(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "stats.json"))
	if err != nil {
		t.Fatal(err)
	}
	pub := time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)
	read := func(at time.Time, views int64) {
		w := Work{ID: "a", Title: "t", PublishedAt: pub, Metrics: Metrics{Views: views}}
		old := Work{ID: "old", Title: "o", PublishedAt: pub.AddDate(0, 0, -20), Metrics: Metrics{Views: 9}}
		if err := s.Record("p", []Work{w, old}, 10, at, func(Work) string { return "m" }); err != nil {
			t.Fatal(err)
		}
	}
	read(pub.Add(2*time.Hour), 5)
	read(pub.Add(26*time.Hour), 50)
	read(pub.Add(30*time.Hour), 60)
	read(pub.Add(80*time.Hour), 90)

	s, err = Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	d := s.Data()
	w := d.Works["p/a"]
	if w.MaterialID != "m" || w.Metrics.Views != 90 {
		t.Fatalf("work = %+v", w)
	}
	// The first read past a day stands for the day; later reads do not move it.
	if w.Marks["1d"].Views != 50 || w.Marks["3d"].Views != 90 {
		t.Fatalf("marks = %+v", w.Marks)
	}
	if _, ok := w.Marks["7d"]; ok {
		t.Fatal("7d mark before 7 days")
	}
	// A work first read long after publishing has no early marks.
	if m := d.Works["p/old"].Marks; m["1d"] != (Metrics{}) || m["3d"] != (Metrics{}) {
		t.Fatalf("old marks = %+v", m)
	}
	if d.Followers["p"][pub.Format(time.DateOnly)] != 10 {
		t.Fatalf("followers = %v", d.Followers)
	}
}
