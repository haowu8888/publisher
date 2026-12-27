package radar

import (
	"context"
	"encoding/json"
	"log"
	"sort"
	"time"

	"publisher/internal/stats"
)

// WeekData is what a review is made of, from the app's stats.
type WeekData struct {
	WeiboPlaysFrom string
	// Names are the platforms read, by id.
	Names     map[string]string
	Daily     map[string]map[string]stats.Gain
	Followers map[string]map[string]int64
	Works     []WeekWork
}

// WeekWork is one video or article over its platforms.
type WeekWork struct {
	Title       string
	Video       bool
	PublishedAt time.Time
	Views       int64
	// Gains are its views gained by local date.
	Gains map[string]int64
}

// PlatformWeek is a platform's week.
type PlatformWeek struct {
	Unsplit         bool   `json:"unsplit,omitempty"`
	ID              string `json:"id"`
	Name            string `json:"name"`
	Views           int64  `json:"views"`
	Reads           int64  `json:"reads"`
	PlaysIncomplete bool   `json:"playsIncomplete,omitempty"`
	ViewsWeekBefore *int64 `json:"viewsWeekBefore"`
	Likes           int64  `json:"likes"`
	Comments        int64  `json:"comments"`
	Followers       *int64 `json:"followers"`
	FollowersGained *int64 `json:"followersGained"`
	FollowersSince  string `json:"followersSince,omitempty"`
}

// WorkGain is a work that gained views in the week.
type WorkGain struct {
	Title       string    `json:"title"`
	Video       bool      `json:"video"`
	Gained      int64     `json:"gained"`
	Views       int64     `json:"views"`
	PublishedAt time.Time `json:"publishedAt"`
}

// WeekStats are a review's numbers.
type WeekStats struct {
	From  string `json:"from"`
	Until string `json:"until"`
	// DataSince is the first day with numbers, when later than From.
	DataSince            string         `json:"dataSince,omitempty"`
	TotalViews           int64          `json:"totalViews"`
	TotalViewsWeekBefore *int64         `json:"totalViewsWeekBefore"`
	Platforms            []PlatformWeek `json:"platforms"`
	TopWorks             []WorkGain     `json:"topWorks"`
	Published            struct {
		Videos   int `json:"videos"`
		Articles int `json:"articles"`
	} `json:"published"`
	Topics struct {
		Picked    int `json:"picked"`
		Done      int `json:"done"`
		Dismissed int `json:"dismissed"`
	} `json:"topics"`
}

// Review is the model's reading of a week.
type Review struct {
	Summary    string   `json:"summary"`
	Highlights []string `json:"highlights"`
	Concerns   []string `json:"concerns"`
	Next       []string `json:"next"`
}

// Report is a weekly review: Week is its key, the Monday it starts on, or
// "recent" for the last seven days made on request.
type Report struct {
	// SplitViews distinguishes snapshots made before video and article counts were separated.
	SplitViews bool      `json:"splitViews,omitempty"`
	Adjusted   bool      `json:"adjusted,omitempty"`
	Week       string    `json:"week"`
	CreatedAt  time.Time `json:"createdAt"`
	Stats      WeekStats `json:"stats"`
	Review     *Review   `json:"review"`
}

const dayLen = 24 * time.Hour

func shiftDate(d string, days int) string {
	t, _ := time.Parse(time.DateOnly, d)
	return t.Add(time.Duration(days) * dayLen).Format(time.DateOnly)
}

func dates(from, until string) []string {
	var out []string
	for d := from; d <= until; d = shiftDate(d, 1) {
		out = append(out, d)
	}
	return out
}

// LastWeek is the Monday-to-Sunday week before now's.
func LastWeek(now time.Time) (from, until string) {
	wd := int(now.Weekday()+6) % 7 // Monday 0
	monday := now.AddDate(0, 0, -wd).Format(time.DateOnly)
	return shiftDate(monday, -7), shiftDate(monday, -1)
}

// weekStats gathers the numbers of the days from from to until.
func (r *Radar) weekStats(from, until string, d WeekData) WeekStats {
	s := WeekStats{From: from, Until: until, Platforms: []PlatformWeek{}, TopWorks: []WorkGain{}}
	days := dates(from, until)
	before := dates(shiftDate(from, -7), shiftDate(from, -1))
	since := ""
	for _, m := range []map[string]map[string]int64{d.Followers} {
		for _, byDay := range m {
			for day := range byDay {
				if since == "" || day < since {
					since = day
				}
			}
		}
	}
	for _, byDay := range d.Daily {
		for day := range byDay {
			if since == "" || day < since {
				since = day
			}
		}
	}
	if since > from {
		s.DataSince = since
	}
	hadBefore := false
	var totalBefore int64
	ids := make([]string, 0, len(d.Names))
	for id := range d.Names {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := PlatformWeek{ID: id, Name: d.Names[id]}
		p.PlaysIncomplete = id == "weibo" && (d.WeiboPlaysFrom == "" || d.WeiboPlaysFrom > from)
		for _, day := range days {
			g := d.Daily[id][day]
			p.Unsplit = p.Unsplit || g.Unsplit
			p.Views += g.Views
			p.Reads += g.Reads
			p.Likes += g.Likes
			p.Comments += g.Comments
		}
		var vb int64
		known := false
		for _, day := range before {
			if g, ok := d.Daily[id][day]; ok {
				vb += g.Views
				known = true
			}
		}
		if known {
			p.ViewsWeekBefore = &vb
			hadBefore = true
			totalBefore += vb
		}
		at := func(day string) (int64, string, bool) {
			best := ""
			for dd := range d.Followers[id] {
				if dd <= day && dd > best {
					best = dd
				}
			}
			if best == "" {
				return 0, "", false
			}
			return d.Followers[id][best], best, true
		}
		if end, _, ok := at(until); ok {
			p.Followers = &end
			start, _, ok := at(shiftDate(from, -1))
			if !ok {
				// The first count, when it comes within the week.
				first := ""
				for dd := range d.Followers[id] {
					if first == "" || dd < first {
						first = dd
					}
				}
				if first != "" && first <= until {
					start, ok, p.FollowersSince = d.Followers[id][first], true, first
				}
			}
			if ok {
				g := end - start
				p.FollowersGained = &g
			}
		}
		s.TotalViews += p.Views
		s.Platforms = append(s.Platforms, p)
	}
	if hadBefore {
		s.TotalViewsWeekBefore = &totalBefore
	}
	for _, w := range d.Works {
		var g int64
		for _, day := range days {
			g += w.Gains[day]
		}
		if g > 0 {
			s.TopWorks = append(s.TopWorks, WorkGain{w.Title, w.Video, g, w.Views, w.PublishedAt})
		}
		pd := w.PublishedAt.Local().Format(time.DateOnly)
		if pd >= from && pd <= until {
			if w.Video {
				s.Published.Videos++
			} else {
				s.Published.Articles++
			}
		}
	}
	sort.Slice(s.TopWorks, func(i, j int) bool { return s.TopWorks[i].Gained > s.TopWorks[j].Gained })
	s.TopWorks = s.TopWorks[:min(len(s.TopWorks), 8)]
	r.st.mu.Lock()
	for _, t := range r.st.s.Topics {
		sd := t.StatusAt.Local().Format(time.DateOnly)
		if t.StatusAt.IsZero() || sd < from || sd > until {
			continue
		}
		switch t.Status {
		case "picked":
			s.Topics.Picked++
		case "done":
			s.Topics.Done++
		case "dismissed":
			s.Topics.Dismissed++
		}
	}
	r.st.mu.Unlock()
	return s
}

// MakeReport makes the review of the days from from to until under week,
// unless there is one and force is not set.
func (r *Radar) MakeReport(ctx context.Context, week, from, until string, d WeekData, now time.Time, force bool) (*Report, error) {
	if old := r.Report(week); old != nil && !force {
		return old, nil
	}
	rep := &Report{Week: week, CreatedAt: now, Stats: r.weekStats(from, until, d), SplitViews: true}
	if ask := r.asker("report"); ask != nil {
		prompt := r.Settings().Prompts["report"]
		if prompt == "" {
			prompt = ReportPrompt
		}
		data, _ := json.Marshal(rep.Stats)
		var v Review
		if err := ask(ctx, prompt, string(data), &v); err != nil {
			log.Println("radar report:", err)
		} else {
			rep.Review = &v
		}
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	r.st.s.Reports[week] = rep
	return rep, r.st.save(now)
}

// Report returns week's review, or nil.
func (r *Radar) Report(week string) *Report {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	return r.st.s.Reports[week]
}

// Reports lists the reviews, the latest first.
func (r *Radar) Reports() []*Report {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	out := []*Report{}
	for _, rep := range r.st.s.Reports {
		out = append(out, rep)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Stats.Until != out[j].Stats.Until {
			return out[i].Stats.Until > out[j].Stats.Until
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out[:min(len(out), 12)]
}

// ReportPrompt is the built-in prompt the reviews are written with.
const ReportPrompt = `你是一个中文 AI 科技自媒体的运营助手，账号在 B站、抖音、快手、小红书、视频号、公众号等平台同步发视频和图文。输入是一周的数据 JSON：
- platforms：只分析列出的平台。views 是本周新增播放和图文阅读合计，reads 是其中的图文阅读。playsIncomplete 为 true 表示缺少部分或全部视频播放记录，不能据此判断视频表现。viewsWeekBefore 是上周合计，null 表示没有数据。另有点赞、评论、粉丝数和本周涨粉（followersGained；followersSince 不为空表示从那天才有数据）
- unsplit 为 true 表示播放和阅读无法拆分，只引用合计。topWorks：本周播放或阅读增长最多的作品；published：本周发了几条视频、几篇图文；topics：选题雷达本周被选中、做完、排除的选题数
- dataSince：数据从哪天开始有（晚于 from 表示不是完整的一周）

写一份简短的周复盘，只输出 JSON：
{"summary":"3–4 句总评：这周整体怎么样、和上周比、最突出的一点","highlights":["做得好的 2–3 条，每条带具体作品或平台和数字"],"concerns":["需要注意的 1–3 条，带数字"],"next":["下周可以做的 3 条具体建议：发什么题材、哪个平台多发或少发、什么形式"]}
只用输入里的数字，不要编造；数据不完整（dataSince 晚于 from、上周为 null）时直接说明，不要硬比。用口语化的中文，不要空话套话。`
