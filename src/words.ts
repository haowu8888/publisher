// The 选题 page's 违禁词 tab: the user's own words platforms forbid or
// hold back, the words suggested once (from an article a platform judged
// against its rules), the built-in words (each can be turned off), and a
// box to try a text against the words being edited. radar.ts draws it
// into the page and passes clicks and inputs on. Saving takes effect at
// once for every check (the radar's /api/check, publishing, promo lines).
import { Words } from "./mygo";
import type { Config, Hit, Rule, WordsInfo, WordsTry } from "./mygo";
import { esc } from "./util";

type Host = { toast: (msg: string, bad?: boolean) => void; render: () => void };
let host: Host = { toast: () => {}, render: () => {} };

const w = {
  info: null as WordsInfo | null,
  draft: null as Config | null,
  dirty: false,
  tryTitle: "",
  tryText: "",
  tryTags: "",
  result: null as WordsTry | null,
  // The rules whose platform list is open, by index.
  platformsOpen: new Set<number>(),
  builtinOpen: false,
};

export function initWords(h: Host) {
  host = h;
}

const clone = (c: Config): Config => ({ own: structuredClone(c.own ?? []), off: [...(c.off ?? [])], skipped: [...(c.skipped ?? [])] });

export async function loadWords() {
  w.info = await Words.info();
  if (!w.draft || !w.dirty) w.draft = clone(w.info.config);
  await runTry();
}

const platformName = (id: string) => w.info?.platforms.find((p) => p.id === id)?.name ?? id;

// ---- Drawing ----

function hitPills(hits: Hit[]) {
  return hits
    .map((h) => {
      const only = h.platforms?.length ? `（只影响${h.platforms.map(platformName).join("、")}）` : "";
      return `<span class="pill ${h.block ? "bad" : "warn"}" title="${esc(h.fix + only)}">${h.own ? "★ " : ""}${esc(h.field)}「${esc(h.word)}」${esc(h.kind)}</span>`;
    })
    .join("");
}

function resultMarkup() {
  const r = w.result;
  if (!r) return "";
  const err = r.error ? `<p class="w-err">${esc(r.error)}（这条先不算，保存时会报错）</p>` : "";
  if (!w.tryTitle.trim() && !w.tryText.trim() && !w.tryTags.trim()) return err + `<small class="muted">粘贴标题和正文，这里实时显示命中的词（用的是下面正在改、还没保存的词表）</small>`;
  if (!r.hits.length) return err + `<span class="pill ok">没有命中</span>`;
  const red = r.hits.filter((h) => h.block).length;
  return `${err}<div class="w-sum">${red ? `<b class="w-red">${red} 处红线</b>（全自动不发）` : "没有红线"}，${r.hits.length - red} 处可能限流 <small class="muted">★ 是自己加的；鼠标移上去看怎么改</small></div>
    <div class="words">${hitPills(r.hits)}</div>`;
}

const levelTag = (block?: boolean) => (block ? `<span class="pill bad">红线</span>` : `<span class="pill warn">限流</span>`);
const scopeText = (ps?: string[]) => (ps?.length ? ps.map(platformName).join("、") : "全部平台");
const wordText = (word: string, regex?: boolean) => (regex ? `<code class="w-re">${esc(word)}</code>` : `<b>${esc(word)}</b>`);

function suggestedMarkup() {
  const list = w.info?.suggested ?? [];
  if (!list.length) return "";
  return `<div class="section w-suggest"><div class="r-sec-head"><h3>建议添加 <small class="muted">${esc(list[0]!.note ?? "")}；不会自动加进内置词表，你决定</small></h3>
      <span class="spacer"></span><button data-wact="skip-all" class="ghost">都不要</button><button data-wact="add-all" class="primary">全部加入（${list.length}）</button></div>
    ${list
      .map(
        (r, i) => `<div class="w-sug"><div class="w-sug-main">${wordText(r.word, r.regex)} ${levelTag(r.block)} <span class="tag">${esc(r.kind)}</span>
          ${r.platforms?.length ? `<span class="tag">只对${esc(scopeText(r.platforms))}</span>` : ""}<small class="muted">${esc(r.fix ?? "")}</small></div>
          <div class="row"><button class="ghost" data-wskip="${i}">不要</button><button data-wadd="${i}">加入</button></div></div>`,
      )
      .join("")}</div>`;
}

function ownMarkup() {
  const d = w.draft!;
  const own = d.own ?? [];
  const kinds = `<datalist id="w-kinds">${(w.info?.kinds ?? []).map((k) => `<option value="${esc(k)}">`).join("")}</datalist>`;
  const rows = own
    .map((r, i) => {
      const open = w.platformsOpen.has(i);
      const chips = (w.info?.platforms ?? [])
        .map((p) => `<button class="chip ${r.platforms?.includes(p.id) ? "on" : ""}" data-wplat="${i}" data-id="${esc(p.id)}">${esc(p.name)}</button>`)
        .join("");
      return `<div class="r-model w-rule" data-i="${i}"><div class="w-grid">
          <label class="r-field w-word"><span>词${r.regex ? "（正则，不分大小写）" : "（普通文字，不分大小写）"}</span><input class="wr-word" value="${esc(r.word)}" placeholder="${r.regex ? "如 (卖|出售).{0,4}账号" : "如 代充值"}" spellcheck="false"></label>
          <label class="r-field"><span>类别</span><input class="wr-kind" list="w-kinds" value="${esc(r.kind)}" placeholder="自定义"></label>
          <label class="r-field"><span>级别</span><select class="wr-block"><option value="" ${r.block ? "" : "selected"}>限流提醒</option><option value="1" ${r.block ? "selected" : ""}>红线（全自动不发）</option></select></label>
        </div><div class="w-grid two">
          <label class="r-field"><span>怎么改</span><input class="wr-fix" value="${esc(r.fix ?? "")}" placeholder="如 写「平台禁售」，别写渠道"></label>
          <label class="r-field"><span>备注</span><input class="wr-note" value="${esc(r.note ?? "")}" placeholder="如 2026-12-16 闲鱼文章被判违规"></label>
        </div><div class="row">
          <label class="r-check"><input type="checkbox" class="wr-regex" ${r.regex ? "checked" : ""}> 正则</label>
          <label class="r-check" title="标题党、极限词这类正文里常是引用的，只查标题和标签"><input type="checkbox" class="wr-title" ${r.title ? "checked" : ""}> 只查标题和标签</label>
          <button class="ghost" data-wplats="${i}">生效平台：${esc(scopeText(r.platforms))} ${open ? "▴" : "▾"}</button>
          <span class="spacer"></span><button class="ghost danger" data-wdel="${i}">删除</button>
        </div>${open ? `<div class="w-chips"><small class="muted">一个都不选就是全部平台（YouTube 本来就不查）</small><div class="row">${chips}</div></div>` : ""}</div>`;
    })
    .join("");
  return `<div class="section"><div class="r-sec-head"><h3>自己加的词 <small class="muted">${own.length} 条；改完点保存，保存后立即用于发布前检查、引流语和 radar.py check</small></h3></div>
    ${kinds}${rows || `<p class="muted"><small>还没有。平台判了违规又没说哪个词时，把可疑的说法加在这里。</small></p>`}
    <button class="ghost" data-wact="add">＋ 添加一个词</button></div>`;
}

function builtinMarkup() {
  const off = new Set(w.draft!.off ?? []);
  const groups = w.info?.builtin ?? [];
  const n = groups.reduce((a, g) => a + g.terms.length, 0);
  const offN = groups.reduce((a, g) => a + (off.has(g.id) ? g.terms.length : g.terms.filter((t) => off.has(t.id)).length), 0);
  const body = groups
    .map((g) => {
      const gOff = off.has(g.id);
      return `<div class="w-group ${gOff ? "off" : ""}"><div class="row">
          <label class="r-check"><input type="checkbox" class="wg-on" data-id="${esc(g.id)}" ${gOff ? "" : "checked"}> <b>${esc(g.kind)}</b></label>
          ${levelTag(g.block)}${g.title ? `<span class="tag">只查标题和标签</span>` : ""}${g.platforms?.length ? `<span class="tag">只对${esc(scopeText(g.platforms))}</span>` : ""}
          <small class="muted">${esc(g.fix)}${g.note ? `；${esc(g.note)}` : ""}</small></div>
        <div class="w-terms">${g.terms
          .map((t) => `<button class="w-term ${off.has(t.id) ? "off" : ""} ${t.regex ? "re" : ""}" data-wterm="${esc(t.id)}" ${gOff ? "disabled" : ""} title="${off.has(t.id) ? "已停用，点一下恢复" : "点一下停用（误报时）"}">${esc(t.word)}</button>`)
          .join("")}</div></div>`;
    })
    .join("");
  return `<details class="promo-fold w-builtin" data-wfold ${w.builtinOpen ? "open" : ""}><summary>内置词 <small class="muted">${n} 个${offN ? `，停用了 ${offN} 个` : ""}；只读，误报的点一下停用，取消勾选停用整类；改了立即保存</small></summary><div>${body}</div></details>`;
}

export function wordsBody() {
  if (!w.info || !w.draft) return `<p class="muted">正在加载…</p>`;
  return `
  <div class="section w-try"><h3>试一试 <small class="muted">粘贴标题和正文，实时看命中哪些词</small></h3>
    <div class="w-grid two"><label class="r-field"><span>标题</span><input id="wt-title" value="${esc(w.tryTitle)}" placeholder="标题"></label>
      <label class="r-field"><span>标签</span><input id="wt-tags" value="${esc(w.tryTags)}" placeholder="空格或逗号分隔"></label></div>
    <label class="r-field"><span>正文</span><textarea id="wt-text" rows="5" placeholder="正文 / 简介">${esc(w.tryText)}</textarea></label>
    <div id="w-result">${resultMarkup()}</div></div>
  ${suggestedMarkup()}
  ${ownMarkup()}
  ${builtinMarkup()}
  <div class="r-savebar"><small class="muted">${w.dirty ? "有没保存的修改" : "已保存"}</small><button class="primary" data-wact="save" ${w.dirty ? "" : "disabled"}>保存违禁词</button></div>`;
}

// ---- Reading the form ----

// collectWords reads the rules' fields into the draft.
export function collectWords() {
  const d = w.draft;
  if (!d) return;
  document.querySelectorAll<HTMLElement>(".w-rule").forEach((el) => {
    const r = d.own?.[Number(el.dataset.i)];
    if (!r) return;
    const v = <T extends HTMLElement = HTMLInputElement>(sel: string) => el.querySelector<T>(sel)!;
    r.word = v(".wr-word").value;
    r.kind = v(".wr-kind").value;
    r.block = v<HTMLSelectElement>(".wr-block").value === "1";
    r.fix = v(".wr-fix").value;
    r.note = v(".wr-note").value;
    r.regex = v(".wr-regex").checked;
    r.title = v(".wr-title").checked;
  });
}

let tryTimer = 0;
let trySeq = 0;

async function runTry() {
  if (!w.draft) return;
  const seq = ++trySeq;
  const tags = w.tryTags.split(/[,，、\s]+/).filter(Boolean);
  const r = await Words.try(w.draft, { title: w.tryTitle, text: w.tryText, tags });
  if (seq !== trySeq) return;
  w.result = r;
  const box = document.querySelector<HTMLElement>("#w-result");
  if (box) box.innerHTML = resultMarkup();
}

function scheduleTry() {
  clearTimeout(tryTimer);
  tryTimer = window.setTimeout(() => void runTry(), 250);
}

function markDirty() {
  w.dirty = true;
  const bar = document.querySelector<HTMLElement>(".r-savebar");
  if (bar) {
    bar.querySelector("small")!.textContent = "有没保存的修改";
    bar.querySelector<HTMLButtonElement>("[data-wact=save]")!.disabled = false;
  }
}

// wordsInput takes typing in the tab without drawing it again.
export function wordsInput(e: Event): boolean {
  const t = e.target as HTMLInputElement;
  if (t.id === "wt-title" || t.id === "wt-text" || t.id === "wt-tags") {
    if (t.id === "wt-title") w.tryTitle = t.value;
    else if (t.id === "wt-text") w.tryText = t.value;
    else w.tryTags = t.value;
    scheduleTry();
    return true;
  }
  if (t.closest(".w-rule")) {
    collectWords();
    markDirty();
    // The placeholder and label follow the regex switch.
    if (t.classList.contains("wr-regex")) host.render();
    scheduleTry();
    return true;
  }
  if (t.classList.contains("wg-on")) {
    const off = new Set(w.draft!.off ?? []);
    if (t.checked) off.delete(t.dataset.id!);
    else off.add(t.dataset.id!);
    w.draft!.off = [...off];
    void save("");
    return true;
  }
  return false;
}

document.addEventListener(
  "toggle",
  (e) => {
    const el = e.target as HTMLElement;
    if (el instanceof HTMLDetailsElement && "wfold" in el.dataset) w.builtinOpen = el.open;
  },
  true,
);

async function save(done: string) {
  collectWords();
  try {
    w.info = await Words.save(w.draft!);
    w.draft = clone(w.info.config);
    w.dirty = false;
    if (done) host.toast(done);
  } catch (err) {
    host.toast(err instanceof Error ? err.message : String(err), true);
    w.dirty = true;
  }
  host.render();
  await runTry();
}

const newRule = (): Rule => ({ id: "", word: "", kind: "", regex: false, block: false, fix: "", note: "", platforms: [] });

// wordsClick handles the tab's buttons; it reports whether the target was
// one.
export async function wordsClick(target: HTMLElement): Promise<boolean> {
  const d = target.dataset;
  const draft = w.draft;
  if (!draft) return false;
  const sug = w.info?.suggested ?? [];
  if (d.wact === "save") {
    (target as HTMLButtonElement).disabled = true;
    await save("违禁词已保存，立即生效");
  } else if (d.wact === "add") {
    collectWords();
    (draft.own ??= []).push(newRule());
    markDirty();
    host.render();
    document.querySelector<HTMLInputElement>(".w-rule:last-of-type .wr-word")?.focus();
  } else if (d.wdel) {
    collectWords();
    const i = Number(d.wdel);
    draft.own!.splice(i, 1);
    w.platformsOpen = new Set([...w.platformsOpen].filter((x) => x !== i).map((x) => (x > i ? x - 1 : x)));
    markDirty();
    host.render();
    scheduleTry();
  } else if (d.wplats) {
    collectWords();
    const i = Number(d.wplats);
    if (w.platformsOpen.has(i)) w.platformsOpen.delete(i);
    else w.platformsOpen.add(i);
    host.render();
  } else if (d.wplat) {
    collectWords();
    const r = draft.own![Number(d.wplat)]!;
    const ps = new Set(r.platforms ?? []);
    if (ps.has(d.id!)) ps.delete(d.id!);
    else ps.add(d.id!);
    r.platforms = [...ps];
    markDirty();
    host.render();
    scheduleTry();
  } else if (d.wterm) {
    const off = new Set(draft.off ?? []);
    if (off.has(d.wterm)) off.delete(d.wterm);
    else off.add(d.wterm);
    draft.off = [...off];
    await save("");
  } else if (d.wadd || d.wact === "add-all") {
    const picked = d.wadd ? [sug[Number(d.wadd)]!] : sug;
    collectWords();
    (draft.own ??= []).push(...picked.map((r) => ({ ...structuredClone(r), id: "" })));
    await save(`已加入 ${picked.length} 个词并保存`);
  } else if (d.wskip || d.wact === "skip-all") {
    const picked = d.wskip ? [sug[Number(d.wskip)]!] : sug;
    collectWords();
    (draft.skipped ??= []).push(...picked.map((r) => r.word));
    await save(d.wskip ? "" : "建议都不要了，不再显示");
  } else return false;
  return true;
}
