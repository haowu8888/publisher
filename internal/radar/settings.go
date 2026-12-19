package radar

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Model is an OpenAI-compatible chat API.
type Model struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Base  string `json:"base"`
	Key   string `json:"key,omitempty"`
	Model string `json:"model"`
	// HasKey tells the page a key is set, which it is never sent.
	HasKey bool `json:"hasKey,omitempty"`
}

// Weights are how a topic's score is made, out of 100 together (shared out
// pro rata otherwise); Outlet is the points for each further outlet.
type Weights struct {
	News   float64 `json:"news"`
	Verify float64 `json:"verify"`
	Fit    float64 `json:"fit"`
	Fresh  float64 `json:"fresh"`
	Outlet float64 `json:"outlet"`
	// Data is the most points a topic gains or loses as the account's
	// works of its tag played above or below all works (nil: the default,
	// dataDefault); a tag with too few works gets none.
	Data *float64 `json:"data"`
}

// dataDefault is the data weight's default: enough to sort close calls.
const dataDefault = 8

// DataWeight is w's data weight.
func (w Weights) DataWeight() float64 {
	if w.Data == nil {
		return dataDefault
	}
	return *w.Data
}

// Settings are what the user can change.
type Settings struct {
	Models []Model `json:"models"`
	// Use are the models' ids for scoring the topics and writing the
	// review; empty uses none.
	Use     map[string]string `json:"use"`
	Weights Weights           `json:"weights"`
	// Prompts empty keep the built-in ones.
	Prompts map[string]string `json:"prompts"`
	// Tags are custom topic categories; empty uses built-in radar.Tags.
	Tags []string `json:"tags,omitempty"`
	// DigestAt is when the day's topics are picked, "07:30"; DigestSize how
	// many; ReportAt when Monday's review is written.
	DigestAt      string `json:"digestAt"`
	DigestSize    int    `json:"digestSize"`
	ReportAt      string `json:"reportAt"`
	RunEveryHours int    `json:"runEveryHours"`
	// Off are the built-in sources turned off; Extra the user's feeds.
	Off   []string `json:"off"`
	Extra []Source `json:"extra"`
	// Token lets the writing skills and the toolbox use the radar's HTTP
	// API (see Serve).
	Token string `json:"token,omitempty"`
}

// Defaults fills in what s leaves out.
func (s Settings) Defaults() Settings {
	if s.Use == nil {
		s.Use = map[string]string{}
	}
	if s.Weights.News+s.Weights.Verify+s.Weights.Fit+s.Weights.Fresh+s.Weights.Outlet == 0 {
		s.Weights = Weights{News: 30, Verify: 25, Fit: 25, Fresh: 20, Outlet: 3, Data: s.Weights.Data}
	}
	if s.Weights.Data == nil {
		d := float64(dataDefault)
		s.Weights.Data = &d
	}
	if s.Prompts == nil {
		s.Prompts = map[string]string{}
	}
	if s.DigestAt == "" {
		s.DigestAt = "07:30"
	}
	if s.DigestSize == 0 {
		s.DigestSize = 10
	}
	if s.ReportAt == "" {
		s.ReportAt = "08:00"
	}
	if s.RunEveryHours == 0 {
		s.RunEveryHours = 2
	}
	if s.Models == nil {
		s.Models = []Model{}
	}
	if s.Off == nil {
		s.Off = []string{}
	}
	if s.Extra == nil {
		s.Extra = []Source{}
	}
	return s
}

// Public is s for the page: keys only say whether set, no token.
func (s Settings) Public() Settings {
	s = s.Defaults()
	models := make([]Model, len(s.Models))
	for i, m := range s.Models {
		m.HasKey, m.Key = m.Key != "", ""
		models[i] = m
	}
	s.Models = models
	s.Token = ""
	return s
}

// ActiveTags returns the configured topic categories, or built-in Tags when empty.
func (s Settings) ActiveTags() []string {
	if len(s.Tags) == 0 {
		return slices.Clone(Tags)
	}
	out := make([]string, 0, len(s.Tags)+1)
	for _, t := range s.Tags {
		t = strings.TrimSpace(t)
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return slices.Clone(Tags)
	}
	if !slices.Contains(out, "其他") {
		out = append(out, "其他")
	}
	return out
}

// Model returns the model set for purpose, "scoring" or "report".
func (s Settings) Model(purpose string) *Model {
	for _, m := range s.Models {
		if m.ID == s.Use[purpose] {
			return &m
		}
	}
	return nil
}

// Read lists the sources read: the built-in ones not turned off and the
// user's own.
func (s Settings) Read() []Source {
	var out []Source
	for _, x := range Sources {
		if !slices.Contains(s.Off, x.ID) {
			out = append(out, x)
		}
	}
	for _, x := range s.Extra {
		x.Own = true
		out = append(out, x)
	}
	return out
}

var (
	clock   = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	webAddr = regexp.MustCompile(`^https?://\S+$`)
	// hasScheme is an address starting with its scheme ("javascript:");
	// one without (rsshub.app/…) is taken as https.
	hasScheme = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:`)
)

// Merge takes the page's settings into old: a model whose key comes empty
// keeps its key (models matched by id), and everything is checked.
func Merge(old, in Settings) (Settings, error) {
	old = old.Defaults()
	s := in.Defaults()
	s.Token = old.Token
	for i, m := range s.Models {
		if m.ID == "" {
			m.ID = fmt.Sprintf("m%d%d", time.Now().UnixNano()%1e9, i)
		}
		m.Base = strings.TrimRight(strings.TrimSpace(m.Base), "/")
		m.Model = strings.TrimSpace(m.Model)
		m.Name = strings.TrimSpace(m.Name)
		if m.Name == "" {
			m.Name = m.Model
		}
		if !webAddr.MatchString(m.Base) {
			return old, fmt.Errorf("「%s」的接口地址不是网址", m.Name)
		}
		if m.Model == "" {
			return old, fmt.Errorf("「%s」没填模型名", m.Name)
		}
		if m.Key = strings.TrimSpace(m.Key); m.Key == "" {
			if p := old.modelByID(m.ID); p != nil {
				m.Key = p.Key
			}
		}
		if m.Key == "" {
			return old, fmt.Errorf("「%s」没填密钥", m.Name)
		}
		m.HasKey = false
		s.Models[i] = m
	}
	for _, k := range []string{"scoring", "report"} {
		if id := s.Use[k]; id != "" && s.modelByID(id) == nil {
			s.Use[k] = ""
		}
	}
	w := s.Weights
	for _, v := range []float64{w.News, w.Verify, w.Fit, w.Fresh, w.Outlet} {
		if v < 0 || v > 100 {
			return old, errors.New("权重要在 0 到 100 之间")
		}
	}
	if d := w.DataWeight(); d < 0 || d > 30 {
		return old, errors.New("「数据」权重要在 0 到 30 之间")
	}
	if w.News+w.Verify+w.Fresh <= 0 {
		return old, errors.New("新闻价值、可核实、时效的权重不能都是 0")
	}
	if !clock.MatchString(s.DigestAt) || !clock.MatchString(s.ReportAt) {
		return old, errors.New("时间要写成 07:30 这样")
	}
	if s.DigestSize < 1 || s.DigestSize > 30 {
		return old, errors.New("每天选题条数要在 1 到 30 之间")
	}
	if !slices.Contains([]int{1, 2, 3, 4, 6, 8, 12}, s.RunEveryHours) {
		return old, errors.New("抓取间隔只能是 1、2、3、4、6、8、12 小时")
	}
	if len(s.Tags) > 0 {
		cleaned := make([]string, 0, len(s.Tags))
		for _, t := range s.Tags {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			if len([]rune(t)) > 20 {
				return old, fmt.Errorf("选题分类「%s」不能超过 20 个字", t)
			}
			if !slices.Contains(cleaned, t) {
				cleaned = append(cleaned, t)
			}
		}
		if len(cleaned) > 30 {
			return old, errors.New("选题分类最多设 30 个")
		}
		if len(cleaned) > 0 && !slices.Contains(cleaned, "其他") {
			cleaned = append(cleaned, "其他")
		}
		if len(cleaned) == 0 || slices.Equal(cleaned, Tags) {
			s.Tags = nil
		} else {
			s.Tags = cleaned
		}
	} else {
		s.Tags = nil
	}
	extra := []Source{}
	for i, x := range s.Extra {
		x.URL, x.Name = strings.TrimSpace(x.URL), strings.TrimSpace(x.Name)
		if x.URL == "" && x.Name == "" {
			continue
		}
		if x.URL != "" && !hasScheme.MatchString(x.URL) {
			x.URL = "https://" + x.URL
		}
		if !webAddr.MatchString(x.URL) {
			name := x.Name
			if name == "" {
				name = fmt.Sprintf("第 %d 个", i+1)
			}
			return old, fmt.Errorf("自加信息源「%s」的地址要填 RSS / Atom 的网址（http:// 或 https:// 开头）", name)
		}
		if x.ID == "" {
			x.ID = fmt.Sprintf("own%d%d", time.Now().UnixNano()%1e9, i)
		}
		if x.Name == "" {
			x.Name = x.URL
		}
		x.Group, x.Own, x.Kind, x.Feed = "自加", true, "", ""
		extra = append(extra, x)
	}
	s.Extra = extra
	return s, nil
}

func (s Settings) modelByID(id string) *Model {
	for _, m := range s.Models {
		if m.ID == id {
			return &m
		}
	}
	return nil
}
