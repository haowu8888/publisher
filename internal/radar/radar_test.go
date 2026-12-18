package radar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"publisher/internal/stats"
)

var now = time.Date(2026, 12, 10, 8, 0, 0, 0, time.Local)

func rss(items ...[3]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><rss><channel>`)
	for _, it := range items {
		fmt.Fprintf(&b, `<item><title><![CDATA[%s]]></title><link>%s</link><pubDate>%s</pubDate><description>&lt;p&gt;%s &amp; more&lt;/p&gt;</description></item>`, it[0], it[1], it[2], it[0])
	}
	b.WriteString(`</channel></rss>`)
	return b.String()
}

func ago(h float64) string {
	return now.Add(-time.Duration(h * float64(time.Hour))).UTC().Format(time.RFC1123Z)
}

// newRadar is a radar over the feeds by url, with Sources replaced.
func newRadar(t *testing.T, feeds map[string]string, ask Asker) *Radar {
	t.Helper()
	saved := Sources
	Sources = []Source{
		{ID: "lab", Name: "OpenAI", Region: "美国", URL: "https://lab/feed", Primary: true},
		{ID: "news", Name: "TechCrunch", Region: "美国", URL: "https://news/feed"},
		{ID: "mixed", Name: "36氪", Region: "中国", URL: "https://mixed/feed", Filter: true},
		{ID: "down", Name: "Down", URL: "https://down/feed"},
	}
	t.Cleanup(func() { Sources = saved })
	fetch := func(ctx context.Context, s Source) (string, error) {
		if f, ok := feeds[s.URL]; ok {
			return f, nil
		}
		return "", errors.New("HTTP 503")
	}
	r, err := Open(filepath.Join(t.TempDir(), "radar.json"), fetch, func() []string { return nil }, func() []Perf { return nil })
	if err != nil {
		t.Fatal(err)
	}
	r.ask = ask
	return r
}

type scripted func(input map[string]json.RawMessage) any

func asker(f scripted) Asker {
	return func(ctx context.Context, system, user string, out any) error {
		var in map[string]json.RawMessage
		if err := json.Unmarshal([]byte(user), &in); err != nil {
			return err
		}
		data, _ := json.Marshal(f(in))
		return json.Unmarshal(data, out)
	}
}

type story struct {
	I     int    `json:"i"`
	Title string `json:"标题"`
}

func stories(in map[string]json.RawMessage) []story {
	var s []story
	json.Unmarshal(in["新报道"], &s)
	return s
}

func TestRunGroupsAndScores(t *testing.T) {
	feeds := map[string]string{
		"https://lab/feed":   rss([3]string{"Introducing GPT-7", "https://openai.com/index/gpt-7/?utm_source=rss", ago(2)}),
		"https://news/feed":  rss([3]string{"OpenAI launches GPT-7", "https://techcrunch.com/gpt7", ago(1)}, [3]string{"Old story", "https://techcrunch.com/old", ago(100)}),
		"https://mixed/feed": rss([3]string{"某公司发布新款汽车", "https://36kr.com/car", ago(1)}, [3]string{"DeepSeek 开源新模型", "https://36kr.com/ds", ago(3)}),
	}
	calls := 0
	r := newRadar(t, feeds, asker(func(in map[string]json.RawMessage) any {
		calls++
		by := map[string]int{}
		for _, s := range stories(in) {
			by[s.Title] = s.I
		}
		return map[string]any{"items": []any{
			map[string]any{"i": by["Introducing GPT-7"], "relevant": true, "primary": true, "new": map[string]any{"title": "OpenAI 发布 GPT-7", "summary": "s", "form": "新闻", "news": 9, "verify": 6, "why": "大新闻"}},
			map[string]any{"i": by["OpenAI launches GPT-7"], "relevant": true, "same_as": by["Introducing GPT-7"]},
			map[string]any{"i": by["DeepSeek 开源新模型"], "relevant": true, "new": map[string]any{"title": "DeepSeek 开源新模型", "summary": "s", "form": "图文", "news": 6, "verify": 5, "done": true}},
		}}
	}))
	r.Run(context.Background(), now)
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	topics := r.Topics(now, 72)
	if len(topics) != 2 || topics[0].Title != "OpenAI 发布 GPT-7" || len(topics[0].Reports) != 2 {
		t.Fatalf("topics = %+v", topics)
	}
	if topics[0].Reports[0].URL != "https://openai.com/index/gpt-7" {
		t.Fatalf("link = %s", topics[0].Reports[0].URL)
	}
	if !topics[1].DoneBefore {
		t.Fatal("done before not kept")
	}
	for _, s := range r.SourceStates() {
		if s.ID == "down" && !strings.Contains(s.Error, "503") {
			t.Fatalf("down = %+v", s)
		}
	}
	d := r.Digest("2026-12-10", now, true)
	if d == nil || len(d.Topics) != 1 || d.Topics[0].Title != "OpenAI 发布 GPT-7" {
		t.Fatalf("digest = %+v", d)
	}
	r.Mark(topics[0].ID, "dismissed", "", "", now)
	if d := r.Digest("2026-12-10", now, true); len(d.Topics) != 1 {
		t.Fatal("digest changed once chosen")
	}
	// A second run asks nothing about stories already scored; the file
	// keeps it all.
	r.Run(context.Background(), now)
	if calls != 1 {
		t.Fatalf("calls after second run = %d", calls)
	}
	r2, _ := Open(r.st.path, r.fetch, r.made, r.perf)
	if len(r2.Topics(now, 72)) != 2 {
		t.Fatal("not saved")
	}
}

func TestBadBatchDoesNotStopOthers(t *testing.T) {
	var items [][3]string
	for i := range 30 {
		items = append(items, [3]string{fmt.Sprintf("OpenAI story %d", i), fmt.Sprintf("https://techcrunch.com/s%d", i), ago(1 + float64(i)/100)})
	}
	calls := 0
	r := newRadar(t, map[string]string{"https://news/feed": rss(items...)}, func(ctx context.Context, system, user string, out any) error {
		calls++
		if strings.Contains(user, `"OpenAI story 0"`) {
			return errors.New("模型返回的 JSON 有误")
		}
		return asker(func(in map[string]json.RawMessage) any {
			var a []any
			for _, s := range stories(in) {
				a = append(a, map[string]any{"i": s.I, "relevant": true, "new": map[string]any{"title": s.Title, "summary": "s", "form": "新闻", "news": 5, "verify": 5}})
			}
			return map[string]any{"items": a}
		})(ctx, system, user, out)
	})
	r.Run(context.Background(), now)
	if calls != 3 || len(r.Topics(now, 72)) != 5 {
		t.Fatalf("calls = %d, topics = %d", calls, len(r.Topics(now, 72)))
	}
	if _, e := r.LastRun(); !strings.Contains(e, "1 批打分失败") {
		t.Fatalf("last error = %q", e)
	}
}

func TestHistoryFit(t *testing.T) {
	var seen map[string]json.RawMessage
	r := newRadar(t, map[string]string{"https://news/feed": rss([3]string{"OpenAI launches GPT-7", "https://techcrunch.com/gpt7", ago(1)})}, asker(func(in map[string]json.RawMessage) any {
		seen = in
		return map[string]any{"items": []any{map[string]any{"i": 0, "relevant": true, "new": map[string]any{"title": "OpenAI 发布 GPT-7", "summary": "s", "form": "新闻", "news": 8, "verify": 6, "fit": 9}}}}
	}))
	r.perf = func() []Perf {
		var p []Perf
		for i := range 12 {
			p = append(p, Perf{fmt.Sprintf("作品%d", i), i%2 == 0, int64(1000 - i*50)})
		}
		return p
	}
	r.Run(context.Background(), now)
	var h map[string][]string
	json.Unmarshal(seen["账号历史表现"], &h)
	if len(h["播放最多"]) == 0 || h["播放最多"][0] != "作品0（视频）：1000" {
		t.Fatalf("history = %v", h)
	}
	tp := r.Topics(now, 72)[0]
	if tp.Fit == nil || *tp.Fit != 9 || tp.Score != 82 { // 24 + 15 + 22.5 + 20
		t.Fatalf("topic = %+v", tp)
	}
}

func TestMarkAndRecheck(t *testing.T) {
	r := newRadar(t, nil, nil)
	r.st.s.Topics[1] = &Topic{ID: 1, Title: "OpenAI 发布 GPT-7", Form: "新闻", News: 5, Verify: 5, FirstAt: now, CreatedAt: now, Status: "open"}
	if _, err := r.Mark(1, "picked", "海报", "", now); err == nil {
		t.Fatal("bad form taken")
	}
	if _, err := r.Mark(1, "picked", "新闻", "", now); err != nil {
		t.Fatal(err)
	}
	if p := r.Picked(now); len(p) != 1 || p[0].Pick != "新闻" {
		t.Fatalf("picked = %+v", p)
	}
	if _, err := r.Mark(9, "done", "", "", now); !errors.Is(err, ErrNoTopic) {
		t.Fatalf("missing = %v", err)
	}
	// Picked as a news video and an article too: done as one, it waits as
	// the other; done as both, it is done.
	r.Mark(1, "picked", "图文", "", now)
	if v, _ := r.Mark(1, "done", "新闻", "", now); v.Status != "picked" || strings.Join(v.Picks, ",") != "图文" || strings.Join(v.Made, ",") != "新闻" || v.Pick != "图文" {
		t.Fatalf("after news done = %+v", v.Topic)
	}
	if v, _ := r.Mark(1, "done", "图文", "", now); v.Status != "done" || v.Picks != nil || len(v.Made) != 2 {
		t.Fatalf("after both done = %+v", v.Topic)
	}
	// Picked again after done: waits once more.
	if v, _ := r.Mark(1, "picked", "日报", "", now); v.Status != "picked" || v.Pick != "日报" {
		t.Fatalf("picked after done = %+v", v.Topic)
	}
	if v, _ := r.Mark(1, "open", "日报", "", now); v.Status != "done" {
		t.Fatalf("pick taken back = %+v", v.Topic)
	}
	r.Mark(1, "open", "", "", now)
	r.made = func() []string { return []string{"OpenAI 发布 GPT-7（已写好）"} }
	r.ask = func(ctx context.Context, system, user string, out any) error {
		if !strings.Contains(system, "已经做过") {
			t.Fatal("not the recheck prompt")
		}
		return json.Unmarshal([]byte(`{"done":[1]}`), out)
	}
	if err := r.RecheckDone(context.Background(), now); err != nil || !r.Topics(now, 72)[0].DoneBefore {
		t.Fatalf("recheck: %v", err)
	}
}

func TestSettingsMerge(t *testing.T) {
	old := Settings{Models: []Model{{ID: "a", Name: "A", Base: "http://relay/v1", Key: "k1", Model: "luna"}}, Use: map[string]string{"scoring": "a"}, Token: "tok"}.Defaults()
	s, err := Merge(old, Settings{Models: []Model{{ID: "a", Name: "A", Base: "http://relay/v1/", Model: "sol"}, {Name: "B", Base: "https://x/v1", Key: "k2", Model: "m"}}, Use: map[string]string{"scoring": "a", "report": "nope"}}.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if s.Models[0].Key != "k1" || s.Models[0].Base != "http://relay/v1" || s.Models[1].ID == "" || s.Use["report"] != "" || s.Token != "tok" {
		t.Fatalf("merged = %+v", s)
	}
	if p := s.Public(); p.Models[0].Key != "" || !p.Models[0].HasKey || p.Token != "" {
		t.Fatalf("public = %+v", p)
	}
	// A feed typed without its scheme is taken as https; a row left empty
	// is dropped.
	e, err := Merge(old, Settings{Extra: []Source{{Name: "R", URL: " rsshub.app/x ", Browser: true, Kind: "x"}, {}}})
	if err != nil || len(e.Extra) != 1 || e.Extra[0].URL != "https://rsshub.app/x" || !e.Extra[0].Own || !e.Extra[0].Browser || e.Extra[0].Kind != "" {
		t.Fatalf("extra = %+v, %v", e.Extra, err)
	}
	for _, bad := range []Settings{
		{Models: []Model{{Name: "x", Base: "ftp://a", Key: "k", Model: "m"}}},
		{DigestAt: "7:30"},
		{Extra: []Source{{Name: "x", URL: "javascript:alert(1)"}}},
	} {
		if _, err := Merge(old, bad); err == nil {
			t.Errorf("took %+v", bad)
		}
	}
}

func TestParse(t *testing.T) {
	atom := `<feed><entry><title type="html">A &amp; B</title><link rel="alternate" href="https://x.com/a"/><updated>2026-12-09T10:00:00Z</updated><summary>sum</summary></entry></feed>`
	items := ParseFeed(atom)
	if len(items) != 1 || items[0].Title != "A & B" || items[0].URL != "https://x.com/a" || items[0].Time.IsZero() {
		t.Fatalf("atom = %+v", items)
	}
	if c := Canonical("https://www.a.com/x/?utm_medium=y&id=2#top"); c != "https://a.com/x/?id=2" {
		t.Fatalf("canonical = %s", c)
	}
	if !AboutAI("Nvidia profits soar", "") || AboutAI("小米发布新款汽车", "") {
		t.Fatal("aboutAI")
	}
	page := `<a href="/news/announcements">Announcements</a><a class="c" href="/news/claude-7"><h3>Introducing Claude 7 today</h3><p>Our best model yet, for everyone.</p></a>`
	if a := ParseAnthropic(page); len(a) != 1 || a[0].Title != "Introducing Claude 7 today" || !a[0].Time.IsZero() {
		t.Fatalf("anthropic = %+v", a)
	}
}

func TestHandler(t *testing.T) {
	r := newRadar(t, nil, nil)
	r.SetToken("tok")
	r.st.s.Topics[1] = &Topic{ID: 1, Title: "t", Form: "新闻", News: 5, Verify: 5, FirstAt: now, CreatedAt: now, Status: "open"}
	shown := false
	srv := httptest.NewServer(r.Handler(func() {}, func() { shown = true }))
	defer srv.Close()
	do := func(method, path, token, body string) *http.Response {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if do("GET", "/api/topics", "bad", "").StatusCode != 401 || do("GET", "/health", "", "").StatusCode != 200 {
		t.Fatal("auth")
	}
	if res := do("POST", "/api/topics/1", "tok", `{"status":"picked","pick":"图文"}`); res.StatusCode != 200 {
		t.Fatalf("mark = %d", res.StatusCode)
	}
	var picked struct{ Topics []TopicView }
	json.NewDecoder(do("GET", "/api/topics/picked", "tok", "").Body).Decode(&picked)
	if len(picked.Topics) != 1 || picked.Topics[0].Pick != "图文" {
		t.Fatalf("picked = %+v", picked)
	}
	if do("POST", "/api/show", "tok", "").StatusCode != 200 || !shown {
		t.Fatal("show")
	}
	shown = false
	if do("GET", "/", "", "").StatusCode != 200 || !shown {
		t.Fatal("old page link")
	}
	if do("POST", "/api/topics/1", "tok", `{"status":"what"}`).StatusCode != 400 || do("POST", "/api/topics/7", "tok", `{"status":"done"}`).StatusCode != 404 {
		t.Fatal("bad marks")
	}

	// Non-local LAN/Tailscale peers, cross-origin browser requests and
	// subresource drive-by embeds on / are rejected; Docker/WSL peers pass.
	h := r.Handler(func() {}, func() { shown = true })
	callRaw := func(remote, path string, hdr map[string]string) int {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = remote
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := callRaw("198.51.100.25:54321", "/health", nil); code != http.StatusForbidden {
		t.Fatalf("external peer got %d, want 403", code)
	}
	if code := callRaw("127.0.0.1:54321", "/health", map[string]string{"Origin": "https://evil.example"}); code != http.StatusForbidden {
		t.Fatalf("cross-origin request got %d, want 403", code)
	}
	if code := callRaw("172.21.192.10:54321", "/api/topics", map[string]string{"Authorization": "Bearer tok"}); code != http.StatusOK {
		t.Fatalf("container peer got %d, want 200", code)
	}
	shown = false
	if code := callRaw("127.0.0.1:54321", "/", map[string]string{"Sec-Fetch-Dest": "image"}); code != http.StatusNotFound || shown {
		t.Fatalf("subresource GET / got %d (shown=%v), want 404", code, shown)
	}
}

func TestWeekReport(t *testing.T) {
	r := newRadar(t, nil, func(ctx context.Context, system, user string, out any) error {
		return json.Unmarshal([]byte(`{"summary":"不错","highlights":[],"concerns":[],"next":[]}`), out)
	})
	pub := time.Date(2026, 12, 12, 8, 0, 0, 0, time.Local)
	d := WeekData{
		Names:     map[string]string{"douyin": "抖音"},
		Daily:     map[string]map[string]stats.Gain{"douyin": {"2026-12-05": {Views: 200}, "2026-12-08": {Views: 100}, "2026-12-12": {Views: 900}}},
		Followers: map[string]map[string]int64{"douyin": {"2026-12-02": 100, "2026-12-06": 110, "2026-12-13": 150}},
		Works: []WeekWork{
			{Title: "新作品", Video: true, PublishedAt: pub, Views: 900, Gains: map[string]int64{"2026-12-12": 900}},
			{Title: "旧作品", Video: true, PublishedAt: pub.AddDate(0, 0, -20), Views: 1300, Gains: map[string]int64{"2026-12-05": 200, "2026-12-08": 100}},
		},
	}
	from, until := LastWeek(time.Date(2026, 12, 14, 8, 5, 0, 0, time.Local))
	if from != "2026-12-07" || until != "2026-12-13" {
		t.Fatalf("week = %s–%s", from, until)
	}
	rep, err := r.MakeReport(context.Background(), from, from, until, d, now, false)
	if err != nil {
		t.Fatal(err)
	}
	s := rep.Stats
	if s.TotalViews != 1000 || s.TotalViewsWeekBefore == nil || *s.TotalViewsWeekBefore != 200 {
		t.Fatalf("views = %d / %v", s.TotalViews, s.TotalViewsWeekBefore)
	}
	p := s.Platforms[0]
	if *p.Followers != 150 || *p.FollowersGained != 40 {
		t.Fatalf("followers = %d +%d", *p.Followers, *p.FollowersGained)
	}
	if len(s.TopWorks) != 2 || s.TopWorks[0].Title != "新作品" || s.Published.Videos != 1 {
		t.Fatalf("works = %+v published %+v", s.TopWorks, s.Published)
	}
	if rep.Review == nil || rep.Review.Summary != "不错" {
		t.Fatal("review")
	}
	again, _ := r.MakeReport(context.Background(), from, from, until, d, now.Add(time.Hour), false)
	if !again.CreatedAt.Equal(rep.CreatedAt) || len(r.Reports()) != 1 {
		t.Fatal("made twice")
	}
}

func TestDoneAndDismissMany(t *testing.T) {
	r := newRadar(t, nil, nil)
	r.st.s.Topics[1] = &Topic{ID: 1, Title: "A", Form: "图文", Status: "open", FirstAt: now.Add(-2 * time.Hour)}
	r.st.s.Topics[2] = &Topic{ID: 2, Title: "B", Form: "图文", Status: "picked", Picks: []string{"图文"}, FirstAt: now.Add(-3 * time.Hour)}
	r.st.s.Topics[3] = &Topic{ID: 3, Title: "C", Form: "新闻", Status: "open", FirstAt: now.Add(-4 * time.Hour)}
	if _, err := r.Mark(1, "done", "图文", "", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Mark(2, "done", "图文", "", now); err != nil {
		t.Fatal(err)
	}
	done := r.Done(now)
	if len(done) != 2 || done[0].ID != 2 || done[1].ID != 1 {
		t.Fatalf("done = %+v", done)
	}
	// DismissMany skips already done/missing topics and marks only open ones.
	n, err := r.DismissMany([]int{1, 3, 99}, now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || r.st.s.Topics[3].Status != "dismissed" || r.st.s.Topics[1].Status != "done" {
		t.Fatalf("n = %d topics = %+v", n, r.st.s.Topics)
	}
	dismissed := r.Dismissed(now)
	if len(dismissed) != 1 || dismissed[0].ID != 3 {
		t.Fatalf("dismissed = %+v", dismissed)
	}
	cleared, err := r.ClearDismissed(now)
	if err != nil || cleared != 1 || len(r.Dismissed(now)) != 0 {
		t.Fatalf("cleared = %d err = %v remaining = %+v", cleared, err, r.Dismissed(now))
	}
	// PickMany picks only open topics, using each topic's suggested Form.
	r.st.s.Topics[4] = &Topic{ID: 4, Title: "D", Form: "新闻", Status: "open", FirstAt: now.Add(-time.Hour)}
	r.st.s.Topics[5] = &Topic{ID: 5, Title: "E", Form: "日报", Status: "open", FirstAt: now.Add(-2 * time.Hour)}
	pickedN, err := r.PickMany([]int{1, 4, 5}, "", now)
	if err != nil || pickedN != 2 {
		t.Fatalf("pickedN = %d err = %v", pickedN, err)
	}
	if r.st.s.Topics[4].Pick != "新闻" || r.st.s.Topics[5].Pick != "日报" || r.st.s.Topics[1].Status != "done" {
		t.Fatalf("topics = %+v", r.st.s.Topics)
	}
	// Topic with an already-made form falls back to done; pure picked returns to open.
	r.st.s.Topics[4].Made = []string{"图文"}
	unpicked, err := r.UnpickMany([]int{1, 4, 5}, now)
	if err != nil || unpicked != 2 {
		t.Fatalf("unpicked = %d err = %v", unpicked, err)
	}
	if r.st.s.Topics[4].Status != "done" || r.st.s.Topics[5].Status != "open" || len(r.Picked(now)) != 0 {
		t.Fatalf("after unpick = %+v", r.st.s.Topics)
	}
}
