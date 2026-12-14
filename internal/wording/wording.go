// Package wording finds words Chinese platforms turn down or hold back in
// a material's title and text: the red lines (VPNs, leading users to
// WeChat, Taiwan named as a country), which a material published by
// itself must not carry, and words that only cost reach (clickbait,
// absolute claims, stock tips). No platform publishes its list; these are
// from the regulators' rules (自媒体管理通知, 广告法, the 清朗 campaigns)
// and what creators report, picked for an AI news account. The app checks
// materials with it, and the radar's API lets the writing skills check
// what they write.
package wording

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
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
}

type rule struct {
	kind  string
	block bool
	// title only checks the title (and tags): clickbait and absolute
	// claims, which an article's body may well quote.
	title bool
	only  []string
	re    *regexp.Regexp
	fix   string
}

// words is a case-insensitive pattern matching any of ws, literally.
func words(ws ...string) *regexp.Regexp {
	for i, w := range ws {
		ws[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile("(?i)" + strings.Join(ws, "|"))
}

var rules = []rule{
	{kind: "翻墙", block: true, re: words("翻墙", "科学上网", "魔法上网", "免翻", "梯子推荐", "机场推荐", "机场节点", "机场订阅"),
		fix: "境外 AI 只报道本身，不写怎么访问"},
	{kind: "翻墙", block: true, re: regexp.MustCompile(`(?i)(国内|大陆)(怎么|如何)?(直连|免费)?(使用|用上|用|访问|注册|登录)\s*(ChatGPT|GPT|Claude|Gemini|Grok)`),
		fix: "境外 AI 只报道本身，不写国内怎么用"},
	{kind: "境外 AI 账号", re: regexp.MustCompile(`(?i)\bVPN\b|梯子|镜像站|API ?中转|中转站|共享账号|合租账号|代充|代注册|低价 ?Plus`),
		fix: "报道这类事件可以，别写成推荐或教程"},
	{kind: "导流", block: true, re: regexp.MustCompile(`(?i)加微信|加我微信|\bvx\b|私信我|进群|加群`),
		fix: "不留联系方式、不引导私聊"},
	{kind: "导流", re: words("微信号：", "微信号:", "二维码", "扫码", "扣1", "评论区领取", "关注领取", "留言领取"),
		fix: "不引导扫码、留言领取"},
	{kind: "诱导关注分享", re: words("转发到朋友圈", "点赞在看", "点个在看", "分享给朋友", "关注我", "欢迎关注", "关注公众号", "求关注"),
		fix: "去掉求关注、求转发的话（公众号、头条系最严）"},
	{kind: "台湾表述", block: true, re: words("台湾国", "中华民国", "台湾总统", "台湾政府", "台湾国家", "台独"),
		fix: "写「中国台湾地区」「台湾当局」「台湾地区领导人」"},
	{kind: "港澳表述", re: words("香港政府", "澳门政府"),
		fix: "写「香港特区政府」「澳门特区政府」"},
	{kind: "标题党", title: true, re: words("震惊", "突发", "刚刚", "紧急", "重磅", "速看", "必看", "炸裂", "杀疯", "封神", "王炸",
		"吊打", "碾压", "颠覆", "史诗级", "天花板", "太可怕", "细思极恐", "惊呆", "万万没想到", "99%的人", "看完沉默", "遥遥领先"),
		fix: "平实说清谁做了什么"},
	{kind: "极限词", title: true, re: regexp.MustCompile(`(?i)史上最|最强|最好|最佳|最先进|最牛|(全球|世界|全网|中国|国内|行业|宇宙)第一|NO\.1|全球首[个款发]|唯一|顶级|顶尖|绝对|100%`),
		fix: "改成有出处的说法，如「官方称」「在 XX 榜单上排第一」"},
	{kind: "金融", re: words("荐股", "概念股", "必涨", "目标价", "抄底", "牛股", "稳赚", "翻倍股", "闭眼买"),
		fix: "只讲财报和数据，不给投资建议"},
	{kind: "医疗", re: words("治愈", "根治", "包治", "特效药", "神药"),
		fix: "写「研究显示」「辅助诊断」，不承诺疗效"},
	{kind: "提到别的平台", only: []string{"xiaohongshu"}, re: regexp.MustCompile(`抖音|快手|B站|哔哩哔哩|淘宝|拼多多|京东|微信|公众号|视频号|微博`),
		fix: "小红书会当成导流；新闻本身就是讲这个平台的可以留，可能限流"},
	{kind: "提到别的平台", only: []string{"douyin"}, re: regexp.MustCompile(`小红书|快手|B站|哔哩哔哩|淘宝|拼多多|微信|公众号|视频号`),
		fix: "抖音会当成导流；新闻本身就是讲这个平台的可以留，可能限流"},
	{kind: "提到别的平台", only: []string{"kuaishou"}, re: regexp.MustCompile(`抖音|小红书|B站|哔哩哔哩|淘宝|拼多多|微信|公众号|视频号`),
		fix: "快手会当成导流；新闻本身就是讲这个平台的可以留，可能限流"},
}

// taiwan finds 台湾 not written as 中国台湾 or 台湾地区/当局/海峡 and the
// like, which may read as naming a country.
var taiwan = regexp.MustCompile(`台湾`)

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

// Foreign are the platforms outside China, which none of this is about.
var Foreign = []string{"youtube"}

// Check returns the words t has, each once a field.
func Check(t Text) []Hit {
	fields := []struct{ name, s string }{{"标题", t.Title}, {"标签", strings.Join(t.Tags, " ")}, {"正文", t.Text}}
	var hits []Hit
	add := func(h Hit) {
		if !slices.ContainsFunc(hits, func(o Hit) bool { return o.Word == h.Word && o.Field == h.Field && o.Kind == h.Kind }) {
			hits = append(hits, h)
		}
	}
	for _, f := range fields {
		for _, r := range rules {
			if r.title && f.name == "正文" {
				continue
			}
			for _, w := range r.re.FindAllString(f.s, -1) {
				add(Hit{Word: w, Field: f.name, Kind: r.kind, Block: r.block, Fix: r.fix, Platforms: r.only})
			}
		}
		for _, at := range taiwan.FindAllStringIndex(f.s, -1) {
			if !taiwanOK(f.s, at[0]) {
				add(Hit{Word: "台湾", Field: f.name, Kind: "台湾表述", Fix: "写「中国台湾地区」，或「台湾地区」「台湾当局」"})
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
