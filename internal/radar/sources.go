// Package radar is the topic radar (创作雷达): it reads AI news from sites
// around the world, has a language model group the stories into topics
// (one per news event, across languages) and score each, picks the day's
// best each morning, and writes a weekly review of the accounts' numbers.
// It keeps its state in radar.json beside the app's data.json.
package radar

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Source is a place the radar reads.
type Source struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Region string `json:"region"`
	Group  string `json:"group"`
	URL    string `json:"url"`
	// Filter is for a source covering more than AI: only items that look
	// like AI news (AboutAI) are kept.
	Filter bool `json:"filter,omitempty"`
	// Primary is the company or lab itself, so its stories can be checked
	// at the source.
	Primary bool `json:"primary,omitempty"`
	// Kind is how to read the page: a feed unless "anthropic", "hf-papers"
	// or "x" (see Parse).
	Kind string `json:"kind,omitempty"`
	// Browser sources are read through the user's own Chrome (browser.go):
	// Linux.do sits behind Cloudflare, which turns programs away; X needs
	// the user's login. Feed is the path fetched in the page.
	Browser bool   `json:"browser,omitempty"`
	Feed    string `json:"feed,omitempty"`
	// Own is a feed the user added.
	Own bool `json:"own,omitempty"`
}

// Sources are the sources out of the box: the AI labs' own pages, news
// sites around the world, newsletters and communities that sum up the AI
// news, and Chinese tech sites. The user's computer, with its proxy,
// reaches them all (the Guardian, Euronews, VentureBeat and Reddit refuse
// automated reads, and are left out). The settings can turn any off and
// add feeds.
var Sources = []Source{
	// Labs and companies
	{ID: "openai", Name: "OpenAI", Region: "美国", Group: "官方", URL: "https://openai.com/news/rss.xml", Primary: true},
	{ID: "anthropic", Name: "Anthropic", Region: "美国", Group: "官方", URL: "https://www.anthropic.com/news", Primary: true, Kind: "anthropic"},
	{ID: "deepmind", Name: "Google DeepMind", Region: "英国", Group: "官方", URL: "https://deepmind.google/blog/rss.xml", Primary: true},
	{ID: "google-ai", Name: "Google AI 博客", Region: "美国", Group: "官方", URL: "https://blog.google/technology/ai/rss/", Primary: true},
	{ID: "huggingface", Name: "Hugging Face 博客", Region: "美国", Group: "官方", URL: "https://huggingface.co/blog/feed.xml", Primary: true},
	{ID: "hf-papers", Name: "HF 每日论文", Region: "全球", Group: "官方", URL: "https://huggingface.co/api/daily_papers", Primary: true, Kind: "hf-papers"},
	{ID: "apple-ml", Name: "Apple 机器学习", Region: "美国", Group: "官方", URL: "https://machinelearning.apple.com/rss.xml", Primary: true},
	{ID: "nvidia", Name: "NVIDIA 博客", Region: "美国", Group: "官方", URL: "https://blogs.nvidia.com/feed/", Primary: true, Filter: true},
	{ID: "qwen", Name: "Qwen 博客", Region: "中国", Group: "官方", URL: "https://qwenlm.github.io/blog/index.xml", Primary: true},
	// News, America
	{ID: "techcrunch", Name: "TechCrunch", Region: "美国", Group: "媒体", URL: "https://techcrunch.com/category/artificial-intelligence/feed/"},
	{ID: "verge", Name: "The Verge", Region: "美国", Group: "媒体", URL: "https://www.theverge.com/rss/ai-artificial-intelligence/index.xml"},
	{ID: "ars", Name: "Ars Technica", Region: "美国", Group: "媒体", URL: "https://arstechnica.com/ai/feed/"},
	{ID: "mittr", Name: "MIT 科技评论", Region: "美国", Group: "媒体", URL: "https://www.technologyreview.com/topic/artificial-intelligence/feed"},
	{ID: "wired", Name: "Wired", Region: "美国", Group: "媒体", URL: "https://www.wired.com/feed/tag/ai/latest/rss"},
	{ID: "nyt", Name: "纽约时报", Region: "美国", Group: "媒体", URL: "https://rss.nytimes.com/services/xml/rss/nyt/Technology.xml", Filter: true},
	{ID: "cnbc", Name: "CNBC", Region: "美国", Group: "媒体", URL: "https://www.cnbc.com/id/19854910/device/rss/rss.html", Filter: true},
	{ID: "axios", Name: "Axios", Region: "美国", Group: "媒体", URL: "https://api.axios.com/feed/", Filter: true},
	{ID: "semafor", Name: "Semafor", Region: "美国", Group: "媒体", URL: "https://www.semafor.com/rss.xml", Filter: true},
	{ID: "techmeme", Name: "Techmeme", Region: "美国", Group: "媒体", URL: "https://www.techmeme.com/feed.xml", Filter: true},
	{ID: "googlenews", Name: "Google 新闻", Region: "全球", Group: "媒体", URL: "https://news.google.com/rss/search?q=artificial+intelligence+when:1d&hl=en-US&gl=US&ceid=US:en"},
	// News, Europe, the Middle East
	{ID: "bbc", Name: "BBC", Region: "英国", Group: "媒体", URL: "https://feeds.bbci.co.uk/news/technology/rss.xml", Filter: true},
	{ID: "register", Name: "The Register", Region: "英国", Group: "媒体", URL: "https://www.theregister.com/headlines.atom", Filter: true},
	{ID: "sifted", Name: "Sifted", Region: "欧洲", Group: "媒体", URL: "https://sifted.eu/feed", Filter: true},
	{ID: "decoder", Name: "The Decoder", Region: "德国", Group: "媒体", URL: "https://the-decoder.com/feed/"},
	{ID: "heise", Name: "heise", Region: "德国", Group: "媒体", URL: "https://www.heise.de/rss/heise-atom.xml", Filter: true},
	{ID: "lemonde", Name: "世界报", Region: "法国", Group: "媒体", URL: "https://www.lemonde.fr/pixels/rss_full.xml", Filter: true},
	{ID: "aljazeera", Name: "半岛电视台", Region: "中东", Group: "媒体", URL: "https://www.aljazeera.com/xml/rss/all.xml", Filter: true},
	{ID: "restofworld", Name: "Rest of World", Region: "全球", Group: "媒体", URL: "https://restofworld.org/feed/latest", Filter: true},
	// News, Asia
	{ID: "itmedia", Name: "ITmedia AI+", Region: "日本", Group: "媒体", URL: "https://rss.itmedia.co.jp/rss/2.0/aiplus.xml"},
	{ID: "nikkei", Name: "日经亚洲", Region: "日本", Group: "媒体", URL: "https://asia.nikkei.com/rss/feed/nar", Filter: true},
	{ID: "japantimes", Name: "Japan Times", Region: "日本", Group: "媒体", URL: "https://www.japantimes.co.jp/feed/", Filter: true},
	{ID: "yonhap", Name: "韩联社", Region: "韩国", Group: "媒体", URL: "https://en.yna.co.kr/RSS/news.xml", Filter: true},
	{ID: "scmp", Name: "南华早报", Region: "中国香港", Group: "媒体", URL: "https://www.scmp.com/rss/36/feed", Filter: true},
	{ID: "cna", Name: "CNA", Region: "新加坡", Group: "媒体", URL: "https://www.channelnewsasia.com/api/v1/rss-outbound-feed?_format=xml", Filter: true},
	{ID: "toi", Name: "Times of India", Region: "印度", Group: "媒体", URL: "https://timesofindia.indiatimes.com/rssfeeds/66949542.cms", Filter: true},
	// Newsletters and communities
	{ID: "smol", Name: "AI News (smol.ai)", Region: "美国", Group: "社区", URL: "https://news.smol.ai/rss.xml"},
	{ID: "tldr", Name: "TLDR AI", Region: "美国", Group: "社区", URL: "https://tldr.tech/api/rss/ai"},
	{ID: "hn", Name: "Hacker News", Region: "社区", Group: "社区", URL: "https://hnrss.org/frontpage?points=150", Filter: true},
	{ID: "simonw", Name: "Simon Willison", Region: "美国", Group: "社区", URL: "https://simonwillison.net/atom/everything/", Filter: true},
	{ID: "marktechpost", Name: "MarkTechPost", Region: "美国", Group: "社区", URL: "https://www.marktechpost.com/feed/"},
	{ID: "v2ex", Name: "V2EX 技术", Region: "中国", Group: "社区", URL: "https://www.v2ex.com/feed/tab/tech.xml", Filter: true},
	// China
	{ID: "qbitai", Name: "量子位", Region: "中国", Group: "中文", URL: "https://www.qbitai.com/feed"},
	{ID: "ithome", Name: "IT之家", Region: "中国", Group: "中文", URL: "https://www.ithome.com/rss/", Filter: true},
	{ID: "ifanr", Name: "爱范儿", Region: "中国", Group: "中文", URL: "https://www.ifanr.com/feed", Filter: true},
	{ID: "sspai", Name: "少数派", Region: "中国", Group: "中文", URL: "https://sspai.com/feed", Filter: true},
	{ID: "infoq", Name: "InfoQ 中文", Region: "中国", Group: "中文", URL: "https://www.infoq.cn/feed", Filter: true},
}

// XAccounts are the accounts whose posts X's source reads, out of the box.
var XAccounts = []string{
	"OpenAI", "OpenAIDevs", "AnthropicAI", "claudeai", "GoogleDeepMind", "GoogleAI", "GeminiApp", "AIatMeta",
	"MistralAI", "deepseek_ai", "Alibaba_Qwen", "Kimi_Moonshot", "Zai_org", "MiniMax__AI", "xai", "perplexity_ai",
	"cursor_ai", "huggingface", "sama", "karpathy", "demishassabis", "AndrewYNg",
	// People who break the news: leaks, launches spotted early, papers.
	"testingcatalog", "btibor91", "kimmonismus", "rowancheung", "_akhaliq", "op7418", "dotey", "swyx",
}

// xChunk is how many accounts one X search takes: its results page shows
// the latest few dozen posts, which a few busy accounts would fill alone;
// and each search counts against X's limit.
const xChunk = 15

// XSources are X's sources for accounts: searches for their latest posts
// (from the companies and people themselves, so first-hand), fifteen
// accounts each, with ids x, x2, x3…; and X 热帖, the most liked posts about AI of
// the last two days, from anyone.
func XSources(accounts []string) []Source {
	var out []Source
	for i := 0; i < len(accounts); i += xChunk {
		part := accounts[i:min(i+xChunk, len(accounts))]
		q := make([]string, len(part))
		for j, a := range part {
			q[j] = "from:" + strings.TrimPrefix(a, "@")
		}
		id, name := "x", "X 账号"
		if n := i/xChunk + 1; n > 1 {
			id, name = fmt.Sprintf("x%d", n), fmt.Sprintf("X 账号（%d）", n)
		}
		out = append(out, Source{
			ID: id, Name: name, Region: "全球", Group: "社区", Kind: "x", Primary: true, Browser: true,
			URL: "https://x.com/search?q=" + url.QueryEscape("("+strings.Join(q, " OR ")+") -filter:replies") + "&f=live",
		})
	}
	return append(out, Source{
		ID: "xhot", Name: "X 热帖", Region: "全球", Group: "社区", Kind: "x", Browser: true, Filter: true,
		URL: "https://x.com/search?q=" + url.QueryEscape("(AI OR OpenAI OR Anthropic OR Claude OR Gemini OR ChatGPT OR LLM OR DeepSeek OR Nvidia) min_faves:2000 -filter:replies within_time:2d") + "&f=top",
	})
}

var (
	aiEN = regexp.MustCompile(`(?i)\b(A\.?I|AGI|artificial intelligence|LLMs?|GPT[-\w.]*|OpenAI|Anthropic|Claude|Gemini|DeepMind|Copilot|chatbots?|machine learning|neural|Nvidia|agents?|agentic|robots?|robotics|humanoids?|Llama|Mistral|DeepSeek|Qwen|xAI|Grok|Perplexity|Cursor|transformer|inference|datacenters?|data centers?|deepfakes?|Sora|Midjourney|Hugging Face|foundation model|KI|künstliche Intelligenz|IA|intelligence artificielle)\b`)
	aiZH = regexp.MustCompile(`AI|AGI|人工智能|大模型|智能体|机器人|算力|英伟达|OpenAI|DeepSeek|豆包|通义|千问|文心|Kimi|智谱|月之暗面|阶跃|MiniMax|具身|生成式|GPT|Claude|Gemini|模型|Agent|生成AI`)
)

// AboutAI reports whether a title, and its summary's start, look like AI
// news.
func AboutAI(title, summary string) bool {
	r := []rune(summary)
	s := title + " " + string(r[:min(len(r), 200)])
	return aiEN.MatchString(s) || aiZH.MatchString(s)
}
