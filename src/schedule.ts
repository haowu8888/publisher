// The 定时发布 view, pending queue ordering and drag-and-drop reordering.
import { Library, Scheduler } from "./mygo";
import type { PendingMaterial, ScheduleInfo } from "./mygo";
import { attempt, platformName, renderBadge, state, triggerRender, view } from "./state";
import { $, esc, kindLabel, moveButton, statements, timeText, whenText } from "./util";

export function renderSchedule() {
  const info = state.schedule;
  if (!info) return;
  const sc = info.schedule;
  // Drawn again after every run and save; the pending list keeps its
  // place while it shows the same kind (render keeps the page's).
  const old = document.querySelector<HTMLElement>("ol.pending");
  const top = old?.dataset.kind === state.kind ? old.scrollTop : 0;
  const kinds: [string, string][] = [
    ["video", "视频发布到"],
    ["article", "文章发布到"],
  ];
  const limits = state.settings?.settings.dailyLimits ?? {};
  const usedMap = info.dailyUsed ?? state.dailyUsed;
  const limitPill = (id: string) => {
    const cap = limits[id] ?? 0;
    if (cap <= 0) return "";
    const used = usedMap[id] ?? 0;
    return `<span class="pill ${used >= cap ? "warn" : ""}" title="每日发布上限 ${cap} 条（视频和文章合计），今日已用 ${used} 条">限 ${used}/${cap}</span>`;
  };
  const checkedLimited = state.accounts.filter(
    (a) => (limits[a.id] ?? 0) > 0 && kinds.some(([k]) => sc.platforms?.[k]?.includes(a.id)),
  );
  const limitNote = checkedLimited.length
    ? `<div class="muted"><small>已启用每日上限（视频和文章合计）：${checkedLimited
        .map((a) => `${esc(a.name)} ${usedMap[a.id] ?? 0}/${limits[a.id]}`)
        .join("、")}，达到上限后定时发布自动跳过；<button class="link" data-act="open-daily-limits">修改上限</button></small></div>`
    : `<div class="muted"><small>部分平台有每日发文上限（如企鹅号），可在 <button class="link" data-act="open-daily-limits">设置 → 各平台每日发布上限</button> 中配置，达到上限后定时发布自动跳过。</small></div>`;
  const notes = state.accounts
    .filter((a) => kinds.some(([k]) => sc.platforms?.[k]?.includes(a.id)))
    .flatMap((a) => [a.autoNote, a.loginNote].filter(Boolean).map((n) => `<div class="muted"><small>${esc(a.name)}：${esc(n!)}</small></div>`))
    .join("");
  view.innerHTML = `
    <div class="view-head"><h2>定时发布</h2></div>
    <div class="view-body">
      <div class="notice">到点后，把素材库里<strong>还没发布过</strong>的素材按导入顺序（先导入的先发，可在下面的列表里调整）<strong>全自动</strong>发布。视频和文章各自按自己的时间发。每个素材只会被定时发一次，失败的请在任务页重试。同步文件夹里的新文件要先同步进素材库，或在设置里打开「定时发布前自动同步文件夹」。需要本应用保持打开（可以最小化）；电脑睡眠错过 10 分钟以上的那次会跳过。</div>
      <div class="section" id="sched-form">
        <label class="switch"><input type="checkbox" id="s-enabled" ${sc.enabled ? "checked" : ""} /> 启用定时发布</label>
        ${kinds
          .map(
            ([k, label]) => `<div class="sched-kind"><h3>${kindLabel(k)}</h3>
              <div class="field"><label>每天发布时间</label>
                <input type="text" data-times="${k}" value="${esc((sc.kindTimes?.[k] ?? []).join("，"))}" placeholder="如：12:00，20:00" />
                <small class="muted">24 小时制，多个时间用逗号（中英文都行）、顿号或空格隔开，例如：9:30，12:00，20:00</small></div>
              <div class="field"><label>每次发布</label>
                <div class="row"><input type="number" data-per="${k}" min="1" max="20" value="${sc.kindPerRun?.[k] || 1}" class="num" /> <span>个${kindLabel(k)}（每个发到下面勾选的全部平台）</span></div></div>
              <div class="field"><label>${label}</label><div class="platforms">${state.accounts
                .filter((a) => a.kinds.includes(k) && a.ready)
                .map(
                  (a) => `<label class="plat"><input type="checkbox" data-kind="${k}" value="${a.id}" ${sc.platforms?.[k]?.includes(a.id) ? "checked" : ""} />
                  <span class="name">${esc(a.name)}</span>${a.loggedIn ? `<span class="pill ok">已登录</span>` : `<span class="pill warn">未登录</span>`}${limitPill(a.id)}</label>`,
                )
                .join("")}</div>
                <small class="muted">都不勾就不定时发${kindLabel(k)}</small></div></div>`,
          )
          .join("")}
        <div class="field"><label>B站创作声明（素材里没选时使用）</label>
          <select id="s-statement">${["", ...statements]
            .map((o) => `<option value="${o}" ${o === (sc.statement ?? "") ? "selected" : ""}>${o || "不设置（没选声明的视频不发 B站）"}</option>`)
            .join("")}</select></div>
        ${notes}
        ${limitNote}
        <div class="row"><button class="primary" data-act="save-schedule">保存设置</button>
          <button data-act="run-schedule" ${info.pending.length ? "" : "disabled"}>立即发布下一批</button></div>
      </div>
      <div class="section">
        <h3>运行情况</h3>
        ${kinds.map(([k]) => `<div>下次发布${kindLabel(k)}：${nextText(info, k)}</div>`).join("")}
        <div class="muted"><small>上次运行：${sc.lastResult ? `${timeText(sc.lastRun)}，${esc(sc.lastResult)}` : "还没有运行过"}</small></div>
      </div>
      <div class="section" id="pending">${pendingSection(info)}</div>
    </div>`;
  const list = view.querySelector<HTMLElement>("ol.pending");
  if (list) list.scrollTop = top;
}

function nextText(info: ScheduleInfo, k: string) {
  if (!info.schedule.enabled) return "未启用";
  const t = info.next?.[k];
  return t && !t.startsWith("0001") ? timeText(t) : "不发";
}

// pendingSection lists the materials waiting for the schedule, one kind at
// a time as the library does, in the batches the coming runs take them in.
export function pendingSection(info: ScheduleInfo) {
  const per = info.schedule.kindPerRun?.[state.kind] || 1;
  const count = (k: string) => info.pending.filter((p) => p.kind === k).length;
  const list = info.pending.filter((p) => p.kind === state.kind);
  const tab = (k: string, label: string) =>
    `<button class="${state.kind === k ? "active" : ""}" data-act="kind" data-kind="${k}">${label} <small>${count(k)}</small></button>`;
  const off = !info.next?.[state.kind] || info.next[state.kind]!.startsWith("0001");
  return `
    <div class="row"><h3>待发布素材（${info.pending.length}）</h3>
      <div class="kind-tabs inline">${tab("video", "视频")}${tab("article", "文章")}</div></div>
    ${
      list.length === 0
        ? `<div class="muted">没有待发布的${kindLabel(state.kind)}。导入新素材，或在上面勾选要发布的平台。</div>`
        : `${off ? `<div class="muted"><small>定时发布${info.schedule.enabled ? `没设${kindLabel(state.kind)}的时间` : "未启用"}，下面是启用后的顺序。</small></div>` : ""}
          <ol class="pending scroll" data-kind="${state.kind}">${list.map((p, i) => pendingItem(p, list, i, per)).join("")}</ol>`
    }`;
}

// pendingItem draws one waiting material, list being its kind's, which
// runs take per at a time; the first of each run shows when it is.
function pendingItem(p: PendingMaterial, list: PendingMaterial[], i: number, per: number) {
  const first = i % per === 0;
  const [day, hm] = p.at ? whenText(p.at).split(" ") : [`第 ${Math.floor(i / per) + 1} 批`, ""];
  const meta = [
    p.file && `<span title="${esc(p.file)}">${esc(p.file)}</span>`,
    p.images && `${p.images} 张图`,
    `<span title="${esc(p.platforms.map(platformName).join("、"))}">${p.platforms.length} 个平台</span>`,
    p.words?.length &&
      `<span class="pill ${p.words.some((w) => w.block) ? "bad" : "warn"}" title="${esc(
        p.words.map((w) => `${w.field}「${w.word}」${w.kind}：${w.fix}`).join("\n"),
      )}">${p.words.some((w) => w.block) ? "有违禁词，全自动不发" : `用词提示 ${p.words.length}`}</span>`,
  ].filter(Boolean);
  return `<li class="pend ${first && i > 0 ? "run" : ""}" draggable="true" data-drag="${p.id}">
    <span class="grip" title="拖动调整顺序">⋮⋮</span>
    <span class="when ${i < per ? "next" : ""}">${first ? `${esc(day!)}<b>${esc(hm ?? "")}</b>` : ""}</span>
    ${p.cover ? `<img class="thumb" src="${esc(p.cover)}" loading="lazy" alt="" />` : `<span class="thumb kind ${p.kind}">${kindLabel(p.kind)}</span>`}
    <span class="info">
      <button class="link t" data-open="${p.id}" title="在素材库中打开">${esc(p.title || "（无标题）")}</button>
      ${p.summary ? `<span class="sum">${esc(p.summary)}</span>` : ""}
      <span class="meta">${(p.tags ?? [])
        .slice(0, 6)
        .map((t) => `<span class="tag">#${esc(t)}</span>`)
        .join("")}${meta.map((m) => `<span>${m}</span>`).join("")}</span>
    </span>
    <span class="moves">${moveButton(p.id, list[0]?.id, false, i > 0, "置顶", "移到最前，下一批先发")}${moveButton(
      p.id,
      list[i - 1]?.id,
      false,
      i > 0,
      "↑",
      "上移",
    )}${moveButton(p.id, list[i + 1]?.id, true, i < list.length - 1, "↓", "下移")}</span></li>`;
}

// moveMaterial puts the material id just before target in import order,
// or after it, and draws the library or the pending list again.
export async function moveMaterial(id: string, target: string, after: boolean) {
  if (!(await attempt(() => Library.move(id, target, after).then(() => true)))) return;
  // The library and the schedule show the same order.
  state.materials = await Library.list();
  if (state.view === "library") return triggerRender();
  const info = await attempt(() => Scheduler.get());
  if (!info) return;
  state.schedule = info;
  const top = document.querySelector<HTMLElement>("ol.pending")?.scrollTop ?? 0;
  $("#pending").innerHTML = pendingSection(info);
  const list = document.querySelector<HTMLElement>("ol.pending");
  if (list) list.scrollTop = top;
}

export function bindDragDrop(beforeLibraryMove: () => Promise<boolean>) {
  let dragged: HTMLElement | undefined;
  const dropTarget = (e: DragEvent) => {
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-drag]");
    return dragged && el && el !== dragged && el.parentElement === dragged.parentElement ? el : undefined;
  };
  const dropAfter = (e: DragEvent, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    return e.clientY > r.top + r.height / 2;
  };
  const clearDrop = () => document.querySelectorAll(".drop-before, .drop-after").forEach((el) => el.classList.remove("drop-before", "drop-after"));
  view.addEventListener("dragstart", (e) => {
    dragged = (e.target as HTMLElement).closest<HTMLElement>("[data-drag]") ?? undefined;
    if (!dragged) return;
    e.dataTransfer!.effectAllowed = "move";
    e.dataTransfer!.setData("text/plain", dragged.dataset.drag!);
    dragged.classList.add("dragging");
  });
  view.addEventListener("dragover", (e) => {
    const el = dropTarget(e);
    clearDrop();
    if (!el) return;
    e.preventDefault();
    el.classList.add(dropAfter(e, el) ? "drop-after" : "drop-before");
  });
  view.addEventListener("drop", async (e) => {
    const el = dropTarget(e);
    clearDrop();
    if (!el) return;
    e.preventDefault();
    const id = dragged!.dataset.drag!;
    if (state.view === "library" && !(await beforeLibraryMove())) return;
    await moveMaterial(id, el.dataset.drag!, dropAfter(e, el));
  });
  view.addEventListener("dragend", () => {
    clearDrop();
    dragged?.classList.remove("dragging");
    dragged = undefined;
  });
}

export function readSchedule() {
  const sc = state.schedule!.schedule;
  const platforms: Record<string, string[]> = {};
  document.querySelectorAll<HTMLInputElement>("#sched-form input[data-kind]:checked").forEach((cb) => {
    (platforms[cb.dataset.kind!] ??= []).push(cb.value);
  });
  const kindTimes: Record<string, string[]> = {};
  document.querySelectorAll<HTMLInputElement>("#sched-form input[data-times]").forEach((el) => {
    kindTimes[el.dataset.times!] = el.value.split(/[,，、\s]+/).filter(Boolean);
  });
  const kindPerRun: Record<string, number> = {};
  document.querySelectorAll<HTMLInputElement>("#sched-form input[data-per]").forEach((el) => {
    kindPerRun[el.dataset.per!] = Number(el.value) || 0;
  });
  return {
    ...sc,
    enabled: $<HTMLInputElement>("#s-enabled").checked,
    kindTimes,
    kindPerRun,
    platforms,
    statement: $<HTMLSelectElement>("#s-statement").value,
  };
}

export async function refreshSchedule() {
  state.schedule = await Scheduler.get();
  state.dailyUsed = state.schedule.dailyUsed ?? {};
  if (state.view === "schedule") triggerRender();
  else renderBadge();
}
