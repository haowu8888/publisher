// The 选题 page (the radar's picks of the day, the topics picked to make,
// every candidate of the last three days; and, on its second tab, the
// radar's settings: models, weights, times, prompts, sources) and the 周报
// page. main.ts draws them into its view and passes clicks and inputs on.
import { activityHints, activityWeek, activityPlatforms } from "./activityReport";
import { Radar } from "./mygo";
import type { Model, RadarInfo, RadarProgressInfo, Report, Settings as RadarSettings, TagStat, TagStats, TopicView } from "./mygo";
import { count, signed } from "./chart";
import { esc } from "./util";
import { collectWords, initWords, loadWords, wordsBody, wordsClick, wordsInput } from "./words";

const PICKS = ["图文", "新闻", "日报"];

type AskFn = (msg: string, opts?: { title?: string; ok?: string; cancel?: string; danger?: boolean }) => Promise<boolean>;
type Host = { toast: (msg: string, bad?: boolean) => void; render: () => void; ask: AskFn };
let host: Host = { toast: () => {}, render: () => {}, ask: async () => false };

const s = {
  info: null as RadarInfo | null,
  reports: null as Report[] | null,
  tab: "topics" as "topics" | "settings" | "words",
  form: "",
  query: "",
  hideDone: true,
  minScore: 0,
  hours: 0,
  region: "",
  primaryOnly: false,
  multiOnly: false,
  sort: "score" as "score" | "time" | "outlets",
  compact: localStorage.getItem("radar.compact") !== "0",
  digestOpen: true,
  restOpen: true,
  pickedOpen: true,
  doneOpen: false,
  dismissedOpen: false,
  openReports: null as Set<string> | null,
  repShowEmpty: false,
  expanded: new Set<number>(),
  shown: 20,
  draft: null as RadarSettings | null,
  testing: {} as Record<string, { ok: boolean; ms?: number; reply?: string; error?: string } | "…">,
  making: false,
  tagsOpen: true,
};

export function initRadar(h: Host) {
  host = h;
  initWords(h);
}

export async function loadRadar() {
  s.info = await Radar.info();
  if (!s.draft) s.draft = structuredClone(s.info.settings);
}

// radarUpdated keeps the page current; the settings draft stays, with what
// was typed in the form and not saved yet. Returns true when only the
// in-progress status changed on the topics list so the caller can patch
// the status bar instead of redrawing the list mid-browse.
export function takeRadar(info: RadarInfo): boolean {
  const progressOnly = !!(s.info?.running && info.running && (s.tab === "topics" || s.tab === "words"));
  collect();
  collectWords();
  s.info = info;
  return progressOnly;
}

export function takeRadarProgress(p: RadarProgressInfo): boolean {
  if (!s.info) return false;
  s.info.running = p.running;
  s.info.progress = p.progress;
  s.info.started = p.started;
  s.info.detail = p.detail;
  return updateRadarStatus();
}

export function updateRadarStatus(): boolean {
  const el = document.querySelector<HTMLElement>("#view .view-head .r-status");
  if (!el) return false;
  const st = statusMarkup(s.info);
  el.className = st.cls;
  el.innerHTML = st.html;
  const btn = document.querySelector<HTMLButtonElement>('#view .view-head button[data-ract="run"]');
  if (btn) btn.disabled = !!s.info?.running;
  return true;
}

export const radarBusy = () => !!s.info?.running;

export function invalidateReports() {
  s.reports = null;
}

export async function loadReports() {
  s.reports = (await Radar.reports()).filter((r): r is Report => !!r);
  if (!s.openReports) {
    s.openReports = new Set(s.reports.length ? [s.reports[0]!.week] : []);
  }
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

function statusMarkup(r: RadarInfo | null) {
  const mins = r?.started ? Math.floor((Date.now() - new Date(r.started).getTime()) / 60000) : 0;
  const status = r ? (r.running ? `正在抓取：${r.progress || "…"}${mins ? `（已 ${mins} 分钟）` : ""}` : r.lastRun ? `抓取于 ${when(r.lastRun)}` : "") : "";
  const detail = r?.running ? (r.detail ?? []) : r?.lastError ? [`上次出错：${r.lastError}`] : [];
  const pop = detail.length ? `<span class="r-pop">${detail.map((x) => `<span>${esc(x)}</span>`).join("")}</span>` : "";
  return { cls: `muted r-status ${detail.length ? "has" : ""}`, html: `<small>${esc(status)}</small>${pop}` };
}

export function topicsPage() {
  const r = s.info;
  const tabs = `<div class="kind-tabs inline">
      <button class="${s.tab === "topics" ? "active" : ""}" data-rtab="topics">选题</button>
      <button class="${s.tab === "settings" ? "active" : ""}" data-rtab="settings">雷达设置</button>
      <button class="${s.tab === "words" ? "active" : ""}" data-rtab="words" title="国内平台的违禁词、限流词：自己加、停用误报的、试一段文字">违禁词</button></div>`;
  const st = statusMarkup(r);
  const head = `<div class="view-head"><h2>选题</h2>${tabs}<span class="${st.cls}">${st.html}</span>
    <button data-ract="run" ${r?.running ? "disabled" : ""} title="读一遍全部信息源，让模型合并、打分新报道，约几分钟">立即抓取</button></div>`;
  if (!r) return `${head}<div class="view-body"><p class="muted">正在加载…</p></div>`;
  return `${head}<div class="view-body">${s.tab === "settings" ? settingsBody() : s.tab === "words" ? wordsBody() : topicsBody(r)}</div>`;
}

const outletCount = (t: TopicView) => new Set(t.reports.map((x) => x.source)).size;
const isZhRegion = (reg?: string) => reg === "中国" || reg === "中国香港";

const matches = (t: TopicView) => {
  if (s.form && t.form !== s.form) return false;
  if (s.hideDone && t.doneBefore) return false;
  if (s.minScore && t.score < s.minScore) return false;
  if (s.hours && Date.now() - Date.parse(t.firstAt) > s.hours * 3600_000) return false;
  if (s.region === "zh" && !t.reports.some((x) => isZhRegion(x.region))) return false;
  if (s.region === "overseas" && !t.reports.some((x) => x.region && !isZhRegion(x.region))) return false;
  if (s.region && s.region !== "zh" && s.region !== "overseas" && !t.reports.some((x) => x.region === s.region)) return false;
  if (s.primaryOnly && !t.reports.some((x) => x.primary)) return false;
  if (s.multiOnly && outletCount(t) < 2) return false;
  if (s.query && !`${t.title} ${t.summary} ${t.reports.map((x) => `${x.source} ${x.region} ${x.title}`).join(" ")}`.toLowerCase().includes(s.query.toLowerCase())) return false;
  return true;
};

const cmpTopics = (a: TopicView, b: TopicView) => {
  if (s.sort === "time") return Date.parse(b.firstAt) - Date.parse(a.firstAt) || b.score - a.score;
  if (s.sort === "outlets") return outletCount(b) - outletCount(a) || b.score - a.score;
  return b.score - a.score || activityPlatforms(b) - activityPlatforms(a) || Date.parse(b.firstAt) - Date.parse(a.firstAt);
};

function filteredDigest(r: RadarInfo) {
  return (r.digest?.topics ?? []).filter((t) => t.status === "open" && matches(t)).sort(cmpTopics);
}

function filteredRest(r: RadarInfo) {
  const inDigest = new Set((r.digest?.topics ?? []).map((t) => t.id));
  const pickedIds = new Set(r.picked.map((t) => t.id));
  return r.topics.filter((t) => t.status === "open" && !inDigest.has(t.id) && !pickedIds.has(t.id) && matches(t)).sort(cmpTopics);
}

function topicsBody(r: RadarInfo) {
  const digestAll = r.digest?.topics ?? [];
  const picked = r.picked;
  const done = r.done ?? [];
  const dismissed = r.dismissed ?? [];
  const digest = filteredDigest(r);
  const rest = filteredRest(r);
  const regions = [...new Set([...digestAll, ...r.topics].flatMap((t) => t.reports.map((x) => x.region)).filter(Boolean))].sort();
  const chip = (v: string, label: string) => `<button class="chip ${s.form === v ? "on" : ""}" data-rform="${v}">${label}</button>`;
  const failing = r.sources.filter((x) => x.error);
  const hasFilter = !!(s.form || s.query || !s.hideDone || s.minScore || s.hours || s.region || s.primaryOnly || s.multiOnly);
  const listCls = `topics${s.compact ? " compact" : ""}`;
  return `<div class="r-toolbar">
      <div class="r-row">
        <div class="chips">${chip("", "全部")}${PICKS.map((p) => chip(p, p)).join("")}</div>
        <input id="r-search" type="search" placeholder="搜索选题、报道、来源" value="${esc(s.query)}">
        <span class="spacer"></span>
        <button class="chip ${s.compact ? "on" : ""}" data-ract="compact" title="只看标题和标签，点单条「详情」可单独展开">精简模式</button>
      </div>
      <div class="r-row r-filters">
        <select id="r-minscore" title="按最低综合分筛选">
          <option value="0" ${s.minScore === 0 ? "selected" : ""}>全部分数</option>
          <option value="70" ${s.minScore === 70 ? "selected" : ""}>≥ 70 分</option>
          <option value="80" ${s.minScore === 80 ? "selected" : ""}>≥ 80 分</option>
          <option value="85" ${s.minScore === 85 ? "selected" : ""}>≥ 85 分</option>
        </select>
        <select id="r-hours" title="按首次报道时间筛选">
          <option value="0" ${s.hours === 0 ? "selected" : ""}>近 3 天</option>
          <option value="12" ${s.hours === 12 ? "selected" : ""}>近 12 小时</option>
          <option value="24" ${s.hours === 24 ? "selected" : ""}>近 24 小时</option>
          <option value="48" ${s.hours === 48 ? "selected" : ""}>近 48 小时</option>
        </select>
        <select id="r-region" title="按报道来源地区筛选">
          <option value="" ${s.region === "" ? "selected" : ""}>全部地区</option>
          <option value="zh" ${s.region === "zh" ? "selected" : ""}>国内中文</option>
          <option value="overseas" ${s.region === "overseas" ? "selected" : ""}>海外来源</option>
          ${regions.map((reg) => `<option value="${esc(reg)}" ${s.region === reg ? "selected" : ""}>${esc(reg)}</option>`).join("")}
        </select>
        <select id="r-sort" title="排序方式">
          <option value="score" ${s.sort === "score" ? "selected" : ""}>按综合分</option>
          <option value="time" ${s.sort === "time" ? "selected" : ""}>按最新时间</option>
          <option value="outlets" ${s.sort === "outlets" ? "selected" : ""}>按来源数</option>
        </select>
        <label class="r-check"><input id="r-hide" type="checkbox" ${s.hideDone ? "checked" : ""}> 隐藏可能做过的</label>
        <label class="r-check"><input id="r-primary" type="checkbox" ${s.primaryOnly ? "checked" : ""}> 仅官方</label>
        <label class="r-check"><input id="r-multi" type="checkbox" ${s.multiOnly ? "checked" : ""}> 多家报道</label>
        ${hasFilter ? `<button class="ghost sm" data-ract="reset-filter">重置</button>` : ""}
      </div>
    </div>
    <div class="r-split">
      <div>
        <div class="section digest-sec">
          <div class="r-sec-head">
            <h3>今日选题 <span class="pill ok">精选</span> <small class="muted">${r.digest ? `${md(r.digest.date)} 早上选出` : `每天 ${esc(r.settings.digestAt)} 选出，今天的还没到`}${digest.length ? ` · ${digest.length} 条` : ""}</small></h3>
            <div class="row">
              ${digest.length ? `<button class="ghost sm" data-ract="pick-digest" title="按各自建议形式将当前显示的 ${digest.length} 条加入已选待做">一键都要（${digest.length}）</button>` : ""}
              ${digest.length ? `<button class="ghost sm" data-ract="toggle-digest">${s.digestOpen ? "收起" : "展开"}</button>` : ""}
            </div>
          </div>${
          !digest.length
            ? `<p class="muted">${r.digest ? (digestAll.some((t) => t.status === "open") ? "没有符合筛选的。" : "今天的都处理过了，下面还有全部候选。") : r.scoring ? "还没选出来，下面是全部候选。" : "还没有配置打分模型（雷达设置 → 模型），现在只抓取不打分。"}</p>`
            : s.digestOpen
              ? `<div class="scroll-box" data-scroll="r-digest"><ul class="${listCls}">${digest.map(item).join("")}</ul></div>`
              : `<p class="muted"><small>已收起 ${digest.length} 条，点「展开」查看。</small></p>`
        }</div>
        <div class="section">
          <div class="r-sec-head">
            <h3>全部候选 <small class="muted">${s.hours ? `近 ${s.hours} 小时` : "近 3 天"}，${rest.length} 条</small></h3>
            ${rest.length ? `<div class="row"><button class="ghost sm" data-ract="pick-rest" title="按各自建议形式将当前筛选出的 ${rest.length} 条加入已选待做">一键都要（${rest.length}）</button><button class="ghost danger sm" data-ract="dismiss-rest" title="将当前筛选出的 ${rest.length} 条全部候选标为不要">一键不要（${rest.length}）</button><button class="ghost sm" data-ract="toggle-rest">${s.restOpen ? "收起" : "展开"}</button></div>` : ""}
          </div>${
          !rest.length
            ? `<p class="muted">暂时没有。</p>`
            : s.restOpen
              ? `<div class="scroll-box tall" data-scroll="r-rest"><ul class="${listCls}">${rest.slice(0, s.shown).map(item).join("")}</ul></div>${rest.length > s.shown ? `<button class="more" data-ract="more">再显示 20 条（共 ${rest.length}）</button>` : ""}`
              : `<p class="muted"><small>已收起 ${rest.length} 条，点「展开」查看。</small></p>`
        }</div>
      </div>
      <aside>
        <div class="section">
          <div class="r-sec-head">
            <h3>已选待做 <small class="muted" title="写作流程开工时取走">${picked.length ? `${picked.length} 条 · 待取走` : "写作流程开工时取走"}</small></h3>
            ${picked.length ? `<div class="row"><button class="ghost sm" data-ract="unpick-all" title="撤销全部待做，放回候选">一键撤销</button><button class="ghost sm" data-ract="toggle-picked">${s.pickedOpen ? "收起" : "展开"}</button></div>` : ""}
          </div>${
          !picked.length
            ? `<p class="muted"><small>在选题上点「做图文」「做新闻」等，就会排到这里；一个选题可以再点「也做…」做成几种。</small></p>`
            : s.pickedOpen
              ? `<div class="scroll-box short" data-scroll="r-picked"><ul class="topics compact">${picked.map(item).join("")}</ul></div>`
              : `<p class="muted"><small>已收起 ${picked.length} 条待做，点「展开」查看。</small></p>`
        }</div>
        <div class="section">
          <div class="r-sec-head">
            <h3>已完成 <small class="muted">${done.length} 条</small></h3>
            ${done.length ? `<button class="ghost sm" data-ract="toggle-done">${s.doneOpen ? "收起" : "展开"}</button>` : ""}
          </div>${
            !done.length
              ? `<p class="muted"><small>做完的选题会收在这里，方便回看或再做成别的形式。</small></p>`
              : s.doneOpen
                ? `<div class="scroll-box short" data-scroll="r-done"><ul class="topics compact">${done.map(item).join("")}</ul></div>`
                : `<p class="muted"><small>已收起，点「展开」查看或放回候选。</small></p>`
          }
        </div>
        <div class="section">
          <div class="r-sec-head">
            <h3>已忽略 <small class="muted">${dismissed.length} 条</small></h3>
            ${dismissed.length ? `<div class="row"><button class="ghost danger sm" data-ract="clear-dismissed" title="彻底清空已忽略的选题">清空</button><button class="ghost sm" data-ract="toggle-dismissed">${s.dismissedOpen ? "收起" : "展开"}</button></div>` : ""}
          </div>${
            !dismissed.length
              ? `<p class="muted"><small>点「不要」的选题会暂留在这里，误点可随时撤销。</small></p>`
              : s.dismissedOpen
                ? `<div class="scroll-box short" data-scroll="r-dismissed"><ul class="topics compact">${dismissed.map(item).join("")}</ul></div>`
                : `<p class="muted"><small>已收起，点「展开」可撤销恢复。</small></p>`
          }
        </div>
        ${tagsPanel(r.tags)}
        <div class="section">
          <div class="r-sec-head">
            <h3>信息源 <small class="muted">${r.sources.length - failing.length}/${r.sources.length} 正常</small></h3>
            <button class="ghost sm" data-rtab="settings">管理</button>
          </div>
          <div class="mini-bar"><span style="width:${r.sources.length ? Math.round(((r.sources.length - failing.length) / r.sources.length) * 100) : 0}%"></span></div>
          <p class="src-note"><small>上一轮收进 <b>${r.sources.reduce((n, x) => n + (x.items ?? 0), 0)}</b> 条报道。</small></p>
          ${failing.length ? `<p class="err src-note"><small>读取失败：${failing.map((x) => `<span title="${esc(x.error ?? "")}">${esc(x.name)}</span>`).join("、")}</small></p>` : ""}
          ${r.lastError ? `<p class="err src-note"><small>上次出错：${esc(r.lastError)}</small></p>` : ""}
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
        ? `<button class="ghost" data-rmark="${t.id}" data-status="open">撤销</button>`
        : picks.map((p) => `<span class="tag on">待做：${esc(p)}</span><button class="ghost" data-rmark="${t.id}" data-status="open" data-pick="${p}" title="不做成${esc(p)}了">撤销</button>`).join("") +
          made.map((p) => `<span class="tag">已做：${esc(p)}</span>`).join("") +
          more.map((p) => `<button class="ghost" data-rmark="${t.id}" data-status="picked" data-pick="${p}">也做${p}</button>`).join("") +
          (t.status === "done" ? `<button class="ghost" data-rmark="${t.id}" data-status="open" title="放回候选重新处理">放回候选</button>` : "");
  const parts = [`价值 ${t.news}`, `核实 ${t.verify}`, ...(t.fit == null ? [] : [`预期 ${t.fit}`])].join(" · ");
  const exp = s.expanded.has(t.id);
  const statusWhen =
    t.status === "done" && t.statusAt
      ? `<span>完成于 ${esc(when(t.statusAt))}</span>`
      : t.status === "dismissed" && t.statusAt
        ? `<span>忽略于 ${esc(when(t.statusAt))}</span>`
        : "";
  const tier = t.score >= 80 ? " hi" : t.score >= 65 ? " mid" : " lo";
  return `<li class="topic${exp ? " expanded" : ""}">
    <div class="score${tier}" title="${esc(parts)}（满分 10）"><b>${t.score}</b></div>
    <div class="body">
      <div class="t">${esc(t.title)}</div>
      <p class="sum">${esc(t.summary)}</p>
      ${activityHints(t)}
      <div class="meta"><span>${esc(when(t.firstAt))}</span>${statusWhen}<span>${outlets.length} 家来源${regions.length ? `（${esc(regions.slice(0, 4).join("、"))}）` : ""}</span><span class="pill">建议${esc(t.form)}</span>${
        t.reports.some((x) => x.primary) ? `<span class="pill ok">官方来源</span>` : ""
      }${t.tag ? `<span class="pill info">${esc(t.tag)}</span>` : ""}${peerNote(t)}${t.doneBefore ? `<span class="pill warn">可能做过</span>` : ""}${
        t.risk ? `<span class="pill warn r-risk" title="${esc(t.risk)}">平台风险</span>` : ""
      }<button class="link r-exp" data-rexp="${t.id}">${exp ? "收起" : "详情"}</button></div>
      ${t.why ? `<div class="why"><span class="score-dims">${esc(parts)}</span> · ${esc(t.why)}</div>` : `<div class="why"><span class="score-dims">${esc(parts)}</span></div>`}
      <details><summary>原始报道（${t.reports.length}）</summary><ul class="reports">${t.reports
        .map((x) => `<li><a href="#" data-rlink="${esc(x.url)}">${esc(x.source)}${x.primary ? "（官方）" : ""}：${esc(x.title)}</a></li>`)
        .join("")}</ul></details>
      <div class="actions">${action}</div>
    </div>
  </li>`;
}

// peerText says how the account's works of a tag played against all.
const peerText = (p: TagStat) => {
  const rel = p.ratio >= 1.15 ? "高于平均" : p.ratio > 0 && p.ratio <= 0.87 ? "低于平均" : "和平均差不多";
  return `同类 7 天中位 ${count(Math.round(p.medianViews7d))}，${rel}`;
};

function peerNote(t: TopicView) {
  const p = t.peer;
  if (!p) return "";
  if (!p.enough) return `<span class="muted r-peer" title="同类作品只有 ${p.works} 篇，不够 5 篇，不加减分">同类作品 ${p.works} 篇</span>`;
  const cls = p.ratio >= 1.15 ? "up" : p.ratio <= 0.87 ? "down" : "";
  const pts = t.dataPoints ? `，打分${t.dataPoints > 0 ? "+" : ""}${t.dataPoints}` : "";
  return `<span class="r-peer ${cls}" title="${p.works} 篇同类作品，发布后 7 天播放中位数是整体的 ${p.ratio} 倍${esc(pts)}">${esc(peerText(p))}</span>`;
}

// tagsPanel is 各类选题表现: the works made from topics, by tag, and
// their views 7 days after publishing against all works'.
function tagsPanel(ts?: TagStats | null) {
  const head = (extra: string) => `<div class="r-sec-head"><h3>各类选题表现 <small class="muted">${extra}</small></h3>${
    ts?.tags.length ? `<button class="ghost sm" data-ract="toggle-tags">${s.tagsOpen ? "收起" : "展开"}</button>` : ""
  }</div>`;
  if (!ts || !ts.works) {
    return `<div class="section">${head("")}<p class="muted"><small>作品发布满 7 天、读到数据后，按选题分类统计 7 天播放；做完选题时写作流程传回成品标题（radar.py done --title），对得更准。</small></p></div>`;
  }
  const max = Math.max(1, ...ts.tags.map((t) => t.medianViews7d));
  const rows = ts.tags
    .map((t) => {
      const pct = Math.max(4, Math.round((t.medianViews7d / max) * 100));
      const cls = !t.enough ? "muted" : t.ratio >= 1.15 ? "up" : t.ratio <= 0.87 ? "down" : "";
      return `<tr title="${t.enough ? "" : "不到 5 篇，只作参考，不加减分"}"><td>${esc(t.tag)}</td><td class="num">${t.works}</td><td class="num"><div>${count(Math.round(t.medianViews7d))}</div><div class="mini-bar"><span style="width:${pct}%"></span></div></td><td class="num ${cls}">${t.ratio ? `${t.ratio.toFixed(2)}×` : "—"}</td></tr>`;
    })
    .join("");
  return `<div class="section">${head(`${ts.tagged}/${ts.works} 篇已分类 · 整体中位 ${count(Math.round(ts.medianViews7d))}`)}${
    !ts.tags.length
      ? `<p class="muted"><small>已有 ${ts.works} 篇作品有 7 天数据，还没分好类：对不上选题的作品，下一轮抓取时让模型按标题分类。</small></p>`
      : s.tagsOpen
        ? `<table class="stats-table r-tags"><thead><tr><th>分类</th><th class="num">作品</th><th class="num">7 天中位</th><th class="num">比整体</th></tr></thead><tbody>${rows}</tbody></table>
           <p class="muted"><small>灰色的类别不到 5 篇，不影响打分。</small></p>`
        : ""
  }</div>`;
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
  <div class="section"><h3>打分权重 <small class="muted">前四项合计 100，现在 ${sum}${sum === 100 ? "" : "（会按比例换算）"}</small></h3>
    <div class="r-grid">
      ${field("新闻价值", `<input type="number" id="rw-news" min="0" max="100" value="${w.news}">`)}
      ${field("可核实", `<input type="number" id="rw-verify" min="0" max="100" value="${w.verify}">`)}
      ${field("本账号预期表现", `<input type="number" id="rw-fit" min="0" max="100" value="${w.fit}">`, "按近一个月作品播放判断")}
      ${field("时效", `<input type="number" id="rw-fresh" min="0" max="100" value="${w.fresh}">`)}
      ${field("每多一家来源加分", `<input type="number" id="rw-outlet" min="0" max="10" value="${w.outlet}">`, "最多算 4 家")}
      ${field("数据（各类选题表现）", `<input type="number" id="rw-data" min="0" max="30" value="${w.data ?? 8}">`, "同类作品 7 天播放中位数是整体的 2 倍加满这么多分、一半减满；不到 5 篇的类别不加减")}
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
  <div class="section"><h3>选题分类 ${(d.tags?.length ?? 0) > 0 ? `<span class="tag on">已自定义</span>` : `<span class="tag">内置</span>`} <small class="muted">用于给选题与已发布作品归类，反哺数据打分；用顿号、逗号或换行分隔</small></h3>
    <div class="r-prompt">
      <div class="row"><b>分类列表</b><span class="spacer"></span><button class="ghost" data-ract="reset-tags">恢复默认</button></div>
      <textarea id="r-tags" rows="2" spellcheck="false" placeholder="${esc((b.tags ?? []).join("、"))}">${esc(((d.tags?.length ? d.tags : b.tags) ?? []).join("、"))}</textarea>
      <small class="muted">最多 30 个分类，会自动保留「其他」兜底。非 AI 赛道可改成自己的垂直分类（如：露营、探店、攻略、评测）。留空保存即恢复内置 12 类。</small>
    </div>
  </div>
  <div class="section"><h3>提示词 <small class="muted">改了就用你写的；「恢复默认」用内置的</small></h3>
    ${prompt("scoring", "选题打分", "输入：已有选题、最近已发布、账号历史表现、各类选题表现、待补标签、新报道；输出格式（含每条的 tag 和补标签用的 tags）要保持不变，程序按它解析")}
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
    <h4>自己加的</h4>
    <p class="muted"><small>「经浏览器读」借你的 Chrome（要开着、Agent Browser 扩展连着${s.info!.browser ? "" : "；<span class=\"err\">这台电脑上没找到 agent-browser-cli</span>"}）在后台标签页读，读完就关。</small></p>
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
  d.weights = { news: +val("rw-news"), verify: +val("rw-verify"), fit: +val("rw-fit"), fresh: +val("rw-fresh"), outlet: +val("rw-outlet"), data: +val("rw-data") };
  d.digestAt = val("r-digestAt");
  d.digestSize = +val("r-digestSize");
  d.runEveryHours = +val("r-every");
  d.reportAt = val("r-reportAt");
  const b = s.info!.builtIn;
  const rawTags = val("r-tags")
    .split(/[,，、;\n]+/)
    .map((x) => x.trim())
    .filter((x, i, a) => x && a.indexOf(x) === i);
  const defTags = b.tags ?? [];
  d.tags = rawTags.length === 0 || (rawTags.length === defTags.length && rawTags.every((x, i) => x === defTags[i])) ? [] : rawTags;
  for (const k of ["scoring", "report"] as const) {
    const v = q<HTMLTextAreaElement>(`#rp-${k}`).value;
    d.prompts[k] = v.trim() === (b.prompts[k] ?? "").trim() ? "" : v;
  }
  d.off = [...document.querySelectorAll<HTMLInputElement>(".rs-on")].filter((x) => !x.checked).map((x) => x.dataset.id!);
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
  const reps = s.reports ?? [];
  const allOpen = reps.length > 0 && reps.every((r) => s.openReports?.has(r.week));
  const head = `<div class="view-head"><h2>周报</h2><span class="muted"><small>每周一生成上周数据，仅统计定时任务勾选的平台</small></span>
    ${reps.length > 0 ? `<button class="ghost" data-ract="toggle-rep-empty" title="切换是否显示本周无新增也无粉丝数据的平台">${s.repShowEmpty ? "隐藏空平台" : "显示全部平台"}</button>` : ""}
    ${reps.length > 1 ? `<button class="ghost" data-ract="toggle-all-reports">${allOpen ? "全部收起" : "全部展开"}</button>` : ""}
    <button data-ract="report" ${s.making ? "disabled" : ""}>${s.making ? "正在生成，约半分钟…" : "生成近 7 天复盘"}</button></div>`;
  if (!s.reports) return `${head}<div class="view-body"><p class="muted">正在加载…</p></div>`;
  if (!s.reports.length) return `${head}<div class="view-body"><div class="empty"><strong>还没有周报</strong><span>周一早上会自动生成上一周的，也可以先生成一份近 7 天的</span></div></div>`;
  return `${head}<div class="view-body">${s.reports.map(reportCard).join("")}</div>`;
}

function reportCard(r: Report) {
  const st = r.stats;
  const v = r.review;
  const open = !!s.openReports?.has(r.week);
  const deltaPill = (now: number, before: number | null) => {
    if (!before) return "";
    const pct = Math.round(((now - before) / before) * 100);
    return ` <span class="pill ${now >= before ? "ok" : "warn"}">${now >= before ? "+" : ""}${pct}%</span>`;
  };
  const partial = st.dataSince && st.dataSince > st.from;
  const rvCard = (cls: string, title: string, items?: string[]) =>
    items?.length ? `<div class="rv-card ${cls}"><h4>${title}</h4><ul class="rv">${items.map((x) => `<li>${esc(x)}</li>`).join("")}</ul></div>` : "";
  const gained = st.platforms.reduce((n, p) => n + (p.followersGained ?? 0), 0);
  const totalLikes = st.platforms.reduce((n, p) => n + p.likes, 0);
  const totalComments = st.platforms.reduce((n, p) => n + p.comments, 0);
  const activePlats = st.platforms.filter((p) => p.views > 0 || (p.followers ?? 0) > 0 || (p.followersGained ?? 0) !== 0 || p.likes > 0);
  const plats = [...(s.repShowEmpty || activePlats.length === 0 ? st.platforms : activePlats)].sort(
    (a, b) => b.views - a.views || (b.followers ?? -1) - (a.followers ?? -1),
  );
  const maxViews = Math.max(1, ...plats.map((p) => p.views));
  const maxGain = Math.max(1, ...st.topWorks.map((w) => w.gained));
  const badge = r.week === "recent" ? `<span class="tag on">近 7 天实时复盘</span>` : `<span class="tag">周报</span>`;
  const body = open
    ? `<div class="stat-cards kpis kpis-4">
      <div class="stat-card"><div class="stat-name">新增播放和阅读</div><div class="stat-num">${count(st.totalViews)}</div><div class="stat-delta">${st.totalViewsWeekBefore == null ? "上周无数据" : `上周 ${count(st.totalViewsWeekBefore)}`}${deltaPill(st.totalViews, st.totalViewsWeekBefore)}</div></div>
      <div class="stat-card"><div class="stat-name">净涨粉</div><div class="stat-num">${signed(gained)}</div><div class="stat-delta">${activePlats.length} 个活跃平台</div></div>
      <div class="stat-card"><div class="stat-name">作品发布</div><div class="stat-num">${st.published.videos + st.published.articles}</div><div class="stat-delta">视频 ${st.published.videos} · 图文 ${st.published.articles}</div></div>
      <div class="stat-card"><div class="stat-name">互动与选题</div><div class="stat-num">${count(totalLikes + totalComments)}<small> 互动</small></div><div class="stat-delta">赞 ${count(totalLikes)} · 评 ${count(totalComments)} · 选题完成 ${st.topics.done}</div></div>
    </div>
    ${
      v
        ? `<div class="rv-summary">${esc(v.summary)}</div><div class="rv-cols">${rvCard("ok", "做得好的", v.highlights)}${rvCard("warn", "要注意的", v.concerns)}${rvCard("info", "下周建议", v.next)}</div>`
        : r.adjusted
          ? '<p class="muted"><small>已按当前勾选的平台和修正后的统计口径重算，原文字复盘可能引用旧数据，已隐藏。</small></p>'
          : `<p class="muted"><small>没有生成文字复盘（雷达设置里没选周报用的模型，或模型出错）。</small></p>`
    }
    ${activityWeek(st)}
    <div class="r-split even">
      <div>
        <div class="r-sec-head"><h4>各平台明细 <small class="muted">${plats.length}${!s.repShowEmpty && plats.length < st.platforms.length ? ` / ${st.platforms.length}` : ""} 个</small></h4></div>
        ${plats.some(p => p.playsIncomplete) ? '<p class="muted"><small>微博历史视频播放记录不完整，合计仅含已记录的播放和图文阅读。</small></p>' : ""}
        <div class="stats-scroll scroll-box short" data-scroll="rep-plat-${esc(r.week)}"><table class="stats-table"><thead><tr><th>平台</th><th class="num">新增合计</th><th class="num">上周合计</th><th class="num">涨粉</th><th class="num">粉丝</th></tr></thead><tbody>${plats
          .map((p) => {
            const pct = p.views > 0 ? Math.max(4, Math.round((p.views / maxViews) * 100)) : 0;
            const plays = p.views - p.reads;
            const video = p.playsIncomplete && !plays ? "—" : count(plays);
            const details = p.unsplit ? "暂无分类明细" : `播放 ${video} · 阅读 ${count(p.reads)}`;
            const tip = p.likes || p.comments ? `点赞 ${p.likes} · 评论 ${p.comments}` : "";
            return `<tr title="${esc(tip)}"><td>${esc(p.name)}</td><td class="num"><div>${count(p.views)}${p.playsIncomplete ? "" : deltaPill(p.views, p.viewsWeekBefore)}</div><div class="cell-s muted">${details}</div>${pct ? `<div class="mini-bar"><span style="width:${pct}%"></span></div>` : ""}</td><td class="num muted">${p.viewsWeekBefore == null ? "—" : count(p.viewsWeekBefore)}</td><td class="num ${p.followersGained && p.followersGained > 0 ? "up" : p.followersGained && p.followersGained < 0 ? "down" : ""}">${p.followersGained == null ? "—" : signed(p.followersGained)}</td><td class="num">${p.followers == null ? "—" : count(p.followers)}</td></tr>`;
          })
          .join("")}</tbody></table></div>
      </div>
      <div>
        <div class="r-sec-head"><h4>播放和阅读增长最多 <small class="muted">${st.topWorks.length} 条</small></h4><small class="muted">选题：选中 ${st.topics.picked} · 做完 ${st.topics.done} · 排除 ${st.topics.dismissed}</small></div>
        ${
          st.topWorks.length
            ? `<div class="scroll-box short" data-scroll="rep-top-${esc(r.week)}"><ol class="top-works">${st.topWorks
                .map((w, i) => {
                  const pct = Math.max(6, Math.round((w.gained / maxGain) * 100));
                  return `<li><span class="rank ${i < 3 ? `top${i + 1}` : ""}">${i + 1}</span><div class="tw-body"><div class="tw-row"><span class="tw-kind ${w.video ? "video" : "article"}">${w.video ? "视频" : "图文"}</span><span class="tw-t">${esc(w.title)}</span><span class="tw-num">+${count(w.gained)}</span></div><div class="tw-sub"><div class="mini-bar"><span style="width:${pct}%"></span></div><small class="muted">累计 ${count(w.views)}</small></div></div></li>`;
                })
                .join("")}</ol></div>`
            : `<p class="muted"><small>本周暂无播放或阅读增长记录。</small></p>`
        }
      </div>
    </div>`
    : `<div class="rep-brief"><span class="pill">新增播放和阅读 ${count(st.totalViews)}</span><span class="pill ${gained > 0 ? "ok" : ""}">涨粉 ${signed(gained)}</span><span class="pill">发布 ${st.published.videos + st.published.articles} 篇</span>${v?.summary ? `<span class="muted rep-one">${esc(v.summary)}</span>` : ""}</div>`;
  return `<div class="section report">
    <div class="r-sec-head">
      <div class="row">${badge}<h3>${md(st.from)}–${md(st.until)} <small class="muted">${partial ? `数据从 ${md(st.dataSince!)} 起 · ` : ""}生成于 ${esc(when(r.createdAt))}</small></h3></div>
      <button class="ghost sm" data-rtogrep="${esc(r.week)}">${open ? "收起" : "展开"}</button>
    </div>
    ${body}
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
    if (s.tab === "words" && (await wordsClick(target))) return true;
    if (d.ract === "toggle-tags") {
      s.tagsOpen = !s.tagsOpen;
    } else if (d.rtab) {
      collect();
      collectWords();
      s.tab = d.rtab as typeof s.tab;
      if (s.tab === "words") {
        host.render();
        await loadWords();
      }
    } else if (d.rform !== undefined) {
      s.form = d.rform;
      s.shown = 20;
    } else if (d.rexp) {
      const id = Number(d.rexp);
      if (s.expanded.has(id)) s.expanded.delete(id);
      else s.expanded.add(id);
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
    } else if (d.ract === "reset-tags") {
      collect();
      s.draft!.tags = [];
    } else if (d.ract === "compact") {
      s.compact = !s.compact;
      localStorage.setItem("radar.compact", s.compact ? "1" : "0");
    } else if (d.ract === "toggle-digest") {
      s.digestOpen = !s.digestOpen;
    } else if (d.ract === "toggle-rest") {
      s.restOpen = !s.restOpen;
    } else if (d.ract === "toggle-picked") {
      s.pickedOpen = !s.pickedOpen;
    } else if (d.ract === "toggle-done") {
      s.doneOpen = !s.doneOpen;
    } else if (d.ract === "toggle-dismissed") {
      s.dismissedOpen = !s.dismissedOpen;
    } else if (d.rtogrep) {
      s.openReports ??= new Set();
      if (s.openReports.has(d.rtogrep)) s.openReports.delete(d.rtogrep);
      else s.openReports.add(d.rtogrep);
    } else if (d.ract === "toggle-all-reports") {
      const reps = s.reports ?? [];
      const allOpen = reps.length > 0 && reps.every((r) => s.openReports?.has(r.week));
      s.openReports = allOpen ? new Set() : new Set(reps.map((r) => r.week));
    } else if (d.ract === "toggle-rep-empty") {
      s.repShowEmpty = !s.repShowEmpty;
    } else if (d.ract === "clear-dismissed") {
      const n0 = s.info?.dismissed?.length ?? 0;
      if (!n0) return true;
      const ok = await host.ask(`彻底清空「已忽略」里的 ${n0} 条选题？清空后无法再撤销恢复（已抓取过的报道不会重复打分）。`, {
        title: "清空已忽略",
        ok: `清空（${n0}）`,
        danger: true,
      });
      if (!ok) return true;
      (target as HTMLButtonElement).disabled = true;
      const n = await Radar.clearDismissed();
      s.info = await Radar.info();
      s.dismissedOpen = false;
      host.toast(`已清空 ${n} 条已忽略选题`);
    } else if (d.ract === "reset-filter") {
      s.form = "";
      s.query = "";
      s.hideDone = true;
      s.minScore = 0;
      s.hours = 0;
      s.region = "";
      s.primaryOnly = false;
      s.multiOnly = false;
      s.shown = 20;
    } else if (d.ract === "unpick-all") {
      const list = s.info?.picked ?? [];
      if (!list.length) return true;
      const ok = await host.ask(`撤销「已选待做」里的全部 ${list.length} 条待做安排？未制作的部分会回到候选列表。`, {
        title: "一键撤销",
        ok: `全部撤销（${list.length}）`,
      });
      if (!ok) return true;
      (target as HTMLButtonElement).disabled = true;
      const n = await Radar.unpickMany(list.map((t) => t.id));
      s.info = await Radar.info();
      host.toast(`已撤销 ${n} 条待做`);
    } else if (d.ract === "pick-digest" || d.ract === "pick-rest") {
      if (!s.info) return true;
      const list = d.ract === "pick-digest" ? filteredDigest(s.info) : filteredRest(s.info);
      if (!list.length) return true;
      const counts = PICKS.map((p) => [p, list.filter((t) => t.form === p).length] as const)
        .filter(([, n]) => n > 0)
        .map(([p, n]) => `${p} ${n} 条`)
        .join("、");
      const label = d.ract === "pick-digest" ? "今日选题" : "全部候选";
      const ok = await host.ask(`按各自建议形式（${counts}），把「${label}」当前显示的 ${list.length} 条全部加入「已选待做」？`, {
        title: "一键都要",
        ok: `全部加入（${list.length}）`,
      });
      if (!ok) return true;
      (target as HTMLButtonElement).disabled = true;
      const n = await Radar.pickMany(list.map((t) => t.id), "");
      s.info = await Radar.info();
      host.toast(`已将 ${n} 条加入待做`);
    } else if (d.ract === "dismiss-rest") {
      if (!s.info) return true;
      const ids = filteredRest(s.info).map((t) => t.id);
      if (!ids.length) return true;
      const ok = await host.ask(`把「全部候选」当前筛选出的 ${ids.length} 条选题全部标为「不要」？`, {
        title: "一键不要",
        ok: `全部不要（${ids.length}）`,
        danger: true,
      });
      if (!ok) return true;
      (target as HTMLButtonElement).disabled = true;
      const n = await Radar.dismissMany(ids);
      s.info = await Radar.info();
      host.toast(`已将 ${n} 条候选标为不要`);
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
  if (s.tab === "words" && wordsInput(e)) return true;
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
    s.shown = 20;
    host.render();
    return true;
  }
  if (t.id === "r-primary") {
    s.primaryOnly = t.checked;
    s.shown = 20;
    host.render();
    return true;
  }
  if (t.id === "r-multi") {
    s.multiOnly = t.checked;
    s.shown = 20;
    host.render();
    return true;
  }
  if (t.id === "r-minscore") {
    s.minScore = Number(t.value) || 0;
    s.shown = 20;
    host.render();
    return true;
  }
  if (t.id === "r-hours") {
    s.hours = Number(t.value) || 0;
    s.shown = 20;
    host.render();
    return true;
  }
  if (t.id === "r-region") {
    s.region = t.value;
    s.shown = 20;
    host.render();
    return true;
  }
  if (t.id === "r-sort") {
    s.sort = t.value as typeof s.sort;
    s.shown = 20;
    host.render();
    return true;
  }
  return false;
}
