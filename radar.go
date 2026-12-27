package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"publisher/internal/radar"
	"publisher/internal/store"

	"github.com/egoist/mygo"
)

// RadarUpdated is sent when the topics change: a run ends, a topic is marked,
// or the settings are saved.
var RadarUpdated = mygo.NewEvent[RadarInfo]("radarUpdated")

// RadarProgressInfo is the lightweight status of an active radar run.
type RadarProgressInfo struct {
	Running  bool      `json:"running"`
	Progress string    `json:"progress,omitempty"`
	Started  time.Time `json:"started,omitzero"`
	Detail   []string  `json:"detail,omitempty"`
}

// RadarProgress is sent during a radar run so the page updates its status bar
// without rebuilding every topic view and tag table on each source step.
var RadarProgress = mygo.NewEvent[RadarProgressInfo]("radarProgress")

// ShowView asks the page to show a view, as the toolbox's reminder asks
// for 选题.
var ShowView = mygo.NewEvent[string]("showView")

// showWindow brings the main window up; main sets it once the window is
// made.
var showWindow func()

// radarAddr is where the radar's HTTP API listens: the writing skills (in
// a container, at host.docker.internal:14180) and the toolbox use it.
const radarAddr = ":14180"

// Radar is the 选题 and 周报 pages and the radar's settings: the topic
// radar (package radar) running inside the app, reading the sources every
// few hours, picking the day's topics, and writing Monday's review.
type Radar struct {
	r     *radar.Radar
	data  *Data
	store *store.Store

	reportMu sync.Mutex
}

// RadarInfo is what the 选题 page and the radar's settings show.
type RadarInfo struct {
	radar.Overview
	Settings radar.Settings `json:"settings"`
	BuiltIn  RadarBuiltIn   `json:"builtIn"`
	// Browser is whether agent-browser-cli was found, for sources read through Chrome (e.g. Linux.do).
	Browser bool `json:"browser"`
}

// RadarBuiltIn is what the settings start from.
type RadarBuiltIn struct {
	Sources []radar.Source    `json:"sources"`
	Prompts map[string]string `json:"prompts"`
	Tags    []string          `json:"tags"`
}

var browserFound = radar.FindBrowser()

func newRadar(path string, data *Data, s *store.Store) (*Radar, error) {
	r, err := radar.Open(path, radar.Fetcher(browserFound), data.made, data.performance)
	if err != nil {
		return nil, err
	}
	x := &Radar{r: r, data: data, store: s}
	r.OnProgress = x.progressChanged
	// How each tag's works played comes from the stats, made again after
	// each read.
	r.Works = data.works
	data.onRead = func() {
		r.RefreshTags(time.Now())
		x.changed()
	}
	// A run's page shows how long it has waited on what.
	go func() {
		for range time.Tick(10 * time.Second) {
			if r.Running() {
				x.progressChanged()
			}
		}
	}()
	// The API's token: the one the old 创作雷达 site took, which the skills
	// and the toolbox already have, or a new one.
	if r.Settings().Token == "" {
		token := s.Settings().Radar.Token
		if token == "" {
			b := make([]byte, 24)
			rand.Read(b)
			token = hex.EncodeToString(b)
		}
		r.SetToken(token)
	}
	return x, nil
}

// Info returns the topics, the day's picks, the sources and the settings.
func (x *Radar) Info() RadarInfo {
	return RadarInfo{
		Overview: x.r.Overview(time.Now()),
		Settings: x.r.Settings().Public(),
		BuiltIn:  RadarBuiltIn{Sources: radar.Sources, Prompts: map[string]string{"scoring": radar.ScoringPrompt, "report": radar.ReportPrompt}, Tags: radar.Tags},
		Browser:  browserFound != nil,
	}
}

func (x *Radar) changed() { RadarUpdated.Broadcast(x.Info()) }

func (x *Radar) progressChanged() {
	progress, started, detail := x.r.Progress(time.Now())
	RadarProgress.Broadcast(RadarProgressInfo{
		Running:  x.r.Running(),
		Progress: progress,
		Started:  started,
		Detail:   detail,
	})
}

// Mark sets a topic's status: picked (with the form to make it in: 图文,
// 新闻, 日报 or 解说), done, dismissed, or open again.
func (x *Radar) Mark(id int, status, pick string) (radar.TopicView, error) {
	t, err := x.r.Mark(id, status, pick, "", time.Now())
	if err == nil {
		x.changed()
	}
	return t, err
}

// DismissMany marks the given open topics as dismissed.
func (x *Radar) DismissMany(ids []int) (int, error) {
	n, err := x.r.DismissMany(ids, time.Now())
	if err == nil && n > 0 {
		x.changed()
	}
	return n, err
}

// PickMany marks the given open topics as picked (in each topic's suggested
// form when form is empty).
func (x *Radar) PickMany(ids []int, form string) (int, error) {
	n, err := x.r.PickMany(ids, form, time.Now())
	if err == nil && n > 0 {
		x.changed()
	}
	return n, err
}

// UnpickMany clears pending picks on the given picked topics.
func (x *Radar) UnpickMany(ids []int) (int, error) {
	n, err := x.r.UnpickMany(ids, time.Now())
	if err == nil && n > 0 {
		x.changed()
	}
	return n, err
}

// ClearDismissed deletes all dismissed topics.
func (x *Radar) ClearDismissed() (int, error) {
	n, err := x.r.ClearDismissed(time.Now())
	if err == nil && n > 0 {
		x.changed()
	}
	return n, err
}

// Run reads the sources and scores the new stories now, in the background.
func (x *Radar) Run() error {
	if x.r.Running() {
		return errors.New("正在抓取，请稍候")
	}
	go func() {
		x.r.Run(context.Background(), time.Now())
		x.changed()
	}()
	// Let the page see it running.
	time.Sleep(100 * time.Millisecond)
	x.progressChanged()
	return nil
}

// SaveSettings takes the settings page's radar settings. A model whose key
// comes empty keeps its key.
func (x *Radar) SaveSettings(s radar.Settings) (radar.Settings, error) {
	saved, err := x.r.SaveSettings(s)
	if err == nil {
		x.changed()
	}
	return saved, err
}

// ModelTest is how a model answered a test question.
type ModelTest struct {
	OK    bool   `json:"ok"`
	MS    int64  `json:"ms"`
	Reply string `json:"reply,omitempty"`
	Error string `json:"error,omitempty"`
}

// TestModel asks a model, as typed on the page (its key the saved one when
// left empty), a small question.
func (x *Radar) TestModel(ctx context.Context, m radar.Model) ModelTest {
	if m.Key == "" {
		for _, s := range x.r.Settings().Models {
			if s.ID == m.ID {
				m.Key = s.Key
			}
		}
	}
	if m.Base == "" || m.Key == "" || m.Model == "" {
		return ModelTest{Error: "地址、密钥、模型名都要填"}
	}
	start := time.Now()
	var out struct {
		Title string `json:"title"`
	}
	err := radar.NewAsker(m)(ctx, "只输出 JSON。", `把「OpenAI releases a new reasoning model」翻译成中文，输出 {"title": "..."}`, &out)
	t := ModelTest{MS: time.Since(start).Milliseconds()}
	if err != nil {
		t.Error = err.Error()
	} else {
		t.OK, t.Reply = true, out.Title
	}
	return t
}

// Reports lists the weekly reviews, the latest first.
func (x *Radar) Reports() []*radar.Report { return x.r.ReportsFor(x.data.weekData()) }

// MakeReport makes a review of the last seven days now.
func (x *Radar) MakeReport(ctx context.Context) (*radar.Report, error) {
	x.reportMu.Lock()
	defer x.reportMu.Unlock()
	now := time.Now()
	return x.r.MakeReport(ctx, "recent", now.AddDate(0, 0, -6).Format(time.DateOnly), now.Format(time.DateOnly), x.data.weekData(), now, true)
}

// OpenLink opens a story's link in the browser.
func (x *Radar) OpenLink(link string) error { return mygo.Shell.OpenExternal(link) }

// schedule reads the sources every few hours (as set), picks the day's
// topics at the set time, after a run that scores the night's news and a
// check for what was made since, and writes Monday's review of the week
// before. A computer asleep at those times catches up on waking: it looks
// each minute.
func (x *Radar) schedule() {
	// A run is due by the interval below, not by the app starting: a day of
	// restarts (rebuilds) searched X into its rate limit.
	time.Sleep(30 * time.Second)
	for range time.Tick(time.Minute) {
		now := time.Now()
		s := x.r.Settings()
		last, _ := x.r.LastRun()
		if !x.r.Running() && now.Sub(last) >= time.Duration(s.RunEveryHours)*time.Hour {
			x.r.Run(context.Background(), now)
			x.changed()
		}
		today := now.Format(time.DateOnly)
		if !x.r.Running() && now.Format("15:04") >= s.DigestAt && x.r.Digest(today, now, false) == nil {
			x.r.Run(context.Background(), now)
			if err := x.r.RecheckDone(context.Background(), time.Now()); err != nil {
				log.Println("radar recheck:", err)
			}
			x.r.Digest(today, time.Now(), true)
			x.changed()
		}
		if now.Weekday() == time.Monday && now.Format("15:04") >= s.ReportAt {
			from, until := radar.LastWeek(now)
			if x.r.Report(from) == nil {
				x.reportMu.Lock()
				x.r.MakeReport(context.Background(), from, from, until, x.data.weekData(), now, false)
				x.reportMu.Unlock()
			}
		}
	}
}

// serve runs the HTTP API, trying again while the port is taken (as by
// the old radar service, until it is stopped).
func (x *Radar) serve() {
	onShow := func() {
		if showWindow != nil {
			showWindow()
		}
		ShowView.Broadcast("topics")
	}
	srv := &http.Server{Addr: radarAddr, Handler: x.r.Handler(x.changed, onShow), ReadHeaderTimeout: 10 * time.Second}
	for {
		err := srv.ListenAndServe()
		log.Println("radar api:", err)
		time.Sleep(time.Minute)
	}
}
