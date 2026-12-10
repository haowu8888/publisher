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
	// DigestAt is when the day's topics are picked, "07:30"; DigestSize how
	// many; ReportAt when Monday's review is written.
	DigestAt      string `json:"digestAt"`
	DigestSize    int    `json:"digestSize"`
	ReportAt      string `json:"reportAt"`
	RunEveryHours int    `json:"runEveryHours"`
	// Off are the built-in sources turned off; Extra the user's feeds.
	Off   []string `json:"off"`
	Extra []Source `json:"extra"`
	// XAccounts empty reads XAccounts.
	XAccounts []string `json:"xAccounts"`
	// Token lets the writing skills and the toolbox use the radar's HTTP
	// API (see Serve).
	Token string `json:"token,omitempty"`
}

// Defaults fills in what s leaves out.
func (s Settings) Defaults() Settings {
	if s.Use == nil {
		s.Use = map[string]string{}
	}
	if s.Weights == (Weights{}) {
		s.Weights = Weights{News: 30, Verify: 25, Fit: 25, Fresh: 20, Outlet: 3}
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
	if s.XAccounts == nil {
		s.XAccounts = []string{}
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

// Model returns the model set for purpose, "scoring" or "report".
func (s Settings) Model(purpose string) *Model {
	for _, m := range s.Models {
		if m.ID == s.Use[purpose] {
			return &m
		}
	}
	return nil
}

// Accounts are the X accounts read.
func (s Settings) Accounts() []string {
	if len(s.XAccounts) > 0 {
		return s.XAccounts
	}
	return XAccounts
}

// Read lists the sources read: the built-in ones not turned off, X's, and
// the user's own.
func (s Settings) Read() []Source {
	var out []Source
	for _, x := range append(slices.Clone(Sources), XSources(s.Accounts())...) {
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
	xName     = regexp.MustCompile(`^\w{1,15}$`)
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
	var accounts []string
	for _, a := range s.XAccounts {
		a = strings.TrimPrefix(strings.TrimSpace(a), "@")
		if a == "" || slices.Contains(accounts, a) {
			continue
		}
		if !xName.MatchString(a) {
			return old, fmt.Errorf("X 账号名「%s」只能是字母、数字和下划线，最长 15 个字", a)
		}
		accounts = append(accounts, a)
	}
	if len(accounts) > 40 {
		return old, errors.New("X 账号最多 40 个")
	}
	s.XAccounts = accounts
	if s.XAccounts == nil {
		s.XAccounts = []string{}
	}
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
