// The 素材库 view: material list, search, sync folders, editor and word checks.
import { activityField } from "./activity";
import { Library } from "./mygo";
import type { AccountInfo, Hit, Material } from "./mygo";
import { refreshSchedule } from "./schedule";
import { attempt, navigateTo, platformName, putMaterial, state, toast, triggerRender, view } from "./state";
import { taskTable } from "./tasks";
import { $, busy, esc, moveButton, statements, statusText, timeText } from "./util";

function folderButtons() {
  const n = state.folders.reduce((n, f) => n + f.new, 0);
  return state.folders.length
    ? `<button class="ghost ${state.showFolders ? "on" : ""}" data-act="toggle-folders">同步文件夹 ${state.folders.length} ▾</button>
       <button data-act="sync-folders" title="导入各同步文件夹里新增的视频和文章">同步${n ? `（${n} 个新）` : ""}</button>`
    : `<button data-act="add-folder" title="添加一个文件夹，以后一键导入里面新增的视频；标题、简介、标签取自同名 _caption.txt，封面取自 _cover 图片">添加同步文件夹</button>`;
}

function folderPanel() {
  if (!state.showFolders || !state.folders.length) return "";
  return `<div class="folders">
    ${state.folders
      .map(
        (f) => `<div class="folder">
          <span class="path">${esc(f.dir)}</span>
          ${f.error ? `<span class="pill bad" title="${esc(f.error)}">读取失败</span>` : f.new ? `<span class="pill info">${f.new} 个新</span>` : `<span class="muted"><small>没有新文件</small></span>`}
          <button class="ghost" data-act="remove-folder" data-dir="${esc(f.dir)}">移除</button>
          ${f.files?.length ? `<div class="new-files">${f.files.map((n) => `<small>${esc(n)}</small>`).join("")}</div>` : ""}
        </div>`,
      )
      .join("")}
    <div class="row"><button data-act="add-folder">添加文件夹</button><small class="muted">移除文件夹不会删除已导入的素材；导入过的文件不会重复导入</small></div>
  </div>`;
}

// showFolders redraws the sync folder parts of the library alone, which
// leaves unsaved edits be.
export function showFolders() {
  const btns = document.querySelector("#folder-btns");
  const box = document.querySelector("#folders-box");
  if (btns) btns.innerHTML = folderButtons();
  if (box) box.innerHTML = folderPanel();
}

export async function refreshFolders() {
  state.folders = await Library.folders();
  if (state.view === "library") showFolders();
}

// The materials of the kind the library tab shows, the first imported
// first: the order the schedule publishes them in. The store keeps the
// newest first.
export const shownMaterials = () => state.materials.filter((m) => m.kind === state.kind).reverse();

// matches reports whether a material holds every word of the search, in
// its title, description, tags, text or file name, ignoring case.
export function matches(m: Material, query: string) {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return true;
  const file = (m.videoPath || m.articlePath || "").split(/[\\/]/).pop() ?? "";
  const text = [m.title, m.description, ...(m.tags ?? []), m.body ?? "", file].join("\n").toLowerCase();
  return words.every((w) => text.includes(w));
}

export function renderLibrary() {
  const list = shownMaterials();
  // The selected material stays open while the search hides it.
  const sel = list.find((m) => m.id === state.selected) ?? list.find((m) => matches(m, state.query)) ?? list[0];
  state.selected = sel?.id ?? "";
  const isVideo = state.kind === "video";
  const count = (k: string) => state.materials.filter((m) => m.kind === k).length;
  // Redrawing would scroll the list back to the top, as when picking a
  // material far down it; the same tab keeps its place.
  const old = document.querySelector<HTMLElement>(".mat-list");
  const top = old?.dataset.kind === state.kind ? old.scrollTop : 0;
  view.innerHTML = `
    <div class="view-head">
      <h2>素材库</h2>
      <span class="muted">可直接把视频/Markdown 文件拖进窗口</span>
      <button class="ghost" data-act="delete-published">清理已发布</button>
      <button class="ghost" data-act="delete-all">全部删除</button>
      <span id="folder-btns" class="row">${folderButtons()}</span>
      <button data-act="import-video">导入视频</button>
      <button data-act="import-article">导入文章</button>
    </div>
    <div id="folders-box">${folderPanel()}</div>
    ${
      state.materials.length === 0
        ? `<div class="empty"><strong>还没有素材</strong><span>导入做好的视频（mp4 等）或文章（.md / .txt），同名图片会自动作为封面</span>
           <div class="row"><button class="primary" data-act="import-video">导入视频</button><button data-act="import-article">导入文章</button></div></div>`
        : `<div class="library">
            <div class="mat-side">
              <div class="kind-tabs">
                <button class="${isVideo ? "active" : ""}" data-act="kind" data-kind="video">视频 <small>${count("video")}</small></button>
                <button class="${isVideo ? "" : "active"}" data-act="kind" data-kind="article">文章 <small>${count("article")}</small></button>
              </div>
              ${list.length ? `<div class="mat-search"><input type="search" id="mat-search" placeholder="搜索标题、简介、标签、正文、文件名" value="${esc(state.query)}"></div>` : ""}
              <div class="mat-list" data-kind="${state.kind}">${
                list.length
                  ? materialItems(list)
                  : `<div class="empty"><span>还没有${isVideo ? "视频" : "文章"}</span>
                     <button data-act="${isVideo ? "import-video" : "import-article"}">导入${isVideo ? "视频" : "文章"}</button></div>`
              }</div>
            </div>
            <div class="editor" id="editor"></div>
          </div>`
    }`;
  document.querySelector(".mat-list")?.scrollTo(0, top);
  if (sel) renderEditor(sel);
}

// latestTasks returns a material's newest task per platform.
function latestTasks(id: string) {
  const seen = new Set<string>();
  return state.tasks.filter((t) => t.materialId === id && !seen.has(t.platform) && seen.add(t.platform));
}

// published reports whether a material went out to every platform it was
// sent to, with nothing under way, as Library.DeletePublished decides it.
export const published = (m: Material) => {
  const done = m.published ?? {};
  return Object.keys(done).length > 0 && state.tasks.every((t) => t.materialId !== m.id || (t.platform in done && !busy(t)));
};

// materialItems draws the library's list, those of it the search matches.
export function materialItems(list: Material[]) {
  const sent = (m: Material) => Object.keys(m.published ?? {}).length > 0;
  const movable = list.filter((m) => !sent(m));
  const shown = list.filter((m) => matches(m, state.query));
  if (list.length && !shown.length) return `<div class="empty"><span>没有匹配「${esc(state.query.trim())}」的素材</span></div>`;
  return shown
    .map((m) => {
      const i = sent(m) ? -1 : movable.indexOf(m);
      return i < 0 ? materialItem(m) : materialItem(m, movable[i - 1]?.id, movable[i + 1]?.id, movable[0]?.id);
    })
    .join("");
}

function materialItem(m: Material, before?: string, after?: string, first?: string) {
  const done = state.accounts.map((a) => a.id).filter((id) => id in (m.published ?? {}));
  const pills = [
    ...done.map((p) => `<span class="pill ok">${esc(platformName(p))} ✓</span>`),
    ...latestTasks(m.id)
      .filter((t) => !done.includes(t.platform))
      .map((t) => `<span class="pill ${statusText[t.status]?.[1] ?? ""}" title="${statusText[t.status]?.[0] ?? t.status}">${esc(platformName(t.platform))}</span>`),
  ].join("");
  const tag = state.tasks.some((t) => t.materialId === m.id && busy(t))
    ? `<span class="state info">发布中</span>`
    : done.length
      ? `<span class="state ok">已发布</span>`
      : `<span class="state">未发布</span>`;
  const drag = first ? ` draggable="true" data-drag="${m.id}" title="拖动调整定时发布的顺序"` : "";
  return `<div class="mat-row"${drag}><button class="mat-item ${m.id === state.selected ? "active" : ""}" data-select="${m.id}">
    <span class="kind ${m.kind}">${m.kind === "video" ? "视频" : "文章"}</span>
    <span style="min-width:0"><span class="t">${esc(m.title || "（无标题）")}</span>
    <span class="dots">${tag}${pills}</span></span>
  </button><span class="moves">${moveButton(m.id, first, false, !!before, "置顶", "移到最前，定时发布先发")}${moveButton(
    m.id,
    before,
    false,
    !!before,
    "↑",
    "上移",
  )}${moveButton(m.id, after, true, !!after, "↓", "下移")}</span></div>`;
}

function renderEditor(m: Material) {
  const el = $("#editor");
  const isVideo = m.kind === "video";
  const plats = state.accounts.filter((a) => a.kinds.includes(m.kind));
  const done = m.published ?? {};
  const limits = state.settings?.settings.dailyLimits ?? {};
  const usedMap = state.dailyUsed;
  const isFull = (id: string) => (limits[id] ?? 0) > 0 && (usedMap[id] ?? 0) >= limits[id]!;
  const picks = state.picks[m.id] ?? plats.filter((a) => a.ready && a.loggedIn && !(a.id in done) && !isFull(a.id)).map((a) => a.id);
  state.picks[m.id] = picks;
  el.innerHTML = `
    <div class="field">
      <label>标题</label>
      <input type="text" id="f-title" value="${esc(m.title)}" maxlength="100" />
      <small class="limit" id="title-limit"></small>
    </div>
    ${
      isVideo
        ? `<div class="field"><label>简介</label><textarea id="f-desc" rows="4" placeholder="视频简介">${esc(m.description)}</textarea><small class="limit" id="text-limit"></small></div>`
        : `<div class="field"><label>正文（Markdown）</label><textarea id="f-body" rows="12">${esc(m.body ?? "")}</textarea><small class="limit" id="text-limit"></small></div>`
    }
    <div class="field">
      <label>标签</label>
      <input type="text" id="f-tags" value="${esc((m.tags ?? []).join("，"))}" placeholder="用逗号分隔，如：AI，教程，效率" />
      ${isVideo ? `<small class="muted">快手只取前 4 个、抖音前 5 个，B站和小红书最多 10 个</small>` : ""}
    </div>
    <div class="field" id="word-hits" hidden></div>
    ${
      isVideo
        ? `<div class="field"><label>创作声明</label>
      <select id="f-statement">${["", ...statements]
        .map((o) => `<option value="${o}" ${o === (m.statement ?? "") ? "selected" : ""}>${o || "不设置（在页面上自己选）"}</option>`)
        .join("")}</select>
      <small class="muted">B站必填；全自动发布 B站时需要选好</small></div>`
        : ""
    }
    ${collectionField(m, plats)}
    ${isVideo ? activityField(m) : ""}
    <div class="field">
      <label>${isVideo ? "视频文件" : "文章文件"}</label>
      <div class="row"><span class="path">${esc((isVideo ? m.videoPath : m.articlePath) ?? "")}</span>
      <button class="ghost" data-act="reveal">打开所在文件夹</button></div>
    </div>
    ${isVideo ? "" : articleImages(m)}
    <div class="field">
      <label>封面</label>
      <div class="row">
        <span class="path">${m.coverPath ? esc(m.coverPath) : isVideo ? "未设置（平台将使用默认封面）" : "未设置（公众号文章需要在页面上自己设）"}</span>
        <button data-act="pick-cover">选择封面</button>
        ${m.coverPath ? `<button class="ghost" data-act="clear-cover">移除</button>` : ""}
      </div>
    </div>
    <div class="row">
      <button data-act="save">保存修改</button>
      <button class="danger" data-act="delete">删除素材</button>
      <button class="danger" data-act="purge" title="从素材库移除，并把本地文件移到回收站">彻底删除</button>
    </div>

    <div class="section">
      <h3>发布到</h3>
      <div class="platforms">
        ${plats
          .map((a) => {
            const off = !a.ready;
            const tag = !a.ready
              ? `<span class="pill">开发中</span>`
              : a.loggedIn
                ? `<span class="pill ok">已登录</span>`
                : `<span class="pill warn">未登录</span>`;
            const cap = limits[a.id] ?? 0;
            const used = usedMap[a.id] ?? 0;
            const limitTag =
              cap > 0
                ? `<span class="pill ${used >= cap ? "warn" : ""}" title="每日上限 ${cap} 条（视频和文章合计），今日已用 ${used} 条">${used >= cap ? `今日已满 ${used}/${cap}` : `今日 ${used}/${cap}`}</span>`
                : "";
            return `<label class="plat ${off ? "disabled" : ""}">
              <input type="checkbox" value="${a.id}" ${picks.includes(a.id) ? "checked" : ""} ${off ? "disabled" : ""} />
              <span class="name">${esc(a.name)}</span>${tag}${limitTag}${a.id in done ? `<button class="pill ok unpub" data-unpub="${a.id}" title="${timeText(done[a.id]!)} 发布；平台上其实没发出去时点这里撤销">已发布 ×</button>` : ""}</label>`;
          })
          .join("")}
      </div>
      <div class="modes">
        <label><input type="radio" name="mode" value="review" ${state.mode === "review" ? "checked" : ""} />填好后由我确认提交</label>
        <label><input type="radio" name="mode" value="auto" ${state.mode === "auto" ? "checked" : ""} />全自动提交</label>
      </div>
      ${plats
        .filter((a) => a.autoNote)
        .map((a) => `<div class="muted"><small>${esc(a.name)}：${esc(a.autoNote!)}</small></div>`)
        .join("")}
      <div class="row"><button class="primary" data-act="publish">开始发布</button>
      <span class="muted">会打开独立的 Chrome 窗口逐个平台上传，请勿关闭</span></div>
    </div>

    <div id="mat-tasks">${materialTasks(m)}</div>`;

  showLimits(m);
  checkWords();
  // Assigned rather than added: the editor element outlives each render.
  el.oninput = el.onchange = (e) => {
    const id = (e.target as HTMLElement).id;
    if (["f-title", "f-desc", "f-body", "f-tags", "f-weixin"].includes(id)) showLimits(m);
    if (["f-title", "f-desc", "f-body", "f-tags"].includes(id)) checkWords();
  };
  el.querySelectorAll<HTMLInputElement>(".plat input").forEach((cb) =>
    cb.addEventListener("change", () => {
      state.picks[m.id] = [...el.querySelectorAll<HTMLInputElement>(".plat input:checked")].map((x) => x.value);
    }),
  );
  el.querySelectorAll<HTMLInputElement>('input[name="mode"]').forEach((r) =>
    r.addEventListener("change", () => (state.mode = r.value as "review" | "auto")),
  );
}

function collectionField(m: Material, plats: AccountInfo[]) {
  const withCollections = plats.filter((a) => a.collections);
  if (withCollections.length === 0) return "";
  const defaults = state.settings?.settings.collections ?? {};
  return `<div class="field"><label>合集</label>
    <div class="collections">${withCollections
      .map(
        (a) => `<label><span>${esc(a.name)}</span><input type="text" data-mcoll="${a.id}" value="${esc(m.collections?.[a.id] ?? "")}"
          placeholder="${defaults[a.id] ? `默认：${esc(defaults[a.id]!)}` : "不加入"}" /></label>`,
      )
      .join("")}</div>
    <small class="muted">填平台上已建好的合集名；留空用设置里的默认合集，填「无」不加入</small></div>`;
}

function limitTargets(m: Material) {
  const images = (document.querySelector<HTMLSelectElement>("#f-weixin")?.value ?? m.weixinType) === "images";
  return state.accounts
    .filter((a) => a.ready && a.kinds.includes(m.kind))
    .flatMap((a) => {
      const weixin = a.id === "weixin-mp";
      const l = a.limits?.[weixin && images ? "images" : m.kind];
      return l ? [{ name: weixin ? (images ? "公众号贴图" : "公众号文章") : a.name, l }] : [];
    });
}

const chars = (s: string) => [...s].length;

const articleText = (md: string) =>
  md
    .split(/\n\s*\n/)
    .map((p) =>
      p
        .replace(/!\[[^\]]*\]\([^)]*\)/g, "")
        .replace(/^\s*\S+\.(jpe?g|png|webp|gif)\s*$/gim, "")
        .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
        .replace(/^\s{0,3}(#{1,6}\s+|>\s?|[-*+]\s+|\d+\.\s+)/gm, "")
        .replace(/[*_`~]/g, "")
        .trim(),
    )
    .filter(Boolean)
    .join("\n");

function showLimits(m: Material) {
  const targets = limitTargets(m);
  const title = $<HTMLInputElement>("#f-title").value.trim();
  const tags = $<HTMLInputElement>("#f-tags").value.split(/[,，、\s]+/).filter(Boolean);
  const text =
    m.kind === "video" ? $<HTMLTextAreaElement>("#f-desc").value.trim() : articleText($<HTMLTextAreaElement>("#f-body").value);
  const note = (n: number, max: [string, number][], over: [string, number, number][], unit: string) =>
    over.length
      ? `${unit}${n} 字 · <span class="over">超出 ${over
          .map(([name, len, cap]) => `${esc(name)}（${len}/${cap}）`)
          .join("、")}，发布时超出部分会被截掉</span>`
      : `${unit}${n} 字${max.length ? ` · 上限：${max.map(([name, cap]) => `${esc(name)} ${cap}`).join("、")}` : ""}`;

  const titled = targets.filter((t) => t.l.title > 0);
  $("#title-limit").innerHTML = note(
    chars(title),
    titled.map((t) => [t.name, t.l.title]),
    titled.filter((t) => chars(title) > t.l.title).map((t) => [t.name, chars(title), t.l.title]),
    "",
  );

  // Kuaishou and Channels have no title: it goes before the text. Topics follow it.
  const texted = targets
    .filter((t) => t.l.text > 0)
    .map((t) => {
      let len = chars(t.l.title === 0 && !text.includes(title) ? `${title}\n${text}` : text);
      for (const tag of tags.slice(0, t.l.tags ?? 0)) len += chars(tag) + 2;
      return { ...t, len };
    });
  $("#text-limit").innerHTML =
    note(
      chars(text),
      texted.map((t) => [t.name, t.l.text]),
      texted.filter((t) => t.len > t.l.text).map((t) => [t.name, t.len, t.l.text]),
      m.kind === "video" ? "" : "按纯文本约 ",
    ) + (tags.length && texted.some((t) => t.l.tags) ? "（话题也占字数）" : "");
}

let wordsTimer = 0;

function checkWords() {
  clearTimeout(wordsTimer);
  wordsTimer = window.setTimeout(async () => {
    const box = document.querySelector<HTMLElement>("#word-hits");
    const text = document.querySelector<HTMLTextAreaElement>("#f-desc, #f-body");
    if (!box || !text) return;
    const title = $<HTMLInputElement>("#f-title").value.trim();
    const tags = $<HTMLInputElement>("#f-tags").value.split(/[,，、\s]+/).filter(Boolean);
    const hits = (await Library.checkWords(title, text.value, tags)) ?? [];
    box.hidden = hits.length === 0;
    box.innerHTML = `<label>用词检查</label><div class="words">${wordHits(hits)}</div>
      <small class="muted">红色是平台违禁的说法，全自动不会发；黄色可能被限流。鼠标移上去看怎么改</small>`;
  }, 400);
}

function wordHits(hits: Hit[]) {
  return hits
    .map((h) => {
      const only = h.platforms?.length ? `（只影响${h.platforms.map(platformName).join("、")}）` : "";
      return `<span class="pill ${h.block ? "bad" : "warn"}" title="${esc(h.fix + only)}">${esc(h.field)}「${esc(h.word)}」${esc(h.kind)}</span>`;
    })
    .join("");
}

export function materialTasks(m: Material) {
  const tasks = state.tasks.filter((t) => t.materialId === m.id);
  if (tasks.length === 0) return "";
  return `<div class="section"><h3>发布记录</h3>${taskTable(tasks, false)}</div>`;
}

export function refreshLibraryTasks() {
  const list = document.querySelector(".mat-list");
  if (list) list.innerHTML = materialItems(shownMaterials());
  const m = state.materials.find((x) => x.id === state.selected);
  const box = document.querySelector("#mat-tasks");
  if (m && box) box.innerHTML = materialTasks(m);
}

const fileName = (p: string) => p.split(/[\\/]/).pop() ?? p;

function articleImages(m: Material) {
  const images = m.images ?? [];
  const names = images.map(fileName);
  return `
    <div class="field">
      <label>图片（${images.length} 张）</label>
      <div class="row">
        <span class="path" title="${esc(images.join("\n"))}">${
          images.length ? esc(names.slice(0, 6).join("、") + (names.length > 6 ? ` 等 ${names.length} 张` : "")) : "未选择"
        }</span>
        <button data-act="pick-images">${images.length ? "重新选择" : "选择图片"}</button>
        ${images.length ? `<button class="ghost" data-act="clear-images">移除</button>` : ""}
      </div>
      <small class="muted">导入时自动取同名文件夹里的图片（按文件名排序，cover 图片作封面）。小红书发成图文笔记（封面在前，最多 18 张），没有图片时发长文；公众号贴图也用这些图片（最多 20 张）</small>
    </div>
    <div class="field">
      <label>公众号发布形式</label>
      <select id="f-weixin">
        <option value="" ${m.weixinType ? "" : "selected"}>文章（正文含图片，自动设置封面）</option>
        <option value="images" ${m.weixinType === "images" ? "selected" : ""}>贴图（多张图片 + 描述）</option>
      </select>
      <small class="muted">文章的正文图片：在正文里想放图的位置单独一行写图片文件名（如 3.jpg）；正文一张都没写时，自动把除封面外的图片均匀插到段落之间</small>
    </div>`;
}

function readForm(m: Material): Material {
  const tags = $<HTMLInputElement>("#f-tags").value.split(/[,，、\s]+/).filter(Boolean);
  return {
    ...m,
    title: $<HTMLInputElement>("#f-title").value,
    description: m.kind === "video" ? $<HTMLTextAreaElement>("#f-desc").value : m.description,
    body: m.kind === "article" ? $<HTMLTextAreaElement>("#f-body").value : m.body,
    statement: m.kind === "video" ? $<HTMLSelectElement>("#f-statement").value : m.statement,
    weixinType: m.kind === "article" ? $<HTMLSelectElement>("#f-weixin").value : m.weixinType,
    collections: Object.fromEntries(
      [...document.querySelectorAll<HTMLInputElement>("[data-mcoll]")].map((i) => [i.dataset.mcoll!, i.value.trim()]),
    ),
    activities: {...m.activities,...Object.fromEntries([...document.querySelectorAll<HTMLSelectElement>("[data-activity]")].map(el=>[el.dataset.activity!,el.value]))},
    tags,
  };
}

function formChanged(m: Material) {
  if (!document.querySelector("#f-title")) return false;
  const f = readForm(m);
  const lines = (s?: string) => (s ?? "").replace(/\r\n?/g, "\n");
  const named = (c?: Record<string, string>) => JSON.stringify(Object.entries(c ?? {}).filter(([, v]) => v).sort());
  return (
    f.title.trim() !== m.title ||
    lines(f.description) !== lines(m.description) ||
    lines(f.body) !== lines(m.body) ||
    (f.statement ?? "") !== (m.statement ?? "") ||
    (f.weixinType ?? "") !== (m.weixinType ?? "") ||
    f.tags.join("\n") !== (m.tags ?? []).join("\n") ||
    named(f.collections) !== named(m.collections) || named(f.activities) !== named(m.activities)
  );
}

// keepEdits saves what was typed into the editor before the page shows
// something else in its place. False means it could not be saved, and the
// page should stay as it is.
export async function keepEdits() {
  const m = state.materials.find((x) => x.id === state.selected);
  if (state.view !== "library" || !m || !formChanged(m)) return true;
  return !!(await saveSelected());
}

export async function saveSelected(): Promise<Material | undefined> {
  const m = state.materials.find((x) => x.id === state.selected);
  if (!m) return;
  const saved = await attempt(() => Library.update(readForm(m)));
  if (saved) putMaterial(saved);
  return saved;
}

export async function importWith(fn: () => Promise<Material[]>, none = "") {
  if (!(await keepEdits())) return;
  const added = await attempt(fn);
  if (added && !added.length && none) toast(none);
  if (!added?.length) return;
  state.materials = await Library.list();
  state.selected = added[0]!.id;
  state.kind = added[0]!.kind as "video" | "article";
  toast(`已导入 ${added.length} 个素材`);
  void refreshSchedule();
  if (state.view !== "library") navigateTo("library");
  else triggerRender();
}
