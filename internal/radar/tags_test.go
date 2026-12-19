package radar

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMedian(t *testing.T) {
	for _, c := range []struct {
		in   []int64
		want float64
	}{{nil, 0}, {[]int64{5}, 5}, {[]int64{9, 1, 5}, 5}, {[]int64{4, 1, 3, 10}, 3.5}} {
		if got := Median(c.in); got != c.want {
			t.Errorf("Median(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func day(n float64) time.Time { return now.Add(time.Duration(n * 24 * float64(time.Hour))) }

// TestTagStats sums up the works by their topics' tags, against all works
// with views at 7 days.
func TestTagStats(t *testing.T) {
	topics := map[int]*Topic{1: {ID: 1, Tag: "模型发布"}, 2: {ID: 2, Tag: ""}}
	var works []WorkPerf
	var made []MadeWork
	for i := range 6 {
		title := "OpenAI 发布新模型第" + string(rune('A'+i)) + "代"
		works = append(works, WorkPerf{Title: title, PublishedAt: day(-20 + float64(i)), Views7d: int64(1000 * (i + 1)), Has7d: true})
		made = append(made, MadeWork{TopicID: 1, Title: title, At: day(-20 + float64(i))})
	}
	// Tagged by the made work's own tag: its topic is gone.
	works = append(works, WorkPerf{Title: "英伟达发布新芯片", PublishedAt: day(-3), Views7d: 100, Has7d: true})
	made = append(made, MadeWork{TopicID: 9, Title: "英伟达发布新芯片（完整版）", Tag: "芯片算力", At: day(-3)})
	// No 7-day views; and one not made from a topic.
	works = append(works, WorkPerf{Title: "没满七天", PublishedAt: day(-1)}, WorkPerf{Title: "自己找的题", PublishedAt: day(-10), Views7d: 500, Has7d: true})
	ts := tagStats(works, made, topics, nil, now)
	if ts.Works != 8 || ts.Tagged != 7 || ts.Median7d != 2500 {
		t.Fatalf("all = %+v", ts)
	}
	m := ts.Of("模型发布")
	if m == nil || m.Works != 6 || m.Median7d != 3500 || !m.Enough || m.Ratio != 1.4 {
		t.Fatalf("模型发布 = %+v", m)
	}
	c := ts.Of("芯片算力")
	if c == nil || c.Works != 1 || c.Enough {
		t.Fatalf("芯片算力 = %+v", c)
	}
	if ts.Tags[0].Tag != "模型发布" {
		t.Fatal("best first")
	}
	if dataPoints(c, 8) != 0 || math.Abs(dataPoints(m, 8)-8*math.Log2(1.4)) > 1e-9 || dataPoints(&TagStat{Enough: true, Ratio: 4}, 8) != 8 {
		t.Fatal("data points")
	}
}

// TestMatchDone matches a done topic with no title given to a work only
// when clearly alike, near when it was done, and not taken.
func TestMatchDone(t *testing.T) {
	topics := map[int]*Topic{
		1: {ID: 1, Title: "OpenAI 发布 GPT-7，推理能力大幅提升", Tag: "模型发布", Made: []string{"图文"}, StatusAt: day(-10)},
		2: {ID: 2, Title: "英伟达发布新一代 Rubin 芯片", Tag: "芯片算力", Made: []string{"新闻"}, StatusAt: day(-10)},
		3: {ID: 3, Title: "谷歌发布 Gemini 4", Made: []string{"图文"}, StatusAt: day(-10)},
		4: {ID: 4, Title: "OpenAI 发布 GPT-7", Status: "open"},
	}
	works := []WorkPerf{
		{Title: "OpenAI 发布 GPT-7：推理能力大幅提升", PublishedAt: day(-9)},
		{Title: "英伟达 Rubin 芯片来了", PublishedAt: day(-30)}, // long before
		{Title: "今天聊聊大模型", PublishedAt: day(-9)},
	}
	made := []MadeWork{{TopicID: 3, Title: "谷歌 Gemini 4 上手", At: day(-9)}}
	got := matchDone(topics, made, works)
	if len(got) != 1 || got[0].TopicID != 1 || got[0].Tag != "模型发布" || !got[0].Matched || got[0].Form != "图文" {
		t.Fatalf("matched = %+v", got)
	}
	// A work given as made is not matched again.
	if again := matchDone(topics, append(made, got...), works); len(again) != 0 {
		t.Fatalf("again = %+v", again)
	}
	if Similarity("今天聊聊大模型", "OpenAI 发布 GPT-7") > 0.1 || Similarity("AB", "ab") != 1 {
		t.Fatal("similarity")
	}
}

// TestMarkTitle keeps the title given with done (C2) by form, as a made
// work, through the API too.
func TestMarkTitle(t *testing.T) {
	r := newRadar(t, nil, nil)
	r.SetToken("tok")
	r.st.s.Topics[1] = &Topic{ID: 1, Title: "t", Tag: "开源", Status: "picked", Picks: []string{"图文", "新闻"}, FirstAt: now}
	srv := httptest.NewServer(r.Handler(func() {}, func() {}))
	defer srv.Close()
	req, _ := http.NewRequest("POST", srv.URL+"/api/topics/1", strings.NewReader(`{"status":"done","pick":"图文","title":"成品标题：开源模型来了"}`))
	req.Header.Set("Authorization", "Bearer tok")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("mark = %v %v", res, err)
	}
	var out struct{ Topic TopicView }
	json.NewDecoder(res.Body).Decode(&out)
	if out.Topic.Titles["图文"] != "成品标题：开源模型来了" || out.Topic.Status != "picked" {
		t.Fatalf("topic = %+v", out.Topic)
	}
	if len(r.st.s.Made) != 1 || r.st.s.Made[0].Tag != "开源" || r.st.s.Made[0].Form != "图文" {
		t.Fatalf("made = %+v", r.st.s.Made)
	}
	// Marked done again with another title: replaced, not added.
	r.Mark(1, "done", "图文", "改过的标题", now)
	r.Mark(1, "done", "新闻", "", now)
	if len(r.st.s.Made) != 1 || r.st.s.Made[0].Title != "改过的标题" {
		t.Fatalf("made = %+v", r.st.s.Made)
	}
}

// TestTagsInScoring gives new topics their tag, tags old ones in the same
// call, shows the model the tags' table, and moves scores by the data
// weight.
func TestTagsInScoring(t *testing.T) {
	var seen map[string]json.RawMessage
	r := newRadar(t, map[string]string{"https://news/feed": rss([3]string{"OpenAI launches GPT-7", "https://techcrunch.com/gpt7", ago(1)})}, asker(func(in map[string]json.RawMessage) any {
		if in["作品"] != nil { // tagWorks after the scoring
			return map[string]any{"tags": []any{}}
		}
		seen = in
		return map[string]any{
			"items": []any{map[string]any{"i": 0, "relevant": true, "new": map[string]any{"title": "OpenAI 发布 GPT-7", "summary": "s", "form": "新闻", "news": 8, "verify": 6, "tag": "模型发布"}}},
			"tags":  map[string]string{"7": "芯片算力", "8": "瞎编的"},
		}
	}))
	r.st.s.Topics[7] = &Topic{ID: 7, Title: "旧选题", Status: "done", Made: []string{"图文"}, FirstAt: now.Add(-48 * time.Hour)}
	r.st.s.Topics[8] = &Topic{ID: 8, Title: "旧选题二", Status: "open", FirstAt: now.Add(-48 * time.Hour)}
	r.st.s.NextID = 9
	r.st.s.Made = []MadeWork{{TopicID: 7, Title: "旧作品", At: now.Add(-20 * 24 * time.Hour)}}
	r.Works = func() []WorkPerf {
		var w []WorkPerf
		for i := range 6 {
			w = append(w, WorkPerf{Title: "模型作品" + string(rune('A'+i)), PublishedAt: now.Add(-15 * 24 * time.Hour), Views7d: 4000, Has7d: true})
			w = append(w, WorkPerf{Title: "别的作品" + string(rune('A'+i)), PublishedAt: now.Add(-15 * 24 * time.Hour), Views7d: 1000, Has7d: true})
		}
		return w
	}
	for i := range 6 {
		r.st.s.Made = append(r.st.s.Made, MadeWork{TopicID: 100 + i, Title: "模型作品" + string(rune('A'+i)), Tag: "模型发布", At: now.Add(-15 * 24 * time.Hour)})
	}
	r.RefreshTags(now)
	r.Run(context.Background(), now)
	if !strings.Contains(string(seen["待补标签"]), "旧选题") || !strings.Contains(string(seen["各类选题表现"]), "模型发布") {
		t.Fatalf("input = %s / %s", seen["待补标签"], seen["各类选题表现"])
	}
	if r.st.s.Topics[7].Tag != "芯片算力" || r.st.s.Topics[8].Tag != "其他" || r.st.s.Made[0].Tag != "芯片算力" {
		t.Fatalf("backfill = %q %q %+v", r.st.s.Topics[7].Tag, r.st.s.Topics[8].Tag, r.st.s.Made[0])
	}
	tp := r.Topics(now, 72)[0]
	if tp.Tag != "模型发布" || tp.Peer == nil || tp.Peer.Ratio != 1.6 || tp.DataPoints != 5 { // 8 × log2(1.6) ≈ 5.4
		t.Fatalf("topic = %+v peer %+v", tp.Topic, tp.Peer)
	}
	// The data weight at 0 moves nothing.
	zero := 0.0
	r.st.s.Settings.Weights.Data = &zero
	if tp2 := r.Topics(now, 72)[0]; tp2.DataPoints != 0 || tp2.Score != tp.Score-5 {
		t.Fatalf("zero weight = %d %d", tp2.DataPoints, tp2.Score)
	}
}

// TestTagWorks tags by title the works no topic is known for, and the
// stats by tag take those tags.
func TestTagWorks(t *testing.T) {
	var asked []string
	r := newRadar(t, nil, asker(func(in map[string]json.RawMessage) any {
		var items []struct {
			I     int    `json:"i"`
			Title string `json:"标题"`
		}
		json.Unmarshal(in["作品"], &items)
		var out []any
		for _, it := range items {
			asked = append(asked, it.Title)
			tag := "芯片算力"
			if strings.HasPrefix(it.Title, "模型") {
				tag = "模型发布"
			}
			out = append(out, map[string]any{"i": it.I, "tag": tag})
		}
		return map[string]any{"tags": out}
	}))
	r.st.s.Made = []MadeWork{{TopicID: 1, Title: "选题作品", Tag: "开源", At: now.Add(-10 * 24 * time.Hour)}}
	r.Works = func() []WorkPerf {
		w := []WorkPerf{{Title: "选题作品", PublishedAt: now.Add(-10 * 24 * time.Hour), Views7d: 500, Has7d: true}}
		for i := range 5 {
			w = append(w, WorkPerf{Title: "模型旧作" + string(rune('A'+i)), PublishedAt: now.Add(-40 * 24 * time.Hour), Views7d: 3000, Has7d: true})
			w = append(w, WorkPerf{Title: "芯片旧作" + string(rune('A'+i)), PublishedAt: now.Add(-40 * 24 * time.Hour), Views7d: 800, Has7d: true})
		}
		return w
	}
	if err := r.tagWorks(context.Background(), r.ask, now); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 10 || slices.Contains(asked, "选题作品") {
		t.Fatalf("asked %v", asked)
	}
	ts := r.TagStats(now)
	if ts.Tagged != 11 || ts.Of("模型发布").Works != 5 || !ts.Of("模型发布").Enough || ts.Of("开源").Works != 1 {
		t.Fatalf("stats %+v", ts)
	}
	// Tagged once: a second round asks nothing.
	asked = nil
	r.tagWorks(context.Background(), r.ask, now)
	if len(asked) != 0 {
		t.Fatalf("asked again %v", asked)
	}
}

func TestCustomTags(t *testing.T) {
	var seenPrompt string
	var seenInput map[string]json.RawMessage
	r := newRadar(t, map[string]string{
		"https://news/feed": rss([3]string{"周末去山里露营攻略", "https://camp.example/1", ago(1)}),
	}, func(_ context.Context, system, user string, out any) error {
		var in map[string]json.RawMessage
		json.Unmarshal([]byte(user), &in)
		if in["作品"] != nil {
			b, _ := json.Marshal(map[string]any{"tags": []any{map[string]any{"i": 0, "tag": "露营"}}})
			return json.Unmarshal(b, out)
		}
		seenPrompt = system
		seenInput = in
		b, _ := json.Marshal(map[string]any{
			"items": []any{map[string]any{"i": 0, "relevant": true, "new": map[string]any{"title": "周末露营攻略", "summary": "s", "form": "图文", "news": 8, "verify": 8, "tag": "露营"}}},
			"tags":  map[string]string{},
		})
		return json.Unmarshal(b, out)
	})
	s := r.Settings()
	s.Tags = []string{"露营", "探店", "装备评测"}
	saved, err := r.SaveSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.Tags, []string{"露营", "探店", "装备评测", "其他"}) {
		t.Fatalf("saved tags = %v", saved.Tags)
	}
	r.Works = func() []WorkPerf {
		var w []WorkPerf
		for i := range 5 {
			w = append(w, WorkPerf{Title: "露营作品" + string(rune('A'+i)), PublishedAt: now.Add(-15 * 24 * time.Hour), Views7d: 2000, Has7d: true})
		}
		return w
	}
	for i := range 5 {
		r.st.s.Made = append(r.st.s.Made, MadeWork{TopicID: 200 + i, Title: "露营作品" + string(rune('A'+i)), Tag: "露营", At: now.Add(-15 * 24 * time.Hour)})
	}
	r.RefreshTags(now)
	r.Run(context.Background(), now)
	if !strings.Contains(seenPrompt, "露营、探店、装备评测、其他") {
		t.Fatalf("prompt did not inject custom tags: %s", seenPrompt)
	}
	if !strings.Contains(string(seenInput["可选分类"]), "露营") {
		t.Fatalf("input missing 可选分类: %s", seenInput["可选分类"])
	}
	tp := r.Topics(now, 72)[0]
	if tp.Tag != "露营" || tp.Peer == nil || tp.Peer.Works != 5 {
		t.Fatalf("topic = %+v peer = %+v", tp.Topic, tp.Peer)
	}
}
