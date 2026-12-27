// The 数据 view: KPIs, daily views bar chart, platform follower cards and
// 60-day works table, with in-place progress updates during background reads.
import { count, days, drawBars, signed, spark } from "./chart";
import { Data } from "./mygo";
import type { StatsInfo, StatsProgressInfo, Work } from "./mygo";
import { renderStatsBadge, state, triggerRender, view } from "./state";
import { esc, timeText, whenText } from "./util";

export async function refreshStats() {
  state.stats = await Data.info();
  if (state.view === "data" || state.view === "settings") triggerRender();
  renderStatsBadge();
}

type Group = StatsInfo["groups"][number];

const views = (r: Group) => Object.values(r.works).reduce((n, w) => n + w.metrics.views, 0);

// firstDay sums the views a day after publishing, of the works read then.
const firstDay = (r: Group) => {
  const marks = Object.values(r.works).flatMap((w) => (w.marks?.["1d"] ? [w.marks["1d"].views] : []));
  return marks.length ? marks.reduce((a, b) => a + b, 0) : undefined;
};

function workCell(w?: Work) {
  if (!w) return `<td class="num muted">—</td>`;
  if (w.viewsPending) return '<td class="num muted" title="旧记录只有微博帖阅读数，重读后显示视频播放量">待重读</td>';
  const metric = w.kind === "article" ? "阅读" : "播放";
  const m = w.metrics;
  const tip = [`${metric} ${m.views}`, `点赞 ${m.likes}`, `评论 ${m.comments}`, `分享 ${m.shares}`, `收藏 ${m.favorites}`];
  const marks: [string, string][] = [
    ["1d", "首日"],
    ["3d", "3 天"],
    ["7d", "7 天"],
    ["30d", "30 天"],
  ];
  for (const [k, label] of marks) {
    const v = w.marks?.[k];
    if (v) tip.push(`${label}${metric} ${v.views}`);
  }
  tip.push(`读取于 ${timeText(w.checkedAt)}`);
  return `<td class="num" title="${esc(tip.join("\n"))}"><div class="cell-v">${count(m.views)}</div>${m.likes ? `<div class="cell-s muted">♥ ${count(m.likes)}</div>` : ""}</td>`;
}

function followerDelta(f: StatsInfo["platforms"][number]["followers"]) {
  const now = f.at(-1);
  // The change since the count about a week before the latest.
  const weekAgo = now && [...f].reverse().find((d) => Date.parse(now.date) - Date.parse(d.date) >= 7 * 864e5);
  const base = weekAgo ?? f[0];
  return { now, weekAgo, base, delta: now && base && base !== now ? now.count - base.count : undefined };
}

function platformCard(p: StatsInfo["platforms"][number], running: boolean, reading: boolean) {
  const f = p.followers;
  const { now, weekAgo, base, delta } = followerDelta(f);
  const run = p.run;
  const unavailable = p.id === "dayu" && !now && !run.error && run.works > 0;
  const hasRun = !!run.at && new Date(run.at).getFullYear() >= 2000;
  const dotCls = reading ? "info" : !hasRun ? "idle" : run.error ? "bad" : "ok";
  const status = reading
    ? `<span class="pill info">读取中…</span>`
    : !hasRun
      ? `<span class="muted">还没读取</span>`
      : run.error
        ? `<span class="pill bad" title="${esc(run.error)}">读取失败</span> <small class="muted">${esc(whenText(run.at))}</small>`
        : `<small class="muted">${esc(whenText(run.at))} · ${run.works} 条</small>`;
  return `<div class="stat-card${reading ? " reading" : ""}">
    <div class="stat-head"><span class="dot ${dotCls}"></span><span class="stat-name">${esc(p.name)}</span></div>
    <div class="stat-num">${now ? count(now.count) : "—"}<small> ${unavailable ? "平台暂未提供粉丝数" : "粉丝"}</small>${spark(f, p.name)}</div>
    <div class="stat-delta ${delta && delta > 0 ? "up" : delta && delta < 0 ? "down" : ""}">${delta === undefined ? "&nbsp;" : `${delta >= 0 ? "+" : ""}${delta} <small class="muted">${weekAgo ? "近 7 天" : `自 ${base!.date.slice(5)}`}</small>`}</div>
    <div class="stat-run"><span>${status}</span><button class="link" data-collect-one="${p.id}" ${running ? "disabled" : ""} title="单独重新读取${esc(p.name)}数据">重读</button></div>
  </div>`;
}

export function statsTableMarkup(info: StatsInfo) {
  const kind = state.kind;
  const q = state.statsQuery.trim().toLowerCase();
  const cut = state.statsDays ? Date.now() - state.statsDays * 864e5 : 0;
  const rows = info.groups
    .filter((r) => r.kind === kind && (!cut || Date.parse(r.publishedAt) >= cut) && (!q || r.title.toLowerCase().includes(q)))
    .sort((a, b) => (state.statsSort === "views" ? views(b) - views(a) : b.publishedAt.localeCompare(a.publishedAt)));
  let cols = info.platforms.filter((p) => state.accounts.find((a) => a.id === p.id)?.kinds.includes(kind));
  if (state.statsHideEmpty && rows.length > 0) {
    const shown = cols.filter((p) => rows.some((r) => !!r.works[p.id]));
    if (shown.length > 0) cols = shown;
  }
  if (rows.length === 0) {
    return info.groups.some((r) => r.kind === kind)
      ? `<div class="empty"><strong>没有符合筛选的作品</strong></div>`
      : `<div class="empty"><strong>还没有${kind === "video" ? "视频" : "文章"}数据</strong><span>定时发布跑完后会自动读取，也可以点右上角「立即读取」</span></div>`;
  }
  const maxViews = Math.max(1, ...rows.map(views));
  return `<table class="stats-table"><thead><tr><th>作品</th><th>发布</th><th class="num">${kind === "article" ? "总阅读" : "总播放"}</th><th class="num" title="发布一天后各平台的播放或阅读合计（只算那时读到过的）">首日</th>${cols
    .map((p) => `<th class="num">${esc(p.name)}</th>`)
    .join("")}</tr></thead><tbody>${rows
    .map((r) => {
      const total = views(r);
      const pct = total > 0 ? Math.max(4, Math.round((total / maxViews) * 100)) : 0;
      const titleCell = r.materialId
        ? `<button class="link work-title" data-open="${r.materialId}" title="${esc(r.title)}（点击在素材库打开）">${esc(r.title)}</button>`
        : `<span class="work-title" title="${esc(r.title)}">${esc(r.title)}</span>`;
      return `<tr><td>${titleCell}</td>
      <td class="muted nowrap"><small>${esc(whenText(r.publishedAt))}</small></td>
      <td class="num"><strong>${count(total)}</strong>${pct ? `<div class="mini-bar"><span style="width:${pct}%"></span></div>` : ""}</td>
      <td class="num">${firstDay(r) === undefined ? `<span class="muted">—</span>` : count(firstDay(r)!)}</td>
      ${cols.map((p) => workCell(r.works[p.id])).join("")}</tr>`;
    })
    .join("")}</tbody></table>`;
}

function dataHeadInner(info: StatsInfo | null) {
  const failedCount = info?.platforms.filter((p) => !p.run.at || new Date(p.run.at).getFullYear() < 2000 || !!p.run.error).length ?? 0;
  return `<h2>数据</h2>
      <span class="muted"><small>${
        info?.running ? `正在读取${info.platform ? `：${esc(info.platform)}` : ""}…` : info && new Date(info.lastRun).getFullYear() > 2000 ? `上次读取 ${esc(whenText(info.lastRun))}` : ""
      }</small></span>
      ${info?.running ? `<button class="ghost danger" data-act="cancel-collect">取消读取</button>` : ""}
      ${failedCount && !info?.running ? `<button class="ghost" data-act="collect-failed" title="只重新读取失败或还没读取过的平台">补读失败/未读（${failedCount}）</button>` : ""}
      <button data-act="collect" ${info?.running ? "disabled" : ""} title="打开自动化浏览器，并发读取各平台的作品数据和粉丝数">立即读取</button>`;
}

function sortedPlatformCards(info: StatsInfo) {
  const active = new Set(info.active ?? []);
  const hasData = (p: StatsInfo["platforms"][number]) => (p.followers.at(-1)?.count ?? 0) > 0 || p.run.works > 0 || !!p.run.error || active.has(p.id);
  const rank = (p: StatsInfo["platforms"][number]) => (active.has(p.id) ? 3 : (p.followers.at(-1)?.count ?? 0) > 0 || p.run.works > 0 ? 2 : p.run.error ? 1 : 0);
  const cards = [...(state.dataHideIdle ? info.platforms.filter(hasData) : info.platforms)].sort(
    (a, b) => rank(b) - rank(a) || (b.followers.at(-1)?.count ?? -1) - (a.followers.at(-1)?.count ?? -1),
  );
  return { cards, active };
}

function cardsTitleInner(info: StatsInfo, countShown: number) {
  const failedP = info.platforms.filter((p) => !!p.run.error).length;
  return `各平台概览 <small class="muted">${countShown}${countShown < info.platforms.length ? ` / ${info.platforms.length}` : ""} 个平台${failedP ? ` · ${failedP} 个失败` : ""}</small>`;
}

export function renderData() {
  const info = state.stats;
  const kind = state.kind;
  const head = `<div class="view-head" id="data-head">${dataHeadInner(info)}</div>`;
  if (!info) return void (view.innerHTML = head);
  if (!info.platforms.length) {
    view.innerHTML = '<div class="view-head"><h2>数据</h2></div><div class="empty"><strong>定时任务里还没有勾选可读取数据的平台</strong></div>';
    return;
  }
  const { cards, active } = sortedPlatformCards(info);
  const n = (k: string) => info.groups.filter((r) => r.kind === k).length;
  const tab = (k: string, label: string) =>
    `<button class="${kind === k ? "active" : ""}" data-act="kind" data-kind="${k}">${label} <small>${n(k)}</small></button>`;
  const sortBtn = (s: string, label: string) => `<button class="${state.statsSort === s ? "active" : ""}" data-stats-sort="${s}">${label}</button>`;
  view.innerHTML = `${head}
    <div class="view-body">
      ${dailySection(info)}
      <div class="section">
        <div class="r-sec-head">
          <h3 id="data-cards-title">${cardsTitleInner(info, cards.length)}</h3>
          <div class="row">
            <button class="ghost sm" data-act="toggle-data-idle">${state.dataHideIdle ? "显示全部平台" : "只看有数据"}</button>
            <button class="ghost sm" data-act="toggle-data-cards">${state.dataCardsOpen ? "收起" : "展开"}</button>
          </div>
        </div>
        ${
          state.dataCardsOpen
            ? `<div class="scroll-box" data-scroll="data-cards"><div class="stat-cards" id="data-cards-grid">${cards.map((p) => platformCard(p, info.running, active.has(p.id))).join("")}</div></div>`
            : `<p class="muted"><small>已收起 ${cards.length} 个平台卡片，点「展开」查看各平台粉丝与读取状态。</small></p>`
        }
        ${info.auto ? "" : `<div class="muted"><small>自动读取已在设置里关闭，只在点「立即读取」时读。</small></div>`}
      </div>
      <div class="section">
        <div class="r-sec-head">
          <h3>作品数据 <small class="muted">近 60 天，${info.groups.length} 条</small></h3>
          <button class="ghost sm" data-act="toggle-data-works">${state.dataWorksOpen ? "收起" : "展开"}</button>
        </div>
        ${
          state.dataWorksOpen
            ? `<div class="data-bar">
                <div class="kind-tabs inline">${tab("video", "视频")}${tab("article", "文章")}</div>
                <input id="stats-search" type="search" placeholder="搜索作品标题" value="${esc(state.statsQuery)}">
                <select id="stats-days" title="按发布时间筛选">
                  <option value="0" ${state.statsDays === 0 ? "selected" : ""}>近 60 天</option>
                  <option value="30" ${state.statsDays === 30 ? "selected" : ""}>近 30 天</option>
                  <option value="7" ${state.statsDays === 7 ? "selected" : ""}>近 7 天</option>
                </select>
                <label class="r-check"><input id="stats-hide-empty" type="checkbox" ${state.statsHideEmpty ? "checked" : ""}> 隐藏空列</label>
                <div class="segmented">${sortBtn("time", "按发布时间")}${sortBtn("views", "按总播放")}</div>
              </div>
              <div class="stats-scroll scroll-box" data-scroll="data-works" id="stats-table-wrap">${statsTableMarkup(info)}</div>
              <div class="muted"><small>数字是播放（文章是阅读），鼠标移到格子上看点赞、评论、分享、收藏和各时间点的播放。</small></div>`
            : `<p class="muted"><small>已收起，点「展开」查看作品播放明细。</small></p>`
        }
      </div>
    </div>`;
}

// patchStatsProgress applies lightweight platform read progress in place,
// leaving the daily chart and 60-day works table undisturbed.
export function patchStatsProgress(p: StatsProgressInfo) {
  if (!state.stats) return;
  state.stats.running = p.running;
  state.stats.platform = p.platform;
  state.stats.active = p.active;
  if (p.updated) {
    const i = state.stats.platforms.findIndex((x) => x.id === p.updated!.id);
    if (i >= 0) state.stats.platforms[i] = p.updated;
  }
  renderStatsBadge();
  if (state.view !== "data") return;
  const head = document.getElementById("data-head");
  if (head) head.innerHTML = dataHeadInner(state.stats);
  const { cards, active } = sortedPlatformCards(state.stats);
  const title = document.getElementById("data-cards-title");
  if (title) title.innerHTML = cardsTitleInner(state.stats, cards.length);
  const grid = document.getElementById("data-cards-grid");
  if (grid) grid.innerHTML = cards.map((c) => platformCard(c, state.stats!.running, active.has(c.id))).join("");
}

// dailySection is the KPIs and the chart of each day's new views.
function dailySection(info: StatsInfo) {
  const month = days(info.daily ?? {}, 30);
  const yesterday = month.at(-2)!;
  const dayBefore = month.at(-3)!;
  const week = month.slice(-7).reduce((t, d) => t + d.views, 0);
  const prevWeek = month.slice(-14, -7).reduce((t, d) => t + d.views, 0);
  const monthViews = month.reduce((t, d) => t + d.views, 0);
  const any = month.some((d) => d.views > 0);
  const fans = info.platforms.reduce((n, p) => n + (p.followers.at(-1)?.count ?? 0), 0);
  const fansDelta = info.platforms.reduce((n, p) => n + (followerDelta(p.followers).delta ?? 0), 0);
  const peak = month.reduce((best, d) => (d.views > best.views ? d : best), month[0]!);
  const avg = Math.round(monthViews / month.length);
  const deltaPill = (now: number, before: number) => {
    if (!before) return "";
    const pct = Math.round(((now - before) / before) * 100);
    return ` <span class="pill ${now >= before ? "ok" : "warn"}">${now >= before ? "+" : ""}${pct}%</span>`;
  };
  return `<div class="section">
    <div class="stat-cards kpis kpis-4">
      <div class="stat-card"><div class="stat-name">总粉丝</div><div class="stat-num">${count(fans)}</div><div class="stat-delta ${fansDelta > 0 ? "up" : fansDelta < 0 ? "down" : ""}">${fansDelta ? `近 7 天 ${signed(fansDelta)}` : `${info.platforms.length} 个平台`}</div></div>
      <div class="stat-card"><div class="stat-name">昨日新增播放和阅读</div><div class="stat-num">${any ? count(yesterday.views) : "—"}</div><div class="stat-delta">${esc(yesterday.date.slice(5))}${any ? deltaPill(yesterday.views, dayBefore.views) : ""}</div></div>
      <div class="stat-card"><div class="stat-name">近 7 天新增播放和阅读</div><div class="stat-num">${any ? count(week) : "—"}</div><div class="stat-delta">含今天${any ? deltaPill(week, prevWeek) : ""}</div></div>
      <div class="stat-card"><div class="stat-name">近 30 天累计</div><div class="stat-num">${any ? count(monthViews) : "—"}</div><div class="stat-delta">${any ? `日均 ${count(avg)}` : `共 ${info.groups.length} 篇`}</div></div>
    </div>
    <div class="r-sec-head">
      <h3>每日新增播放和阅读 <small class="muted">近 30 天，定时任务勾选的平台${any ? ` · 峰值 ${Number(peak.date.slice(5, 7))}/${Number(peak.date.slice(8, 10))}（${count(peak.views)}）` : ""}</small></h3>
      <button class="ghost sm" data-act="toggle-data-daily">${state.dataDailyOpen ? "收起" : "展开"}</button>
    </div>
    ${
      !state.dataDailyOpen
        ? `<p class="muted"><small>图表已收起，点「展开」查看。</small></p>`
        : any
          ? `<div class="chart" id="daily-chart"></div>`
          : `<p class="muted"><small>每次读取后和上一次比，算出各作品新增的播放和阅读；读取两次以上就有了。</small></p>`
    }
  </div>`;
}

// drawDaily draws the chart once the page is in place.
export function drawDaily() {
  const box = document.querySelector<HTMLElement>("#daily-chart");
  if (box && state.stats) drawBars(box, days(state.stats.daily ?? {}, 30), Object.fromEntries(state.stats.platforms.map((p) => [p.id, p.name])));
}
