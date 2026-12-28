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
	"publisher/internal/radar"
	"publisher/internal/stats"
	"publisher/internal/store"

	"github.com/egoist/mygo"
)

// StatsUpdated is sent when a read of the platforms' stats ends with full data.
var StatsUpdated = mygo.NewEvent[StatsInfo]("statsUpdated")

// StatsProgressInfo is the lightweight progress update while stats are read.
type StatsProgressInfo struct {
	Running  bool           `json:"running"`
	Platform string         `json:"platform,omitempty"`
	Active   []string       `json:"active,omitempty"`
	Updated  *PlatformStats `json:"updated,omitempty"`
}

// StatsProgress is sent as platforms start and finish during a stats read,
// avoiding cloning and regrouping all works on every platform step.
var StatsProgress = mygo.NewEvent[StatsProgressInfo]("statsProgress")

const (
	// statsSince is how far back each full read goes: the oldest age a
	// work's counts are kept at, and some.
	statsSince = 35 * 24 * time.Hour
	// statsQuickSince is how far back frequent post-task reads go once a
	// full read ran within statsDaily.
	statsQuickSince = 7 * 24 * time.Hour
	// statsEvery is the least time between the reads that follow the
	// schedule's tasks.
	statsEvery = 3 * time.Hour
	// statsDaily is how stale the stats may get before the app reads them
	// on its own, opening the browser if it must.
	statsDaily = 24 * time.Hour
	// statsShown is how far back the 数据 page lists works.
	statsShown = 60 * 24 * time.Hour
	// statsWorkers bounds how many platforms open tabs at once.
	statsWorkers = 3
)

// Data reads the platforms' stats (views, likes, followers) for the 数据
// page: after each round of the schedule's tasks while the browser is
// open anyway, once a day otherwise, and when the user asks.
type Data struct {
	store    *store.Store
	stats    *stats.Store
	browser  *browser.Browser
	accounts *Accounts

	mu        sync.Mutex
	running   bool
	bgBusy    bool
	activeIDs []string
	cancel    context.CancelFunc
	done      chan struct{}
	// onRead hears of each read's end, for the radar to judge topics by
	// the works' latest numbers.
	onRead func()
}

// StatsInfo is what the 数据 page shows.
type StatsInfo struct {
	Running bool `json:"running"`
	// Platform is the names of the platforms being read.
	Platform string `json:"platform,omitempty"`
	// Active holds the platform IDs currently being read.
	Active    []string        `json:"active,omitempty"`
	LastRun   time.Time       `json:"lastRun"`
	Platforms []PlatformStats `json:"platforms"`
	// Groups are the works of the last 60 days, newest first, each group
	// one video or article on the platforms it went to.
	Groups []WorkGroup `json:"groups"`
	// Auto is whether the app reads the stats by itself.
	Auto bool `json:"auto"`
	// Daily are the platforms' gains by local date, of the last 30 days.
	Daily map[string]map[string]stats.Gain `json:"daily"`
}

// WorkGroup is one video or article as it went out to the platforms: the
// works matched to one material, or else those whose titles start alike
// and that came out about together, since the library drops materials
// once published.
type WorkGroup struct {
	Title string `json:"title"`
	Kind  string `json:"kind"`
	// MaterialID is the material in the library, if it still is.
	MaterialID  string    `json:"materialId,omitempty"`
	PublishedAt time.Time `json:"publishedAt"`
	// Works are by platform id.
	Works map[string]stats.Work `json:"works"`

	key string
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
	data, names := d.visibleStats()
	st := d.store.Settings()
	d.mu.Lock()
	progress := d.progress(names)
	d.mu.Unlock()
	info := StatsInfo{Running: progress.Running, Platform: progress.Platform, Active: progress.Active, LastRun: data.LastRun,
		Auto: !st.NoStats, Daily: map[string]map[string]stats.Gain{}, Platforms: []PlatformStats{}}
	for _, p := range platforms.All {
		if names[p.ID] == "" {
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
	var works []*stats.Work
	for _, w := range stats.Sorted(data.Works) {
		if w.PublishedAt.After(cut) {
			works = append(works, w)
		}
	}
	info.Groups = groupWorks(works, d.store.Materials())
	since := time.Now().AddDate(0, 0, -30).Format(time.DateOnly)
	for p, days := range data.Daily {
		for date, g := range days {
			if date > since {
				if info.Daily[p] == nil {
					info.Daily[p] = map[string]stats.Gain{}
				}
				info.Daily[p][date] = g
			}
		}
	}
	return info
}

// weekData is what the radar's weekly review is made of.
func (d *Data) weekData() radar.WeekData {
	data, names := d.visibleStats()
	w := radar.WeekData{Names: names, Daily: data.Daily, Followers: data.Followers, WeiboPlaysFrom: data.WeiboPlaysFrom}
	for _, g := range groupWorks(stats.Sorted(data.Works), d.store.Materials()) {
		ww := radar.WeekWork{Title: g.Title, Video: g.Kind == string(store.KindVideo), PublishedAt: g.PublishedAt, Gains: map[string]int64{}}
		for _, x := range g.Works {
			ww.Views += x.Metrics.Views
			for day, v := range x.Gains {
				ww.Gains[day] += v
			}
		}
		w.Works = append(w.Works, ww)
	}
	return w
}

// performance is how the works published 3 to 30 days ago did, for the
// radar to learn what plays on the account.
func (d *Data) performance() []radar.Perf {
	data := d.stats.Data()
	now := time.Now()
	var out []radar.Perf
	for _, g := range groupWorks(stats.Sorted(data.Works), d.store.Materials()) {
		age := now.Sub(g.PublishedAt)
		if age < 3*24*time.Hour || age > 30*24*time.Hour {
			continue
		}
		p := radar.Perf{Title: g.Title, Video: g.Kind == string(store.KindVideo)}
		for _, x := range g.Works {
			p.Views += x.Metrics.Views
		}
		out = append(out, p)
	}
	return out
}

// works lists the published works (each group of platforms' works as one)
// with their views seven days after they came out, for the radar to sum
// up how each tag's works played. A group counts its platforms that have
// views at 7 days (stats.Marks); one with none has no 7-day views.
func (d *Data) works() []radar.WorkPerf {
	data := d.stats.Data()
	var out []radar.WorkPerf
	for _, g := range groupWorks(stats.Sorted(data.Works), d.store.Materials()) {
		out = append(out, workPerf(g))
	}
	return out
}

func workPerf(g WorkGroup) radar.WorkPerf {
	p := radar.WorkPerf{Title: g.Title, Video: g.Kind == string(store.KindVideo), PublishedAt: g.PublishedAt}
	for _, w := range g.Works {
		if m, ok := w.Marks["7d"]; ok {
			p.Views7d += m.Views
			p.Has7d = true
		}
	}
	return p
}

// made lists what was made lately, for the radar to leave out topics
// already done: the materials imported in the last week, published or
// not, and the works published in the last five days.
func (d *Data) made() []string {
	now := time.Now()
	out := madeTitles(d.store.Materials(), now)
	data := d.stats.Data()
	for _, g := range groupWorks(stats.Sorted(data.Works), d.store.Materials()) {
		if now.Sub(g.PublishedAt) <= 5*24*time.Hour && !slices.Contains(out, g.Title) {
			out = append(out, g.Title)
		}
	}
	return out
}

// groupWindow is how far apart the platforms' times of one video or
// article may be: the official account sends drafts when the user does.
const groupWindow = 48 * time.Hour

// groupWorks gathers works, newest first, into one group per video or
// article.
func groupWorks(works []*stats.Work, materials []store.Material) []WorkGroup {
	titles := map[string]store.Material{}
	for _, m := range materials {
		titles[m.ID] = m
	}
	groups := []WorkGroup{}
	for _, w := range works {
		key := fold(w.Title)
		i := slices.IndexFunc(groups, func(g WorkGroup) bool {
			if _, taken := g.Works[w.Platform]; taken || g.Kind != w.Kind {
				return false
			}
			if w.MaterialID != "" && g.MaterialID != "" {
				return g.MaterialID == w.MaterialID
			}
			return g.PublishedAt.Sub(w.PublishedAt).Abs() <= groupWindow && samePrefix(g.key, key)
		})
		if i < 0 {
			groups = append(groups, WorkGroup{Title: w.Title, Kind: w.Kind, PublishedAt: w.PublishedAt, Works: map[string]stats.Work{}, key: key})
			i = len(groups) - 1
		}
		g := &groups[i]
		g.Works[w.Platform] = *w
		if w.PublishedAt.Before(g.PublishedAt) {
			g.PublishedAt = w.PublishedAt
		}
		// Platforms cut long titles: keep the longest.
		if len([]rune(w.Title)) > len([]rune(g.Title)) {
			g.Title, g.key = w.Title, key
		}
		if m, ok := titles[w.MaterialID]; ok && g.MaterialID == "" {
			g.MaterialID = m.ID
		}
	}
	for i := range groups {
		if m, ok := titles[groups[i].MaterialID]; ok {
			groups[i].Title = m.Title
		}
	}
	return groups
}

// samePrefix reports whether folded titles a and b start alike: in their
// first ten letters, or all of the shorter one's, if it has four.
func samePrefix(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	n := min(len(ra), len(rb), 10)
	return n >= 4 && string(ra[:n]) == string(rb[:n])
}

func allStatsPlatforms() []*platforms.Platform {
	var list []*platforms.Platform
	for _, p := range platforms.All {
		if p.Stats != nil {
			list = append(list, p)
		}
	}
	return list
}

func failedStatsPlatforms(runs map[string]stats.Run) []*platforms.Platform {
	var list []*platforms.Platform
	for _, p := range platforms.All {
		if p.Stats == nil {
			continue
		}
		r := runs[p.ID]
		if r.At.IsZero() || r.Error != "" {
			list = append(list, p)
		}
	}
	return list
}

// Collect reads every platform's stats now, in the background; the page
// hears of it through statsUpdated.
func (d *Data) Collect() error {
	return d.launch(allStatsPlatforms(), statsSince, true)
}

// CollectFailed reads only the platforms whose last read failed or never
// ran, in the background.
func (d *Data) CollectFailed() error {
	names := d.selectedPlatforms()
	list := failedStatsPlatforms(d.stats.Data().Runs)
	list = slices.DeleteFunc(list, func(p *platforms.Platform) bool { return names[p.ID] == "" })
	if len(list) == 0 {
		return errors.New("没有失败或未读取的平台")
	}
	return d.launch(list, statsSince, false)
}

// CollectOne reads a single platform's stats in the background.
func (d *Data) CollectOne(id string) error {
	p := platforms.Get(id)
	if p == nil || p.Stats == nil {
		return errors.New("该平台暂不支持读取数据")
	}
	return d.launch([]*platforms.Platform{p}, statsSince, false)
}

// CancelCollect cancels an active stats collection run.
func (d *Data) CancelCollect() {
	d.mu.Lock()
	var cancel context.CancelFunc
	if d.running {
		cancel = d.cancel
	}
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (d *Data) launch(list []*platforms.Platform, lookback time.Duration, full bool) error {
	if d.tasksBusy() {
		return errors.New("当前有发布任务正在进行，请等任务跑完再读取数据")
	}
	ctx, cancel, done, ok := d.start()
	if !ok {
		return errors.New("正在读取数据，请稍候")
	}
	go func() {
		defer close(done)
		defer cancel()
		opened := !d.browser.Running()
		d.collect(ctx, list, lookback)
		if full && ctx.Err() == nil && !d.tasksBusy() {
			d.stats.MarkFull(time.Now())
		}
		// Close a browser opened only for this, unless tasks came along
		// meanwhile and use it.
		if opened && !d.tasksBusy() && !d.store.Settings().KeepBrowser {
			d.browser.Close()
		}
	}()
	return nil
}

// afterTasks reads the stats after a round of tasks, at most every few
// hours, while the browser the tasks used is still open. Frequent reads
// only look back 7 days; once a day a full 35-day read runs.
func (d *Data) afterTasks() {
	if d.store.Settings().NoStats || time.Since(d.stats.LastRun()) < statsEvery {
		return
	}
	ctx, cancel, done, ok := d.start()
	if !ok {
		return
	}
	defer close(done)
	defer cancel()
	full := time.Since(d.stats.LastFull()) >= statsDaily
	lookback := statsQuickSince
	if full {
		lookback = statsSince
	}
	d.collect(ctx, allStatsPlatforms(), lookback)
	if full && ctx.Err() == nil && !d.tasksBusy() {
		d.stats.MarkFull(time.Now())
	}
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

// yieldToTasks cancels any active background stats read and waits for it to
// leave the shared browser alone before publish tasks start.
func (d *Data) yieldToTasks() {
	d.mu.Lock()
	cancel, done := d.cancel, d.done
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// start marks a stats read as running, unless any background browser scan is active.
func (d *Data) start() (context.Context, context.CancelFunc, chan struct{}, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.bgBusy || d.running {
		return nil, nil, nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	d.running, d.bgBusy, d.cancel, d.done = true, true, cancel, done
	return ctx, cancel, done, true
}

// startBrowser claims exclusive background access to the shared browser for
// non-stats work (such as scanning activities) without marking stats as running.
// yieldToTasks still cancels and waits for it before publish tasks start.
func (d *Data) startBrowser(parent context.Context) (context.Context, func(), bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.bgBusy || d.running {
		return nil, nil, false
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	d.bgBusy, d.cancel, d.done = true, cancel, done
	release := func() {
		cancel()
		d.mu.Lock()
		d.bgBusy, d.cancel, d.done = false, nil, nil
		d.mu.Unlock()
		close(done)
	}
	return ctx, release, true
}

func (d *Data) platformStatsSummary(p *platforms.Platform) *PlatformStats {
	run, followers := d.stats.PlatformSummary(p.ID)
	ps := PlatformStats{ID: p.ID, Name: p.Name, Run: run, Followers: make([]DayCount, 0, len(followers))}
	for date, n := range followers {
		ps.Followers = append(ps.Followers, DayCount{date, n})
	}
	slices.SortFunc(ps.Followers, func(a, b DayCount) int { return strings.Compare(a.Date, b.Date) })
	return &ps
}

func (d *Data) markActive(p *platforms.Platform, on bool) {
	names := d.selectedPlatforms()
	d.mu.Lock()
	if on {
		if !slices.Contains(d.activeIDs, p.ID) {
			d.activeIDs = append(d.activeIDs, p.ID)
		}
	} else {
		d.activeIDs = slices.DeleteFunc(d.activeIDs, func(x string) bool { return x == p.ID })
	}
	prog := d.progress(names)
	d.mu.Unlock()
	if !on && names[p.ID] != "" {
		prog.Updated = d.platformStatsSummary(p)
	}
	StatsProgress.Broadcast(prog)
}

// isSerialStats reports whether p uses network capture / pagination clicks
// or strict rate limiting and should not run alongside another such read.
func isSerialStats(id string) bool {
	return id == "kuaishou" || id == "xiaohongshu" || id == "csdn" || id == "mgtv" || id == "sohuhao"
}

// collect reads the given logged-in platforms with bounded concurrency;
// one that fails does not stop the others.
func (d *Data) collect(ctx context.Context, list []*platforms.Platform, lookback time.Duration) {
	defer func() {
		d.mu.Lock()
		d.running, d.bgBusy, d.activeIDs, d.cancel, d.done = false, false, nil, nil, nil
		d.mu.Unlock()
		StatsUpdated.Broadcast(d.Info())
		if d.onRead != nil {
			d.onRead()
		}
	}()
	if len(list) == 0 {
		return
	}
	StatsProgress.Broadcast(StatsProgressInfo{Running: true})
	since := time.Now().Add(-lookback)
	ch := make(chan *platforms.Platform, len(list))
	for _, p := range list {
		ch <- p
	}
	close(ch)

	var captureMu sync.Mutex
	var wg sync.WaitGroup
	workers := min(statsWorkers, len(list))
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range ch {
				if ctx.Err() != nil || d.tasksBusy() {
					return
				}
				d.markActive(p, true)
				var err error
				if isSerialStats(p.ID) {
					captureMu.Lock()
					if ctx.Err() == nil && !d.tasksBusy() {
						err = d.collectOne(ctx, p, since)
					}
					captureMu.Unlock()
				} else {
					err = d.collectOne(ctx, p, since)
				}
				if err != nil && !errors.Is(err, context.Canceled) {
					log.Printf("stats %s: %v", p.ID, err)
					d.stats.Failed(p.ID, err, time.Now())
				}
				d.markActive(p, false)
			}
		}()
	}
	wg.Wait()
}

func (d *Data) collectOne(ctx context.Context, p *platforms.Platform, since time.Time) error {
	if d.stats.NeedsBaseline(p.ID) {
		since = time.Now().Add(-statsShown)
	}
	result, err := p.ReadStats(ctx, d.browser, since)
	if err != nil {
		if errors.Is(err, platforms.ErrNotLoggedIn) {
			d.accounts.record(p, false)
		}
		return err
	}
	return d.stats.RecordSnapshot(p.ID, result, stats.ReadOptions{Now: time.Now(), Match: matcher(d.store.Materials())})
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

// madeDays is how far back the materials imported count as made, for the
// radar to leave out topics already done, published or not.
const madeDays = 7

// madeTitles lists the titles of the materials imported lately.
func madeTitles(materials []store.Material, now time.Time) []string {
	out := []string{}
	for _, m := range materials {
		if now.Sub(m.CreatedAt) <= madeDays*24*time.Hour {
			out = append(out, m.Title)
		}
	}
	return out
}
