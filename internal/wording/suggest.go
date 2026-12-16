package wording

// fromXianyu is the note of the words suggested after 「闲鱼禁卖ChatGPT账号和
// API中转」 was judged against the rules on 2026-12-16 (the platform did
// not say which words).
const fromXianyu = "2026-12-16 闲鱼禁卖 ChatGPT 账号和 API 中转一文被判违规后整理"

// Suggested are words the page offers to add once, each with one click.
// They are not built in: they would hold back plenty of ordinary AI news,
// so the user decides. Their notes say where they came from.
var Suggested = []Rule{
	{Word: `去衣|脱衣`, Regex: true, Kind: "色情低俗", Block: true, Note: fromXianyu,
		Fix: "「AI 去衣」等字眼机审直接按色情处理；写「生成不雅图像」或不提"},
	{Word: `(越狱|破解)\s*(工具|教程|版|软件|方法|环境)`, Regex: true, Kind: "越狱破解", Block: true, Note: fromXianyu,
		Fix: "不写越狱、破解的工具和教程；写「禁止绕过模型安全限制」"},
	{Word: `越狱|绕过(安全)?限制|绕开(安全)?限制|解除限制`, Regex: true, Kind: "越狱破解", Note: fromXianyu,
		Fix: "少写绕过限制的说法，别让人读成教程"},
	{Word: `去(除|掉)?\s*(AI\s*)?(水印|标识)|去除.{0,10}标识|隐藏\s*AI\s*来源`, Regex: true, Kind: "去 AI 标识", Note: fromXianyu,
		Fix: "《人工智能生成合成内容标识办法》禁止去标识；只说「禁售去标识工具」，不写手段"},
	{Word: "换脸", Kind: "深度伪造", Note: fromXianyu,
		Fix: "写「深度伪造」「AI 合成人脸」，不写工具和用法"},
	{Word: "代写", Kind: "代写", Note: fromXianyu,
		Fix: "论文代写属学术不端服务，提到时别带价格、渠道"},
	{Word: `短信(骚扰|轰炸)|呼死你`, Regex: true, Kind: "骚扰工具", Note: fromXianyu,
		Fix: "写「骚扰类工具」即可"},
	{Word: `(账号|帐号)\s*(买卖|出租|出售|转让|交易)|(买卖|出租|出售|转让|租用|购买|买过|卖过|卖)\s*(AI|GPT|ChatGPT|Claude|Gemini|Sora|Grok|海外|境外)?\s*(账号|帐号)`,
		Regex: true, Kind: "账号交易", Note: fromXianyu,
		Fix: "平台把账号买卖当违规交易；写「下架这类商品」，标题别出现「卖账号」"},
	{Word: `(ChatGPT|GPT|Claude|Gemini|Sora|Grok|Midjourney)\s*(Plus|Pro)?\s*(账号|帐号)`, Regex: true, Kind: "境外 AI 账号", Note: fromXianyu,
		Fix: "境外 AI 账号在国内平台敏感，标题尽量写「AI 账号」「境外大模型账号」"},
	{Word: `(转卖|倒卖|出售|低价|便宜)\s*的?\s*(API|密钥|Key|Token|额度|账号|会员)|(API|密钥|Token|额度)\s*(转卖|倒卖)|(便宜|低价)\s*渠道`,
		Regex: true, Kind: "转卖额度", Note: fromXianyu,
		Fix: "别写成哪里有便宜渠道；只说平台禁售"},
	{Word: `代购|代部署|代生成`, Regex: true, Kind: "境外 AI 账号", Note: fromXianyu,
		Fix: "报道这类事件可以，别写成推荐或教程"},
	{Word: `代理接口|镜像接口|反向代理|反代|聚合调用`, Regex: true, Kind: "境外 AI 账号", Note: fromXianyu,
		Fix: "代理、镜像接口接近翻墙访问，报道时少列名目"},
	{Word: `(想用|使用|用上|访问)\s*(海外|境外|国外)\s*(AI|大模型|模型)`, Regex: true, Kind: "境外 AI 访问", Note: fromXianyu,
		Fix: "「国内用户想用海外 AI」容易被读成翻墙引导；改成「境外大模型相关交易」"},
	{Word: "闲鱼", Kind: "提到别的平台", Platforms: []string{"xiaohongshu", "douyin", "kuaishou"}, Note: fromXianyu,
		Fix: "小红书、抖音、快手会当成导流到别的交易平台；新闻本身就是讲它的可以留，可能限流"},
}
