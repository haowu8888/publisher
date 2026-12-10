// The 选题 page (the radar's picks of the day, the topics picked to make,
// every candidate of the last three days; and, on its second tab, the
// radar's settings: models, weights, times, prompts, sources) and the 周报
// page. main.ts draws them into its view and passes clicks and inputs on.
import { Radar } from "./mygo";
import type { Model, RadarInfo, Report, Settings as RadarSettings, TopicView } from "./mygo";
import { count, signed } from "./chart";
import { esc } from "./util";

const PICKS = ["图文", "新闻", "日报"];

type Host = { toast: (msg: string, bad?: boolean) => void; render: () => void };
let host: Host = { toast: () => {}, render: () => {} };

const s = {
  info: null as RadarInfo | null,
  reports: null as Report[] | null,
  tab: "topics" as "topics" | "settings",
  form: "",
  query: "",
  hideDone: true,
  shown: 20,
  draft: null as RadarSettings | null,
  testing: {} as Record<string, { ok: boolean; ms?: number; reply?: string; error?: string } | "…">,
  making: false,
};

export function initRadar(h: Host) {
  host = h;
}

export async function loadRadar() {
  s.info = await Radar.info();
  if (!s.draft) s.draft = structuredClone(s.info.settings);
}

// radarUpdated keeps the page current; the settings draft stays, with what
// was typed in the form and not saved yet (the page is drawn again).
export function takeRadar(info: RadarInfo) {
  collect();
  s.info = info;
}

export const radarBusy = () => !!s.info?.running;

export async function loadReports() {
  s.reports = (await Radar.reports()).filter((r): r is Report => !!r);
}

const when = (iso?: string) => {
  if (!iso) return "";
  const d = new Date(iso);
  const days = Math.round((new Date(d).setHours(0, 0, 0, 0) - new Date().setHours(0, 0, 0, 0)) / 864e5);
  const hm = d.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", hour12: false });
  return `${({ 0: "今天", [-1]: "昨天" } as Record<number, string>)[days] ?? `${d.getMonth() + 1}/${d.getDate()}`} ${hm}`;
};
const md = (date: string) => `${Number(date.slice(5, 7))}/${Number(date.slice(8, 10))}`;

// ---- 选题 ----

export function topicsPage() {
  const r = s.info;
  const tabs = `<div class="kind-tabs inline">
      <button class="${s.tab === "topics" ? "active" : ""}" data-rtab="topics">选题</button>
      <button class="${s.tab === "settings" ? "active" : ""}" data-rtab="settings">雷达设置</button></div>`;
  const mins = r?.started ? Math.floor((Date.now() - new Date(r.started).getTime()) / 60000) : 0;
  const status = r ? (r.running ? `正在抓取：${r.progress || "…"}${mins ? `（已 ${mins} 分钟）` : ""}` : r.lastRun ? `抓取于 ${when(r.lastRun)}` : "") : "";
  const detail = r?.running ? (r.detail ?? []) : r?.lastError ? [`上次出错：${r.lastError}`] : [];
  const pop = detail.length ? `<span class="r-pop">${detail.map((x) => `<span>${esc(x)}</span>`).join("")}</span>` : "";
  const head = `<div class="view-head"><h2>选题</h2>${tabs}<span class="muted r-status ${detail.length ? "has" : ""}"><small>${esc(status)}</small>${pop}</span>
    <button data-ract="run" ${r?.running ? "disabled" : ""} title="读一遍全部信息源，让模型合并、打分新报道，约几分钟">立即抓取</button></div>`;
  if (!r) return `${head}<div class="view-body"><p class="muted">正在加载…</p></div>`;
  return `${head}<div class="view-body">${s.tab === "settings" ? settingsBody() : topicsBody(r)}</div>`;
}

const matches = (t: TopicView) =>
  (!s.form || t.form === s.form) &&
  (!s.hideDone || !t.doneBefore) &&
  (!s.query || `${t.title} ${t.summary} ${t.reports.map((x) => x.title).join(" ")}`.toLowerCase().includes(s.query.toLowerCase()));

function topicsBody(r: RadarInfo) {
  const digestAll = r.digest?.topics ?? [];
  const inDigest = new Set(digestAll.map((t) => t.id));
  const picked = r.picked;
  const pickedIds = new Set(picked.map((t) => t.id));
  // Picked ones wait under 已选待做; done and dismissed ones are gone.
  const digest = digestAll.filter((t) => t.status === "open" && matches(t));
  const rest = r.topics.filter((t) => t.status === "open" && !inDigest.has(t.id) && !pickedIds.has(t.id) && matches(t));
  const chip = (v: string, label: string) => `<button class="chip ${s.form === v ? "on" : ""}" data-rform="${v}">${label}</button>`;
  const failing = r.sources.filter((x) => x.error);
  return `<div class="r-toolbar">
      <div class="chips">${chip("", "全部")}${PICKS.map((p) => chip(p, p)).join("")}</div>
      <input id="r-search" type="search" placeholder="搜索选题、报道" value="${esc(s.query)}">
      <label class="r-check"><input id="r-hide" type="checkbox" ${s.hideDone ? "checked" : ""}> 隐藏可能做过的</label>
    </div>
    <div class="r-split">
      <div>
        <div class="section"><h3>今日选题 <small class="muted">${r.digest ? `${md(r.digest.date)} 早上选出` : `每天 ${esc(r.settings.digestAt)} 选出，今天的还没到`}</small></h3>${
          digest.length ? `<ul class="topics">${digest.map(item).join("")}</ul>` : `<p class="muted">${r.digest ? (digestAll.some((t) => t.status === "open") ? "没有符合筛选的。" : "今天的都处理过了，下面还有全部候选。") : r.scoring ? "还没选出来，下面是全部候选。" : "还没有配置打分模型（雷达设置 → 模型），现在只抓取不打分。"}</p>`
        }</div>
        <div class="section"><h3>全部候选 <small class="muted">近 3 天，${rest.length} 条</small></h3>${
          rest.length ? `<ul class="topics">${rest.slice(0, s.shown).map(item).join("")}</ul>` : `<p class="muted">暂时没有。</p>`
        }${rest.length > s.shown ? `<button class="more" data-ract="more">再显示 20 条（共 ${rest.length}）</button>` : ""}</div>
      </div>
      <aside>
        <div class="section"><h3>已选待做 <small class="muted">写作流程开工时取走</small></h3>${
          picked.length ? `<ul class="topics compact">${picked.map(item).join("")}</ul>` : `<p class="muted"><small>在选题上点「做图文」「做新闻」等，就会排到这里；一个选题可以再点「也做…」做成几种。</small></p>`
        }</div>
        <div class="section"><h3>信息源 <small class="muted">${r.sources.length - failing.length}/${r.sources.length} 正常</small></h3>
          <p><small>上一轮收进 ${r.sources.reduce((n, x) => n + (x.items ?? 0), 0)} 条报道。</small></p>
          ${failing.length ? `<p class="err"><small>读取失败：${failing.map((x) => `<span title="${esc(x.error ?? "")}">${esc(x.name)}</span>`).join("、")}</small></p>` : ""}
          ${r.lastError ? `<p class="err"><small>上次出错：${esc(r.lastError)}</small></p>` : ""}
          <button class="ghost" data-rtab="settings">管理信息源</button>
        </div>
      </aside>
    </div>`;
}

function item(t: TopicView) {
  const outlets = [...new Map(t.reports.map((x) => [x.source, x])).values()];
  const regions = [...new Set(outlets.map((x) => x.region).filter(Boolean))];
  // A topic can wait to be made in more than one form, each marked done
  // by its own workflow.
  const picks = t.picks ?? [], made = t.made ?? [];
  const more = PICKS.filter((p) => !picks.includes(p) && !made.includes(p));
  const action =
    t.status === "open"
      ? PICKS.map((p) => `<button data-rmark="${t.id}" data-status="picked" data-pick="${p}" class="${p === t.form ? "suggest" : ""}">做${p}</button>`).join("") +
        `<button class="ghost" data-rmark="${t.id}" data-status="dismissed">不要</button>`
      : t.status === "dismissed"
        ? `<span class="tag">不要了</span><button class="ghost" data-rmark="${t.id}" data-status="open">撤销</button>`
        : picks.map((p) => `<span class="tag on">待做：${esc(p)}</span><button class="ghost" data-rmark="${t.id}" data-status="open" data-pick="${p}" title="不做成${esc(p)}了">撤销</button>`).join("") +
          made.map((p) => `<span class="tag">已做：${esc(p)}</span>`).join("") +
          more.map((p) => `<button class="ghost" data-rmark="${t.id}" data-status="picked" data-pick="${p}">也做${p}</button>`).join("");
  const parts = [`新闻价值 ${t.news}`, `可核实 ${t.verify}`, ...(t.fit == null ? [] : [`本账号预期 ${t.fit}`])].join(" · ");
  return `<li class="topic">
    <div class="score" title="${esc(parts)}（满分 10）">${t.score}</div>
    <div class="body">
      <div class="t">${esc(t.title)}</div>
      <p class="sum">${esc(t.summary)}</p>
      <div class="meta"><span>${esc(when(t.firstAt))}</span><span>${outlets.length} 家来源${regions.length ? `（${esc(regions.slice(0, 4).join("、"))}）` : ""}</span><span>建议做${esc(t.form)}</span>${
        t.reports.some((x) => x.primary) ? `<span class="tag">有官方来源</span>` : ""
      }${t.doneBefore ? `<span class="tag warn">可能做过</span>` : ""}</div>
      ${t.why ? `<div class="why">${esc(t.why)}</div>` : ""}
      <details><summary>原始报道（${t.reports.length}）</summary><ul class="reports">${t.reports
        .map((x) => `<li><a href="#" data-rlink="${esc(x.url)}">${esc(x.source)}${x.primary ? "（官方）" : ""}：${esc(x.title)}</a></li>`)
        .join("")}</ul></details>
      <div class="actions">${action}</div>
    </div>
  </li>`;
}

// ---- 雷达设置 ----

const field = (label: string, html: string, note = "") => `<label class="r-field"><span>${label}</span>${html}${note ? `<small>${note}</small>` : ""}</label>`;

function settingsBody() {
  const d = s.draft!;
  const b = s.info!.builtIn;
  const opts = (sel: string) => `<option value="">不用模型</option>` + d.models.map((m) => `<option value="${esc(m.id)}" ${m.id === sel ? "selected" : ""}>${esc(m.name || m.model)}</option>`).join("");
  const w = d.weights;
  const sum = w.news + w.verify + w.fit + w.fresh;
  const states = Object.fromEntries(s.info!.sources.map((x) => [x.id, x]));
  const stateOf = (id: string) => {
    const st = states[id];
    if (!st?.checkedAt) return `<span class="muted">还没读过</span>`;
    return st.error ? `<span class="err" title="${esc(st.error)}">失败</span>` : `<span class="muted">${st.items ?? 0} 条 · ${esc(when(st.checkedAt))}</span>`;
  };
  const groups = [...new Set(b.sources.map((x) => x.group))];
  const prompt = (k: "scoring" | "report", label: string, note: string) => {
    const def = b.prompts[k] ?? "";
    const own = d.prompts[k] && d.prompts[k] !== def;
    return `<div class="r-prompt"><div class="row"><b>${label}</b>${own ? `<span class="tag on">已自定义</span>` : `<span class="tag">内置</span>`}<span class="spacer"></span><button class="ghost" data-rreset="${k}">恢复默认</button></div>
      <textarea id="rp-${k}" rows="8" spellcheck="false">${esc(d.prompts[k] || def)}</textarea><small class="muted">${note}</small></div>`;
  };
  return `
  <div class="section"><h3>模型 <small class="muted">任何 OpenAI 兼容接口（地址带 /v1），密钥只存在这台电脑上</small></h3>
    ${d.models
      .map((m, i) => {
        const t = s.testing[m.id || String(i)];
        return `<div class="r-model" data-i="${i}"><div class="r-grid">
          ${field("名称", `<input class="rm-name" value="${esc(m.name ?? "")}" placeholder="如 中转 luna">`)}
          ${field("接口地址", `<input class="rm-base" value="${esc(m.base ?? "")}" placeholder="https://…/v1">`)}
          ${field("模型名", `<input class="rm-model" value="${esc(m.model ?? "")}" placeholder="gpt-5.6-luna">`)}
          ${field("密钥", `<input class="rm-key" type="password" autocomplete="off" value="${esc(m.key ?? "")}" placeholder="${m.hasKey ? "已设置，留空不改" : "必填"}">`)}
        </div><div class="row">
          <button data-rtest="${i}" ${t === "…" ? "disabled" : ""}>${t === "…" ? "测试中…" : "测试"}</button>
          <button class="ghost danger" data-rdelmodel="${i}">删除</button>
          ${t && t !== "…" ? `<small class="${t.ok ? "" : "err"}">${t.ok ? `能用，${t.ms} 毫秒：${esc(t.reply ?? "")}` : `不能用：${esc(t.error ?? "")}`}</small>` : ""}
        </div></div>`;
      })
      .join("") || `<p class="muted"><small>还没有模型。</small></p>`}
    <button class="ghost" data-ract="addmodel">＋ 添加模型</button>
    <div class="r-grid two">
      ${field("选题打分用", `<select id="ru-scoring">${opts(d.use.scoring ?? "")}</select>`, "合并报道、写中文标题摘要、打分，每轮十几次调用")}
      ${field("周报复盘用", `<select id="ru-report">${opts(d.use.report ?? "")}</select>`, "每周一次")}
    </div>
  </div>
  <div class="section"><h3>打分权重 <small class="muted">四项合计 100，现在 ${sum}${sum === 100 ? "" : "（会按比例换算）"}</small></h3>
    <div class="r-grid">
      ${field("新闻价值", `<input type="number" id="rw-news" min="0" max="100" value="${w.news}">`)}
      ${field("可核实", `<input type="number" id="rw-verify" min="0" max="100" value="${w.verify}">`)}
      ${field("本账号预期表现", `<input type="number" id="rw-fit" min="0" max="100" value="${w.fit}">`, "按近一个月作品播放判断")}
      ${field("时效", `<input type="number" id="rw-fresh" min="0" max="100" value="${w.fresh}">`)}
      ${field("每多一家来源加分", `<input type="number" id="rw-outlet" min="0" max="10" value="${w.outlet}">`, "最多算 4 家")}
    </div>
  </div>
  <div class="section"><h3>时间和数量</h3>
    <div class="r-grid">
      ${field("每天选题时间", `<input type="time" id="r-digestAt" value="${esc(d.digestAt)}">`)}
      ${field("每天选几条", `<input type="number" id="r-digestSize" min="1" max="30" value="${d.digestSize}">`)}
      ${field("抓取间隔", `<select id="r-every">${[1, 2, 3, 4, 6, 8, 12].map((h) => `<option value="${h}" ${h === d.runEveryHours ? "selected" : ""}>每 ${h} 小时</option>`).join("")}</select>`)}
      ${field("周报时间（周一）", `<input type="time" id="r-reportAt" value="${esc(d.reportAt)}">`)}
    </div>
  </div>
  <div class="section"><h3>提示词 <small class="muted">改了就用你写的；「恢复默认」用内置的</small></h3>
    ${prompt("scoring", "选题打分", "输入：已有选题、最近已发布、账号历史表现、新报道；输出格式要保持不变，程序按它解析")}
    ${prompt("report", "周报复盘", "输入一周的数据，输出 summary / highlights / concerns / next")}
  </div>
  <div class="section"><h3>信息源 <small class="muted">取消勾选就不再读</small></h3>
    ${groups
      .map(
        (g) => `<h4>${esc(g)}</h4><div class="r-srcs">${b.sources
          .filter((x) => x.group === g)
          .map(
            (x) => `<label class="r-src"><input type="checkbox" class="rs-on" data-id="${esc(x.id)}" ${d.off.includes(x.id) ? "" : "checked"}>
              <span class="n">${esc(x.name)}</span><span class="r">${x.browser ? "经浏览器 · " : ""}${esc(x.region)}</span><span class="st">${stateOf(x.id)}</span></label>`,
          )
          .join("")}</div>`,
      )
      .join("")}
    <h4>X 账号</h4>
    <p class="muted"><small>「经浏览器」的源借你的 Chrome（要开着、Agent Browser 扩展连着${s.info!.browser ? "" : "；<span class=\"err\">这台电脑上没找到 agent-browser-cli</span>"}）在后台标签页读，读完就关。X 读这些账号的最新帖子，空格或换行分隔，留空用默认的 ${b.xAccounts.length} 个。</small></p>
    <textarea id="r-x" rows="3" spellcheck="false" placeholder="${esc(b.xAccounts.join(" "))}">${esc(d.xAccounts.join(" "))}</textarea>
    <h4>自己加的</h4>
    ${d.extra
      .map(
        (x, i) => `<div class="r-extra" data-i="${i}">
          <input class="rx-name" value="${esc(x.name)}" placeholder="名称"><input class="rx-url" value="${esc(x.url)}" placeholder="RSS / Atom 地址">
          <input class="rx-region" value="${esc(x.region ?? "")}" placeholder="地区">
          <label class="r-check"><input type="checkbox" class="rx-filter" ${x.filter ? "checked" : ""}> 只留 AI 相关</label>
          <label class="r-check" title="直接请求被拦（如 Linux.do 有 Cloudflare）时，借你的 Chrome 在网站页面里读"><input type="checkbox" class="rx-browser" ${x.browser ? "checked" : ""}> 经浏览器读</label>
          <small>${stateOf(x.id)}</small><button class="ghost danger" data-rdelsrc="${i}">删除</button></div>`,
      )
      .join("")}
    <button class="ghost" data-ract="addsrc">＋ 添加 RSS 源</button>
  </div>
  <div class="r-savebar"><small class="muted">改完点保存才生效</small><button class="primary" data-ract="save">保存雷达设置</button></div>`;
}

// collect reads the settings form into the draft.
function collect() {
  const d = s.draft;
  if (!d || !document.querySelector("#ru-scoring")) return;
  const q = <T extends HTMLElement>(sel: string, root: ParentNode = document) => root.querySelector<T>(sel)!;
  const val = (id: string) => q<HTMLInputElement>(`#${id}`).value;
  document.querySelectorAll<HTMLElement>(".r-model").forEach((el) => {
    const m = d.models[Number(el.dataset.i)]!;
    m.name = q<HTMLInputElement>(".rm-name", el).value.trim();
    m.base = q<HTMLInputElement>(".rm-base", el).value.trim();
    m.model = q<HTMLInputElement>(".rm-model", el).value.trim();
    m.key = q<HTMLInputElement>(".rm-key", el).value.trim();
  });
  d.use = { scoring: val("ru-scoring"), report: val("ru-report") };
  d.weights = { news: +val("rw-news"), verify: +val("rw-verify"), fit: +val("rw-fit"), fresh: +val("rw-fresh"), outlet: +val("rw-outlet") };
  d.digestAt = val("r-digestAt");
  d.digestSize = +val("r-digestSize");
  d.runEveryHours = +val("r-every");
  d.reportAt = val("r-reportAt");
  const b = s.info!.builtIn;
  for (const k of ["scoring", "report"] as const) {
    const v = q<HTMLTextAreaElement>(`#rp-${k}`).value;
    d.prompts[k] = v.trim() === (b.prompts[k] ?? "").trim() ? "" : v;
  }
  d.off = [...document.querySelectorAll<HTMLInputElement>(".rs-on")].filter((x) => !x.checked).map((x) => x.dataset.id!);
  d.xAccounts = q<HTMLTextAreaElement>("#r-x").value.split(/[\s,，]+/).map((a) => a.trim().replace(/^@/, "")).filter(Boolean);
  document.querySelectorAll<HTMLElement>(".r-extra").forEach((el) => {
    const x = d.extra[Number(el.dataset.i)]!;
    x.name = q<HTMLInputElement>(".rx-name", el).value.trim();
    x.url = q<HTMLInputElement>(".rx-url", el).value.trim();
    x.region = q<HTMLInputElement>(".rx-region", el).value.trim();
    x.filter = q<HTMLInputElement>(".rx-filter", el).checked;
    x.browser = q<HTMLInputElement>(".rx-browser", el).checked;
  });
}

// ---- 周报 ----

export function reportsPage() {
  const head = `<div class="view-head"><h2>周报</h2><span class="muted"><small>每周一早上生成上一周的</small></span>
    <button data-ract="report" ${s.making ? "disabled" : ""}>${s.making ? "正在生成，约半分钟…" : "生成近 7 天复盘"}</button></div>`;
  if (!s.reports) return `${head}<div class="view-body"><p class="muted">正在加载…</p></div>`;
  if (!s.reports.length) return `${head}<div class="view-body"><div class="empty"><strong>还没有周报</strong><span>周一早上会自动生成上一周的，也可以先生成一份近 7 天的</span></div></div>`;
  return `${head}<div class="view-body">${s.reports.map(reportCard).join("")}</div>`;
}

function reportCard(r: Report) {
  const st = r.stats;
  const v = r.review;
  const change = (now: number, before: number | null) => (!before ? "" : ` <span class="${now >= before ? "up" : "down"}">${now >= before ? "+" : ""}${Math.round(((now - before) / before) * 100)}%</span>`);
  const partial = st.dataSince && st.dataSince > st.from;
  const list = (title: string, items?: string[]) => (items?.length ? `<div><h4>${title}</h4><ul class="rv">${items.map((x) => `<li>${esc(x)}</li>`).join("")}</ul></div>` : "");
  const gained = st.platforms.reduce((n, p) => n + (p.followersGained ?? 0), 0);
  return `<div class="section report">
    <h3>${r.week === "recent" ? "近 7 天" : "周报"} <small class="muted">${md(st.from)}–${md(st.until)}${partial ? `，数据从 ${md(st.dataSince!)} 起` : ""} · 生成于 ${esc(when(r.createdAt))}</small></h3>
    <div class="stat-cards">
      <div class="stat-card"><div class="stat-name">新增播放</div><div class="stat-num">${count(st.totalViews)}</div><div class="stat-delta">${st.totalViewsWeekBefore == null ? "上周无数据" : `上周 ${count(st.totalViewsWeekBefore)}`}${change(st.totalViews, st.totalViewsWeekBefore)}</div></div>
      <div class="stat-card"><div class="stat-name">涨粉</div><div class="stat-num">${signed(gained)}</div><div class="stat-delta">${st.platforms.length} 个平台</div></div>
      <div class="stat-card"><div class="stat-name">发布</div><div class="stat-num">${st.published.videos + st.published.articles}</div><div class="stat-delta">视频 ${st.published.videos} · 图文 ${st.published.articles}</div></div>
    </div>
    ${v ? `<p>${esc(v.summary)}</p><div class="rv-cols">${list("做得好的", v.highlights)}${list("要注意的", v.concerns)}${list("下周建议", v.next)}</div>` : `<p class="muted">没有生成文字复盘（雷达设置里没选周报用的模型，或模型出错）。</p>`}
    <div class="r-split even">
      <div><h4>各平台</h4><table class="stats-table"><thead><tr><th>平台</th><th class="num">新增播放</th><th class="num">上周</th><th class="num">涨粉</th><th class="num">粉丝</th></tr></thead><tbody>${st.platforms
        .map((p) => `<tr><td>${esc(p.name)}</td><td class="num">${count(p.views)}</td><td class="num">${p.viewsWeekBefore == null ? "—" : count(p.viewsWeekBefore)}</td><td class="num">${p.followersGained == null ? "—" : signed(p.followersGained)}</td><td class="num">${p.followers == null ? "—" : count(p.followers)}</td></tr>`)
        .join("")}</tbody></table></div>
      <div>${st.topWorks.length ? `<h4>播放增长最多</h4><ol class="rv">${st.topWorks.map((w) => `<li>${esc(w.title)} <span class="muted">+${count(w.gained)}</span></li>`).join("")}</ol>` : ""}
        <p class="muted"><small>选题雷达：选中 ${st.topics.picked} · 做完 ${st.topics.done} · 排除 ${st.topics.dismissed}</small></p></div>
    </div>
  </div>`;
}

// ---- Events ----

// radarClick handles the radar pages' buttons and links; it reports
// whether the target was one.
export async function radarClick(target: HTMLElement): Promise<boolean> {
  const d = target.dataset;
  const link = target.closest<HTMLElement>("[data-rlink]");
  if (link) {
    await Radar.openLink(link.dataset.rlink!);
    return true;
  }
  try {
    if (d.rtab) {
      collect();
      s.tab = d.rtab as "topics" | "settings";
    } else if (d.rform !== undefined) {
      s.form = d.rform;
      s.shown = 20;
    } else if (d.rmark) {
      (target as HTMLButtonElement).disabled = true;
      await Radar.mark(Number(d.rmark), d.status!, d.pick ?? "");
      if (d.status === "picked") host.toast(`已加入待做：${d.pick}`);
      s.info = await Radar.info();
    } else if (d.rtest) {
      collect();
      const i = Number(d.rtest);
      const m = s.draft!.models[i]!;
      const key = m.id || String(i);
      s.testing[key] = "…";
      host.render();
      s.testing[key] = await Radar.testModel(m);
    } else if (d.rdelmodel) {
      collect();
      s.draft!.models.splice(Number(d.rdelmodel), 1);
    } else if (d.rdelsrc) {
      collect();
      s.draft!.extra.splice(Number(d.rdelsrc), 1);
    } else if (d.rreset) {
      collect();
      s.draft!.prompts[d.rreset] = "";
    } else if (d.ract === "more") {
      s.shown += 20;
    } else if (d.ract === "run") {
      await Radar.run();
      host.toast("开始抓取，约几分钟");
    } else if (d.ract === "addmodel") {
      collect();
      s.draft!.models.push({ id: "", name: "", base: "", model: "", key: "" } as Model);
    } else if (d.ract === "addsrc") {
      collect();
      s.draft!.extra.push({ id: "", name: "", url: "", region: "", group: "自加", filter: true, browser: false });
    } else if (d.ract === "save") {
      collect();
      (target as HTMLButtonElement).disabled = true;
      s.draft = structuredClone(await Radar.saveSettings(s.draft!));
      s.info = await Radar.info();
      host.toast("雷达设置已保存");
    } else if (d.ract === "report") {
      s.making = true;
      host.render();
      try {
        await Radar.makeReport();
        await loadReports();
      } finally {
        s.making = false;
      }
    } else return false;
  } catch (err) {
    host.toast(err instanceof Error ? err.message : String(err), true);
    (target as HTMLButtonElement).disabled = false;
  }
  host.render();
  return true;
}

// radarInput handles the 选题 page's search and filter.
export function radarInput(e: Event): boolean {
  const t = e.target as HTMLInputElement;
  if (t.id === "r-search") {
    s.query = t.value;
    s.shown = 20;
    host.render();
    const el = document.querySelector<HTMLInputElement>("#r-search");
    el?.focus();
    el?.setSelectionRange(s.query.length, s.query.length);
    return true;
  }
  if (t.id === "r-hide") {
    s.hideDone = t.checked;
    host.render();
    return true;
  }
  return false;
}
