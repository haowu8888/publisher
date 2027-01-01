// Package activity matches scheduled videos to creator campaigns.
package activity

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"

	"publisher/internal/fileutil"
	"publisher/internal/store"
)

type Campaign struct {
	ID           string       `json:"id"`
	Platform     string       `json:"platform"`
	Name         string       `json:"name"`
	Topic        string       `json:"topic"`
	Method       string       `json:"method"`
	Rules        string       `json:"rules"`
	Reward       string       `json:"reward"`
	Link         string       `json:"link"`
	PublishURL   string       `json:"publishURL,omitempty"`
	Start        int64        `json:"start"`
	End          int64        `json:"end"`
	OpenEnded    bool         `json:"openEnded,omitempty"`
	OfficialOpen bool         `json:"officialOpen,omitempty"`
	Participants int64        `json:"participants"`
	Remaining    *int         `json:"remaining,omitempty"`
	Joined       bool         `json:"joined"`
	Blocked      string       `json:"blocked"`
	RuleNote     string       `json:"ruleNote,omitempty"`
	RulesChecked bool         `json:"rulesChecked,omitempty"`
	Custom       bool         `json:"custom"`
	MinSeconds   int          `json:"minSeconds"`
	MaxSeconds   int          `json:"maxSeconds"`
	Aspect       string       `json:"aspect"`
	Original     bool         `json:"original"`
	Kinds        []store.Kind `json:"kinds,omitempty"`
	Organizer    string       `json:"organizer,omitempty"`
}

const (
	ChannelEvent = "channel-event"
	JuejinTheme  = "juejin-theme"
)

func (a Campaign) PickerMethod() bool {
	return a.Method == ChannelEvent || a.Method == JuejinTheme
}

func (a Campaign) Accepts(kind store.Kind) bool {
	if len(a.Kinds) == 0 {
		return kind == store.KindVideo
	}
	return slices.Contains(a.Kinds, kind)
}

type Source struct {
	Platform   string `json:"platform"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Note       string `json:"note"`
	Error      string `json:"error"`
	Checked    int64  `json:"checked"`
	CanRefresh bool   `json:"canRefresh"`
}

type Policy struct {
	Enabled        bool     `json:"enabled"`
	ChannelQueries []string `json:"channelQueries,omitempty"`
}

type Entry struct {
	Kind     store.Kind `json:"kind,omitempty"`
	Topic    string     `json:"topic"`
	Task     string     `json:"task"`
	Material string     `json:"material"`
	Title    string     `json:"title"`
	Platform string     `json:"platform"`
	Campaign string     `json:"campaign"`
	Name     string     `json:"name"`
	Status   string     `json:"status"`
	Note     string     `json:"note"`
	At       int64      `json:"at"`
}

type Catalog struct {
	Policy        Policy             `json:"policy"`
	Items         []Campaign         `json:"items"`
	Sources       map[string]Source  `json:"sources"`
	Matches       map[string]Ranking `json:"matches"`
	Entries       []Entry            `json:"entries"`
	Updated       int64              `json:"updated"`
	Error         string             `json:"error"`
	ErrorPlatform string             `json:"errorPlatform,omitempty"`
	Ignored       map[string]bool    `json:"ignored,omitempty"`
}

type Store struct {
	mu   sync.Mutex
	path string
	data Catalog
}

func Open(path string) (*Store, error) {
	s := &Store{path: path, data: Catalog{Policy: Policy{Enabled: true}, Sources: map[string]Source{}, Matches: map[string]Ranking{}, Items: []Campaign{}, Entries: []Entry{}}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &s.data); err != nil {
		return nil, err
	}
	if s.data.Sources == nil || s.data.Matches == nil {
		return nil, errors.New("活动数据格式错误")
	}
	return s, nil
}

func (s *Store) Read() Catalog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data
}

// A published snapshot is never mutated, including its slices and maps.
func (s *Store) Change(edit func(Catalog) (Catalog, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := edit(s.data)
	if err != nil {
		return err
	}
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = fileutil.WriteAtomic(s.path, b, 0600); err != nil {
		return err
	}
	s.data = next
	return nil
}

func (c Campaign) Active(now int64) bool { return c.Start <= now && (c.End == 0 || now < c.End) }

var topicName = regexp.MustCompile(`^[\p{L}\p{N}_·-]{1,40}$`)

func (c Campaign) Check() error {
	if c.Platform == "" || c.Name == "" || c.ID == "" {
		return errors.New("缺少活动名称或编号")
	}
	if c.End != 0 && c.End <= c.Start {
		return errors.New("截止时间必须晚于开始时间")
	}
	if c.OpenEnded && c.End != 0 {
		return errors.New("无固定截止时间的活动不能填写截止日期")
	}
	if c.Link != "" && !ValidURL(c.Link) {
		return fmt.Errorf("活动链接无效：%s", c.Name)
	}
	if c.Topic != "" && !topicName.MatchString(c.Topic) {
		return errors.New("请填写单个话题，不含空格或井号")
	}
	if c.MinSeconds < 0 || c.MaxSeconds < 0 || c.MaxSeconds > 0 && c.MinSeconds > c.MaxSeconds {
		return errors.New("时长范围无效")
	}
	if !slices.Contains([]string{"", "横屏", "竖屏", "方形"}, c.Aspect) {
		return errors.New("画幅无效")
	}
	for _, kind := range c.Kinds {
		if !slices.Contains(store.Kinds, kind) {
			return errors.New("活动素材类型无效")
		}
	}
	return nil
}

func ValidURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func (c Campaign) VideoURL() string {
	return c.PublishTargetURL("video")
}

func (c Campaign) PublishTargetURL(target string) string {
	if c.Platform != "xiaohongshu" || !ValidURL(c.PublishURL) {
		return ""
	}
	u, _ := url.Parse(c.PublishURL)
	if u.Host != "creator.xiaohongshu.com" || u.Path != "/publish/publish" {
		return ""
	}
	q := u.Query()
	if "xiaohongshu/"+q.Get("activity_id") != c.ID {
		return ""
	}
	if target != "" {
		q.Set("target", target)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func Clean(items []Campaign, source Source) []Campaign {
	out := []Campaign{}
	seen := map[string]bool{}
	for _, c := range items {
		c.Name = strings.TrimSpace(c.Name)
		if c.ID == "" || c.Name == "" || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		c.ID = source.Platform + "/" + c.ID
		c.Platform = source.Platform
		if !ValidURL(c.Link) {
			c.Link = source.URL
		}
		c.Topic = strings.Trim(strings.TrimSpace(c.Topic), "#")
		if !topicName.MatchString(c.Topic) {
			c.Topic = ""
		}
		if c.Method == "" {
			c.Method = "manual"
		}
		out = append(out, c)
	}
	return out
}
