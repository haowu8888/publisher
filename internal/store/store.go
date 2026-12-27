// Package store persists materials (videos and articles) and publish tasks
// as a JSON file in the app's user data directory.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"publisher/internal/fileutil"
	"publisher/internal/wording"
)

// Kind is what a material is, and so which platforms can take it.
type Kind string

const (
	KindVideo   Kind = "video"
	KindArticle Kind = "article"
)

// Kinds are all kinds of material.
var Kinds = []Kind{KindVideo, KindArticle}

// Material is a finished video or article waiting to be published.
type Material struct {
	ID    string `json:"id"`
	Kind  Kind   `json:"kind"`
	Title string `json:"title"`
	// Description is the video's description (简介); unused for articles.
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	// VideoPath is the local video file of a video.
	VideoPath string `json:"videoPath,omitempty"`
	// CoverPath is an optional local cover image.
	CoverPath string `json:"coverPath,omitempty"`
	// ArticlePath is the file an article was imported from.
	ArticlePath string `json:"articlePath,omitempty"`
	// Images are an article's pictures, in order: the folder beside it
	// with its name. Xiaohongshu posts them as an image note, and the
	// official account as a picture post (贴图) when WeixinType says so.
	Images []string `json:"images,omitempty"`
	// WeixinType is how the official account posts an article: empty for
	// an article (图文) with its cover, "images" for a picture post.
	WeixinType string `json:"weixinType,omitempty"`
	// Collections are the collections (合集) the material joins, by
	// platform id, in place of Settings.Collections; NoCollection joins
	// none.
	Collections map[string]string `json:"collections,omitempty"`
	// Activities maps a video destination to a required campaign, "off", or automatic selection.
	Activities map[string]string `json:"activities,omitempty"`
	// Statement is the creation statement platforms ask for, in Bilibili's
	// words: "内容无需标注", "含AI生成内容" and so on; empty leaves it to the
	// user.
	Statement string `json:"statement,omitempty"`
	// Body is an article's content, in Markdown.
	Body      string    `json:"body,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// ScheduledAt is when the schedule queued the material, which it does
	// once only; a failed publish is for the user to retry.
	ScheduledAt time.Time `json:"scheduledAt,omitzero"`
	// Published is when the material first went out to each platform, by
	// platform id. It outlives the tasks, which the user may clear.
	Published map[string]time.Time `json:"published,omitempty"`
}

// Status is where a task is in its life.
type Status string

const (
	StatusPending Status = "pending"
	StatusRunning Status = "running"
	// StatusReview means the form is filled in the browser and waits for
	// the user to check it and submit it there.
	StatusReview   Status = "review"
	StatusSuccess  Status = "success"
	StatusFailed   Status = "failed"
	StatusCanceled Status = "canceled"
)

// Mode is how far a task goes on its own.
type Mode string

const (
	// ModeReview fills the form and leaves the submit to the user.
	ModeReview Mode = "review"
	// ModeAuto submits the form.
	ModeAuto Mode = "auto"
)

// Task publishes one material to one platform.
type Task struct {
	ID         string `json:"id"`
	MaterialID string `json:"materialId"`
	// Title and Kind are the material's, so the task still shows what it
	// published once the material is deleted.
	Title    string `json:"title,omitempty"`
	Kind     Kind   `json:"kind,omitempty"`
	Platform string `json:"platform"`
	Mode     Mode   `json:"mode"`
	Status   Status `json:"status"`
	Step     string `json:"step"`
	Error    string `json:"error,omitempty"`
	// Shot is set when the task failed and a screenshot of its page was
	// saved, as <id>.jpg in the queue's shots folder.
	Shot      bool      `json:"shot,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Account is the last known login state of a platform.
type Account struct {
	LoggedIn  bool      `json:"loggedIn"`
	CheckedAt time.Time `json:"checkedAt"`
}

// Schedule publishes materials not yet published at set times of day,
// each kind of material at its own times.
type Schedule struct {
	Enabled bool `json:"enabled"`
	// Times are the local times of day, as "15:04", to publish each kind
	// of material at.
	Times map[Kind][]string `json:"kindTimes"`
	// PerRun is how many materials of a kind each of its runs publishes.
	PerRun map[Kind]int `json:"kindPerRun"`
	// Platforms are the platform ids to publish each kind of material to.
	Platforms map[Kind][]string `json:"platforms"`
	// Statement is the creation statement for materials without one.
	Statement string `json:"statement,omitempty"`
	// Ran is when each kind last ran, or its times were last saved.
	Ran map[Kind]time.Time `json:"ran"`
	// LastRun is when the schedule last ran, and LastResult what it did.
	LastRun    time.Time `json:"lastRun"`
	LastResult string    `json:"lastResult,omitempty"`
	// OldTimes and OldPerRun are the one setting all kinds shared before
	// each had its own.
	OldTimes  []string `json:"times,omitempty"`
	OldPerRun int      `json:"perRun,omitempty"`
}

// Settings are the app's preferences. Their zero values are the defaults.
type Settings struct {
	// Theme is "light", "dark", or empty to follow the system.
	Theme string `json:"theme,omitempty"`
	// QuitOnClose ends the app when its window closes, instead of hiding
	// it to the tray.
	QuitOnClose bool `json:"quitOnClose,omitempty"`
	// KeepBrowser leaves the browser open after tasks that submit
	// themselves, which the queue otherwise closes.
	KeepBrowser bool `json:"keepBrowser,omitempty"`
	// Collections are the collections (合集) materials join, by platform
	// id, unless they name their own.
	Collections map[string]string `json:"collections,omitempty"`
	// DailyLimits caps how many publishes a day (local date, videos and
	// articles together) each platform allows, by platform id; 0 or omitted
	// means no limit.
	DailyLimits map[string]int `json:"dailyLimits,omitempty"`
	// Original declares Xiaohongshu notes original (原创声明).
	Original bool `json:"original,omitempty"`
	// Quote is the title of the account's note that Xiaohongshu notes
	// quote (引用笔记), as one selling the author's services; none if empty.
	Quote string `json:"quote,omitempty"`
	// AutoSync has the schedule add the new files of the sync folders
	// before each of its runs.
	AutoSync bool `json:"autoSync,omitempty"`
	// NoUpdateCheck stops the app looking for a newer build by itself.
	NoUpdateCheck bool `json:"noUpdateCheck,omitempty"`
	// NoStats stops the app reading the platforms' stats by itself, after
	// the schedule's tasks and once a day.
	NoStats bool `json:"noStats,omitempty"`
	// Radar is the old push to the 创作雷达 site, from before the radar ran
	// inside the app; its token became the radar API's (see newRadar).
	Radar Radar `json:"radar"`
	// Import is how imported and synced files become materials.
	Import Import `json:"import"`
	// UI is the look: colors, style, background.
	UI UI `json:"ui"`
	// Promo is the line added to what goes out, leading readers to the
	// author's products (引流).
	Promo Promo `json:"promo"`
	// Wording is the user's own words platforms forbid and the built-in
	// ones turned off (选题 → 违禁词); only Words.Save changes it.
	Wording wording.Config `json:"wording"`
}

// Promo is the line added at the end of a video's description and an
// article's body as they go out, pointing readers to the Haowu pass with
// a code (口令) per platform, so the pass can tell where its users came
// from. Zero values are the defaults (package promo).
type Promo struct {
	// On turns the line on; it is off by default.
	On bool `json:"on,omitempty"`
	// Video and Article are the lines for each kind, taken in turn; "{口令}"
	// in them is the platform's code. Empty keeps the built-in ones.
	Video   []string `json:"video,omitempty"`
	Article []string `json:"article,omitempty"`
	// Platforms switch the line on or off by platform id; one left out
	// takes its default (on, but YouTube off).
	Platforms map[string]bool `json:"platforms,omitempty"`
	// Codes are the platforms' codes by platform id; one left out is the
	// default (XHS for Xiaohongshu and so on).
	Codes map[string]string `json:"codes,omitempty"`
	// PassURL is the pass's address, empty for https://pass.haowu.fun;
	// PassToken its ops token (运维令牌), which the page never gets back:
	// HasToken tells it one is set.
	PassURL   string `json:"passUrl,omitempty"`
	PassToken string `json:"passToken,omitempty"`
	HasToken  bool   `json:"hasToken,omitempty"`
}

// Radar is the old 创作雷达 site the stats were pushed to.
type Radar struct {
	URL   string `json:"url,omitempty"`
	Token string `json:"token,omitempty"`
}

// Import is how imported and synced files become materials; zero values
// are the defaults, which main fills in.
type Import struct {
	// CoverSuffix is what a video's or article's cover image adds to its
	// name ("_cover"); an image of the very name is its cover too.
	CoverSuffix string `json:"coverSuffix,omitempty"`
	// NoCaption leaves videos' caption files unread.
	NoCaption bool `json:"noCaption,omitempty"`
	// CaptionSuffix is what a video's caption file adds to its name
	// ("_caption"), before ".txt"; a .txt of the very name is one too.
	CaptionSuffix string `json:"captionSuffix,omitempty"`
	// NameTitle keeps a video's file name as its title, rather than one
	// taken from its caption.
	NameTitle bool `json:"nameTitle,omitempty"`
	// TitleMin and TitleMax are the lengths of a title taken from a
	// caption: sentences join while under TitleMin (10), and it is cut back
	// to whole clauses when over TitleMax (30).
	TitleMin int `json:"titleMin,omitempty"`
	TitleMax int `json:"titleMax,omitempty"`
	// Statement is the creation statement new videos take (the first of
	// Bilibili's).
	Statement string `json:"statement,omitempty"`
	// NoHeading keeps an article's file name as its title, and its "# "
	// heading in its body.
	NoHeading bool `json:"noHeading,omitempty"`
	// NoTags leaves lines of "#tag"s in captions and articles as text.
	NoTags bool `json:"noTags,omitempty"`
	// NoImages leaves the folder of pictures beside an article alone.
	NoImages bool `json:"noImages,omitempty"`
	// ImageCover is the name of the cover in an article's folder of
	// pictures ("cover"), else the first is.
	ImageCover string `json:"imageCover,omitempty"`
	// Weixin is how articles go to the official account: "" as picture
	// posts, "article" as articles.
	Weixin string `json:"weixin,omitempty"`
	// Settle is how many minutes a file must have been left alone before
	// the schedule's own sync takes it (5).
	Settle int `json:"settle,omitempty"`
	// VideoOrder and ArticleOrder are the order a sync folder's files come
	// in: "name" for names with their numbers by value, "created" for when
	// they were made; videos go by name, articles by creation.
	VideoOrder   string `json:"videoOrder,omitempty"`
	ArticleOrder string `json:"articleOrder,omitempty"`
}

// UI is the look of the app beyond light and dark; zero values are the
// defaults.
type UI struct {
	// Accent is the main color as #rrggbb, or empty for the pink.
	Accent string `json:"accent,omitempty"`
	// Style is "" for the standard one, "glass" for see-through panels
	// or "soft" for shadows in place of borders.
	Style string `json:"style,omitempty"`
	// Corner is "", "small" or "large".
	Corner string `json:"corner,omitempty"`
	// Zoom scales the page, in percent; 0 is 100.
	Zoom int `json:"zoom,omitempty"`
	// Background is the background image, a file in the backgrounds
	// folder beside data.json.
	Background string `json:"background,omitempty"`
	// Veil is how much the page color covers the background image: its
	// transparency, 0–95 %.
	Veil int `json:"veil,omitempty"`
	// Panel is the panels' transparency over the background, 0–90 %.
	Panel int `json:"panel,omitempty"`
	// Blur blurs the background, in pixels.
	Blur int `json:"blur,omitempty"`
}

// NoCollection, as a material's collection, keeps it out of the default
// one.
const NoCollection = "无"

// Collection is the collection m joins on platform, or empty for none.
func (st Settings) Collection(m Material, platform string) string {
	c, ok := m.Collections[platform]
	if !ok || c == "" {
		c = st.Collections[platform]
	}
	if c == NoCollection {
		return ""
	}
	return c
}

// DailyLimit returns the configured daily publish limit for platform, or 0
// when unlimited.
func (st Settings) DailyLimit(platform string) int {
	if n := st.DailyLimits[platform]; n > 0 {
		return n
	}
	return 0
}

// PublishedRecord remembers that a material succeeded on a platform at At,
// so daily limits stay accurate even if both the material and its task are
// deleted on the same day.
type PublishedRecord struct {
	Platform   string    `json:"platform"`
	MaterialID string    `json:"materialId"`
	At         time.Time `json:"at"`
}

type data struct {
	Materials []Material         `json:"materials"`
	Tasks     []Task             `json:"tasks"`
	Accounts  map[string]Account `json:"accounts"`
	Schedule  Schedule           `json:"schedule"`
	Settings  Settings           `json:"settings"`
	// Folders are the folders the library syncs new files from.
	Folders []string `json:"folders,omitempty"`
	// Folder is the one folder kept before there could be several.
	Folder string `json:"folder,omitempty"`
	// Imported are the files ever added as materials, by fileKey, so a
	// material deleted after publishing does not come back on syncing.
	Imported []string `json:"imported,omitempty"`
	// PromoTurn counts the publishes the promo lines take turns by.
	PromoTurn int `json:"promoTurn,omitempty"`
	// DailyPublished keeps recent successful publishes for daily limit
	// counting even after materials and tasks are cleaned up.
	DailyPublished []PublishedRecord `json:"dailyPublished,omitempty"`
}

// ErrNotFound is returned for an unknown id.
var ErrNotFound = errors.New("记录不存在，可能已经被删除")

// ErrBusy is returned for deleting a task that is queued or running.
var ErrBusy = errors.New("任务还在排队或进行中，请先取消")

// ErrMaterialBusy is returned for deleting a material with such a task,
// which would go on publishing it with nowhere to record how it went.
var ErrMaterialBusy = errors.New("素材还有排队或进行中的发布任务，请先在任务页取消")

// Store is safe for concurrent use.
type Store struct {
	mu       sync.Mutex
	path     string
	d        data
	imported map[string]struct{}
	// restored is when the backup that Open fell back on was made.
	restored time.Time
}

// Open loads the store at path, or starts an empty one. Each good load is
// kept beside it as a backup, which takes the place of a file that can no
// longer be read; that one is kept too, as ".corrupt". The backup may miss
// what was published since, so the schedule is turned off with it: see
// Restored.
func Open(path string) (*Store, error) {
	s := &Store{path: path, imported: map[string]struct{}{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	bak := path + ".bak"
	if bad := json.Unmarshal(b, &s.d); bad != nil {
		info, err := os.Stat(bak)
		old, _ := os.ReadFile(bak)
		s.d = data{}
		if err != nil || json.Unmarshal(old, &s.d) != nil {
			return nil, fmt.Errorf("%s 已损坏，也没有可用的备份: %w", path, bad)
		}
		if err := os.Rename(path, path+".corrupt"); err != nil {
			return nil, err
		}
		s.restored = info.ModTime()
		s.d.Schedule.Enabled = false
		if err := s.save(); err != nil {
			return nil, err
		}
	} else {
		os.WriteFile(bak, b, 0o644)
	}
	// A task cut short by quitting the app may have left a form half
	// filled, or even submitted, so it is not run again by itself. Those
	// that had not started stay queued: see Queue.Resume. Not those of a
	// backup, which may have gone out since it was made.
	for i := range s.d.Tasks {
		if t := &s.d.Tasks[i]; t.Status == StatusRunning || t.Status == StatusPending && !s.restored.IsZero() {
			t.Status, t.Error = StatusFailed, "应用退出时任务被中断"
		}
	}
	// Data from before Published was kept has it only in tasks.
	for _, t := range slices.Backward(s.d.Tasks) {
		if t.Status == StatusSuccess {
			s.markPublished(t)
		}
	}
	if s.d.Folder != "" {
		s.d.Folders = append(s.d.Folders, s.d.Folder)
		s.d.Folder = ""
	}
	if sc := &s.d.Schedule; sc.Times == nil && (sc.OldTimes != nil || sc.OldPerRun != 0) {
		sc.Times, sc.PerRun, sc.Ran = map[Kind][]string{}, map[Kind]int{}, map[Kind]time.Time{}
		for _, k := range Kinds {
			sc.Times[k], sc.PerRun[k], sc.Ran[k] = slices.Clone(sc.OldTimes), sc.OldPerRun, sc.LastRun
		}
		sc.OldTimes, sc.OldPerRun = nil, 0
	}
	// Tasks from before they kept their material's title and kind.
	for i := range s.d.Tasks {
		t := &s.d.Tasks[i]
		if j := slices.IndexFunc(s.d.Materials, func(m Material) bool { return m.ID == t.MaterialID }); j >= 0 && t.Kind == "" {
			t.Title, t.Kind = s.d.Materials[j].Title, s.d.Materials[j].Kind
		}
	}
	for _, k := range s.d.Imported {
		s.imported[k] = struct{}{}
	}
	// Data from before Imported was kept has it only in materials.
	for _, m := range s.d.Materials {
		s.markImported(m)
	}
	s.pruneDailyPublished(time.Now())
	return s, nil
}

// Restored is when the backup was made that Open took in place of a data
// file it could not read, or the zero time for one it could.
func (s *Store) Restored() time.Time { return s.restored }

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.path, b, 0o644)
}

// NewID returns a random id.
func NewID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Materials returns all materials, newest first.
func (s *Store) Materials() []Material {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.Materials)
}

// Material returns the material with id.
func (s *Store) Material(id string) (Material, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.d.Materials, func(m Material) bool { return m.ID == id })
	if i < 0 {
		return Material{}, ErrNotFound
	}
	return s.d.Materials[i], nil
}

// PutMaterial adds m, or replaces the material with its id. Published is
// the store's to keep and stays as it was.
func (s *Store) PutMaterial(m Material) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.d.Materials, func(x Material) bool { return x.ID == m.ID }); i >= 0 {
		m.Published = s.d.Materials[i].Published
		s.d.Materials[i] = m
	} else {
		s.d.Materials = slices.Insert(s.d.Materials, 0, m)
		s.markImported(m)
	}
	return s.save()
}

// AddMaterials adds new materials in order, so the last is the newest, and
// returns those it added. One of a file the library already has is left
// out: two imports at once, as the user's sync and the schedule's, would
// otherwise both add it, and it would be published twice.
func (s *Store) AddMaterials(ms ...Material) ([]Material, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	added := []Material{}
	for _, m := range ms {
		if (m.VideoPath != "" && s.hasFile(m.VideoPath)) || (m.ArticlePath != "" && s.hasFile(m.ArticlePath)) {
			continue
		}
		s.d.Materials = slices.Insert(s.d.Materials, 0, m)
		s.markImported(m)
		added = append(added, m)
	}
	if len(added) == 0 {
		return added, nil
	}
	return added, s.save()
}

// MoveMaterial moves the material with id next to the one with target, so
// that in import order (oldest first, the schedule's order) it comes just
// before target, or just after it if after is set.
func (s *Store) MoveMaterial(id, target string, after bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.d.Materials, func(m Material) bool { return m.ID == id })
	if i < 0 || id == target {
		return ErrNotFound
	}
	m := s.d.Materials[i]
	s.d.Materials = slices.Delete(s.d.Materials, i, i+1)
	j := slices.IndexFunc(s.d.Materials, func(m Material) bool { return m.ID == target })
	if j < 0 {
		s.d.Materials = slices.Insert(s.d.Materials, i, m)
		return ErrNotFound
	}
	// Materials are kept newest first: earlier in import order is later here.
	if !after {
		j++
	}
	s.d.Materials = slices.Insert(s.d.Materials, j, m)
	return s.save()
}

// UpdateMaterial applies fn to the material with id and returns the
// result, all under the lock: a material read, changed and put back whole
// would undo what the schedule or the user changed meanwhile. Published is
// the store's to keep and stays as it was.
func (s *Store) UpdateMaterial(id string, fn func(*Material) error) (Material, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.d.Materials, func(m Material) bool { return m.ID == id })
	if i < 0 {
		return Material{}, ErrNotFound
	}
	m := s.d.Materials[i]
	if err := fn(&m); err != nil {
		return s.d.Materials[i], err
	}
	m.Published = s.d.Materials[i].Published
	s.d.Materials[i] = m
	return m, s.save()
}

// HasFile reports whether a material in the library is of the file at
// path.
func (s *Store) HasFile(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hasFile(path)
}

func (s *Store) hasFile(path string) bool {
	k := fileKey(path)
	return slices.ContainsFunc(s.d.Materials, func(m Material) bool {
		return (m.VideoPath != "" && fileKey(m.VideoPath) == k) || (m.ArticlePath != "" && fileKey(m.ArticlePath) == k)
	})
}

// Imported reports whether the file at path was ever added as a material.
func (s *Store) Imported(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.imported[fileKey(path)]
	return ok
}

// ImportedSet returns a snapshot function reporting whether a file path was
// ever imported, acquiring the store lock only once for a directory scan.
func (s *Store) ImportedSet() func(path string) bool {
	s.mu.Lock()
	set := maps.Clone(s.imported)
	s.mu.Unlock()
	return func(path string) bool {
		_, ok := set[fileKey(path)]
		return ok
	}
}

func (s *Store) markImported(m Material) {
	for _, p := range []string{m.VideoPath, m.ArticlePath} {
		if p == "" {
			continue
		}
		k := fileKey(p)
		if _, ok := s.imported[k]; !ok {
			s.imported[k] = struct{}{}
			s.d.Imported = append(s.d.Imported, k)
		}
	}
}

// fileKey identifies a file by path; Windows paths ignore case.
func fileKey(p string) string { return strings.ToLower(filepath.Clean(p)) }

// Folders returns the folders the library syncs from, in the order added.
func (s *Store) Folders() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.Folders)
}

// AddFolder adds a folder to sync from; one already there stays once.
func (s *Store) AddFolder(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.d.Folders, func(d string) bool { return fileKey(d) == fileKey(dir) }) {
		return nil
	}
	s.d.Folders = append(s.d.Folders, dir)
	return s.save()
}

// RemoveFolder stops syncing from a folder. Its materials stay.
func (s *Store) RemoveFolder(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Folders = slices.DeleteFunc(s.d.Folders, func(d string) bool { return d == dir })
	return s.save()
}

// DeleteMaterials removes materials, or none of them when one has a task
// queued or running. Their tasks stay, for "清除已结束" to clear. Their
// files may be synced again unless they were published.
func (s *Store) DeleteMaterials(ids ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.d.Tasks, func(t Task) bool {
		return slices.Contains(ids, t.MaterialID) && (t.Status == StatusPending || t.Status == StatusRunning)
	}) {
		return ErrMaterialBusy
	}
	s.d.Materials = slices.DeleteFunc(s.d.Materials, func(m Material) bool {
		if !slices.Contains(ids, m.ID) {
			return false
		}
		// Syncing brings back a material deleted before it went out
		// anywhere, but not one published.
		if len(m.Published) == 0 {
			vk, ak := fileKey(m.VideoPath), fileKey(m.ArticlePath)
			delete(s.imported, vk)
			delete(s.imported, ak)
			s.d.Imported = slices.DeleteFunc(s.d.Imported, func(k string) bool {
				return k == vk || k == ak
			})
		}
		return true
	})
	return s.save()
}

// Tasks returns all tasks, newest first.
func (s *Store) Tasks() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.Tasks)
}

// AddTask stores a new task.
func (s *Store) AddTask(t Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Tasks = slices.Insert(s.d.Tasks, 0, t)
	return s.save()
}

// UpdateTask applies fn to the task with id and returns the result. A
// change of its step alone is not written to the file until the next
// change of anything: an upload reports one every other second, and a
// step is of no use once the app has quit.
func (s *Store) UpdateTask(id string, fn func(*Task)) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.d.Tasks, func(t Task) bool { return t.ID == id })
	if i < 0 {
		return Task{}, ErrNotFound
	}
	t := &s.d.Tasks[i]
	old := *t
	fn(t)
	t.UpdatedAt = time.Now()
	if t.Status == StatusSuccess {
		s.markPublished(*t)
		s.recordDailyPublished(*t)
	}
	if old.Step, old.UpdatedAt = t.Step, t.UpdatedAt; old == *t {
		return *t, nil
	}
	return *t, s.save()
}

// recordDailyPublished remembers a successful task for daily limit counting
// and drops records older than 7 days.
func (s *Store) recordDailyPublished(t Task) {
	if t.Platform == "" || t.UpdatedAt.IsZero() {
		return
	}
	key := t.MaterialID
	if key == "" {
		key = "task:" + t.ID
	}
	s.pruneDailyPublished(t.UpdatedAt)
	if !slices.ContainsFunc(s.d.DailyPublished, func(r PublishedRecord) bool {
		return r.Platform == t.Platform && r.MaterialID == key && sameLocalDay(r.At, t.UpdatedAt)
	}) {
		s.d.DailyPublished = append(s.d.DailyPublished, PublishedRecord{
			Platform:   t.Platform,
			MaterialID: key,
			At:         t.UpdatedAt,
		})
	}
}

func (s *Store) pruneDailyPublished(now time.Time) {
	cutoff := now.AddDate(0, 0, -7)
	s.d.DailyPublished = slices.DeleteFunc(s.d.DailyPublished, func(r PublishedRecord) bool {
		return r.At.IsZero() || r.At.Before(cutoff)
	})
}

func sameLocalDay(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return false
	}
	a = a.In(b.Location())
	y1, m1, d1 := a.Date()
	y2, m2, d2 := b.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

// DailyUsed returns how many publishes platform has used on now's local day
// (videos and articles combined). When includePending is true, queued tasks
// count as reserved quota; excludeTaskID omits that task (such as a running
// task checking its own quota).
func (s *Store) DailyUsed(platform string, now time.Time, includePending bool, excludeTaskID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.dailyUsedKeys(platform, now, includePending, excludeTaskID))
}

// DailyUsage returns today's publish count (including queued, running and
// today's review tasks) for every platform with at least one publish.
func (s *Store) DailyUsage(now time.Time) map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]map[string]struct{}{}
	add := func(platform, key string) {
		if platform == "" || key == "" {
			return
		}
		if seen[platform] == nil {
			seen[platform] = map[string]struct{}{}
		}
		seen[platform][key] = struct{}{}
	}
	for _, r := range s.d.DailyPublished {
		if sameLocalDay(r.At, now) {
			add(r.Platform, r.MaterialID)
		}
	}
	for _, m := range s.d.Materials {
		for p, at := range m.Published {
			if sameLocalDay(at, now) {
				add(p, m.ID)
			}
		}
	}
	for _, t := range s.d.Tasks {
		key := t.MaterialID
		if key == "" {
			key = "task:" + t.ID
		}
		switch t.Status {
		case StatusSuccess, StatusReview:
			if sameLocalDay(t.UpdatedAt, now) {
				add(t.Platform, key)
			}
		case StatusPending, StatusRunning:
			add(t.Platform, key)
		}
	}
	out := map[string]int{}
	for p, keys := range seen {
		if len(keys) > 0 {
			out[p] = len(keys)
		}
	}
	return out
}

func (s *Store) dailyUsedKeys(platform string, now time.Time, includePending bool, excludeTaskID string) map[string]struct{} {
	keys := map[string]struct{}{}
	for _, r := range s.d.DailyPublished {
		if r.Platform == platform && sameLocalDay(r.At, now) {
			keys[r.MaterialID] = struct{}{}
		}
	}
	for _, m := range s.d.Materials {
		if at, ok := m.Published[platform]; ok && sameLocalDay(at, now) {
			keys[m.ID] = struct{}{}
		}
	}
	for _, t := range s.d.Tasks {
		if t.ID == excludeTaskID || t.Platform != platform {
			continue
		}
		key := t.MaterialID
		if key == "" {
			key = "task:" + t.ID
		}
		switch t.Status {
		case StatusSuccess, StatusReview:
			if sameLocalDay(t.UpdatedAt, now) {
				keys[key] = struct{}{}
			}
		case StatusRunning:
			keys[key] = struct{}{}
		case StatusPending:
			if includePending {
				keys[key] = struct{}{}
			}
		}
	}
	return keys
}

// markPublished records that t's material went out to t's platform, unless
// it already had.
func (s *Store) markPublished(t Task) {
	i := slices.IndexFunc(s.d.Materials, func(m Material) bool { return m.ID == t.MaterialID })
	if i < 0 {
		return
	}
	m := &s.d.Materials[i]
	if _, ok := m.Published[t.Platform]; ok {
		return
	}
	// Callers may hold the old map, from Materials.
	m.Published = maps.Clone(m.Published)
	if m.Published == nil {
		m.Published = map[string]time.Time{}
	}
	m.Published[t.Platform] = t.UpdatedAt
}

// Unpublish takes back that material id went out to platform, as when a
// task took a page for success though nothing was published. Its tasks
// that succeeded there turn failed, or Open would mark it again from them,
// and are returned with the material.
func (s *Store) Unpublish(id, platform string) (Material, []Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.d.Materials, func(m Material) bool { return m.ID == id })
	if i < 0 {
		return Material{}, nil, ErrNotFound
	}
	m := &s.d.Materials[i]
	m.Published = maps.Clone(m.Published)
	delete(m.Published, platform)
	s.d.DailyPublished = slices.DeleteFunc(s.d.DailyPublished, func(r PublishedRecord) bool {
		return r.Platform == platform && r.MaterialID == id
	})
	var changed []Task
	for j := range s.d.Tasks {
		if t := &s.d.Tasks[j]; t.MaterialID == id && t.Platform == platform && t.Status == StatusSuccess {
			t.Status, t.Step, t.Error, t.UpdatedAt = StatusFailed, "已撤销「已发布」", "平台上其实没有发出去", time.Now()
			changed = append(changed, *t)
		}
	}
	return *m, changed, s.save()
}

// DeleteTask removes a task that is not queued or running. One already
// gone, as with its material, is no error: a page may still list it.
func (s *Store) DeleteTask(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.d.Tasks, func(t Task) bool { return t.ID == id })
	if i < 0 {
		return nil
	}
	if st := s.d.Tasks[i].Status; st == StatusPending || st == StatusRunning {
		return ErrBusy
	}
	s.d.Tasks = slices.Delete(s.d.Tasks, i, i+1)
	return s.save()
}

// ClearFinishedTasks removes tasks that are over. One waiting for the user
// to submit it stays: without it the material would count as never sent,
// and the schedule would publish it once more.
func (s *Store) ClearFinishedTasks() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Tasks = slices.DeleteFunc(s.d.Tasks, func(t Task) bool {
		return t.Status != StatusPending && t.Status != StatusRunning && t.Status != StatusReview
	})
	return s.save()
}

// Accounts returns the last known login states, by platform id.
func (s *Store) Accounts() map[string]Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.d.Accounts)
}

// SetAccount records the login state of a platform.
func (s *Store) SetAccount(platform string, a Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Accounts == nil {
		s.d.Accounts = map[string]Account{}
	}
	s.d.Accounts[platform] = a
	return s.save()
}

// Schedule returns the schedule settings.
func (s *Store) Schedule() Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc := s.d.Schedule
	sc.Times = maps.Clone(sc.Times)
	sc.PerRun = maps.Clone(sc.PerRun)
	sc.Platforms = maps.Clone(sc.Platforms)
	sc.Ran = maps.Clone(sc.Ran)
	return sc
}

// UpdateSchedule applies fn to the schedule settings and returns the result.
func (s *Store) UpdateSchedule(fn func(*Schedule)) (Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.d.Schedule)
	return s.d.Schedule, s.save()
}

// Settings returns the app's preferences.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.d.Settings
	st.DailyLimits = maps.Clone(st.DailyLimits)
	return st
}

// NextPromoTurn counts a publish and returns its turn, which picks the
// promo line it takes.
func (s *Store) NextPromoTurn() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.d.PromoTurn
	s.d.PromoTurn++
	if err := s.save(); err != nil {
		log.Println("store:", err)
	}
	return t
}

// SetSettings replaces the app's preferences.
func (s *Store) SetSettings(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Settings = st
	return s.save()
}

// UpdateSettings applies fn to the app's preferences and returns the
// result, so a part of them changes without overwriting the rest.
func (s *Store) UpdateSettings(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.d.Settings)
	return s.d.Settings, s.save()
}
