// Package promo is the line added at the end of what goes out (引流语),
// pointing readers to the Haowu pass with a code (口令) per platform: the
// pass gives the code's reader free credit and counts where its users
// came from. The settings are store.Promo; zero values are the defaults
// here.
package promo

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"publisher/internal/platforms"
	"publisher/internal/store"
	"publisher/internal/wording"
)

// Placeholder is replaced by the platform's code in a line.
const Placeholder = "{口令}"

// DefaultPass is the pass's address.
const DefaultPass = "https://pass.haowu.fun"

// Channels are the pass's channel names (来源渠道) of the platforms, by
// platform id; a platform's default code is its channel in capitals.
var Channels = map[string]string{
	"bilibili":        "bili",
	"douyin":          "dy",
	"kuaishou":        "ks",
	"xiaohongshu":     "xhs",
	"weixin-channels": "sph",
	"weixin-mp":       "gzh",
	"baijiahao":       "bjh",
	"toutiao":         "tt",
	"weibo":           "wb",
	"dayu":            "dayu",
	"qie":             "qie",
	"sohu":            "sohu",
	"sohuhao":         "shh",
	"zhihu":           "zhihu",
	"netease":         "wy",
	"yidian":          "yd",
	"mgtv":            "mgtv",
	"iqiyi":           "iqy",
	"csdn":            "csdn",
	"juejin":          "jj",
	"youtube":         "yt",
}

// Channel is platform's channel name at the pass.
func Channel(platform string) string {
	if c, ok := Channels[platform]; ok {
		return c
	}
	return strings.ReplaceAll(platform, "-", "")
}

// DefaultCode is the code a platform has unless the user sets another.
func DefaultCode(platform string) string { return strings.ToUpper(Channel(platform)) }

// DefaultOff are the platforms without the line until the user says
// otherwise: YouTube's viewers are not the pass's.
var DefaultOff = []string{"youtube"}

// DefaultVideo and DefaultArticle are the built-in lines: follow and
// leave the code as a comment, and the reply tells the reader to enter
// the same code in the pass. No address, WeChat or "message me" (the
// platforms punish leading readers off them).
var (
	DefaultVideo = []string{
		"觉得有用就点个关注，评论区留言「{口令}」，免费送你 AI 工具试用额度。",
		"想试试视频里的 AI 工具？关注后留言「{口令}」，免费领一份 AI 额度。",
	}
	DefaultArticle = []string{
		"觉得文章有用就点个关注，评论区留言「{口令}」，免费送你 AI 工具试用额度。",
		"想动手试试文中的工具？关注后留言「{口令}」，免费领一份 AI 额度。",
	}
)

// Off are the platforms without the line.
func Off(p store.Promo) []string {
	var out []string
	for _, pl := range platforms.All {
		on, set := p.Platforms[pl.ID]
		if set && !on || !set && slices.Contains(DefaultOff, pl.ID) {
			out = append(out, pl.ID)
		}
	}
	return out
}

// Enabled reports whether platform's materials get the line.
func Enabled(p store.Promo, platform string) bool {
	return p.On && !slices.Contains(Off(p), platform)
}

// Code is platform's code.
func Code(p store.Promo, platform string) string {
	if c := strings.TrimSpace(p.Codes[platform]); c != "" {
		return c
	}
	return DefaultCode(platform)
}

// Lines are the lines for kind, the user's or the built-in ones.
func Lines(p store.Promo, kind store.Kind) []string {
	l, def := p.Video, DefaultVideo
	if kind == store.KindArticle {
		l, def = p.Article, DefaultArticle
	}
	if len(l) == 0 {
		return def
	}
	return l
}

// PassURL is the pass's address, without a trailing slash.
func PassURL(p store.Promo) string {
	if u := strings.TrimRight(strings.TrimSpace(p.PassURL), "/"); u != "" {
		return u
	}
	return DefaultPass
}

// Line is the line for a material of kind going to platform at a turn:
// the turn-th of the lines, with the platform's code in it. It refuses a
// line with words the platform forbids (wording's red lines).
func Line(p store.Promo, kind store.Kind, platform string, turn int) (string, error) {
	lines := Lines(p, kind)
	line := strings.ReplaceAll(lines[(turn%len(lines)+len(lines))%len(lines)], Placeholder, Code(p, platform))
	if err := wording.Blocked(wording.On(wording.Check(wording.Text{Text: line}), platform)); err != nil {
		return "", fmt.Errorf("引流语有平台违禁的说法，这次没加：%s", blockedWords(line, platform))
	}
	return line, nil
}

func blockedWords(line, platform string) string {
	var out []string
	for _, h := range wording.On(wording.Check(wording.Text{Text: line}), platform) {
		if h.Block {
			out = append(out, fmt.Sprintf("「%s」（%s）", h.Word, h.Kind))
		}
	}
	return strings.Join(out, "、")
}

// Apply returns m with the line for platform at its end, and a note for
// the task's last step: what code went in, or why none did. A material
// whose text already has the line (the user wrote it in) keeps its text.
func Apply(p store.Promo, m store.Material, pl *platforms.Platform, turn int) (store.Material, string) {
	if pl == nil || !Enabled(p, pl.ID) {
		return m, ""
	}
	line, err := Line(p, m.Kind, pl.ID, turn)
	if err != nil {
		return m, "（" + err.Error() + "）"
	}
	if strings.Contains(platforms.PromoText(m), line) {
		return m, ""
	}
	out, ok := pl.AddPromo(m, line)
	if !ok {
		return m, "（这个平台没有放引流语的地方，没加）"
	}
	return out, "（已加引流口令 " + Code(p, pl.ID) + "）"
}

// code is what the pass takes as a code: 2–24 letters, digits or Chinese
// characters, no spaces.
var code = regexp.MustCompile(`^[\p{L}\p{N}]{2,24}$`)

// Clean checks the settings the page sends, keeping the token from old
// when the page leaves it empty (it never gets it back).
func Clean(in, old store.Promo) (store.Promo, error) {
	out := in
	clean := func(lines []string, kind string) ([]string, error) {
		var l []string
		for _, s := range lines {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if utf8.RuneCountInString(s) > 200 {
				return nil, fmt.Errorf("%s引流语太长（最多 200 字）：%s", kind, s)
			}
			if err := wording.Blocked(wording.Check(wording.Text{Text: s})); err != nil {
				return nil, fmt.Errorf("%s引流语有平台违禁的说法：%s", kind, blockedWords(s, ""))
			}
			l = append(l, s)
		}
		// The built-in ones are kept as the default, not as the user's.
		if slices.Equal(l, map[string][]string{"视频": DefaultVideo, "文章": DefaultArticle}[kind]) {
			return nil, nil
		}
		return l, nil
	}
	var err error
	if out.Video, err = clean(in.Video, "视频"); err != nil {
		return old, err
	}
	if out.Article, err = clean(in.Article, "文章"); err != nil {
		return old, err
	}
	codes := map[string]string{}
	seen := map[string]string{}
	ids := make([]string, 0, len(platforms.All))
	for _, p := range platforms.All {
		ids = append(ids, p.ID)
	}
	for _, id := range ids {
		c := strings.TrimSpace(in.Codes[id])
		if c == "" || c == DefaultCode(id) {
			c = ""
		} else {
			codes[id] = c
		}
		if c == "" {
			c = DefaultCode(id)
		}
		if !code.MatchString(c) {
			return old, fmt.Errorf("口令「%s」要 2–24 个字母、数字或汉字，不能有空格和符号", c)
		}
		if other, ok := seen[strings.ToLower(c)]; ok {
			return old, fmt.Errorf("口令「%s」重复了（%s 和 %s），每个平台要不一样，通行证才分得清来源", c, platformName(other), platformName(id))
		}
		seen[strings.ToLower(c)] = id
	}
	out.Codes = codes
	if len(out.Codes) == 0 {
		out.Codes = nil
	}
	// Only the switches away from the default are kept.
	out.Platforms = nil
	for id, on := range in.Platforms {
		if slices.Contains(ids, id) && on == slices.Contains(DefaultOff, id) {
			if out.Platforms == nil {
				out.Platforms = map[string]bool{}
			}
			out.Platforms[id] = on
		}
	}
	out.PassURL = strings.TrimRight(strings.TrimSpace(in.PassURL), "/")
	if out.PassURL == DefaultPass {
		out.PassURL = ""
	}
	if out.PassURL != "" {
		u, err := url.Parse(out.PassURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return old, errors.New("通行证地址要是 https:// 开头的网址")
		}
	}
	out.PassToken = strings.TrimSpace(in.PassToken)
	if out.PassToken == "" {
		out.PassToken = old.PassToken
	}
	out.HasToken = false
	return out, nil
}

// Public is p for the page: the token only says whether it is set.
func Public(p store.Promo) store.Promo {
	p.HasToken, p.PassToken = p.PassToken != "", ""
	return p
}

func platformName(id string) string {
	if p := platforms.Get(id); p != nil {
		return p.Name
	}
	return id
}
