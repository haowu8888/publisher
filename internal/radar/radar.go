package radar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// fresh is how old a story may be and still be news.
	fresh = 72 * time.Hour
	// batch is how many stories the model sees at once, openShown how many
	// open topics it matches them against.
	batch     = 25
	openShown = 80
	// runMax is the most new stories one run scores, newest first; the
	// first run would otherwise take every feed's backlog.
	runMax = 150
	// historyMin is the fewest works with views that tell what plays on the
	// account.
	historyMin = 10
)

// Forms are what a topic can be made into.
var Forms = []string{"图文", "新闻", "日报"}

// Perf is how one of the account's works did: its views on all platforms.
type Perf struct {
	Title string
	Video bool
	Views int64
}

// Radar reads the sources and scores the topics. fetch reads a source's
// page; made lists the titles made lately (published, or waiting in the
// library); perf how the account's works of the last month did.
type Radar struct {
	st    *store
	fetch func(ctx context.Context, s Source) (string, error)
	made  func() []string
	perf  func() []Perf
	// ask, for tests, stands in for the settings' model.
	ask Asker

	// Works, when set, lists the account's published works with their
	// views at seven days, for how each tag's works played (TagStats).
	Works func() []WorkPerf
	// tags are the last TagStats, made by RefreshTags outside the store's
	// lock so the topics' views can read them under it.
	tags atomic.Pointer[TagStats]

	// OnProgress, when set, hears of each step of a run.
	OnProgress func()

	runMu    sync.Mutex
	running  bool
	progress string
	started  time.Time
	// reading are the sources being read, by name, with when they began;
	// failed the names of those that failed this run; stepAt when the
	// step (a batch the model scores) began.
	reading map[string]time.Time
	failed  []string
	stepAt  time.Time
}

// runLimit bounds a run: a model timing out batch after batch held one
// up for most of an hour.
const runLimit = 15 * time.Minute

// step tells how far the run is.
func (r *Radar) step(format string, args ...any) {
	r.runMu.Lock()
	r.progress, r.stepAt = fmt.Sprintf(format, args...), time.Now()
	r.runMu.Unlock()
	if r.OnProgress != nil {
		r.OnProgress()
	}
}

// Progress is the step a run is at and when it started, and, for a
// closer look, what it is waiting on; empty when none goes on.
func (r *Radar) Progress(now time.Time) (step string, started time.Time, detail []string) {
	r.runMu.Lock()
	defer r.runMu.Unlock()
	if !r.running {
		return "", time.Time{}, nil
	}
	since := func(t time.Time) string {
		d := now.Sub(t).Round(time.Second)
		if d < time.Minute {
			return fmt.Sprintf("%d 秒", int(d.Seconds()))
		}
		return fmt.Sprintf("%d 分 %d 秒", int(d.Minutes()), int(d.Seconds())%60)
	}
	if len(r.reading) > 0 {
		names := make([]string, 0, len(r.reading))
		for n := range r.reading {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool { return r.reading[names[i]].Before(r.reading[names[j]]) })
		for _, n := range names {
			detail = append(detail, fmt.Sprintf("正在读 %s（%s）", n, since(r.reading[n])))
		}
	} else if strings.HasPrefix(r.progress, "模型打分") {
		detail = append(detail, fmt.Sprintf("等模型回答这一批（%s，一批最多等 %d 分钟，失败重试一次）", since(r.stepAt), int(llmTimeout.Minutes())))
	}
	if len(r.failed) > 0 {
		detail = append(detail, fmt.Sprintf("读取失败 %d 个：%s", len(r.failed), strings.Join(r.failed, "、")))
	}
	detail = append(detail, fmt.Sprintf("这一轮已跑 %s，最多 %d 分钟", since(r.started), int(runLimit.Minutes())))
	return r.progress, r.started, detail
}

// Open opens the radar's file at path.
func Open(path string, fetch func(ctx context.Context, s Source) (string, error), made func() []string, perf func() []Perf) (*Radar, error) {
	st, err := openStore(path)
	if err != nil {
		return nil, err
	}
	return &Radar{st: st, fetch: fetch, made: made, perf: perf}, nil
}

// Settings returns the settings.
func (r *Radar) Settings() Settings {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	return r.st.s.Settings
}

// SaveSettings takes the page's settings.
func (r *Radar) SaveSettings(in Settings) (Settings, error) {
	r.st.mu.Lock()
	oldTags := r.st.s.Settings.ActiveTags()
	s, err := Merge(r.st.s.Settings, in)
	if err != nil {
		pub := r.st.s.Settings.Public()
		r.st.mu.Unlock()
		return pub, err
	}
	r.st.s.Settings = s
	saveErr := r.st.save(time.Now())
	tagsChanged := !slices.Equal(oldTags, s.ActiveTags())
	pub := s.Public()
	r.st.mu.Unlock()
	if saveErr == nil && tagsChanged {
		r.RefreshTags(time.Now())
	}
	return pub, saveErr
}

// SetToken sets the HTTP API's token.
func (r *Radar) SetToken(token string) error {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	r.st.s.Settings.Token = token
	return r.st.save(time.Now())
}

// asker returns the model for purpose, or nil when none is set.
func (r *Radar) asker(purpose string) Asker {
	if r.ask != nil {
		return r.ask
	}
	if m := r.Settings().Model(purpose); m != nil {
		return NewAsker(*m)
	}
	return nil
}

// Running reports whether a run goes on.
func (r *Radar) Running() bool {
	r.runMu.Lock()
	defer r.runMu.Unlock()
	return r.running
}

// LastRun is when the sources were last read, and how it went.
func (r *Radar) LastRun() (time.Time, string) {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	return r.st.s.LastRun, r.st.s.LastError
}

// Run reads the sources and scores what is new, unless a run is going;
// it reports whether it ran.
func (r *Radar) Run(ctx context.Context, now time.Time) bool {
	r.runMu.Lock()
	if r.running {
		r.runMu.Unlock()
		return false
	}
	r.running, r.progress, r.started = true, "读信息源", time.Now()
	r.reading, r.failed = map[string]time.Time{}, nil
	r.runMu.Unlock()
	defer func() {
		r.runMu.Lock()
		r.running = false
		r.runMu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, runLimit)
	defer cancel()
	r.crawl(ctx, now)
	var err error
	if ask := r.asker("scoring"); ask != nil {
		err = r.score(ctx, now, ask)
		// Older works no topic is known for get a tag by title, so the
		// stats by tag have something to go by from the start.
		if err == nil && ctx.Err() == nil {
			if e := r.tagWorks(ctx, ask, now); e != nil {
				log.Println("radar:", e)
			}
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("这一轮超过 %d 分钟，停下了，没打完分的留到下一轮（多半是模型一直超时）", int(runLimit.Minutes()))
	}
	r.st.mu.Lock()
	r.st.s.LastRun, r.st.s.LastError = now, ""
	if err != nil {
		r.st.s.LastError = err.Error()
		log.Println("radar:", err)
	}
	r.st.save(time.Now())
	r.st.mu.Unlock()
	return true
}

func (r *Radar) crawl(ctx context.Context, now time.Time) {
	sources := r.Settings().Read()
	queue := make(chan Source, len(sources))
	for _, s := range sources {
		queue <- s
	}
	close(queue)
	var wg sync.WaitGroup
	var done atomic.Int32
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range queue {
				r.runMu.Lock()
				r.reading[s.Name] = time.Now()
				r.runMu.Unlock()
				failed := r.read(ctx, s, now)
				r.runMu.Lock()
				delete(r.reading, s.Name)
				if failed {
					r.failed = append(r.failed, s.Name)
				}
				r.runMu.Unlock()
				r.step("读信息源 %d/%d", done.Add(1), len(sources))
			}
		}()
	}
	wg.Wait()
}

// read reads one source, once more if it fails (connections abroad drop
// now and then), and takes in its fresh stories.
func (r *Radar) read(ctx context.Context, s Source, now time.Time) (failed bool) {
	body, err := r.fetch(ctx, s)
	if err != nil && ctx.Err() == nil {
		select {
		case <-time.After(3 * time.Second):
		case <-ctx.Done():
		}
		body, err = r.fetch(ctx, s)
	}
	var items []Item
	if err == nil {
		items, err = Parse(s.Kind, body)
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	ss := r.st.s.SourceStates[s.ID]
	ss.CheckedAt = now
	if err != nil {
		ss.Error, ss.Items = cut(err.Error(), 200), 0
		r.st.s.SourceStates[s.ID] = ss
		return true
	}
	// A page without dates (Anthropic's) read for the first time holds its
	// whole history: take it as seen, not as news.
	first := ss.OKAt.IsZero()
	kept := 0
	for _, it := range items {
		key := Canonical(it.URL)
		if _, ok := r.st.s.Items[key]; ok {
			continue
		}
		state := "new"
		at := it.Time
		if at.IsZero() {
			at = now
			if first {
				state = "stale"
			}
		}
		if now.Sub(at) > fresh || at.Sub(now) > time.Hour {
			continue
		}
		if s.Filter && !AboutAI(it.Title, it.Summary) {
			continue
		}
		r.st.s.Items[key] = &StoredItem{Source: s.ID, Title: cut(it.Title, 300), Summary: it.Summary, PublishedAt: at, SeenAt: now, Primary: s.Primary, State: state}
		if state == "new" {
			kept++
		}
	}
	ss.OKAt, ss.Error, ss.Items = now, "", kept
	if len(items) == 0 {
		ss.Error = "没有读到条目"
	}
	r.st.s.SourceStates[s.ID] = ss
	return len(items) == 0
}

type pending struct {
	key string
	it  StoredItem
}

func (r *Radar) score(ctx context.Context, now time.Time, ask Asker) error {
	r.st.mu.Lock()
	var todo []pending
	for k, it := range r.st.s.Items {
		if it.State != "new" {
			continue
		}
		if now.Sub(it.PublishedAt) > fresh {
			it.State = "stale"
			continue
		}
		todo = append(todo, pending{k, *it})
	}
	sort.Slice(todo, func(i, j int) bool { return todo[i].it.PublishedAt.After(todo[j].it.PublishedAt) })
	// Past the run's share, the oldest wait for no one: they would be
	// stale by the next run's turn anyway.
	for _, p := range todo[min(len(todo), runMax):] {
		r.st.s.Items[p.key].State = "skipped"
	}
	todo = todo[:min(len(todo), runMax)]
	r.st.mu.Unlock()

	names := map[string]string{}
	for _, s := range r.Settings().Read() {
		names[s.ID] = s.Name
	}
	// A batch the model answers badly (broken JSON, a timeout) is tried once
	// more, then left for the next run; the others go on.
	var failures []string
	// The first batch also tags up to tagFill topics that have no tag yet
	// (those from before tags), so they catch up without calls of their own.
	fill := true
	for i := 0; i < len(todo); i += batch {
		if ctx.Err() != nil {
			break
		}
		r.step("模型打分 %d/%d 批", i/batch+1, (len(todo)+batch-1)/batch)
		b := todo[i:min(i+batch, len(todo))]
		err := r.scoreBatch(ctx, b, names, now, ask, fill)
		if err != nil && ctx.Err() == nil {
			err = r.scoreBatch(ctx, b, names, now, ask, fill)
		}
		fill = false
		if err != nil {
			failures = append(failures, cut(err.Error(), 120))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%d 批打分失败，留到下一轮：%s", len(failures), failures[0])
	}
	return nil
}

// answer is the model's word on one story.
type answer struct {
	I        int   `json:"i"`
	Relevant *bool `json:"relevant"`
	Primary  bool  `json:"primary"`
	Topic    *int  `json:"topic"`
	SameAs   *int  `json:"same_as"`
	New      *struct {
		Title   string   `json:"title"`
		Summary string   `json:"summary"`
		Form    string   `json:"form"`
		News    float64  `json:"news"`
		Verify  float64  `json:"verify"`
		Fit     *float64 `json:"fit"`
		Done    bool     `json:"done"`
		Why     string   `json:"why"`
		Risk    string   `json:"risk"`
		Tag     string   `json:"tag"`
	} `json:"new"`
}

// tagFill is how many untagged topics one run asks the model to tag.
const tagFill = 20

func (r *Radar) scoreBatch(ctx context.Context, b []pending, names map[string]string, now time.Time, ask Asker, fill bool) error {
	r.st.mu.Lock()
	type untagged struct {
		ID    int    `json:"id"`
		Title string `json:"标题"`
	}
	var toTag []untagged
	if fill {
		for _, t := range r.st.s.Topics {
			if t.Tag == "" && t.Status != "dismissed" {
				toTag = append(toTag, untagged{t.ID, t.Title})
			}
		}
		// Topics made into works first: their tags are what the stats
		// by tag go by. Then the newest.
		made := func(id int) bool { t := r.st.s.Topics[id]; return len(t.Made) > 0 }
		sort.Slice(toTag, func(i, j int) bool {
			if mi, mj := made(toTag[i].ID), made(toTag[j].ID); mi != mj {
				return mi
			}
			return toTag[i].ID > toTag[j].ID
		})
		toTag = toTag[:min(len(toTag), tagFill)]
	}
	type openTopic struct {
		ID    int    `json:"id"`
		Title string `json:"标题"`
	}
	var open []openTopic
	for _, t := range r.st.s.Topics {
		if now.Sub(t.FirstAt) <= fresh {
			open = append(open, openTopic{t.ID, t.Title})
		}
	}
	sort.Slice(open, func(i, j int) bool { return open[i].ID > open[j].ID })
	open = open[:min(len(open), openShown)]
	prompt := r.st.s.Settings.Prompts["scoring"]
	allowed := r.st.s.Settings.ActiveTags()
	r.st.mu.Unlock()
	if prompt == "" {
		prompt = scoringPromptFor(allowed)
	}

	type story struct {
		I       int    `json:"i"`
		Source  string `json:"来源"`
		Title   string `json:"标题"`
		Summary string `json:"摘要"`
		Time    string `json:"时间"`
	}
	input := map[string]any{"已有选题": open, "最近已发布": firstN(r.made(), 60)}
	if !slices.Equal(allowed, Tags) {
		input["可选分类"] = allowed
	}
	history := r.history()
	if history != nil {
		input["账号历史表现"] = history
	}
	if table := r.tagTable(); table != nil {
		input["各类选题表现"] = table
	}
	if len(toTag) > 0 {
		input["待补标签"] = toTag
	}
	stories := make([]story, len(b))
	for i, p := range b {
		name := names[p.it.Source]
		if name == "" {
			name = p.it.Source
		}
		stories[i] = story{i, name, p.it.Title, cut(p.it.Summary, 240), p.it.PublishedAt.Local().Format("2006-01-02 15:04")}
	}
	input["新报道"] = stories
	data, _ := json.Marshal(input)
	var reply struct {
		Items []answer `json:"items"`
		// Tags are the tags of the topics 待补标签 listed, by id.
		Tags map[string]string `json:"tags"`
	}
	if err := ask(ctx, prompt, string(data), &reply); err != nil {
		return err
	}
	answers := map[int]answer{}
	for _, a := range reply.Items {
		answers[a.I] = a
	}
	isOpen := func(id int) bool {
		return slices.ContainsFunc(open, func(t openTopic) bool { return t.ID == id })
	}
	clamp := func(v float64) int { return int(math.Max(0, math.Min(10, math.Round(v)))) }

	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	// New topics first, so a story the model calls the same as a later one
	// in the batch finds its topic.
	order := make([]int, len(b))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool {
		return answers[order[x]].New != nil && answers[order[y]].New == nil
	})
	created := map[int]int{}
	for _, i := range order {
		a, ok := answers[i]
		if !ok {
			continue // asked again next run
		}
		it := r.st.s.Items[b[i].key]
		if it == nil {
			continue
		}
		if a.Relevant != nil && !*a.Relevant {
			it.State = "irrelevant"
			continue
		}
		topic := 0
		switch {
		case a.Topic != nil && isOpen(*a.Topic):
			topic = *a.Topic
		case a.SameAs != nil && created[*a.SameAs] != 0:
			topic = created[*a.SameAs]
		case a.New != nil && strings.TrimSpace(a.New.Title) != "":
			n := a.New
			t := &Topic{
				ID: r.st.s.NextID, Title: cut(n.Title, 80), Summary: cut(n.Summary, 400), Form: n.Form,
				News: clamp(n.News), Verify: clamp(n.Verify), Why: cut(n.Why, 200), Risk: cut(strings.TrimSpace(n.Risk), 200), DoneBefore: n.Done,
				FirstAt: it.PublishedAt, CreatedAt: now, Status: "open", Tag: cleanTagWith(n.Tag, allowed),
			}
			if !slices.Contains(Forms, t.Form) {
				t.Form = "图文"
			}
			if history != nil && n.Fit != nil {
				f := clamp(*n.Fit)
				t.Fit = &f
			}
			r.st.s.NextID++
			r.st.s.Topics[t.ID] = t
			topic = t.ID
			created[i] = topic
		}
		if topic == 0 {
			it.State = "irrelevant"
			continue
		}
		it.State, it.TopicID, it.Primary = "scored", topic, it.Primary || a.Primary
		if t := r.st.s.Topics[topic]; t != nil && it.PublishedAt.Before(t.FirstAt) {
			t.FirstAt = it.PublishedAt
		}
	}
	for _, u := range toTag {
		if t := r.st.s.Topics[u.ID]; t != nil && t.Tag == "" {
			if tag := cleanTagWith(reply.Tags[strconv.Itoa(u.ID)], allowed); tag != "" {
				t.Tag = tag
				r.retagMade(t)
			}
		}
	}
	return r.st.save(time.Now())
}

// history gives the model the account's best and worst played works of the
// last month, or nil while there are too few.
func (r *Radar) history() map[string][]string {
	var works []Perf
	for _, w := range r.perf() {
		if w.Views > 0 {
			works = append(works, w)
		}
	}
	if len(works) < historyMin {
		return nil
	}
	sort.Slice(works, func(i, j int) bool { return works[i].Views > works[j].Views })
	line := func(w Perf) string {
		k := "图文"
		if w.Video {
			k = "视频"
		}
		return fmt.Sprintf("%s（%s）：%d", w.Title, k, w.Views)
	}
	var top, bottom []string
	for _, w := range works[:min(15, len(works))] {
		top = append(top, line(w))
	}
	rest := works[min(15, len(works)):]
	for _, w := range rest[max(0, len(rest)-10):] {
		bottom = append(bottom, line(w))
	}
	return map[string][]string{"播放最多": top, "播放最少": bottom}
}

// Report is a story under a topic, as the page lists it.
type ReportView struct {
	Source  string    `json:"source"`
	Region  string    `json:"region"`
	Title   string    `json:"title"`
	URL     string    `json:"url"`
	At      time.Time `json:"at"`
	Primary bool      `json:"primary"`
}

// TopicView is a topic with its score and stories.
type TopicView struct {
	Topic
	Score   int          `json:"score"`
	Reports []ReportView `json:"reports"`
	// Peer is how the account's works of the topic's tag played, and
	// DataPoints what that added to Score (the data weight).
	Peer       *TagStat `json:"peer,omitempty"`
	DataPoints int      `json:"dataPoints,omitempty"`
}

// view makes ids' topics views. Call with mu held.
func (r *Radar) view(ids []int, now time.Time) []TopicView {
	sources := map[string]Source{}
	for _, s := range r.st.s.Settings.Read() {
		sources[s.ID] = s
	}
	byTopic := map[int][]ReportView{}
	for link, it := range r.st.s.Items {
		if it.TopicID == 0 {
			continue
		}
		s := sources[it.Source]
		name := s.Name
		if name == "" {
			name = it.Source
		}
		byTopic[it.TopicID] = append(byTopic[it.TopicID], ReportView{name, s.Region, it.Title, link, it.PublishedAt, it.Primary})
	}
	w := r.st.s.Settings.Weights
	ts := r.tags.Load()
	out := []TopicView{}
	for _, id := range ids {
		t := r.st.s.Topics[id]
		if t == nil {
			continue
		}
		reps := byTopic[id]
		sort.Slice(reps, func(i, j int) bool { return reps[i].At.Before(reps[j].At) })
		if reps == nil {
			reps = []ReportView{}
		}
		v := *t
		if !slices.Contains(Forms, v.Form) {
			v.Form = "图文"
		}
		tv := TopicView{Topic: v, Score: Score(v, reps, now, w), Reports: reps}
		if peer := ts.Of(v.Tag); peer != nil {
			p := *peer
			tv.Peer = &p
			if adj := int(math.Round(dataPoints(peer, w.DataWeight()))); adj != 0 {
				tv.DataPoints = adj
				tv.Score = max(0, min(100, tv.Score+adj))
			}
		}
		out = append(out, tv)
	}
	return out
}

// Topics returns the topics first reported in the last hours, best first.
func (r *Radar) Topics(now time.Time, hours int) []TopicView {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	var ids []int
	for id, t := range r.st.s.Topics {
		if now.Sub(t.FirstAt) <= time.Duration(hours)*time.Hour {
			ids = append(ids, id)
		}
	}
	out := r.view(ids, now)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// Picked returns the topics picked to make, in the order picked.
func (r *Radar) Picked(now time.Time) []TopicView {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	var ids []int
	for id, t := range r.st.s.Topics {
		if t.Status == "picked" {
			ids = append(ids, id)
		}
	}
	out := r.view(ids, now)
	sort.SliceStable(out, func(i, j int) bool { return out[i].StatusAt.Before(out[j].StatusAt) })
	return out
}

func (r *Radar) topicsByStatus(status string, now time.Time) []TopicView {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	var ids []int
	for id, t := range r.st.s.Topics {
		if t.Status == status {
			ids = append(ids, id)
		}
	}
	out := r.view(ids, now)
	sort.SliceStable(out, func(i, j int) bool { return out[i].StatusAt.After(out[j].StatusAt) })
	return out
}

// Done returns the topics marked done, most recently finished first.
func (r *Radar) Done(now time.Time) []TopicView { return r.topicsByStatus("done", now) }

// Dismissed returns the topics marked dismissed, most recently ignored first.
func (r *Radar) Dismissed(now time.Time) []TopicView { return r.topicsByStatus("dismissed", now) }

// DismissMany marks the given open topics as dismissed in one save.
func (r *Radar) DismissMany(ids []int, now time.Time) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	n := 0
	for _, id := range ids {
		t := r.st.s.Topics[id]
		if t == nil || t.Status != "open" {
			continue
		}
		t.mark("dismissed", "")
		t.StatusAt = now
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, r.st.save(now)
}

// PickMany marks the given open topics as picked in form, or each topic's
// suggested Form when form is empty, in one save.
func (r *Radar) PickMany(ids []int, form string, now time.Time) (int, error) {
	if form != "" && !slices.Contains(Forms, form) {
		return 0, errors.New("要选做成什么：图文、新闻或日报")
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	n := 0
	for _, id := range ids {
		t := r.st.s.Topics[id]
		if t == nil || t.Status != "open" {
			continue
		}
		p := form
		if p == "" {
			p = t.Form
		}
		if !slices.Contains(Forms, p) {
			p = "图文"
		}
		t.mark("picked", p)
		t.StatusAt = now
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, r.st.save(now)
}

// UnpickMany clears pending Picks on the given picked topics in one save,
// returning them to open (or done if another form was already made).
func (r *Radar) UnpickMany(ids []int, now time.Time) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	n := 0
	for _, id := range ids {
		t := r.st.s.Topics[id]
		if t == nil || t.Status != "picked" {
			continue
		}
		for _, p := range slices.Clone(t.Picks) {
			t.mark("open", p)
		}
		t.StatusAt = now
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, r.st.save(now)
}

// ClearDismissed deletes all dismissed topics and returns how many were
// removed. Seen items keep their state so the same stories are not scored again.
func (r *Radar) ClearDismissed(now time.Time) (int, error) {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	n := 0
	for id, t := range r.st.s.Topics {
		if t.Status == "dismissed" {
			delete(r.st.s.Topics, id)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, r.st.save(now)
}

// Digest is the day's picks.
type Digest struct {
	Date   string      `json:"date"`
	Topics []TopicView `json:"topics"`
}

// Digest returns date's picks, choosing them the first time it is asked
// with choose: the best open topics of the last two days that look not
// yet made. Nil when there are none.
func (r *Radar) Digest(date string, now time.Time, choose bool) *Digest {
	r.st.mu.Lock()
	ids, ok := r.st.s.Digests[date]
	if ok {
		d := &Digest{date, r.view(ids, now)}
		r.st.mu.Unlock()
		return d
	}
	r.st.mu.Unlock()
	if !choose {
		return nil
	}
	size := r.Settings().DigestSize
	var pick []int
	for _, t := range r.Topics(now, 48) {
		if t.Status == "open" && !t.DoneBefore && len(pick) < size {
			pick = append(pick, t.ID)
		}
	}
	if len(pick) == 0 {
		return nil
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	r.st.s.Digests[date] = pick
	r.st.save(now)
	return &Digest{date, r.view(pick, now)}
}

// RecheckDone asks the model once more which of the best candidates were
// made already: a topic is judged so when first seen, and what was made
// since (a draft waiting in Publisher) would otherwise get picked.
func (r *Radar) RecheckDone(ctx context.Context, now time.Time) error {
	ask := r.asker("scoring")
	made := r.made()
	if ask == nil || len(made) == 0 {
		return nil
	}
	type cand struct {
		ID    int    `json:"id"`
		Title string `json:"标题"`
	}
	var cands []cand
	for _, t := range r.Topics(now, 48) {
		if t.Status == "open" && !t.DoneBefore && len(cands) < r.Settings().DigestSize*2+5 {
			cands = append(cands, cand{t.ID, t.Title})
		}
	}
	if len(cands) == 0 {
		return nil
	}
	data, _ := json.Marshal(map[string]any{"候选": cands, "已做": firstN(made, 80)})
	var reply struct {
		Done []int `json:"done"`
	}
	if err := ask(ctx, recheckPrompt, string(data), &reply); err != nil {
		return err
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	for _, id := range reply.Done {
		if t := r.st.s.Topics[id]; t != nil && slices.ContainsFunc(cands, func(c cand) bool { return c.ID == id }) {
			t.DoneBefore = true
		}
	}
	return r.st.save(now)
}

// Mark sets a topic's status for a form (see Topic.mark): picked to make
// in that form, done, open (taken back), or dismissed. A title, with
// done, is what was made (C2): it is kept by form and as a made work, to
// find the work among the published ones.
func (r *Radar) Mark(id int, status, pick, title string, now time.Time) (TopicView, error) {
	if !slices.Contains([]string{"open", "picked", "done", "dismissed"}, status) {
		return TopicView{}, errors.New("未知的状态")
	}
	if status == "picked" && !slices.Contains(Forms, pick) {
		return TopicView{}, errors.New("要选做成什么：图文、新闻或日报")
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	t := r.st.s.Topics[id]
	if t == nil {
		return TopicView{}, ErrNoTopic
	}
	forms := []string{pick}
	if pick == "" {
		forms = slices.Clone(t.Picks)
	}
	t.mark(status, pick)
	t.StatusAt = now
	if title = strings.TrimSpace(title); title != "" && status == "done" {
		title = cut(title, 120)
		if len(forms) == 0 {
			forms = []string{""}
		}
		for _, f := range forms {
			if t.Titles == nil {
				t.Titles = map[string]string{}
			}
			t.Titles[f] = title
			r.st.s.Made = slices.DeleteFunc(r.st.s.Made, func(m MadeWork) bool { return m.TopicID == id && m.Form == f })
			r.st.s.Made = append(r.st.s.Made, MadeWork{TopicID: id, Form: f, Title: title, Tag: t.Tag, At: now})
		}
	}
	if err := r.st.save(now); err != nil {
		return TopicView{}, err
	}
	return r.view([]int{id}, now)[0], nil
}

// mark takes a status for one form (pick), or for the whole topic when
// pick is empty: picked adds a form to make; done moves a form (or all)
// from Picks to Made; open takes a pick back (or the whole topic, made
// ones too, back to the candidates); dismissed drops the topic.
func (t *Topic) mark(status, pick string) {
	without := func(l []string, x string) []string {
		return slices.DeleteFunc(slices.Clone(l), func(y string) bool { return y == x })
	}
	switch {
	case status == "picked":
		if !slices.Contains(t.Picks, pick) {
			t.Picks = append(t.Picks, pick)
		}
		t.Made = without(t.Made, pick)
	case status == "done" && pick != "":
		t.Picks = without(t.Picks, pick)
		if !slices.Contains(t.Made, pick) {
			t.Made = append(t.Made, pick)
		}
	case status == "done":
		for _, p := range t.Picks {
			if !slices.Contains(t.Made, p) {
				t.Made = append(t.Made, p)
			}
		}
		t.Picks = nil
	case status == "open" && pick != "":
		t.Picks = without(t.Picks, pick)
	default:
		t.Picks, t.Made = nil, nil
	}
	if len(t.Picks) == 0 {
		t.Picks = nil
	}
	if len(t.Made) == 0 {
		t.Made = nil
	}
	switch {
	case status == "dismissed":
		t.Status = "dismissed"
	case len(t.Picks) > 0:
		t.Status = "picked"
	case len(t.Made) > 0 || status == "done":
		t.Status = "done"
	default:
		t.Status = "open"
	}
	t.Pick = ""
	if len(t.Picks) > 0 {
		t.Pick = t.Picks[0]
	} else if len(t.Made) > 0 {
		t.Pick = t.Made[len(t.Made)-1]
	}
}

// ErrNoTopic is a topic not there.
var ErrNoTopic = errors.New("没有这个选题")

// SourceView is a source with how its last read went.
type SourceView struct {
	Source
	SourceState
}

// SourceStates lists the sources read, with how each fared.
func (r *Radar) SourceStates() []SourceView {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	out := []SourceView{}
	for _, s := range r.st.s.Settings.Read() {
		out = append(out, SourceView{s, r.st.s.SourceStates[s.ID]})
	}
	return out
}

// Score rates a topic out of 100 at now, by the weights. A topic without
// fit shares fit's weight out among the others.
func Score(t Topic, reports []ReportView, now time.Time, w Weights) int {
	verify := t.Verify
	if slices.ContainsFunc(reports, func(r ReportView) bool { return r.Primary }) {
		verify = max(verify, 9)
	}
	age := now.Sub(t.FirstAt)
	freshness := 15.0
	switch {
	case age <= 24*time.Hour:
		freshness = 100
	case age <= 48*time.Hour:
		freshness = 70
	case age <= 72*time.Hour:
		freshness = 40
	}
	outlets := map[string]bool{}
	for _, r := range reports {
		outlets[r.Source] = true
	}
	bonus := float64(min(max(len(outlets)-1, 0), 4)) * w.Outlet
	type part struct{ v, w float64 }
	parts := []part{{float64(t.News) / 10, w.News}, {float64(verify) / 10, w.Verify}, {freshness / 100, w.Fresh}}
	if t.Fit != nil {
		parts = append(parts, part{float64(*t.Fit) / 10, w.Fit})
	}
	var total, sum float64
	for _, p := range parts {
		total += p.w
		sum += p.v * p.w
	}
	if total == 0 {
		total = 1
	}
	return int(math.Min(100, math.Round(sum*100/total+bonus)))
}

func firstN(s []string, n int) []string {
	if s == nil {
		return []string{}
	}
	return s[:min(len(s), n)]
}

const recheckPrompt = `你帮一个中文 AI 自媒体排除已经做过的选题。输入 JSON 里「候选」是选题（id + 标题），「已做」是账号最近做过或正在做的作品标题。和「已做」里某条讲的是同一件事的候选，把 id 列出来。只输出 JSON：{"done": [id, ...]}`

const defaultTagLine = `tag（分类，只能是这几个之一）：模型发布、产品功能、公司商业、资本融资、政策监管、芯片算力、机器人、研究论文、安全伦理、开源、应用案例、其他。按事件的主体选最贴切的一个：新模型或模型新版本是模型发布；已有产品加功能、改价格是产品功能；合作、收购、财报、人事、诉讼是公司商业；融资、上市、估值是资本融资；法规、监管、政府表态是政策监管；芯片、算力、数据中心是芯片算力；论文和评测是研究论文；开源发布是开源；AI 在具体行业落地是应用案例。「待补标签」里的旧选题也按同样标准在 tags 里给分类。`

func scoringPromptFor(allowed []string) string {
	if len(allowed) == 0 || slices.Equal(allowed, Tags) {
		return ScoringPrompt
	}
	customLine := fmt.Sprintf("tag（分类，只能是这几个之一）：%s。按事件的主体选最贴切的一个，都不沾边选「其他」；「待补标签」里的旧选题也按同样标准在 tags 里给分类。", strings.Join(allowed, "、"))
	return strings.Replace(ScoringPrompt, defaultTagLine, customLine, 1)
}

// ScoringPrompt is the built-in prompt the stories are scored with.
const ScoringPrompt = `你是一个中文 AI 科技自媒体的选题编辑。账号做三类内容：图文（3:4 卡片文章）、新闻短视频（一条新闻 40–55 秒）、AI 新闻日报（几条短新闻合成一期）。受众是对 AI 感兴趣的普通中文用户。

输入是 JSON：「已有选题」是最近三天已经建好的选题（id + 中文标题），「最近已发布」是账号最近发过的作品标题，「账号历史表现」（可能没有）是账号近一个月作品在各平台合计的播放/阅读，「各类选题表现」（可能没有）是账号按选题分类统计的作品数和发布后 7 天播放的中位数、和整体中位数的比值，「待补标签」（可能没有）是还没有分类的旧选题（id + 标题），「新报道」是刚抓到的报道（i 是序号）。

对每条新报道判断，输出 JSON（只输出 JSON）：
{"items": [ ... 每条报道一项 ... ], "tags": {"<待补标签的 id>": "分类", ...}}
没有「待补标签」时 tags 给 {}。
每项必须有 "i" 和 "relevant"：
- relevant=false：和 AI 无关、纯广告/招聘/活动通知、或对中文受众没有意义。
- 和「已有选题」是同一件事：{"i":0,"relevant":true,"primary":false,"topic":<已有选题 id>}
- 和本批里更早一条新报道是同一件事：{"i":3,"relevant":true,"primary":false,"same_as":<那条的 i>}
- 新的一件事：{"i":1,"relevant":true,"primary":<true/false>,"new":{"title":"中文选题标题，15–30 字，像一条新闻标题，说清谁做了什么","summary":"中文摘要 2–3 句，只写报道里有的事实，带关键数字和日期","form":"图文|新闻|日报","news":0-10,"verify":0-10,"fit":0-10,"done":<true/false>,"why":"一句话：为什么值得做或不值得做","risk":"国内平台风险，一句话；没有就空字符串","tag":"分类"}}

判断「同一件事」看事件本身（同一个发布、同一笔交易、同一个判决），不看措辞或语言；同一家公司的两件不同的事不算同一件。
primary：报道来源就是当事公司/机构本身（官方博客、新闻稿、论文作者、当事人自己发的帖子），为 true。
news（新闻价值）：影响面大、头部公司或重要机构、普通人关心、有反差或冲突的高；小版本更新、软文、观点评论、融资金额很小的低。
verify（可核实）：有官方公告、原始文件、多家主流媒体报道的高；只有单一匿名信源、传闻、自媒体转述的低。
fit（本账号预期表现）：有「账号历史表现」时，按这个账号上播放多和播放少的作品是哪类题材、哪类说法，判断这个选题在本账号上可能的表现（像播放多的那些就高）；没有时给 5。
form：有画面感、能讲成故事的单条大新闻选「新闻」；信息密、适合配图解读的选「图文」；小新闻选「日报」。
done：和「最近已发布」里某条讲的是同一件事时为 true。
tag（分类，只能是这几个之一）：模型发布、产品功能、公司商业、资本融资、政策监管、芯片算力、机器人、研究论文、安全伦理、开源、应用案例、其他。按事件的主体选最贴切的一个：新模型或模型新版本是模型发布；已有产品加功能、改价格是产品功能；合作、收购、财报、人事、诉讼是公司商业；融资、上市、估值是资本融资；法规、监管、政府表态是政策监管；芯片、算力、数据中心是芯片算力；论文和评测是研究论文；开源发布是开源；AI 在具体行业落地是应用案例。「待补标签」里的旧选题也按同样标准在 tags 里给分类。
fit 还可以参考「各类选题表现」：这一类作品在本账号上 7 天播放明显高于整体（比值大于 1）的酌情调高，明显低于的酌情调低；作品数少的类别参考价值低。
title：平实说清谁做了什么，不用震惊、突发、重磅、炸裂、杀疯了、吊打、碾压这类标题党，也不用最强、第一、全球首个、唯一这类极限词；当事方自称的要写成「称」「号称」。
risk（国内平台风险）：作品要发到抖音、小红书、公众号、头条等国内平台，碰到下面的情况时写明要注意什么，没有就是空字符串；有 risk 的 fit 酌情降低：
- 境外 AI 怎么访问（翻墙、VPN、镜像站、API 中转、共享账号、代充）：只能报道事件本身（如平台封禁中转、OpenAI 封号），不能写成教程或推荐；纯教程、推荐类的报道 relevant=false。
- 时政和地缘（领导人、中美对抗、出口管制、制裁、台湾、香港）：只陈述事实、不加立场，台湾写「中国台湾地区」，领导人不进标题。
- 只有单一匿名信源、传闻，或国内企业的负面（裁员、倒闭、被调查）：要写明是传闻、写清来源。
- 股票投资：只讲财报数据，不给投资建议。
- 医疗：不承诺疗效。
- 用 AI 生成真人（尤其公众人物）的形象或声音会被当成深度伪造。`
