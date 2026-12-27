// The 数据 page's charts: each day's new views as bars (hover or click for
// the platforms), and a platform's followers as a small line.
import { esc } from "./util";

// count shows a count the way the platforms do: 1.2万 past ten thousand.
export const count = (n: number) => (n >= 10000 ? `${(n / 10000).toFixed(n >= 100000 ? 0 : 1)}万` : String(n ?? 0));
export const signed = (n: number) => (n > 0 ? `+${count(n)}` : n < 0 ? `-${count(-n)}` : "0");
const md = (date: string) => `${Number(date.slice(5, 7))}/${Number(date.slice(8, 10))}`;
const ymd = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

export type Day = { date: string; views: number; by: { platform: string; views: number }[] };

// days lists the last n dates, oldest first, with each one's new views in
// all and by platform.
export function days(daily: Record<string, Record<string, { views: number }>>, n: number): Day[] {
  const out: Day[] = [];
  for (let i = n - 1; i >= 0; i--) {
    const date = ymd(new Date(Date.now() - i * 864e5));
    const by = Object.entries(daily).flatMap(([platform, d]) => (d[date] ? [{ platform, views: d[date].views }] : []));
    out.push({ date, views: by.reduce((t, x) => t + x.views, 0), by });
  }
  return out;
}

// niceMax rounds a chart's top up to 1, 2 or 5 times a power of ten.
function niceMax(v: number) {
  if (v <= 0) return 1;
  const p = 10 ** Math.floor(Math.log10(v));
  return [1, 2, 5, 10].map((m) => m * p).find((m) => m >= v)!;
}

// drawBars draws the days into box, with a line above telling a day's
// platforms.
export function drawBars(box: HTMLElement, month: Day[], names: Record<string, string>) {
  const W = Math.max(box.clientWidth, 280);
  const H = 180;
  const left = 40;
  const bottom = 20;
  const top = 8;
  const max = niceMax(Math.max(...month.map((d) => d.views)));
  const band = (W - left) / month.length;
  const bw = Math.max(Math.min(band - 2, 22), 2);
  const y = (v: number) => top + (H - top - bottom) * (1 - v / max);
  const r = Math.min(4, bw / 2);
  const bar = (x: number, v: number) => {
    const y0 = H - bottom;
    const y1 = y(v);
    if (v <= 0) return "";
    const rr = Math.min(r, y0 - y1);
    return `M${x},${y0} L${x},${y1 + rr} Q${x},${y1} ${x + rr},${y1} L${x + bw - rr},${y1} Q${x + bw},${y1} ${x + bw},${y1 + rr} L${x + bw},${y0} Z`;
  };
  const step = Math.max(1, Math.floor((month.length - 1) / 5));
  const labels = [...new Set([...Array.from({ length: 6 }, (_, k) => Math.min(month.length - 1, k * step)), month.length - 1])];
  box.innerHTML = `<svg class="bars" viewBox="0 0 ${W} ${H}" role="img" aria-label="近 30 天每日新增播放和阅读">
    <defs>
      <linearGradient id="bar-grad" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0%" stop-color="var(--accent)" stop-opacity="0.95"/>
        <stop offset="100%" stop-color="var(--accent)" stop-opacity="0.52"/>
      </linearGradient>
    </defs>
    ${[0, max / 2, max].map((t) => `<line class="grid${t === 0 ? " base" : ""}" x1="${left}" x2="${W}" y1="${y(t)}" y2="${y(t)}"/><text class="axis" x="${left - 6}" y="${y(t) + 4}" text-anchor="end">${count(t)}</text>`).join("")}
    ${month
      .map((d, i) => `<g class="col" data-i="${i}"><rect class="hit" x="${left + i * band}" y="${top}" width="${band}" height="${H - top}"/><path class="bar" d="${bar(left + i * band + (band - bw) / 2, d.views)}"/></g>`)
      .join("")}
    ${labels.map((i) => `<text class="axis" x="${left + i * band + band / 2}" y="${H - 4}" text-anchor="middle">${md(month[i]!.date)}</text>`).join("")}
  </svg>`;
  box.insertAdjacentHTML("afterbegin", `<div class="chart-detail"></div>`);
  const detail = box.querySelector<HTMLElement>(".chart-detail")!;
  const cols = [...box.querySelectorAll<SVGGElement>(".col")];
  // The line above the bars tells a day's platforms, so nothing covers the
  // chart or the page below it: the hovered day, else the clicked one, else
  // the last day with views.
  let pinned = month.length - 1;
  while (pinned > 0 && month[pinned]!.views <= 0) pinned--;
  const tell = (i: number, hovering: boolean) => {
    cols.forEach((c, k) => c.classList.toggle("dim", hovering && k !== i));
    cols.forEach((c, k) => c.classList.toggle("on", k === i));
    const d = month[i];
    if (!d) return void (detail.innerHTML = "");
    const by = d.by.filter((x) => x.views > 0).sort((a, b) => b.views - a.views);
    detail.innerHTML = `<b>${md(d.date)} 新增播放和阅读 ${count(d.views)}</b>${by
      .map((x) => `<span class="chip-sm">${esc(names[x.platform] ?? x.platform)} <b>${count(x.views)}</b></span>`)
      .join("")}${by.length ? "" : `<span class="muted">没有新增</span>`}`;
  };
  const at = (e: Event) => (e.target as Element).closest<SVGGElement>(".col");
  const svg = box.querySelector("svg")!;
  svg.addEventListener("pointermove", (e) => {
    const g = at(e);
    if (g) tell(Number(g.dataset.i), true);
  });
  svg.addEventListener("pointerleave", () => tell(pinned, false));
  svg.addEventListener("click", (e) => {
    const g = at(e);
    if (g) pinned = Number(g.dataset.i);
  });
  tell(pinned, false);
}

// spark draws a platform's followers as a small line, its last count marked.
export function spark(series: { date: string; count: number }[], name: string) {
  const w = 80;
  const h = 28;
  const pad = 4;
  if (series.length < 2) return `<svg class="spark" viewBox="0 0 ${w} ${h}" aria-hidden="true"></svg>`;
  const vals = series.map((d) => d.count);
  const lo = Math.min(...vals);
  const hi = Math.max(...vals);
  const x = (i: number) => pad + (i * (w - 2 * pad)) / (series.length - 1);
  const y = (v: number) => (hi === lo ? h / 2 : h - pad - ((v - lo) * (h - 2 * pad)) / (hi - lo));
  const pts = series.map((d, i) => `${x(i).toFixed(1)},${y(d.count).toFixed(1)}`);
  const label = `${name}粉丝：${md(series[0]!.date)} ${series[0]!.count}，${md(series.at(-1)!.date)} ${series.at(-1)!.count}`;
  return `<svg class="spark" viewBox="0 0 ${w} ${h}" role="img" aria-label="${esc(label)}"><title>${esc(label)}</title>
    <path class="area" d="M${pts[0]} L${pts.join(" L")} L${x(series.length - 1)},${h} L${x(0)},${h} Z"/>
    <polyline class="line" points="${pts.join(" ")}"/>
    <circle class="end" cx="${x(series.length - 1)}" cy="${y(vals.at(-1)!)}" r="3.5"/></svg>`;
}
