package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"publisher/internal/store"
)

func TestCampaignSelection(t *testing.T) {
	now := time.Now()
	campaigns := []Campaign{
		{ID: "a", Name: "已过期", Platform: "douyin", Topic: "摄影", End: now.Add(-time.Hour).Unix(), Method: "topic", Custom: true},
		{ID: "b", Name: "开源", Platform: "douyin", Topic: "开源项目", End: now.Add(time.Hour).Unix(), Method: "topic", Custom: true},
		{ID: "k", Name: "快手开源", Platform: "kuaishou", Topic: "开源项目", End: now.Add(time.Hour).Unix(), Method: "topic", Custom: true},
		{ID: "n", Name: "规则未确认", Platform: "douyin", Topic: "技术", End: now.Add(time.Hour).Unix(), Method: "claim"},
		{ID: "c", Name: "技术科普", Platform: "douyin", Topic: "技术", End: now.Add(time.Hour).Unix(), Method: "topic", Custom: true},
	}
	m := store.Material{ID: "video", Kind: store.KindVideo, Title: "解析开源项目", Tags: []string{"AI", "开源项目"}}
	c := Catalog{Items: campaigns, Policy: Policy{Enabled: true}, Matches: map[string]Ranking{}}
	request := Request{Video: m, Platform: "douyin", Platforms: []string{"douyin", "kuaishou"}, Now: now}
	candidates := Candidates(c, request.Platforms)
	if len(candidates) != 3 {
		t.Fatalf("input candidates: %+v", candidates)
	}
	c.Matches[m.ID] = Ranking{Fingerprint: Version(Summary(m), candidates), Matches: []Match{{"k", 99, "同题"}, {"b", 80, "开源"}, {"a", 100, "过期"}, {"n", 98, "未领任务"}, {"c", 60, "科普"}}}
	plans := c.Plans(request)
	if len(plans) != 2 || plans[0].Offer.ID != "b" || plans[1].Offer.ID != "c" {
		t.Fatalf("plans=%+v", plans)
	}
	if tags := plans[0].Tags(m.Tags); !slices.Equal(tags, []string{"开源项目", "AI"}) || m.Tags[0] != "AI" {
		t.Fatalf("tags=%v", tags)
	}
	c.Ignored = map[string]bool{"b": true}
	request.Video.Activities = map[string]string{"douyin": "b"}
	if c.Plans(request) != nil {
		t.Fatal("ignored required campaign stopped normal publishing")
	}
}

func TestRequiredCampaign(t *testing.T) {
	now := time.Now()
	a := Campaign{ID: "a", Name: "创意作品", Platform: "xiaohongshu", Topic: "AI新生", Rules: "展示过程，并带话题 #AI新生 #设计生长 #我的创意生长", End: now.Add(time.Hour).Unix(), Method: "topic", Custom: true}
	c := Catalog{Items: []Campaign{a}}
	r := Request{Video: store.Material{ID: "v", Kind: store.KindVideo, Activities: map[string]string{"xiaohongshu": "a"}}, Platform: "xiaohongshu", Platforms: []string{"xiaohongshu"}, Now: now}
	p := c.Plans(r)[0]
	if !p.Required || p.Note != "" || !slices.Equal(p.Tags([]string{"AI新生", "AI"}), []string{"AI新生", "设计生长", "我的创意生长", "AI"}) {
		t.Fatalf("required plan=%+v", p)
	}
	c.Entries = []Entry{{Material: "v", Campaign: "a", Status: "submitted"}}
	if p := c.Plans(r)[0]; p.Note != "该视频已投过此活动" {
		t.Fatalf("duplicate=%+v", p)
	}
	c.Entries = nil
	r.Now = now.Add(2 * time.Hour)
	if p := c.Plans(r)[0]; p.Note != "活动未开始或已截止" {
		t.Fatalf("expired=%+v", p)
	}
	r.Video.Activities = map[string]string{"xiaohongshu": Off}
	if c.Plans(r) != nil {
		t.Fatal("disabled video enrolled")
	}
}

func TestActivityModelIgnoresUnknownCampaigns(t *testing.T) {
	b := Batch{Videos: []Video{{ID: "v"}, {ID: "v2"}}, Items: []Campaign{{ID: "x", Platform: "douyin"}}}
	answer := func(ctx context.Context, system, input string, out any) error {
		return json.Unmarshal([]byte(`{"results":[{"video":"v","matches":[{"id":"invented","score":99,"reason":"bad"},{"id":"x","score":120,"reason":"ok"},{"id":"x","score":50,"reason":"dup"}]},{"video":"v2","matches":null}]}`), out)
	}
	res, err := Assess(context.Background(), answer, b)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res["v"].Matches) != 1 || res["v"].Matches[0].ID != "x" || res["v"].Matches[0].Score != 100 {
		t.Fatalf("sanitized v matches=%+v", res["v"].Matches)
	}
	if len(res["v2"].Matches) != 0 {
		t.Fatalf("null matches should become empty slice, got %+v", res["v2"].Matches)
	}
}

func TestAssessPartialFailurePreservesOtherPlatform(t *testing.T) {
	job := Batch{Videos: []Video{{ID: "v", Kind: store.KindVideo}}, Items: []Campaign{
		{ID: "x1", Platform: "xiaohongshu"}, {ID: "w1", Platform: "weixin-channels"},
	}}
	ask := func(ctx context.Context, system, input string, out any) error {
		var payload struct{ Campaigns []struct{ ID, Platform string } }
		if err := json.Unmarshal([]byte(input), &payload); err != nil {
			return err
		}
		if payload.Campaigns[0].Platform == "xiaohongshu" {
			return errors.New("rate limit")
		}
		row := `{"results":[{"video":"v","matches":[{"id":"w1","score":85,"reason":"适合"}]}]}`
		return json.Unmarshal([]byte(row), out)
	}
	results, err := Assess(context.Background(), ask, job)
	if err == nil {
		t.Fatal("expected partial failure error")
	}
	if len(results["v"].Platforms) != 1 || len(results["v"].Platforms["weixin-channels"].Matches) != 1 {
		t.Fatalf("expected weixin-channels ranking preserved on partial failure, got %+v", results)
	}
}

func TestAssessRetriesTransientError(t *testing.T) {
	b := Batch{Videos: []Video{{ID: "v"}}, Items: []Campaign{{ID: "x", Platform: "douyin"}}}
	calls := 0
	ask := func(ctx context.Context, system, input string, out any) error {
		calls++
		if calls == 1 {
			return errors.New("temporary timeout")
		}
		return json.Unmarshal([]byte(`{"results":[{"video":"v","matches":[{"id":"x","score":75,"reason":"匹配"}]}]}`), out)
	}
	res, err := Assess(context.Background(), ask, b)
	if err != nil || calls != 2 || len(res["v"].Matches) != 1 {
		t.Fatalf("calls=%d res=%+v err=%v", calls, res, err)
	}
}

func TestOpenEndedCampaigns(t *testing.T) {
	now := time.Now()
	a := Campaign{ID: "custom/1", Platform: "douyin", Name: "长期征集", Topic: "技术分享", Method: "topic", Custom: true}
	c := Catalog{}
	if note := c.Availability(a, now); note != "截止日期待核实" {
		t.Fatal(note)
	}
	a.OpenEnded = true
	if err := a.Check(); err != nil {
		t.Fatal(err)
	}
	if note := c.Availability(a, now.AddDate(1, 0, 0)); note != "" {
		t.Fatal(note)
	}
	a.End = now.Add(time.Hour).Unix()
	if err := a.Check(); err == nil {
		t.Fatal("ambiguous deadline accepted")
	}
}

func TestArticleUsesArticleCampaigns(t *testing.T) {
	now := time.Now()
	a := Campaign{ID: "article", Platform: "weixin-channels", Name: "科普图文", Method: ChannelEvent,
		OfficialOpen: true, OpenEnded: true, Kinds: []store.Kind{store.KindArticle}}
	v := Campaign{ID: "video", Platform: a.Platform, Name: "视频", Method: ChannelEvent,
		OfficialOpen: true, OpenEnded: true}
	c := Catalog{Items: []Campaign{a, v}, Policy: Policy{Enabled: true}, Matches: map[string]Ranking{},
		Sources: map[string]Source{a.Platform: {Checked: now.Unix()}}}
	m := store.Material{ID: "test", Kind: store.KindArticle, Title: "科普", Body: "文章正文"}
	ids := []string{a.Platform}
	items := CandidatesFor(c, ids, m.Kind)
	if len(items) != 1 || items[0].ID != a.ID {
		t.Fatalf("wrong candidates: %+v", items)
	}
	c.Matches[m.ID] = Ranking{Fingerprint: Version(Summary(m), items), Matches: []Match{{a.ID, 85, "图文"}}}
	plans := c.Plans(Request{Video: m, Platform: a.Platform, Platforms: ids, Now: now})
	if len(plans) != 1 || plans[0].Offer.ID != a.ID || !slices.Equal(plans[0].Tags([]string{"科普"}), []string{"科普"}) {
		t.Fatalf("article plans: %+v", plans)
	}
}

func TestAssessMatchesPlatformsSeparately(t *testing.T) {
	job := Batch{Videos: []Video{{ID: "v", Kind: store.KindVideo}}, Items: []Campaign{
		{ID: "x1", Platform: "xiaohongshu"}, {ID: "w1", Platform: "weixin-channels"},
	}}
	ask := func(ctx context.Context, system, input string, out any) error {
		var payload struct{ Campaigns []struct{ ID string } }
		if err := json.Unmarshal([]byte(input), &payload); err != nil {
			return err
		}
		if len(payload.Campaigns) != 1 {
			return errors.New("expected one platform per call")
		}
		row := fmt.Sprintf(`{"results":[{"video":"v","matches":[{"id":%q,"score":80,"reason":"适用"}]}]}`, payload.Campaigns[0].ID)
		return json.Unmarshal([]byte(row), out)
	}
	results, err := Assess(context.Background(), ask, job)
	if err != nil || len(results["v"].Matches) != 2 || results["v"].Fingerprint != Version(job.Videos[0], job.Items) {
		t.Fatalf("combined ranking=%+v err=%v", results, err)
	}
}

func TestXiaohongshuArticleAndBaijiahaoGuard(t *testing.T) {
	now := time.Now()
	xhs := Campaign{
		ID: "xiaohongshu/123", Platform: "xiaohongshu", Name: "AI新生", Topic: "AI新生",
		Method: "link", OfficialOpen: true, OpenEnded: true,
		PublishURL: "https://creator.xiaohongshu.com/publish/publish?activity_id=123",
		Kinds:      []store.Kind{store.KindVideo, store.KindArticle},
	}
	bjh := Campaign{
		ID: "baijiahao/1", Platform: "baijiahao", Name: "年终盘点", Topic: "年终盘点",
		Method: "topic", RulesChecked: true, End: now.Add(time.Hour).Unix(),
		Kinds: []store.Kind{store.KindVideo, store.KindArticle},
	}
	c := Catalog{
		Items:   []Campaign{xhs, bjh},
		Policy:  Policy{Enabled: true},
		Matches: map[string]Ranking{},
		Sources: map[string]Source{
			"xiaohongshu": {Checked: now.Unix()},
			"baijiahao":   {Checked: now.Unix()},
		},
	}
	articleCandidates := CandidatesFor(c, []string{"xiaohongshu", "baijiahao"}, store.KindArticle)
	if len(articleCandidates) != 1 || articleCandidates[0].ID != xhs.ID {
		t.Fatalf("article candidates=%+v", articleCandidates)
	}
	videoCandidates := CandidatesFor(c, []string{"xiaohongshu", "baijiahao"}, store.KindVideo)
	if len(videoCandidates) != 2 {
		t.Fatalf("video candidates=%+v", videoCandidates)
	}
	// Adding KindArticle to a campaign must keep existing video ranking fingerprint stable.
	legacyXhs := xhs
	legacyXhs.Kinds = nil
	if VersionOf([]Campaign{legacyXhs}) != VersionOf([]Campaign{xhs}) {
		t.Fatal("adding Kinds to an existing campaign should not invalidate video cache")
	}
}

func TestJuejinThemeArticleCampaign(t *testing.T) {
	now := time.Now()
	theme := Campaign{
		ID:           "juejin/7509033842892603419",
		Platform:     "juejin",
		Name:         "AI 编程",
		Method:       JuejinTheme,
		OfficialOpen: true,
		OpenEnded:    true,
		Kinds:        []store.Kind{store.KindArticle},
	}
	c := Catalog{
		Items:   []Campaign{theme},
		Policy:  Policy{Enabled: true},
		Matches: map[string]Ranking{},
		Sources: map[string]Source{"juejin": {Checked: now.Unix()}},
	}
	if reason := c.AvailabilityFor(theme, store.KindArticle, now); reason != "" {
		t.Fatalf("juejin theme with space should be available: %s", reason)
	}
	if got := CandidatesFor(c, []string{"juejin"}, store.KindVideo); len(got) != 0 {
		t.Fatalf("video should not match juejin article theme: %+v", got)
	}
	items := CandidatesFor(c, []string{"juejin"}, store.KindArticle)
	if len(items) != 1 || items[0].ID != theme.ID {
		t.Fatalf("article candidates=%+v", items)
	}
	m := store.Material{ID: "art1", Kind: store.KindArticle, Title: "AI 编程实践", Tags: []string{"人工智能", "大模型"}}
	c.Matches[m.ID] = Ranking{Fingerprint: Version(Summary(m), items), Matches: []Match{{ID: theme.ID, Score: 92, Reason: "切题"}}}
	plans := c.Plans(Request{Video: m, Platform: "juejin", Platforms: []string{"juejin"}, Now: now})
	if len(plans) != 1 || plans[0].Offer.ID != theme.ID {
		t.Fatalf("juejin plans=%+v", plans)
	}
	// PickerMethod must not inject theme name into article technical tags.
	if tags := plans[0].Tags(m.Tags); !slices.Equal(tags, []string{"人工智能", "大模型"}) {
		t.Fatalf("unexpected tags=%v", tags)
	}
}
