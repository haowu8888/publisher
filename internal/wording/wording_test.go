package wording

import (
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
