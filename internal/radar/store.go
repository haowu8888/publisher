package radar

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// StoredItem is a story read, by its canonical link.
type StoredItem struct {
	Source      string    `json:"source"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary,omitempty"`
	PublishedAt time.Time `json:"publishedAt"`
	SeenAt      time.Time `json:"seenAt"`
	TopicID     int       `json:"topicId,omitempty"`
	Primary     bool      `json:"primary,omitempty"`
	// State is new (to score), scored, irrelevant, stale (too old when
	// read) or skipped (past a run's share).
	State string `json:"state"`
}

// Topic is one news event, from one or more stories.
type Topic struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	// Form is the form the model suggests: 图文, 新闻 or 日报 (解说, dropped
	// 2026-12-10, shows as 图文).
	Form   string `json:"form"`
	News   int    `json:"news"`
	Verify int    `json:"verify"`
	// Fit is how the model expects it to do on this account; nil when the
	// account had too few works to judge by.
	Fit *int   `json:"fit"`
	Why string `json:"why,omitempty"`
	// Risk is what the model says Chinese platforms may take down or hold
	// back in it (VPNs, politics, rumours about companies), if anything.
	Risk string `json:"risk,omitempty"`
	// Tag is the topic's kind, one of Tags; empty until the model gives
	// it (topics before 2026-12-16 get theirs in a later run).
	Tag        string    `json:"tag,omitempty"`
	DoneBefore bool      `json:"doneBefore,omitempty"`
	FirstAt    time.Time `json:"firstAt"`
	CreatedAt  time.Time `json:"createdAt"`
	// Status is open, picked (forms in Picks wait to be made), done (all
	// made, in Made) or dismissed. A topic can be made in more than one
	// form, an article and a news video both, each its workflow takes and
	// marks done apart. Pick is Picks' first, or else Made's last, for
	// callers before (2026-12-10) there could be more.
	Status   string    `json:"status"`
	Picks    []string  `json:"picks,omitempty"`
	Made     []string  `json:"made,omitempty"`
	Pick     string    `json:"pick,omitempty"`
	StatusAt time.Time `json:"statusAt,omitzero"`
	// Titles are the titles of what was made, by form, as the writing
	// workflows give them when they mark the topic done.
	Titles map[string]string `json:"titles,omitempty"`
}

// SourceState is how a source's last read went.
type SourceState struct {
	CheckedAt time.Time `json:"checkedAt,omitzero"`
	OKAt      time.Time `json:"okAt,omitzero"`
	Error     string    `json:"error,omitempty"`
	Items     int       `json:"items"`
}

type state struct {
	Items        map[string]*StoredItem `json:"items"`
	Topics       map[int]*Topic         `json:"topics"`
	NextID       int                    `json:"nextId"`
	SourceStates map[string]SourceState `json:"sourceStates"`
	Digests      map[string][]int       `json:"digests"`
	Reports      map[string]*Report     `json:"reports"`
	// Made are the works made from topics, kept past the topics, to sum
	// up how each tag's works played.
	Made []MadeWork `json:"made,omitempty"`
	// WorkTags are published works' tags by their folded title, for the
	// works no topic is known for (made before the radar, or from topics
	// long gone): the model tags them by title (tagWorks).
	WorkTags  map[string]string `json:"workTags,omitempty"`
	LastRun   time.Time         `json:"lastRun,omitzero"`
	LastError string            `json:"lastError,omitempty"`
	Settings  Settings          `json:"settings"`
}

// How long things are kept: stories long enough to know a link seen, topics
// past their candidacy (and any picked), the day's picks two months.
const (
	keepItems   = 10 * 24 * time.Hour
	keepTopics  = 21 * 24 * time.Hour
	keepDigests = 60 * 24 * time.Hour
)

// store is radar.json. Every method takes mu.
type store struct {
	path string
	mu   sync.Mutex
	s    state
}

func openStore(path string) (*store, error) {
	st := &store{path: path}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(data, &st.s); err != nil {
			// Topics come again with the next read; keep the bad file.
			os.Rename(path, path+".corrupt")
			settings := st.s.Settings
			st.s = state{Settings: settings}
		}
	}
	if st.s.Items == nil {
		st.s.Items = map[string]*StoredItem{}
	}
	if st.s.Topics == nil {
		st.s.Topics = map[int]*Topic{}
	}
	// Topics picked when there was one form to a topic.
	for _, t := range st.s.Topics {
		if t.Pick != "" && t.Picks == nil && t.Made == nil {
			switch t.Status {
			case "picked":
				t.Picks = []string{t.Pick}
			case "done":
				t.Made = []string{t.Pick}
			}
		}
	}
	if st.s.SourceStates == nil {
		st.s.SourceStates = map[string]SourceState{}
	}
	if st.s.Digests == nil {
		st.s.Digests = map[string][]int{}
	}
	if st.s.Reports == nil {
		st.s.Reports = map[string]*Report{}
	}
	if st.s.NextID == 0 {
		st.s.NextID = 1
		for id := range st.s.Topics {
			st.s.NextID = max(st.s.NextID, id+1)
		}
	}
	st.s.Settings = st.s.Settings.Defaults()
	return st, nil
}

// save prunes what is past keeping and writes the file. Call with mu held.
func (st *store) save(now time.Time) error {
	for k, it := range st.s.Items {
		if now.Sub(it.SeenAt) > keepItems {
			delete(st.s.Items, k)
		}
	}
	for id, t := range st.s.Topics {
		if t.Status != "picked" && now.Sub(t.FirstAt) > keepTopics {
			delete(st.s.Topics, id)
		}
	}
	for d := range st.s.Digests {
		if t, err := time.ParseInLocation(time.DateOnly, d, now.Location()); err == nil && now.Sub(t) > keepDigests {
			delete(st.s.Digests, d)
		}
	}
	st.s.Made = slices.DeleteFunc(st.s.Made, func(m MadeWork) bool { return now.Sub(m.At) > keepMade })
	data, err := json.Marshal(st.s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(st.path), 0o755); err != nil {
		return err
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}
