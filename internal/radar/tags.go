package radar

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Tags are the fixed kinds of topic (选题分类) the model puts each topic
// under, so that how the account's works of each kind played can steer
// the scores.
var Tags = []string{"模型发布", "产品功能", "公司商业", "资本融资", "政策监管", "芯片算力", "机器人", "研究论文", "安全伦理", "开源", "应用案例", "其他"}

// cleanTag is s if it is one of Tags, "其他" for anything else the model
// says, and "" for nothing.
func cleanTag(s string) string {
	return cleanTagWith(s, Tags)
}

// cleanTagWith validates s against allowed categories, falling back to "其他".
func cleanTagWith(s string, allowed []string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(allowed) == 0 {
		allowed = Tags
	}
	if slices.Contains(allowed, s) {
		return s
	}
	return "其他"
}

// MadeWork is a work made from a topic: its title as the writing workflow
// gave it when it marked the topic done (C2), or as found among the
// published works by title likeness (Matched).
type MadeWork struct {
	TopicID int    `json:"topicId"`
	Form    string `json:"form,omitempty"`
	Title   string `json:"title"`
	// Tag is the topic's tag when last seen, for once the topic is gone.
	Tag     string    `json:"tag,omitempty"`
	At      time.Time `json:"at"`
	Matched bool      `json:"matched,omitempty"`
}

// keepMade is how long made works are kept: past the stats' 30-day mark.
const keepMade = 120 * 24 * time.Hour

// WorkPerf is one published work (all its platforms) and its views seven
// days after it came out, when known.
type WorkPerf struct {
	Title       string
	Video       bool
	PublishedAt time.Time
	Views7d     int64
	Has7d       bool
}

// TagStat is how the works of a tag played.
type TagStat struct {
	Tag string `json:"tag"`
	// Works are the works of the tag with views at 7 days; Median7d their
	// median; Ratio that over all works' median.
	Works    int     `json:"works"`
	Median7d float64 `json:"medianViews7d"`
	Ratio    float64 `json:"ratio"`
	// Enough is whether there are works enough (tagMin) to go by.
	Enough bool `json:"enough"`
}

// TagStats are the works by tag.
type TagStats struct {
	Tags []TagStat `json:"tags"`
	// Works and Median7d are all works with views at 7 days, tagged or not;
	// Tagged those of them with a tag, from the topic they were made from
	// or, with no topic known, from their title.
	Works    int       `json:"works"`
	Median7d float64   `json:"medianViews7d"`
	Tagged   int       `json:"tagged"`
	At       time.Time `json:"at"`
}

// tagMin is the fewest works of a tag that tell how the tag plays.
const tagMin = 5

// Of returns tag's stat, or nil.
func (s *TagStats) Of(tag string) *TagStat {
	if s == nil || tag == "" {
		return nil
	}
	for i := range s.Tags {
		if s.Tags[i].Tag == tag {
			return &s.Tags[i]
		}
	}
	return nil
}

// Median is the median of v, 0 for none.
func Median(v []int64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return float64(s[n/2])
	}
	return float64(s[n/2-1]+s[n/2]) / 2
}

// foldTitle keeps a title's letters and digits, lower-cased.
func foldTitle(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// Similarity is how alike two titles are, 0 to 1: the Dice coefficient of
// their folded titles' character pairs, which suits Chinese titles that
// say the same thing in a different order.
func Similarity(a, b string) float64 {
	pairs := func(s string) map[string]int {
		r := []rune(foldTitle(s))
		m := map[string]int{}
		for i := 0; i+1 < len(r); i++ {
			m[string(r[i:i+2])]++
		}
		return m
	}
	pa, pb := pairs(a), pairs(b)
	na, nb := 0, 0
	for _, n := range pa {
		na += n
	}
	for _, n := range pb {
		nb += n
	}
	if na == 0 || nb == 0 {
		return 0
	}
	common := 0
	for k, n := range pa {
		common += min(n, pb[k])
	}
	return 2 * float64(common) / float64(na+nb)
}

// sameWork reports whether a work's title is the title given: equal once
// folded, or one starting with the other's first ten letters (platforms
// cut long titles), or very alike.
func sameWork(work, given string) bool {
	a, b := []rune(foldTitle(work)), []rune(foldTitle(given))
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if string(a) == string(b) {
		return true
	}
	n := min(len(a), len(b), 10)
	if n >= 6 && string(a[:n]) == string(b[:n]) {
		return true
	}
	return Similarity(work, given) >= 0.75
}

// workWindow is how far apart a made work's time (when the topic was marked
// done, or the matched work came out) and the work's own may be.
const workWindow = 10 * 24 * time.Hour

// Matching a done topic with no title given to a published work by
// likeness is kept tight: a wrong tag is worse than none. The model's
// topic title and the author's work title say the same event in other
// words, so the bar is the pairs they share (matchMin), and the next best
// work must trail by matchGap.
const (
	matchMin = 0.4
	matchGap = 0.12
	// The work comes out after the topic is marked done (made, then
	// published by the schedule), or a little before.
	matchBefore = 2 * 24 * time.Hour
	matchAfter  = 7 * 24 * time.Hour
)

// matchDone finds, for each done topic with nothing made recorded, the
// published work made from it, by title likeness, and returns the new
// records. Each work goes to one topic at most, and only to the topic it
// is most like.
func matchDone(topics map[int]*Topic, made []MadeWork, works []WorkPerf) []MadeWork {
	has := map[int]bool{}
	for _, m := range made {
		has[m.TopicID] = true
	}
	claimed := func(w WorkPerf) bool {
		return slices.ContainsFunc(made, func(m MadeWork) bool {
			return sameWork(w.Title, m.Title) && w.PublishedAt.Sub(m.At).Abs() <= workWindow
		})
	}
	type cand struct {
		topic, work int
		sim         float64
	}
	var cands []cand
	ids := make([]int, 0, len(topics))
	for id, t := range topics {
		if len(t.Made) > 0 && !has[id] && !t.StatusAt.IsZero() {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	for _, id := range ids {
		t := topics[id]
		best, second, at := 0.0, 0.0, -1
		for i, w := range works {
			if w.PublishedAt.Before(t.StatusAt.Add(-matchBefore)) || w.PublishedAt.After(t.StatusAt.Add(matchAfter)) || claimed(w) {
				continue
			}
			s := Similarity(t.Title, w.Title)
			switch {
			case s > best:
				best, second, at = s, best, i
			case s > second:
				second = s
			}
		}
		if at >= 0 && best >= matchMin && best-second >= matchGap {
			cands = append(cands, cand{id, at, best})
		}
	}
	// A work two topics want goes to the one it is most like, if clearly.
	var out []MadeWork
	for _, c := range cands {
		mine := true
		for _, o := range cands {
			if o.topic != c.topic && o.work == c.work && o.sim > c.sim-matchGap {
				mine = false
			}
		}
		if !mine {
			continue
		}
		t, w := topics[c.topic], works[c.work]
		form := ""
		if len(t.Made) == 1 {
			form = t.Made[0]
		}
		out = append(out, MadeWork{TopicID: c.topic, Form: form, Title: w.Title, Tag: t.Tag, At: w.PublishedAt, Matched: true})
	}
	return out
}

// tagStats sums up works by the tags of the topics they were made from.
// topics give the tags of the topics still kept, made's own the others';
// a work no topic is known for takes its own tag from byTitle.
func tagStats(works []WorkPerf, made []MadeWork, topics map[int]*Topic, byTitle map[string]string, now time.Time) TagStats {
	out := TagStats{Tags: []TagStat{}, At: now}
	var all []int64
	byTag := map[string][]int64{}
	for _, w := range works {
		if !w.Has7d {
			continue
		}
		all = append(all, w.Views7d)
		tag := ""
		for _, m := range made {
			if w.PublishedAt.Sub(m.At).Abs() > workWindow || !sameWork(w.Title, m.Title) {
				continue
			}
			tag = m.Tag
			if t := topics[m.TopicID]; t != nil && t.Tag != "" {
				tag = t.Tag
			}
			if tag != "" {
				break
			}
		}
		if tag == "" {
			tag = byTitle[foldTitle(w.Title)]
		}
		if tag != "" {
			byTag[tag] = append(byTag[tag], w.Views7d)
			out.Tagged++
		}
	}
	out.Works, out.Median7d = len(all), Median(all)
	order := slices.Clone(Tags)
	for tag := range byTag {
		if !slices.Contains(order, tag) {
			order = append(order, tag)
		}
	}
	for _, tag := range order {
		v := byTag[tag]
		if len(v) == 0 {
			continue
		}
		s := TagStat{Tag: tag, Works: len(v), Median7d: Median(v), Enough: len(v) >= tagMin}
		if out.Median7d > 0 {
			s.Ratio = math.Round(s.Median7d/out.Median7d*100) / 100
		}
		out.Tags = append(out.Tags, s)
	}
	sort.SliceStable(out.Tags, func(i, j int) bool { return out.Tags[i].Median7d > out.Tags[j].Median7d })
	return out
}

// dataPoints is what the data weight adds to a topic's score: up to w
// points up or down as its tag's works played above or below all works
// (twice the median is the most up, half the most down); none for a tag
// with too few works.
func dataPoints(s *TagStat, w float64) float64 {
	if s == nil || !s.Enough || s.Ratio <= 0 || w <= 0 {
		return 0
	}
	return w * math.Max(-1, math.Min(1, math.Log2(s.Ratio)))
}

// retagMade carries t's tag over to the works made from it. Call with
// the store's lock held.
func (r *Radar) retagMade(t *Topic) {
	for i := range r.st.s.Made {
		if r.st.s.Made[i].TopicID == t.ID {
			r.st.s.Made[i].Tag = t.Tag
		}
	}
}

// tagsMaxAge is how long a TagStats is used before it is made again.
const tagsMaxAge = 2 * time.Minute

// TagStats are how the account's works of each tag played, made again
// when older than a couple of minutes; nil without Works.
func (r *Radar) TagStats(now time.Time) *TagStats {
	if ts := r.tags.Load(); ts != nil && now.Sub(ts.At) < tagsMaxAge && !now.Before(ts.At) {
		return ts
	}
	return r.RefreshTags(now)
}

// RefreshTags matches the done topics with no title given to the
// published works (matchDone), keeps what it found, and sums up the works
// by tag. It takes the works outside the store's lock.
func (r *Radar) RefreshTags(now time.Time) *TagStats {
	if r.Works == nil {
		return nil
	}
	works := r.Works()
	r.st.mu.Lock()
	found := matchDone(r.st.s.Topics, r.st.s.Made, works)
	if len(found) > 0 {
		r.st.s.Made = append(r.st.s.Made, found...)
		r.st.save(now)
	}
	ts := tagStats(works, r.st.s.Made, r.st.s.Topics, r.st.s.WorkTags, now)
	r.st.mu.Unlock()
	r.tags.Store(&ts)
	return &ts
}

// tagTable is the tags' stats for the scoring model, nil while no tag has
// works enough.
func (r *Radar) tagTable() map[string]any {
	ts := r.tags.Load()
	if ts == nil {
		return nil
	}
	type row struct {
		Tag    string  `json:"类别"`
		Works  int     `json:"作品数"`
		Median float64 `json:"七天播放中位数"`
		Ratio  float64 `json:"相对整体"`
	}
	var rows []row
	for _, t := range ts.Tags {
		if t.Enough {
			rows = append(rows, row{t.Tag, t.Works, t.Median7d, t.Ratio})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return map[string]any{"整体七天播放中位数": ts.Median7d, "整体作品数": ts.Works, "各类": rows}
}

// workTagBatch is the most work titles tagged in one call.
const workTagBatch = 80

// workTagPromptFor builds the classification prompt for the active tags.
func workTagPromptFor(tags []string) string {
	if len(tags) == 0 {
		tags = Tags
	}
	first := tags[0]
	if slices.Equal(tags, Tags) {
		return `你在给一个 AI 资讯账号已发布的作品分类。输入是作品标题列表（i 是序号）。
按标题判断每篇主要讲的是哪一类，只能从这些分类里选一个：` + strings.Join(tags, "、") + `。
拿不准就选最接近的；和 AI、科技都不沾边的选「其他」。
只输出 JSON：{"tags":[{"i":0,"tag":"` + first + `"}]}，每个序号都要有。`
	}
	return `你在给账号已发布的作品分类。输入是作品标题列表（i 是序号）。
按标题判断每篇主要讲的是哪一类，只能从这些分类里选一个：` + strings.Join(tags, "、") + `。
拿不准就选最接近的；都不沾边的选「其他」。
只输出 JSON：{"tags":[{"i":0,"tag":"` + first + `"}]}，每个序号都要有。`
}

// tagWorks has the model tag, by title, the published works that no
// topic is known for and that have no tag yet, those with views at 7
// days first; at most workTagBatch a call. Works made from a known topic
// go by the topic's tag and are left alone.
func (r *Radar) tagWorks(ctx context.Context, ask Asker, now time.Time) error {
	if r.Works == nil || ask == nil {
		return nil
	}
	allowed := r.Settings().ActiveTags()
	works := r.Works()
	r.st.mu.Lock()
	var todo []WorkPerf
	seen := map[string]bool{}
	for _, w := range works {
		key := foldTitle(w.Title)
		if key == "" || seen[key] || r.st.s.WorkTags[key] != "" {
			continue
		}
		seen[key] = true
		if slices.ContainsFunc(r.st.s.Made, func(m MadeWork) bool {
			return w.PublishedAt.Sub(m.At).Abs() <= workWindow && sameWork(w.Title, m.Title)
		}) {
			continue
		}
		todo = append(todo, w)
	}
	r.st.mu.Unlock()
	if len(todo) == 0 {
		return nil
	}
	sort.SliceStable(todo, func(i, j int) bool {
		if todo[i].Has7d != todo[j].Has7d {
			return todo[i].Has7d
		}
		return todo[i].PublishedAt.After(todo[j].PublishedAt)
	})
	todo = todo[:min(len(todo), workTagBatch)]
	type item struct {
		I     int    `json:"i"`
		Title string `json:"标题"`
	}
	in := make([]item, len(todo))
	for i, w := range todo {
		in[i] = item{i, w.Title}
	}
	data, _ := json.Marshal(map[string]any{"作品": in})
	var reply struct {
		Tags []struct {
			I   int    `json:"i"`
			Tag string `json:"tag"`
		} `json:"tags"`
	}
	if err := ask(ctx, workTagPromptFor(allowed), string(data), &reply); err != nil {
		return fmt.Errorf("给作品分类：%w", err)
	}
	r.st.mu.Lock()
	if r.st.s.WorkTags == nil {
		r.st.s.WorkTags = map[string]string{}
	}
	for _, t := range reply.Tags {
		if tag := cleanTagWith(t.Tag, allowed); tag != "" && t.I >= 0 && t.I < len(todo) {
			r.st.s.WorkTags[foldTitle(todo[t.I].Title)] = tag
		}
	}
	err := r.st.save(now)
	r.st.mu.Unlock()
	r.RefreshTags(now)
	return err
}
