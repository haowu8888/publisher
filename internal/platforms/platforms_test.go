package platforms

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-rod/rod/lib/proto"

	"publisher/internal/store"
)

func TestFitTitle(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"跟你聊天的是人还是 AI？", 20, "跟你聊天的是人还是 AI？"},
		{"作业、周报、文案全交给 AI，人会不会越用越笨？", 20, "作业、周报、文案全交给 AI"},
		{"Claude Code：Anthropic 的 AI 编程工具", 20, "Claude Code"},
		{"下周面试心里没底？三步让 AI 当面试官来练手吧", 20, "下周面试心里没底？三步让 AI"},
		{"一二三四五六七八九十一二三四五六七八九十一二", 20, "一二三四五六七八九十一二三四五六七八九十"},
	} {
		if got := fitTitle(c.in, c.n); got != c.want {
			t.Errorf("fitTitle(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

// TestFitText leaves room in the text for the tags typed after it.
func TestFitText(t *testing.T) {
	l := Limits{Text: 20, Tags: 2}
	got := l.fitText("一二三四五六七八九十一二三四五六七八九十", []string{"AI", "教程", "不算"})
	// 20, less a space, less "#AI " and "#教程 ".
	if want := "一二三四五六七八九十一"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestShortTitle(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"AI 测试，标题!@ 短", "AI 测试 标题 短"},
		{"Claude Code：Anthropic 的 AI 编程工具", "Claude Code"},
		{"《三体》里的 AI？", "《三体》里的 AI？"},
		{"你好，AI", ""},
		{"一二三四五六七八九十一二三四五六七八九十", "一二三四五六七八九十一二三四五六"},
	} {
		if got := shortTitle(c.in); got != c.want {
			t.Errorf("shortTitle(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestCheckDayu refuses, ahead of the form, the articles Dayu would turn
// down when submitted by themselves.
func TestCheckDayu(t *testing.T) {
	art := func(title, body, cover string) store.Material {
		return store.Material{Kind: store.KindArticle, Title: title, Body: body, CoverPath: cover}
	}
	for _, c := range []struct {
		name string
		m    store.Material
		mode store.Mode
		ok   bool
	}{
		{"cover", art("一个够长的标题", "正文", `C:\a.png`), store.ModeAuto, true},
		{"picture in body", art("一个够长的标题", "![](https://example.com/a.png)", ""), store.ModeAuto, true},
		{"no picture", art("一个够长的标题", "正文", ""), store.ModeAuto, false},
		{"short title", art("短标题", "正文", `C:\a.png`), store.ModeAuto, false},
		{"review", art("短", "正文", ""), store.ModeReview, true},
		{"video", store.Material{Kind: store.KindVideo, Title: "短"}, store.ModeAuto, true},
	} {
		if err := checkDayu(c.m, c.mode); (err == nil) != c.ok {
			t.Errorf("%s: checkDayu = %v, want ok %v", c.name, err, c.ok)
		}
	}
}

// TestIqiyiText drops what iQiyi's form turns down, emoji and other
// symbols, and keeps Chinese, ASCII and the punctuation it takes.
func TestIqiyiText(t *testing.T) {
	for in, want := range map[string]string{
		"把检索、模型串起来，好用但复杂 🔗":     "把检索、模型串起来，好用但复杂",
		"《AI 词典》：过拟合？100% 讲清楚！": "《AI 词典》：过拟合？100% 讲清楚！",
		"温度 30℃ → 很热 ✨\n第二行":    "温度 30  很热 \n第二行",
	} {
		if got := iqiyiText(in); got != want {
			t.Errorf("iqiyiText(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSohuText drops emoji, which Sohu refuses, and keeps the rest.
func TestSohuText(t *testing.T) {
	for in, want := range map[string]string{
		"豆包开始试水付费订阅，基础版仍免费 🫘":  "豆包开始试水付费订阅，基础版仍免费",
		"温度 30℃ → 很热 ✨❤️ 100%": "温度 30℃ → 很热  100%",
		"👨‍💻 程序员 1️⃣":          "程序员 1",
	} {
		if got := sohuText(in); got != want {
			t.Errorf("sohuText(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestHalfLen counts ASCII as half a character, as Mango TV does.
func TestHalfLen(t *testing.T) {
	for in, want := range map[string]float64{"AI": 1, "人工智能": 4, "LangChain": 4.5, "AI开发": 3} {
		if got := halfLen(in); got != want {
			t.Errorf("halfLen(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestChTopic(t *testing.T) {
	for tag, want := range map[string]bool{"AI代理": true, "GPT-6": true, "GPT-6.2": false, "C++": false, "AI 工具": false} {
		if got := chTopic.MatchString(tag); got != want {
			t.Errorf("chTopic(%q) = %v, want %v", tag, got, want)
		}
	}
}

// TestNeHeading makes headings h5, the only one NetEase's editor has.
func TestNeHeading(t *testing.T) {
	in := "<h1>一</h1>\n<h2>二</h2>\n<h5>五</h5>\n<h6>六</h6>\n<p>正文</p>"
	want := "<h5>一</h5>\n<h5>二</h5>\n<h5>五</h5>\n<h5>六</h5>\n<p>正文</p>"
	if got := neHeading.ReplaceAllString(in, "<${1}h5>"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestCheckTitleMin refuses, ahead of the form, titles NetEase, Yidian, Sohu
// and Mango TV turn down as too short when submitted by themselves, counting
// two ASCII characters as one.
func TestCheckTitleMin(t *testing.T) {
	for name, check := range map[string]func(store.Material, store.Mode) error{"netease": checkNetease, "yidian": checkYidian, "sohuhao": checkSohuhao, "mgtv": checkMgtv} {
		short := store.Material{Kind: store.KindArticle, Title: "四个字的"}
		if check(short, store.ModeAuto) == nil {
			t.Errorf("%s: a 4-character title passed", name)
		}
		if err := check(short, store.ModeReview); err != nil {
			t.Errorf("%s: review refused: %v", name, err)
		}
		if err := check(store.Material{Kind: store.KindVideo, Title: "五个字标题"}, store.ModeAuto); err != nil {
			t.Errorf("%s: a 5-character title refused: %v", name, err)
		}
		if check(store.Material{Kind: store.KindVideo, Title: "Anthropic"}, store.ModeAuto) == nil {
			t.Errorf("%s: a 9-letter English title passed", name)
		}
		if err := check(store.Material{Kind: store.KindVideo, Title: "Claude Code"}, store.ModeAuto); err != nil {
			t.Errorf("%s: an 11-letter English title refused: %v", name, err)
		}
	}
}

func TestLasting(t *testing.T) {
	until := time.Unix(1900000000, 0)
	got := lasting([]*proto.NetworkCookie{
		{Name: "NTES_SESS", Value: "v", Domain: ".163.com", Path: "/", Session: true, HTTPOnly: true},
		{Name: "a", Value: "v", Domain: "mp.163.com", Path: "/", Session: true, Secure: true},
		{Name: "P_INFO", Value: "v", Domain: ".163.com", Path: "/", Expires: 1800000000},
		{Name: "PHPSESSID", Value: "s", Domain: "baijiahao.baidu.com", Path: "/", Session: true},
		{Name: "XFCS", Value: "x", Domain: "baijiahao.baidu.com", Path: "", Session: true},
		{Name: "BDUSS", Value: "b", Domain: ".baidu.com", Path: "/", Expires: 1800000000},
		{Name: "SESSDATA", Value: "v", Domain: ".bilibili.com", Path: "/", Session: true},
	}, until)
	if len(got) != 4 {
		t.Fatalf("got %d cookies, want the 4 session cookies of 163.com and baidu.com", len(got))
	}
	if got[0].Domain != ".163.com" || got[0].Expires != 1900000000 || !got[0].HTTPOnly {
		t.Errorf("domain cookie: %+v", got[0])
	}
	if got[1].Domain != "" || got[1].URL != "https://mp.163.com/" {
		t.Errorf("host-only cookie: %+v", got[1])
	}
	if got[2].Domain != "" || got[2].URL != "http://baijiahao.baidu.com/" || got[2].Expires != 1900000000 {
		t.Errorf("baijiahao PHPSESSID cookie: %+v", got[2])
	}
	if got[3].Domain != "" || got[3].URL != "http://baijiahao.baidu.com/" || got[3].Path != "/" {
		t.Errorf("baijiahao XFCS cookie: %+v", got[3])
	}
}

func TestBaijiahaoLoginRecognition(t *testing.T) {
	p := Get("baijiahao")
	if p == nil {
		t.Fatal("baijiahao platform missing")
	}
	if !p.KeepSession {
		t.Errorf("baijiahao.KeepSession = false, want true")
	}
	if p.Cookie != "" {
		t.Errorf("baijiahao.Cookie = %q, want empty so CheckLogin verifies creator center", p.Cookie)
	}
	for _, c := range []struct {
		url  string
		want bool
	}{
		{"https://baijiahao.baidu.com/builder/rc/home", true},
		{"https://baijiahao.baidu.com/builder/rc/edit?type=videoV2", true},
		{"https://baijiahao.baidu.com/builder/theme/bjh/login", false},
		{"https://baijiahao.baidu.com/pcui/register/index", false},
		{"https://passport.baidu.com/v2/?login", false},
	} {
		if got := p.landedLoggedIn(c.url); got != c.want {
			t.Errorf("landedLoggedIn(%q) = %v, want %v", c.url, got, c.want)
		}
	}
	for _, c := range []struct {
		url  string
		want bool
	}{
		{"https://passport.baidu.com/v2/?login", true},
		{"https://wappass.baidu.com/passport/", true},
		{"https://baijiahao.baidu.com/builder/theme/bjh/login", false},
		{"https://baijiahao.baidu.com/builder/rc/edit?type=videoV2", false},
	} {
		if got := isBjhSSO(c.url); got != c.want {
			t.Errorf("isBjhSSO(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}

func TestCutText(t *testing.T) {
	for _, c := range []struct {
		text string
		n    int
		want string
	}{
		{"短文", 5, "短文"},
		{"来源：\nhttps://a.com/xyz", 12, "来源："},
		{"来源：\nhttps://a.com/xyz\n下一行", 21, "来源：\nhttps://a.com/xyz"},
		{"一二三四五六", 3, "一二三"},
	} {
		if got := cutText(c.text, c.n); got != c.want {
			t.Errorf("cutText(%q, %d) = %q, want %q", c.text, c.n, got, c.want)
		}
	}
}

func TestKuaishouFit(t *testing.T) {
	text := "标题\n" + strings.Repeat("字", 600) + "\n\n\n来源：\nhttps://a.com/x"
	tags := []string{"AI", "人工智能"}
	got := kuaishouFit(text, tags)
	// What the page counts: an empty line is two characters.
	n := utf8.RuneCountInString(got) + strings.Count(got, "\n\n") + 1
	for _, tag := range tags {
		n += utf8.RuneCountInString(tag) + 2
	}
	if n > kuaishouLimits.Text {
		t.Errorf("kuaishouFit gives %d characters with the tags, over %d", n, kuaishouLimits.Text)
	}
	short := "标题\n简介\n\n\n\n来源：\nhttps://a.com/x"
	if got := kuaishouFit(short, tags); got != "标题\n简介\n\n来源：\nhttps://a.com/x" {
		t.Errorf("kuaishouFit(%q) = %q", short, got)
	}
}

func TestKuaishouFitLinkFragments(t *testing.T) {
	text := "正文 #真实话题\n来源：https://docs.trae.cn/ide_get-started-with-the-agent-window?lang=zh#选择运行环境\nhttps://example.com/a%23b#section\nhttps://example.org/article"
	want := "正文 #真实话题\n来源：https://docs.trae.cn/ide_get-started-with-the-agent-window?lang=zh\nhttps://example.com/a%23b\nhttps://example.org/article"
	if got := kuaishouFit(text, []string{"AI", "人工智能", "TRAE"}); got != want {
		t.Errorf("kuaishouFit() = %q, want %q", got, want)
	}
}

func TestStripLinks(t *testing.T) {
	for in, want := range map[string]string{
		"看这里 https://github.com/a/b，很好用":          "看这里 ，很好用",
		"第一段\n原文：https://x.com/a/status/1\n第二段":   "第一段\n第二段",
		"- 来源: github.com/anthropics/claude-code": "",
		"官网 www.example.cn 上可以下载":                 "官网 上可以下载",
		"Node.js 和 GPT-4.5 不是链接，3.14 也不是":         "Node.js 和 GPT-4.5 不是链接，3.14 也不是",
		"开发者开源 chonk.cpp：单张 3090":                 "开发者开源 chonk.cpp：单张 3090",
		"结尾有链接 https://a.com/x":                   "结尾有链接",
		"第一段\n\n\n来源：\nhttps://a.com/1\nhttps://b.com/2": "第一段",
		"第一段\n\n\n来源：\nhttps://a.com/1\nhttps://b.com/2\n\n关注后评论区留言「WB」领免费 AI 额度": "第一段\n\n关注后评论区留言「WB」领免费 AI 额度",
		"第一段\n来源：\nCNBC 报道\nhttps://a.com/1": "第一段\n来源：\nCNBC 报道",
	} {
		if got := stripLinks(in); got != want {
			t.Errorf("stripLinks(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWbText(t *testing.T) {
	desc := "AI 新闻日报第 17 期\n\n1. 开发者开源 chonk.cpp\n\n\n来源：\nhttps://www.cnbc.com/a\nhttps://github.com/V3sr/chonk.cpp"
	got := wbText(desc, []string{"AI新闻", "人工智能"})
	want := "AI 新闻日报第 17 期\n\n1. 开发者开源 chonk.cpp\n#AI新闻# #人工智能#"
	if got != want {
		t.Errorf("wbText = %q, want %q", got, want)
	}
}

func TestQieQuotaError(t *testing.T) {
	intPtr := func(n int) *int { return &n }
	for _, c := range []struct {
		name string
		q    qieQuotaInfo
		want string
	}{
		{
			name: "whitelist exhausted even when remain positive",
			q:    qieQuotaInfo{Max: 1, Done: 1, Remain: intPtr(1), VideoRemain: intPtr(1), Whitelist: true, Video: true, MediaStatus: 4},
			want: "每天 1 条，视频和文章合计，已发 1 条",
		},
		{
			name: "whitelist remaining",
			q:    qieQuotaInfo{Max: 5, Done: 2, Remain: intPtr(3), VideoRemain: intPtr(3), Whitelist: true, Video: true, MediaStatus: 4},
		},
		{
			name: "video remain zero without whitelist",
			q:    qieQuotaInfo{Max: 5, Done: 2, Remain: intPtr(3), VideoRemain: intPtr(0), Video: true, MediaStatus: 4},
			want: "发布次数已用完",
		},
		{
			name: "article remain zero",
			q:    qieQuotaInfo{Max: 5, Done: 5, Remain: intPtr(0), MediaStatus: 4},
			want: "每天 5 条，视频和文章合计，已发 5 条",
		},
		{
			name: "punished",
			q:    qieQuotaInfo{Max: 5, Done: 0, Remain: intPtr(5), Punished: true, MediaStatus: 4},
			want: "违规行为",
		},
		{
			name: "not real name",
			q:    qieQuotaInfo{Max: 5, Done: 0, Remain: intPtr(5), NotRealName: true, MediaStatus: 4},
			want: "实名认证",
		},
	} {
		err := qieQuotaError(c.q)
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: got %v, want nil", c.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want substring %q", c.name, err, c.want)
		}
	}
}
