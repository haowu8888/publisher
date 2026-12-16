package wording

import (
	"slices"
	"strings"
	"testing"
)

func list(hits []Hit) string {
	var out []string
	for _, h := range hits {
		s := h.Field + ":" + h.Word
		if h.Block {
			s += "!"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		t    Text
		want string
	}{
		{Text{Title: "震惊！最强开源模型来了"}, "标题:震惊 标题:最强"},
		// Absolute claims in the body are often quotes; only the title counts.
		{Text{Title: "智谱发布 GLM-5.5", Text: "官方称这是最强的开源模型。"}, ""},
		{Text{Title: "国内怎么用ChatGPT", Text: "教你科学上网"}, "标题:国内怎么用ChatGPT! 正文:科学上网!"},
		{Text{Text: "闲鱼禁卖 API 中转和共享账号"}, "正文:API 中转 正文:共享账号"},
		{Text{Text: "需要的加我微信，或者私信我"}, "正文:加我微信! 正文:私信我! 正文:微信"},
		{Text{Text: "VPN 漏洞被利用；vivo 发布新机"}, "正文:VPN"},
		{Text{Text: "台积电在中国台湾地区扩产，台湾地区出口增长，台湾当局回应"}, ""},
		{Text{Text: "台湾配合美国调查"}, "正文:台湾"},
		{Text{Tags: []string{"AI", "全球第一"}}, "标签:全球第一"},
		{Text{Title: "OpenAI 发布 GPT-6.3", Text: "新模型在多项测试上提升。"}, ""},
	} {
		if got := list(Check(c.t)); got != c.want {
			t.Errorf("Check(%+v) = %q, want %q", c.t, got, c.want)
		}
	}
}

func TestOn(t *testing.T) {
	hits := Check(Text{Text: "抖音上线 AI 标签；翻墙"})
	if got := list(On(hits, "xiaohongshu")); got != "正文:翻墙! 正文:抖音" {
		t.Errorf("xiaohongshu: %q", got)
	}
	if got := list(On(hits, "bilibili")); got != "正文:翻墙!" {
		t.Errorf("bilibili: %q", got)
	}
	if got := On(hits, "youtube"); got != nil {
		t.Errorf("youtube: %v", got)
	}
	if Blocked(On(hits, "bilibili")) == nil || Blocked(Check(Text{Title: "最强"})) != nil {
		t.Error("Blocked")
	}
	if n := Note(Check(Text{Title: "重磅"})); !strings.Contains(n, "重磅") {
		t.Errorf("Note = %q", n)
	}
}

func TestOwn(t *testing.T) {
	cfg, err := Clean(Config{Own: []Rule{
		{Word: "  去衣 ", Kind: "色情低俗", Block: true, Note: "闲鱼文章"},
		{Word: `卖\s*ChatGPT\s*账号`, Regex: true},
		{Word: "闲鱼", Platforms: []string{"xiaohongshu"}},
		{Word: "代写", Title: true},
		{Word: ""}, // an empty row is dropped
	}}, []string{"xiaohongshu", "bilibili"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Own) != 4 || cfg.Own[0].Word != "去衣" || cfg.Own[1].Kind != "自定义" || cfg.Own[0].ID == "" || cfg.Own[0].ID == cfg.Own[1].ID {
		t.Fatalf("Clean = %+v", cfg.Own)
	}
	ch, err := Compile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	hits := ch.Check(Text{Title: "闲鱼禁卖 chatgpt 账号", Text: "AI 去衣、论文代写"})
	if got := list(hits); got != "正文:去衣! 标题:卖 chatgpt 账号 标题:闲鱼" {
		t.Errorf("own: %q", got)
	}
	if !hits[0].Own || hits[0].Rule != cfg.Own[0].ID || hits[0].Kind != "色情低俗" {
		t.Errorf("hit: %+v", hits[0])
	}
	// Platforms: 闲鱼 only matters on Xiaohongshu.
	if got := list(On(hits, "bilibili")); got != "正文:去衣! 标题:卖 chatgpt 账号" {
		t.Errorf("bilibili: %q", got)
	}
	if got := list(On(hits, "xiaohongshu")); !strings.Contains(got, "标题:闲鱼") {
		t.Errorf("xiaohongshu: %q", got)
	}
	if Blocked(On(hits, "bilibili")) == nil {
		t.Error("own red line does not block")
	}
}

func TestOff(t *testing.T) {
	text := Text{Title: "最强开源模型，唯一的选择", Text: "教你科学上网"}
	if got := list(Check(text)); got != "正文:科学上网! 标题:最强 标题:唯一" {
		t.Fatalf("built-in: %q", got)
	}
	// One word off, then a whole group.
	cfg, err := Clean(Config{Off: []string{"absolute:唯一", "vpn", "nope"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Off, []string{"absolute:唯一", "vpn"}) {
		t.Errorf("Off = %q", cfg.Off)
	}
	ch, _ := Compile(cfg)
	if got := list(ch.Check(text)); got != "标题:最强" {
		t.Errorf("off: %q", got)
	}
	// The bare 台湾 check is a group too.
	ch, _ = Compile(Config{Off: []string{"taiwan-bare"}})
	if got := list(ch.Check(Text{Text: "台湾配合美国调查"})); got != "" {
		t.Errorf("taiwan-bare off: %q", got)
	}
}

func TestBadRegex(t *testing.T) {
	for _, r := range []Rule{
		{Word: "(代充", Regex: true},
		{Word: "a*", Regex: true},
		{Word: `\p{Nope}`, Regex: true},
	} {
		if _, err := Clean(Config{Own: []Rule{{Word: "好词"}, r}}, nil); err == nil || !strings.Contains(err.Error(), "第 2 条") {
			t.Errorf("Clean(%q) = %v", r.Word, err)
		}
	}
	// As plain text the same is fine.
	if _, err := Clean(Config{Own: []Rule{{Word: "(代充"}}}, nil); err != nil {
		t.Errorf("literal: %v", err)
	}
	if _, err := Clean(Config{Own: []Rule{{Word: "代充"}, {Word: "代充"}}}, nil); err == nil {
		t.Error("duplicate accepted")
	}
	if _, err := Clean(Config{Own: []Rule{{Word: "x", Platforms: []string{"nope"}}}}, []string{"bilibili"}); err == nil {
		t.Error("unknown platform accepted")
	}
	// A bad rule that got in anyway is left out; the rest still works.
	defer Configure(Config{})
	err := Configure(Config{Own: []Rule{{ID: "a", Word: "(代充", Regex: true}, {ID: "b", Word: "闲鱼"}}})
	if err == nil {
		t.Error("Configure took a bad regex silently")
	}
	if got := list(Check(Text{Text: "闲鱼代充"})); got != "正文:代充 正文:闲鱼" {
		t.Errorf("after bad: %q", got)
	}
}

func TestConfigure(t *testing.T) {
	defer Configure(Config{})
	if err := Configure(Config{Own: []Rule{{ID: "x", Word: "闲鱼", Block: true}}, Off: []string{"vpn"}}); err != nil {
		t.Fatal(err)
	}
	if got := list(Check(Text{Text: "闲鱼禁卖，科学上网"})); got != "正文:闲鱼!" {
		t.Errorf("configured: %q", got)
	}
	Configure(Config{})
	if got := list(Check(Text{Text: "闲鱼禁卖，科学上网"})); got != "正文:科学上网!" {
		t.Errorf("reset: %q", got)
	}
}

func TestSuggestions(t *testing.T) {
	all := Suggestions(Config{})
	if len(all) != len(Suggested) {
		t.Fatal(len(all))
	}
	for _, s := range Suggested {
		if _, err := Clean(Config{Own: []Rule{s}}, nil); err != nil {
			t.Errorf("suggested %q: %v", s.Word, err)
		}
	}
	got := Suggestions(Config{Own: []Rule{Suggested[0]}, Skipped: []string{Suggested[1].Word}})
	if len(got) != len(Suggested)-2 || got[0].Word != Suggested[2].Word {
		t.Errorf("left: %d", len(got))
	}
	// The suggestions catch the article that was judged against the rules.
	ch, _ := Compile(Config{Own: Suggested})
	hits := ch.Check(Text{Title: "闲鱼禁卖ChatGPT账号和API中转", Text: "AI 换脸、AI 去衣、AI 论文代写；越狱工具、教程；去 AI 水印；Token 转卖；对想用海外 AI 的普通用户，便宜渠道会变少"})
	for _, w := range []string{"去衣", "越狱工具", "换脸", "代写", "卖ChatGPT账号", "ChatGPT账号", "去 AI 水印", "Token 转卖", "想用海外 AI", "便宜渠道", "闲鱼"} {
		if !slices.ContainsFunc(hits, func(h Hit) bool { return h.Word == w }) {
			t.Errorf("no %q in %s", w, list(hits))
		}
	}
	if Blocked(hits) == nil {
		t.Error("no red line")
	}
}

func TestBuiltins(t *testing.T) {
	ids := map[string]bool{}
	for _, b := range Builtins() {
		for _, x := range b.Terms {
			if ids[x.ID] || !known(x.ID) {
				t.Errorf("term id %q", x.ID)
			}
			ids[x.ID] = true
		}
	}
	if len(ids) < 100 || !slices.Contains(Kinds(), "翻墙") {
		t.Errorf("%d terms, kinds %q", len(ids), Kinds())
	}
}
