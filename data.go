package main

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"publisher/internal/browser"
	"publisher/internal/platforms"
	"publisher/internal/stats"
	"publisher/internal/store"

	"github.com/egoist/mygo"
)

// StatsUpdated is sent when a read of the platforms' stats starts and when
// it ends.
var StatsUpdated = mygo.NewEvent[StatsInfo]("statsUpdated")

const (
	// statsSince is how far back each read goes: the oldest age a work's
	// counts are kept at, and some.
	statsSince = 35 * 24 * time.Hour
	// statsEvery is the least time between the reads that follow the
	// schedule's tasks.
	statsEvery = 3 * time.Hour
	// statsDaily is how stale the stats may get before the app reads them
	// on its own, opening the browser if it must.
	statsDaily = 24 * time.Hour
	// statsShown is how far back the 数据 page lists works.
	statsShown = 60 * 24 * time.Hour
)

// Data reads the platforms' stats (views, likes, followers) for the 数据
// page: after each round of the schedule's tasks while the browser is
// open anyway, once a day otherwise, and when the user asks.
type Data struct {
	store    *store.Store
	stats    *stats.Store
	browser  *browser.Browser
	accounts *Accounts

	mu      sync.Mutex
	running bool
	// platform is the one being read, for the page to show.
	platform string
}

// StatsInfo is what the 数据 page shows.
type StatsInfo struct {
	Running bool `json:"running"`
	// Platform is the name of the platform being read.
	Platform  string           `json:"platform,omitempty"`
	LastRun   time.Time        `json:"lastRun"`
	Platforms []PlatformStats  `json:"platforms"`
	Works     []*stats.Work    `json:"works"`
	Titles    map[string]Title `json:"titles"`
	// Auto is whether the app reads the stats by itself.
	Auto bool `json:"auto"`
}

// Title is a material's title and kind, by its id, for the works matched
// to it.
type Title struct {
	Title string     `json:"title"`
	Kind  store.Kind `json:"kind"`
}

// PlatformStats is a platform's followers and how its last read went.
type PlatformStats struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Followers are by local date, oldest first.
	Followers []DayCount `json:"followers"`
	Run       stats.Run  `json:"run"`
}

// DayCount is a count on a date, "2006-01-02".
type DayCount struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

// Info returns the stats of the works published in the last 60 days.
func (d *Data) Info() StatsInfo {
	data := d.stats.Data()
	d.mu.Lock()
	info := StatsInfo{Running: d.running, Platform: d.platform, LastRun: data.LastRun, Titles: map[string]Title{}, Auto: !d.store.Settings().NoStats}
	d.mu.Unlock()
	for _, p := range platforms.All {
		if p.Stats == nil {
			continue
		}
		ps := PlatformStats{ID: p.ID, Name: p.Name, Run: data.Runs[p.ID], Followers: []DayCount{}}
		for date, n := range data.Followers[p.ID] {
			ps.Followers = append(ps.Followers, DayCount{date, n})
		}
		slices.SortFunc(ps.Followers, func(a, b DayCount) int { return strings.Compare(a.Date, b.Date) })
		info.Platforms = append(info.Platforms, ps)
	}
	cut := time.Now().Add(-statsShown)
	info.Works = []*stats.Work{}
	for _, w := range stats.Sorted(data.Works) {
		if w.PublishedAt.After(cut) {
			info.Works = append(info.Works, w)
		}
	}
	for _, m := range d.store.Materials() {
		info.Titles[m.ID] = Title{m.Title, m.Kind}
	}
	return info
}

// Collect reads every platform's stats now, in the background; the page
// hears of it through statsUpdated.
func (d *Data) Collect() error {
	if !d.start() {
		return errors.New("正在读取数据，请稍候")
	}
	go func() {
		opened := !d.browser.Running()
		d.collect(context.Background())
		// Close a browser opened only for this, unless tasks came along
		// meanwhile and use it.
		if opened && !d.tasksBusy() && !d.store.Settings().KeepBrowser {
			d.browser.Close()
		}
	}()
	return nil
}

// afterTasks reads the stats after a round of tasks, at most every few
// hours, while the browser the tasks used is still open.
func (d *Data) afterTasks() {
	if d.store.Settings().NoStats || time.Since(d.stats.LastRun()) < statsEvery || !d.start() {
		return
	}
	d.collect(context.Background())
}

// watch reads the stats once a day when no tasks have done so, as when
// the schedule is off.
func (d *Data) watch() {
	for {
		time.Sleep(30 * time.Minute)
		if d.store.Settings().NoStats || time.Since(d.stats.LastRun()) < statsDaily || d.tasksBusy() {
			continue
		}
		if err := d.Collect(); err != nil {
			log.Println("stats:", err)
		}
	}
}

// tasksBusy reports whether tasks are queued or running, which would
// share the browser.
func (d *Data) tasksBusy() bool {
	return slices.ContainsFunc(d.store.Tasks(), func(t store.Task) bool {
		return t.Status == store.StatusPending || t.Status == store.StatusRunning
	})
}

// start marks a read as running, unless one is.
func (d *Data) start() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.running {
		return false
	}
	d.running = true
	return true
}

func (d *Data) setPlatform(name string) {
	d.mu.Lock()
	d.platform = name
	d.mu.Unlock()
	StatsUpdated.Broadcast(d.Info())
}

// collect reads each logged-in platform in turn; one that fails does not
// stop the others.
func (d *Data) collect(ctx context.Context) {
	defer func() {
		d.mu.Lock()
		d.running, d.platform = false, ""
		d.mu.Unlock()
		StatsUpdated.Broadcast(d.Info())
	}()
	since := time.Now().Add(-statsSince)
	for _, p := range platforms.All {
		if p.Stats == nil {
			continue
		}
		d.setPlatform(p.Name)
		err := d.collectOne(ctx, p, since)
		if err != nil {
			log.Printf("stats %s: %v", p.ID, err)
			d.stats.Failed(p.ID, err, time.Now())
		}
	}
}

func (d *Data) collectOne(ctx context.Context, p *platforms.Platform, since time.Time) error {
	ok, err := p.CheckLogin(ctx, d.browser)
	if err != nil {
		return err
	}
	if !ok {
		d.accounts.record(p, false)
		return platforms.ErrNotLoggedIn
	}
	works, followers, err := p.Stats(ctx, d.browser, since)
	if err != nil {
		return err
	}
	return d.stats.Record(p.ID, works, followers, time.Now(), matcher(d.store.Materials()))
}

// matchWindow is how far apart a material's publish, as the app saw it,
// and the platform's time of the work may be. The official account's
// drafts go out when the user sends them, hours or days later.
const matchWindow = 72 * time.Hour

// matcher returns a function naming the material a work was published
// from: one published to the work's platform about when the work came out,
// whose title the work's title or text starts with (platforms cut long
// titles, or have none and start the text with it).
func matcher(materials []store.Material) func(stats.Work) string {
	return func(w stats.Work) string {
		title, text := fold(w.Title), fold(w.Text)
		best, bestGap := "", matchWindow
		for _, m := range materials {
			at, ok := m.Published[w.Platform]
			if !ok {
				continue
			}
			gap := at.Sub(w.PublishedAt).Abs()
			if gap > bestGap {
				continue
			}
			mt := fold(m.Title)
			key := []rune(mt)
			if len(key) < 4 {
				continue
			}
			key = key[:min(len(key), 12)]
			k := string(key)
			if strings.HasPrefix(title, k) || strings.HasPrefix(text, k) ||
				len([]rune(title)) >= 6 && strings.HasPrefix(mt, title) {
				best, bestGap = m.ID, gap
			}
		}
		return best
	}
}

// fold keeps a title's letters and digits, lower-cased, so that the
// spacing and punctuation platforms change do not matter.
func fold(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// rematch matches the works read before their materials were published or
// imported.
func (d *Data) rematch() {
	if err := d.stats.Matched(matcher(d.store.Materials())); err != nil {
		log.Println("stats:", err)
	}
}
