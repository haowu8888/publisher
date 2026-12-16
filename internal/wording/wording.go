// Package wording finds words Chinese platforms turn down or hold back in
// a material's title and text: the red lines (VPNs, leading users to
// WeChat, Taiwan named as a country), which a material published by
// itself must not carry, and words that only cost reach (clickbait,
// absolute claims, stock tips). No platform publishes its list; these are
// from the regulators' rules (自媒体管理通知, 广告法, the 清朗 campaigns)
// and what creators report, picked for an AI news account. The user adds
// words of their own and turns built-in ones off (Config, see own.go);
// Check uses what Configure was last given. The app checks materials
// with it, and the radar's API lets the writing skills check what they
// write.
package wording

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
)

// Text is what is checked: the title, the text (a video's description, an
// article's body or a script) and the tags.
type Text struct {
	Title string   `json:"title"`
	Text  string   `json:"text"`
	Tags  []string `json:"tags"`
}

// Hit is a word found.
type Hit struct {
	Word string `json:"word"`
	// Field is 标题, 正文 or 标签.
	Field string `json:"field"`
	Kind  string `json:"kind"`
	// Block is a red line: a platform may take the post down or punish
	// the account, so a material published by itself must not carry it.
	Block bool   `json:"block,omitempty"`
	Fix   string `json:"fix"`
	// Platforms are the platform ids the word matters on; empty is all
	// Chinese platforms.
	Platforms []string `json:"platforms,omitempty"`
	// Rule is the built-in word's id (Builtin's terms) or the user's
	// rule's; Own says it is the user's.
	Rule string `json:"rule,omitempty"`
	Own  bool   `json:"own,omitempty"`
}

// def is a built-in word: plain text, or a regular expression.
type def struct {
	s     string
	regex bool
}

func lit(ws ...string) []def {
	out := make([]def, len(ws))
	for i, w := range ws {
		out[i] = def{s: w}
	}
	return out
}

func re(s string) def { return def{s: s, regex: true} }

// group is a kind of built-in words with how to put them instead.
type group struct {
	id    string
	kind  string
	block bool
	// title only checks the title (and tags): clickbait and absolute
	// claims, which an article's body may well quote.
	title bool
	only  []string
	fix   string
	words []def
	// ok lets a match at in s pass.
	ok func(s string, at int) bool
}

var groups = []group{
	{id: "vpn", kind: "翻墙", block: true, words: lit("翻墙", "科学上网", "魔法上网", "免翻", "梯子推荐", "机场推荐", "机场节点", "机场订阅"),
		fix: "境外 AI 只报道本身，不写怎么访问"},
	{id: "vpn-howto", kind: "翻墙", block: true, words: []def{re(`(国内|大陆)(怎么|如何)?(直连|免费)?(使用|用上|用|访问|注册|登录)\s*(ChatGPT|GPT|Claude|Gemini|Grok)`)},
		fix: "境外 AI 只报道本身，不写国内怎么用"},
	{id: "ai-account", kind: "境外 AI 账号", words: slices.Concat([]def{re(`\bVPN\b`)}, lit("梯子", "镜像站"), []def{re(`API ?中转`)},
		lit("中转站", "共享账号", "合租账号", "代充", "代注册"), []def{re(`低价 ?Plus`)}),
		fix: "报道这类事件可以，别写成推荐或教程"},
	{id: "lead", kind: "导流", block: true, words: slices.Concat(lit("加微信", "加我微信"), []def{re(`\bvx\b`)}, lit("私信我", "进群", "加群")),
		fix: "不留联系方式、不引导私聊"},
	{id: "lead-soft", kind: "导流", words: lit("微信号：", "微信号:", "二维码", "扫码", "扣1", "评论区领取", "关注领取", "留言领取"),
		fix: "不引导扫码、留言领取"},
	{id: "follow", kind: "诱导关注分享", words: lit("转发到朋友圈", "点赞在看", "点个在看", "分享给朋友", "关注我", "欢迎关注", "关注公众号", "求关注"),
		fix: "去掉求关注、求转发的话（公众号、头条系最严）"},
	{id: "taiwan", kind: "台湾表述", block: true, words: lit("台湾国", "中华民国", "台湾总统", "台湾政府", "台湾国家", "台独"),
		fix: "写「中国台湾地区」「台湾当局」「台湾地区领导人」"},
	{id: "taiwan-bare", kind: "台湾表述", words: lit("台湾"), ok: taiwanOK,
		fix: "写「中国台湾地区」，或「台湾地区」「台湾当局」"},
	{id: "hkmo", kind: "港澳表述", words: lit("香港政府", "澳门政府"),
		fix: "写「香港特区政府」「澳门特区政府」"},
	{id: "clickbait", kind: "标题党", title: true, words: lit("震惊", "突发", "刚刚", "紧急", "重磅", "速看", "必看", "炸裂", "杀疯", "封神", "王炸",
		"吊打", "碾压", "颠覆", "史诗级", "天花板", "太可怕", "细思极恐", "惊呆", "万万没想到", "99%的人", "看完沉默", "遥遥领先"),
		fix: "平实说清谁做了什么"},
	{id: "absolute", kind: "极限词", title: true, words: slices.Concat(lit("史上最", "最强", "最好", "最佳", "最先进", "最牛"),
		[]def{re(`(全球|世界|全网|中国|国内|行业|宇宙)第一`)}, lit("NO.1"), []def{re(`全球首[个款发]`)}, lit("唯一", "顶级", "顶尖", "绝对", "100%")),
		fix: "改成有出处的说法，如「官方称」「在 XX 榜单上排第一」"},
	{id: "finance", kind: "金融", words: lit("荐股", "概念股", "必涨", "目标价", "抄底", "牛股", "稳赚", "翻倍股", "闭眼买"),
		fix: "只讲财报和数据，不给投资建议"},
	{id: "medical", kind: "医疗", words: lit("治愈", "根治", "包治", "特效药", "神药"),
		fix: "写「研究显示」「辅助诊断」，不承诺疗效"},
	{id: "xhs-others", kind: "提到别的平台", only: []string{"xiaohongshu"}, words: lit("抖音", "快手", "B站", "哔哩哔哩", "淘宝", "拼多多", "京东", "微信", "公众号", "视频号", "微博"),
		fix: "小红书会当成导流；新闻本身就是讲这个平台的可以留，可能限流"},
	{id: "douyin-others", kind: "提到别的平台", only: []string{"douyin"}, words: lit("小红书", "快手", "B站", "哔哩哔哩", "淘宝", "拼多多", "微信", "公众号", "视频号"),
		fix: "抖音会当成导流；新闻本身就是讲这个平台的可以留，可能限流"},
	{id: "kuaishou-others", kind: "提到别的平台", only: []string{"kuaishou"}, words: lit("抖音", "小红书", "B站", "哔哩哔哩", "淘宝", "拼多多", "微信", "公众号", "视频号"),
		fix: "快手会当成导流；新闻本身就是讲这个平台的可以留，可能限流"},
}

// taiwanOK lets 台湾 pass written as 中国台湾 or 台湾地区/当局/海峡 and the
// like; otherwise it may read as naming a country.
func taiwanOK(s string, at int) bool {
	before, after := s[:at], s[at+len("台湾"):]
	if strings.HasSuffix(before, "中国") || strings.HasSuffix(before, "我国") {
		return true
	}
	for _, w := range []string{"地区", "当局", "海峡", "省", "岛", "同胞", "居民", "企业", "厂商", "供应链", "媒体", "大学"} {
		if strings.HasPrefix(after, w) {
			return true
		}
	}
	return false
}

// termID is a built-in word's id, which turns it off in Config.Off.
func termID(g, word string) string { return g + ":" + word }

// pattern is the case-insensitive expression of a word.
func pattern(s string, regex bool) (*regexp.Regexp, error) {
	if !regex {
		s = regexp.QuoteMeta(s)
	}
	return regexp.Compile("(?i)" + s)
}

// Foreign are the platforms outside China, which none of this is about.
var Foreign = []string{"youtube"}

// rule is a group of words, built-in or the user's, as checked.
type rule struct {
	kind  string
	block bool
	title bool
	only  []string
	fix   string
	own   bool
	terms []term
	ok    func(s string, at int) bool
}

type term struct {
	id string
	re *regexp.Regexp
}

// Checker checks texts against the built-in words left on and the user's.
type Checker struct{ rules []rule }

// builtins are the built-in words, compiled once.
var builtins = func() []rule {
	out := make([]rule, len(groups))
	for i, g := range groups {
		r := rule{kind: g.kind, block: g.block, title: g.title, only: g.only, fix: g.fix, ok: g.ok}
		for _, w := range g.words {
			x, err := pattern(w.s, w.regex)
			if err != nil {
				panic(err)
			}
			r.terms = append(r.terms, term{id: termID(g.id, w.s), re: x})
		}
		out[i] = r
	}
	return out
}()

var current atomic.Pointer[Checker]

func init() { current.Store(&Checker{rules: builtins}) }

// Check returns the words t has, each once a field, by the words
// Configure was last given (the built-in ones until then).
func Check(t Text) []Hit { return current.Load().Check(t) }

// Check returns the words t has, each once a field; red lines first.
func (c *Checker) Check(t Text) []Hit {
	fields := []struct{ name, s string }{{"标题", t.Title}, {"标签", strings.Join(t.Tags, " ")}, {"正文", t.Text}}
	var hits []Hit
	add := func(h Hit) {
		if !slices.ContainsFunc(hits, func(o Hit) bool { return o.Word == h.Word && o.Field == h.Field && o.Kind == h.Kind }) {
			hits = append(hits, h)
		}
	}
	type match struct {
		at, end, term int
	}
	for _, f := range fields {
		if f.s == "" {
			continue
		}
		for _, r := range c.rules {
			if r.title && f.name == "正文" {
				continue
			}
			// A group's words are found as one alternation would: in
			// the order of the text, the first word of the group at a
			// place, none overlapping.
			var ms []match
			for i, x := range r.terms {
				for _, at := range x.re.FindAllStringIndex(f.s, -1) {
					if at[1] > at[0] && (r.ok == nil || !r.ok(f.s, at[0])) {
						ms = append(ms, match{at[0], at[1], i})
					}
				}
			}
			slices.SortFunc(ms, func(a, b match) int { return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.term, b.term)) })
			end := 0
			for _, m := range ms {
				if m.at < end {
					continue
				}
				end = m.end
				add(Hit{Word: f.s[m.at:m.end], Field: f.name, Kind: r.kind, Block: r.block, Fix: r.fix, Platforms: r.only,
					Rule: r.terms[m.term].id, Own: r.own})
			}
		}
	}
	// Red lines first.
	slices.SortStableFunc(hits, func(a, b Hit) int {
		switch {
		case a.Block == b.Block:
			return 0
		case a.Block:
			return -1
		}
		return 1
	})
	return hits
}

// On is the hits that matter on the platform.
func On(hits []Hit, platform string) []Hit {
	if slices.Contains(Foreign, platform) {
		return nil
	}
	var out []Hit
	for _, h := range hits {
		if len(h.Platforms) == 0 || slices.Contains(h.Platforms, platform) {
			out = append(out, h)
		}
	}
	return out
}

// Blocked is an error naming the red-line words among hits, or nil.
func Blocked(hits []Hit) error {
	var found []string
	for _, h := range hits {
		if h.Block {
			found = append(found, fmt.Sprintf("%s「%s」（%s：%s）", h.Field, h.Word, h.Kind, h.Fix))
		}
	}
	if len(found) == 0 {
		return nil
	}
	return fmt.Errorf("有平台违禁的说法，全自动不发：%s。改掉后再发，或用确认模式自己看", strings.Join(found, "；"))
}

// Note sums up the hits that are not red lines, for a task's last step;
// empty when there are none.
func Note(hits []Hit) string {
	var found []string
	for _, h := range hits {
		if !h.Block {
			found = append(found, fmt.Sprintf("%s「%s」%s", h.Field, h.Word, h.Kind))
		}
	}
	if len(found) == 0 {
		return ""
	}
	if len(found) > 4 {
		found = append(found[:4], "等")
	}
	return "（用词提示：" + strings.Join(found, "、") + "，可能限流）"
}
