// Package stats keeps what the platforms report about the published works:
// views, likes and the like per work, and each account's followers by day,
// as a JSON file beside the app's data.json. The platforms' creator centers
// are read by package platforms; matching their works to the library's
// materials is left to the caller.
package stats

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"publisher/internal/fileutil"
)

// Metrics are a work's counts at one time. A platform that shows no such
// count leaves it zero.
type Metrics struct {
	Views     int64 `json:"views"`
	Likes     int64 `json:"likes"`
	Comments  int64 `json:"comments"`
	Shares    int64 `json:"shares"`
	Favorites int64 `json:"favorites"`
}

// Work is one published video or post on a platform.
type Work struct {
	Platform string `json:"platform"`
	// ID is the platform's own id of the work.
	ID    string `json:"id"`
	Title string `json:"title"`
	// Text is the work's description, kept only for matching it to a
	// material.
	Text string `json:"-"`
	// Kind is "video" or "article", as the library's materials.
	Kind        string    `json:"kind"`
	URL         string    `json:"url,omitempty"`
	PublishedAt time.Time `json:"publishedAt"`
	// MaterialID is the library material the work was published from,
	// once matched.
	MaterialID string `json:"materialId,omitempty"`
	// Metrics are the latest counts, read at CheckedAt.
	Metrics Metrics `json:"metrics"`
	// ViewsPending marks a video whose old post reads cannot serve as a play baseline.
	ViewsPending bool      `json:"viewsPending,omitempty"`
	CheckedAt    time.Time `json:"checkedAt"`
	// Marks are the counts at set ages after publishing, by Mark name, so
	// works published at different times compare alike.
	Marks map[string]Metrics `json:"marks,omitempty"`
	// Gains are the views the work gained each local day, "2006-01-02", of
	// the last GainDays, for the weekly review.
	Gains map[string]int64 `json:"gains,omitempty"`
}

// Gain is what a platform's works gained in a day: the sums of how much
// each work's counts rose since the read before.
type Gain struct {
	Unsplit bool  `json:"unsplit,omitempty"`
	Views   int64 `json:"views"`
	// Reads is the article portion of Views.
	Reads    int64 `json:"reads,omitempty"`
	Likes    int64 `json:"likes"`
	Comments int64 `json:"comments"`
}

// Keep the twelve displayed weeks plus the current partial week.
const GainDays = 13 * 7

// KeepDays is how long works, daily gains and follower history are kept:
// past the 60-day stats table and the radar's 120-day tag window.
const KeepDays = 180

// freshAge is how young a work first read may be for all its counts to
// count as gained; an older one first read (as when the stats began) only
// sets the base.
const freshAge = 3 * day

// Key identifies w among all platforms' works.
func (w *Work) Key() string { return w.Platform + "/" + w.ID }

// Mark is an age after publishing at which a work's counts are kept. A
// read within Grace after the age stands for it; a work first read later
// than that, as one published before the app kept stats, has no count for
// the age.
type Mark struct {
	Name  string
	Age   time.Duration
	Grace time.Duration
}

const day = 24 * time.Hour

// Marks are the ages a work's counts are kept at.
var Marks = []Mark{
	{"1d", day, 12 * time.Hour},
	{"3d", 3 * day, day},
	{"7d", 7 * day, 2 * day},
	{"30d", 30 * day, 5 * day},
}

// Run is how a platform's last read went.
type Run struct {
	At    time.Time `json:"at"`
	Works int       `json:"works"`
	Error string    `json:"error,omitempty"`
}

// Data is everything the file holds.
type Data struct {
	SplitViews     bool             `json:"splitViews"`
	WeiboPlaysFrom string           `json:"weiboPlaysFrom,omitempty"`
	Works          map[string]*Work `json:"works"`
	// Followers are each platform's follower counts by local date,
	// "2006-01-02", the last read of the day.
	Followers map[string]map[string]int64 `json:"followers"`
	// Daily is each platform's gains by local date.
	Daily map[string]map[string]Gain `json:"daily"`
	Runs  map[string]Run             `json:"runs"`
	// LastRun is when stats were last read from any platform.
	LastRun time.Time `json:"lastRun"`
	// LastFull is when a full 35-day read last completed.
	LastFull time.Time `json:"lastFull,omitzero"`
}

// Store is the stats file.
type Store struct {
	path string
	mu   sync.Mutex
	d    Data
}

// Open reads the stats file at path, or starts an empty one.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(data, &s.d); err != nil {
			// Stats can be read again; the materials cannot. Keep the bad
			// file for a look and start over.
			os.Rename(path, path+".corrupt")
			s.d = Data{}
		}
	}
	if s.d.Works == nil {
		s.d.Works = map[string]*Work{}
	}
	if s.d.Followers == nil {
		s.d.Followers = map[string]map[string]int64{}
	}
	if s.d.Runs == nil {
		s.d.Runs = map[string]Run{}
	}
	if s.d.Daily == nil {
		s.d.Daily = map[string]map[string]Gain{}
	}
	if !s.d.SplitViews {
		s.restoreArticleReads()
		s.d.SplitViews = true
	}
	return s, nil
}

// Record takes in what a read of platform found at now: its works, and its
// followers unless negative. match names the material a work not matched
// before was published from, or "".
func (s *Store) Record(platform string, works []Work, followers int64, now time.Time, match func(Work) string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	today := now.Format(time.DateOnly)
	if platform == "weibo" && s.d.WeiboPlaysFrom == "" {
		s.d.WeiboPlaysFrom = today
	}
	// The platform's very first read only sets the base.
	first := true
	for _, w := range s.d.Works {
		if w.Platform == platform {
			first = false
			break
		}
	}
	// A work listed twice in one read (a pinned one, or a second list the
	// page fetched with the counts left out) counts once, with its higher
	// views; otherwise the lower one is kept and the next read gains it all
	// again.
	seen := map[string]int{}
	var list []Work
	for _, w := range works {
		w.Platform = platform
		if i, ok := seen[w.Key()]; ok {
			if w.Metrics.Views > list[i].Metrics.Views {
				list[i] = w
			}
			continue
		}
		seen[w.Key()] = len(list)
		list = append(list, w)
	}
	var gain Gain
	for _, w := range list {
		old := s.d.Works[w.Key()]
		if old != nil && w.Metrics.Views < old.Metrics.Views {
			// Views do not go down; a read that shows fewer (as 0 on
			// 2026-12-12 on Kuaishou) is wrong and keeps the counts before.
			w.Metrics = old.Metrics
		}
		var g Metrics
		if old != nil {
			w.MaterialID, w.Marks, w.Gains = old.MaterialID, old.Marks, old.Gains
			g = Metrics{Views: max(0, w.Metrics.Views-old.Metrics.Views), Likes: max(0, w.Metrics.Likes-old.Metrics.Likes), Comments: max(0, w.Metrics.Comments-old.Metrics.Comments)}
			if old.ViewsPending {
				g.Views = 0
			}
		} else if !first && now.Sub(w.PublishedAt) <= freshAge {
			g = w.Metrics
		}
		gain.Views += g.Views
		if w.Kind == "article" {
			gain.Reads += g.Views
		}
		gain.Likes += g.Likes
		gain.Comments += g.Comments
		if g.Views > 0 {
			if w.Gains == nil {
				w.Gains = map[string]int64{}
			}
			w.Gains[today] += g.Views
		}
		if w.MaterialID == "" && match != nil {
			w.MaterialID = match(w)
		}
		w.CheckedAt = now
		age := now.Sub(w.PublishedAt)
		for _, m := range Marks {
			if _, ok := w.Marks[m.Name]; !ok && age >= m.Age && age < m.Age+m.Grace {
				if w.Marks == nil {
					w.Marks = map[string]Metrics{}
				}
				w.Marks[m.Name] = w.Metrics
			}
		}
		s.d.Works[w.Key()] = &w
	}
	if gain != (Gain{}) {
		if s.d.Daily[platform] == nil {
			s.d.Daily[platform] = map[string]Gain{}
		}
		g := s.d.Daily[platform][today]
		g.Views += gain.Views
		g.Reads += gain.Reads
		g.Likes += gain.Likes
		g.Comments += gain.Comments
		s.d.Daily[platform][today] = g
	}
	if followers >= 0 {
		if s.d.Followers[platform] == nil {
			s.d.Followers[platform] = map[string]int64{}
		}
		s.d.Followers[platform][today] = followers
	}
	s.d.Runs[platform] = Run{At: now, Works: len(list)}
	s.d.LastRun = now
	s.prune(now)
	return s.save()
}

// Failed records that reading platform failed at now.
func (s *Store) Failed(platform string, err error, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.d.Runs[platform]
	r.At, r.Error = now, err.Error()
	s.d.Runs[platform] = r
	s.d.LastRun = now
	return s.save()
}

// Matched names the material of each work that has none yet, by match,
// as after materials were imported or published since the works were read.
func (s *Store) Matched(match func(Work) string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, w := range s.d.Works {
		if w.MaterialID == "" {
			if id := match(*w); id != "" {
				w.MaterialID, changed = id, true
			}
		}
	}
	if !changed {
		return nil
	}
	return s.save()
}

// Data returns a copy of the stats.
func (s *Store) Data() Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := Data{
		SplitViews:     s.d.SplitViews,
		WeiboPlaysFrom: s.d.WeiboPlaysFrom,
		Works:          make(map[string]*Work, len(s.d.Works)),
		Followers:      make(map[string]map[string]int64, len(s.d.Followers)),
		Runs:           maps.Clone(s.d.Runs),
		LastRun:        s.d.LastRun,
		LastFull:       s.d.LastFull,
	}
	for k, w := range s.d.Works {
		c := *w
		c.Marks = maps.Clone(w.Marks)
		c.Gains = maps.Clone(w.Gains)
		d.Works[k] = &c
	}
	d.Daily = make(map[string]map[string]Gain, len(s.d.Daily))
	for p, g := range s.d.Daily {
		d.Daily[p] = maps.Clone(g)
	}
	for p, f := range s.d.Followers {
		d.Followers[p] = maps.Clone(f)
	}
	return d
}

// PlatformSummary returns one platform's run record and follower counts
// without cloning every work and daily map.
func (s *Store) PlatformSummary(id string) (Run, map[string]int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.Runs[id], maps.Clone(s.d.Followers[id])
}

func (s *Store) prune(now time.Time) {
	if now.IsZero() {
		return
	}
	gainCut := now.AddDate(0, 0, -GainDays).Format(time.DateOnly)
	keepCut := now.AddDate(0, 0, -KeepDays).Format(time.DateOnly)
	workCut := now.Add(-KeepDays * day)
	for k, w := range s.d.Works {
		if !w.PublishedAt.IsZero() && w.PublishedAt.Before(workCut) {
			delete(s.d.Works, k)
			continue
		}
		for d := range w.Gains {
			if d < gainCut {
				delete(w.Gains, d)
			}
		}
		if len(w.Gains) == 0 {
			w.Gains = nil
		}
	}
	for p, days := range s.d.Daily {
		for d := range days {
			if d < keepCut {
				delete(days, d)
			}
		}
		if len(days) == 0 {
			delete(s.d.Daily, p)
		}
	}
	for p, days := range s.d.Followers {
		for d := range days {
			if d < keepCut {
				delete(days, d)
			}
		}
		if len(days) == 0 {
			delete(s.d.Followers, p)
		}
	}
}

// LastRun is when stats were last read.
func (s *Store) LastRun() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.LastRun
}

// LastFull is when a full 35-day read last completed.
func (s *Store) LastFull() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.LastFull
}

// MarkFull records when a full 35-day read completed.
func (s *Store) MarkFull(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.LastFull = now
	return s.save()
}

// Sorted returns works newest first.
func Sorted(works map[string]*Work) []*Work {
	out := slices.Collect(maps.Values(works))
	slices.SortFunc(out, func(a, b *Work) int { return b.PublishedAt.Compare(a.PublishedAt) })
	return out
}

func (s *Store) save() error {
	data, err := json.Marshal(s.d)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.path, data, 0o644)
}
