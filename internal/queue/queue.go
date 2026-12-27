// Package queue runs publish tasks one at a time, since they share one
// browser and one user watching it.
package queue

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod/lib/proto"

	"publisher/internal/browser"
	"publisher/internal/platforms"
	"publisher/internal/store"
	"publisher/internal/wording"
)

const taskTimeout = time.Hour

// Queue runs the store's pending tasks.
type Queue struct {
	store    *store.Store
	browser  *browser.Browser
	shotDir  string
	onUpdate func(store.Task)
	// onLoggedOut is told of a platform whose task found its login gone.
	onLoggedOut func(platformID string)

	wake chan struct{}

	addMu   sync.Mutex
	mu      sync.Mutex
	running string
	cancel  context.CancelFunc
	// beforeRun runs before a round of tasks uses the browser, so background
	// work sharing it (as stats collection) can stop and yield cleanly.
	beforeRun func()
	// afterRun runs once a round of tasks is done, before the browser
	// that round opened is closed.
	afterRun func()
	// gate refuses tasks when the app is not licensed.
	gate func() error
	// promo changes the material as it goes out to a platform (the promo
	// line), with a note for the task's last step.
	promo     func(m store.Material, platform string) (store.Material, string)
	campaigns Campaigns
}

// Promo has fn change each task's copy of its material just before it is
// published, as to add the promo line to its text, and say what it did in
// a note for the task's last step. The material in the store stays as it
// was, so a retry or a resumed task adds the line once again, not twice.
// Call it before tasks run.
func (q *Queue) Promo(fn func(m store.Material, platform string) (store.Material, string)) {
	q.promo = fn
}

// Gate has fn approve every task added, retried or run: without a license
// (or trial) the app publishes nothing. Call it before tasks run.
func (q *Queue) Gate(fn func() error) { q.gate = fn }

func (q *Queue) allowed() error {
	if q.gate == nil {
		return nil
	}
	return q.gate()
}

// BeforeRun has fn run when pending tasks are about to start, before the
// queue inspects or opens the browser. Call it before tasks run.
func (q *Queue) BeforeRun(fn func()) { q.beforeRun = fn }

// AfterRun has fn run after each round of tasks, while the browser they
// used is still open, as to read the platforms' stats without opening it
// again. Call it before tasks run.
func (q *Queue) AfterRun(fn func()) { q.afterRun = fn }

// New returns a queue that reports every task change to onUpdate, and a
// platform whose task found its login gone to onLoggedOut. A failed task's
// page is saved to shotDir as a screenshot.
func New(s *store.Store, b *browser.Browser, shotDir string, onUpdate func(store.Task), onLoggedOut func(platformID string)) *Queue {
	q := &Queue{store: s, browser: b, shotDir: shotDir, onUpdate: onUpdate, onLoggedOut: onLoggedOut, wake: make(chan struct{}, 1)}
	go q.loop()
	return q
}

// checkDailyLimit refuses a publish when platformID has reached its
// configured daily limit on today's local date.
func (q *Queue) checkDailyLimit(platformID string, includePending bool, excludeTaskID string) error {
	limit := q.store.Settings().DailyLimit(platformID)
	if limit <= 0 {
		return nil
	}
	used := q.store.DailyUsed(platformID, time.Now(), includePending, excludeTaskID)
	if used < limit {
		return nil
	}
	name := platformID
	if p := platforms.Get(platformID); p != nil {
		name = p.Name
	}
	return fmt.Errorf("%s已达今日发布上限（%d/%d），请明天再试或在设置中调整", name, used, limit)
}

// Add queues a task for each platform, or none if one of them refuses the
// material.
func (q *Queue) Add(materialID string, platformIDs []string, mode store.Mode) ([]store.Task, error) {
	q.addMu.Lock()
	defer q.addMu.Unlock()
	m, err := q.store.Material(materialID)
	if err != nil {
		return nil, err
	}
	if err := q.allowed(); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ids []string
	for _, id := range platformIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		p := platforms.Get(id)
		if p == nil {
			return nil, fmt.Errorf("未知平台 %q", id)
		}
		if !p.Takes(m.Kind) {
			return nil, fmt.Errorf("%s 不接受这类素材", p.Name)
		}
		if err := p.Allow(m, mode); err != nil {
			return nil, err
		}
		if err := q.checkDailyLimit(id, true, ""); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	var tasks []store.Task
	for _, id := range ids {
		t := store.Task{
			ID: store.NewID(), MaterialID: m.ID, Title: m.Title, Kind: m.Kind, Platform: id, Mode: mode,
			Status: store.StatusPending, Step: "排队中",
		}
		t.CreatedAt = time.Now()
		t.UpdatedAt = t.CreatedAt
		if err := q.store.AddTask(t); err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
		q.onUpdate(t)
	}
	q.poke()
	return tasks, nil
}

// Retry queues a finished task again.
func (q *Queue) Retry(id string) error {
	q.addMu.Lock()
	defer q.addMu.Unlock()
	tasks := q.store.Tasks()
	if i := slices.IndexFunc(tasks, func(t store.Task) bool { return t.ID == id }); i >= 0 {
		t := tasks[i]
		if _, err := q.store.Material(t.MaterialID); err != nil {
			return errors.New("素材已删除，不能重试")
		}
		if err := q.allowed(); err != nil {
			return err
		}
		if err := q.checkDailyLimit(t.Platform, true, t.ID); err != nil {
			return err
		}
	}
	t, err := q.store.UpdateTask(id, func(t *store.Task) {
		if t.Status != store.StatusRunning {
			t.Status, t.Step, t.Error, t.Shot = store.StatusPending, "排队中", "", false
		}
	})
	if err != nil {
		return err
	}
	os.Remove(q.ShotPath(id))
	q.onUpdate(t)
	q.poke()
	return nil
}

// Cancel stops a running task, or drops a pending one.
func (q *Queue) Cancel(id string) error {
	q.mu.Lock()
	if q.running == id {
		q.cancel()
		q.mu.Unlock()
		return nil
	}
	q.mu.Unlock()
	t, err := q.store.UpdateTask(id, func(t *store.Task) {
		if t.Status == store.StatusPending {
			t.Status, t.Step = store.StatusCanceled, "已取消"
		}
	})
	if err == nil {
		q.onUpdate(t)
	}
	return err
}

// Resume runs the tasks left queued when the app last quit.
func (q *Queue) Resume() { q.poke() }

func (q *Queue) poke() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *Queue) loop() {
	for range q.wake {
		if _, ok := q.next(); !ok {
			continue
		}
		if q.beforeRun != nil {
			q.beforeRun()
		}
		// A browser opened only for tasks that submit themselves, as the
		// schedule's, is closed again once they are done: nobody is
		// watching it. One already open, with a review task left to
		// submit or with a failed task's page to look at, stays, as does
		// any when the settings say so.
		opened := !q.browser.Running()
		ran, keep := false, false
		for {
			t, ok := q.next()
			if !ok {
				break
			}
			ran = true
			if q.run(t) {
				keep = true
			}
			// The task's pages may have renewed the session cookies.
			platforms.KeepSessions(q.browser)
		}
		if ran && q.afterRun != nil {
			q.afterRun()
		}
		if opened && ran && !keep && !q.store.Settings().KeepBrowser {
			q.browser.Close()
		}
	}
}

// next returns the oldest pending task.
func (q *Queue) next() (store.Task, bool) {
	tasks := q.store.Tasks()
	for i := len(tasks) - 1; i >= 0; i-- {
		if tasks[i].Status == store.StatusPending {
			return tasks[i], true
		}
	}
	return store.Task{}, false
}

func (q *Queue) update(id string, fn func(*store.Task)) {
	if t, err := q.store.UpdateTask(id, fn); err == nil {
		q.onUpdate(t)
	}
}

// run runs t and reports whether it left a page for the user: a failed
// task's, or one to review.
func (q *Queue) run(t store.Task) (keep bool) {
	// A page that stops answering must not hold up the tasks behind it.
	ctx, cancel := context.WithTimeout(context.Background(), taskTimeout)
	defer cancel()
	q.mu.Lock()
	q.running, q.cancel = t.ID, cancel
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		q.running, q.cancel = "", nil
		q.mu.Unlock()
	}()

	q.update(t.ID, func(t *store.Task) { t.Status, t.Step = store.StatusRunning, "准备中" })
	q.browser.ForgetLast()
	// Queued while the trial ran, run after it ended.
	err := q.allowed()
	var promoNote string
	if err == nil {
		promoNote, err = q.publish(ctx, t)
	}
	if errors.Is(err, platforms.ErrNotLoggedIn) {
		q.onLoggedOut(t.Platform)
	}
	// Words a platform may hold back, to look at once it is out.
	var note string
	if m, err := q.store.Material(t.MaterialID); err == nil {
		note = wording.Note(wording.On(wording.Check(platforms.Wording(m)), t.Platform))
	}
	note += promoNote
	var handOver *platforms.HandOver
	handed := errors.As(err, &handOver)
	shot := err != nil && !handed && !errors.Is(err, context.Canceled) && q.screenshot(t.ID)
	q.update(t.ID, func(t *store.Task) {
		switch {
		case errors.Is(err, context.Canceled):
			t.Status, t.Step = store.StatusCanceled, "已取消"
		case handed:
			t.Status, t.Step = store.StatusReview, handOver.Step
		// A page's own timeouts are DeadlineExceeded too: only the task's
		// is the hour.
		case err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
			t.Status, t.Error = store.StatusFailed, "超过一小时未完成，已停止；请在浏览器中查看页面"
		case browserGone(err):
			t.Status, t.Error = store.StatusFailed, fmt.Sprintf("浏览器在「%s」时被关闭或崩溃，任务中断，请重试", t.Step)
		case err != nil:
			t.Status, t.Error = store.StatusFailed, err.Error()
		case t.Mode == store.ModeReview:
			t.Status, t.Step = store.StatusReview, t.Step+note
		default:
			t.Status, t.Step = store.StatusSuccess, t.Step+note
		}
		failed := t.Status == store.StatusFailed
		t.Shot = failed && shot
		keep = failed || t.Status == store.StatusReview
	})
	return keep
}

// browserGone reports whether err is the browser's connection closing
// mid-task, as when the user closes Chrome or it crashes: the page's own
// error then only says "use of closed network connection".
func browserGone(err error) bool {
	return errors.Is(err, net.ErrClosed) || err != nil && strings.Contains(err.Error(), "use of closed network connection")
}

// ShotPath is where the screenshot of task id's failed page goes.
func (q *Queue) ShotPath(id string) string { return filepath.Join(q.shotDir, id+".jpg") }

// screenshot saves the page the task opened last, which shows where it
// failed even once the browser is closed, and reports whether it did.
func (q *Queue) screenshot(id string) bool {
	page := q.browser.Last()
	if page == nil {
		return false
	}
	page = page.Timeout(10 * time.Second)
	// A background tab, or a minimized window, may not paint.
	browser.Show(page)
	quality := 70
	img, err := page.Screenshot(false, &proto.PageCaptureScreenshot{Format: proto.PageCaptureScreenshotFormatJpeg, Quality: &quality})
	if err != nil {
		return false
	}
	if err := os.MkdirAll(q.shotDir, 0o755); err != nil {
		return false
	}
	return os.WriteFile(q.ShotPath(id), img, 0o644) == nil
}

// PruneShots deletes the screenshots of tasks that are gone or no longer
// failed with one.
func (q *Queue) PruneShots() {
	entries, err := os.ReadDir(q.shotDir)
	if err != nil {
		return
	}
	keep := map[string]bool{}
	for _, t := range q.store.Tasks() {
		if t.Shot {
			keep[t.ID+".jpg"] = true
		}
	}
	for _, e := range entries {
		if !keep[e.Name()] {
			os.Remove(filepath.Join(q.shotDir, e.Name()))
		}
	}
}

// publish runs t's platform's publishing, returning the promo's note.
func (q *Queue) publish(ctx context.Context, t store.Task) (string, error) {
	p := platforms.Get(t.Platform)
	if p == nil {
		return "", fmt.Errorf("未知平台 %q", t.Platform)
	}
	if !p.Ready() {
		return "", fmt.Errorf("%s 的自动发布还在开发中", p.Name)
	}
	m, err := q.store.Material(t.MaterialID)
	if err != nil {
		return "", err
	}
	// A file moved or renamed since it was imported fails here, by name,
	// rather than halfway through a form.
	for _, f := range append([]string{m.VideoPath, m.ArticlePath, m.CoverPath}, m.Images...) {
		if _, err := os.Stat(f); f != "" && err != nil {
			return "", fmt.Errorf("素材文件不存在：%s，请在素材里重新选择", f)
		}
	}
	if err := p.Allow(m, t.Mode); err != nil {
		return "", err
	}
	if err := q.checkDailyLimit(t.Platform, false, t.ID); err != nil {
		return "", err
	}
	if p.Cookie != "" {
		if ok, err := p.CheckLogin(ctx, q.browser); err != nil {
			return "", err
		} else if !ok {
			return "", platforms.ErrNotLoggedIn
		}
	}
	var note string
	if q.promo != nil {
		m, note = q.promo(m, t.Platform)
	}
	st := q.store.Settings()
	return q.post(ctx, t, delivery{p, note, platforms.Job{
		Material:   m,
		Mode:       t.Mode,
		Collection: st.Collection(m, p.ID),
		Original:   st.Original,
		Quote:      st.Quote,
		Report: func(step string) {
			q.update(t.ID, func(t *store.Task) { t.Step = step })
		},
	}})
}
