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

func TestDailyGains(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "stats.json"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)
	old := Work{ID: "old", PublishedAt: at.AddDate(0, 0, -20), Metrics: Metrics{Views: 1000}}
	read := func(now time.Time, works ...Work) {
		if err := s.Record("p", works, -1, now, nil); err != nil {
			t.Fatal(err)
		}
	}
	// The first read sets the base.
	read(at, old)
	old.Metrics.Views = 1030
	fresh := Work{ID: "new", PublishedAt: at.Add(time.Hour), Metrics: Metrics{Views: 50, Likes: 2}}
	read(at.Add(3*time.Hour), old, fresh)
	fresh.Metrics.Views = 80
	read(at.Add(16*time.Hour), old, fresh) // the next day
	d := s.Data()
	if g := d.Daily["p"]["2026-12-09"]; g.Views != 80 || g.Likes != 2 {
		t.Fatalf("12-09 = %+v", g)
	}
	if g := d.Daily["p"]["2026-12-10"]; g.Views != 30 {
		t.Fatalf("12-10 = %+v", g)
	}
	if g := d.Works["p/new"].Gains; g["2026-12-09"] != 50 || g["2026-12-10"] != 30 {
		t.Fatalf("gains = %v", g)
	}
	// A read listing a work twice, once without its counts, or showing fewer
	// views, gains nothing, and the next read only what it really rose.
	zero := old
	zero.Metrics = Metrics{}
	read(at.Add(17*time.Hour), old, zero)
	read(at.Add(18*time.Hour), zero)
	old.Metrics.Views = 1040
	read(at.Add(19*time.Hour), old)
	if g := s.Data().Daily["p"]["2026-12-10"]; g.Views != 40 {
		t.Fatalf("12-10 after a bad read = %+v", g)
	}
	if err := s.MarkFull(at); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if !reopened.LastFull().Equal(at) {
		t.Fatalf("LastFull = %v, want %v", reopened.LastFull(), at)
	}
}
