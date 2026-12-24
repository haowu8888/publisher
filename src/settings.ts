// The 设置 view: appearance, licensing, publish defaults, promo, import rules and updates.
import { licenseRow } from "./license";
import { Settings } from "./mygo";
import type { SettingsInfo } from "./mygo";
import { promoChange, promoSection } from "./promo";
import { attempt, navigateTo, state, triggerRender, view } from "./state";
import { esc, mb } from "./util";

let dailyLimitsOpen = false;
document.addEventListener(
  "toggle",
  (e) => {
    const el = e.target as HTMLDetailsElement;
    if (el.dataset?.settingsFold === "dailyLimits") dailyLimitsOpen = el.open;
  },
  true,
);

export function openDailyLimits() {
  dailyLimitsOpen = true;
  navigateTo("settings");
  requestAnimationFrame(() => document.querySelector("#daily-limits-fold")?.scrollIntoView({ behavior: "smooth", block: "center" }));
}

function dailyLimitsSection(info: SettingsInfo) {
  const limits = info.settings.dailyLimits ?? {};
  const usedMap = info.dailyUsed ?? state.dailyUsed;
  const plats = state.accounts.filter((a) => a.ready);
  const limited = plats.filter((a) => (limits[a.id] ?? 0) > 0);
  const summaryNote = limited.length
    ? `已设 ${limited.length} 个平台（${limited.map((a) => `${a.name} ${limits[a.id]} 条/天`).join("、")}）；点开修改`
    : "默认不限制；点开按平台配置";
  const rows = plats
    .map((a) => {
      const limit = limits[a.id] ?? 0;
      const used = usedMap[a.id] ?? 0;
      const badge =
        limit > 0
          ? `<span class="pill ${used >= limit ? "warn" : ""}" title="今日已发布或排队 ${used} 条，上限 ${limit} 条">${used}/${limit}</span>`
          : used > 0
            ? `<span class="muted"><small>今日 ${used}</small></span>`
            : "";
      return `<label class="limit-row">
        <span class="n">${esc(a.name)}</span>
        ${badge}
        <input type="number" class="num daily-limit-input" data-daily-limit="${a.id}" min="0" max="999" value="${limit || ""}" placeholder="不限" />
      </label>`;
    })
    .join("");
  return `<details class="promo-fold" id="daily-limits-fold" data-settings-fold="dailyLimits" ${dailyLimitsOpen ? "open" : ""}>
    <summary>各平台每日发布上限 <small class="muted">${esc(summaryNote)}</small></summary>
    <div class="promo-scroll">
      <div class="limit-head">
        <small class="muted">按自然日统计，视频和文章合计；留空或填 0 表示不限制。达到上限后，定时发布自动跳过该平台（其他平台照常发），手动发布也会拦截。</small>
        ${limited.length ? `<button class="ghost sm" data-act="reset-daily-limits">全部清空</button>` : ""}
      </div>
      <div class="limit-grid">${rows}</div>
    </div>
  </details>`;
}

const accents: [string, string][] = [
  ["", "樱粉"],
  ["#3b82f6", "天蓝"],
  ["#10b981", "青绿"],
  ["#8b5cf6", "紫罗兰"],
  ["#f97316", "橙色"],
  ["#475569", "石墨"],
];

// inkOn is the text color that reads on the color hex: dark on light ones.
function inkOn(hex: string) {
  const lin = (i: number) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(1) + 0.7152 * lin(3) + 0.0722 * lin(5) > 0.45 ? "#111318" : "#ffffff";
}

// applyLook gives the page the chosen appearance: light or dark (also
// where the system's override does not reach the web view), the accent,
// the style, the corners and the background. The zoom is the web view's
// (Settings.Save).
export function applyLook(info: SettingsInfo) {
  const root = document.documentElement;
  const st = info.settings;
  const ui = st.ui ?? {};
  root.style.colorScheme = st.theme ?? "";
  const set = (name: string, value?: string) => (value ? root.style.setProperty(name, value) : root.style.removeProperty(name));
  set("--accent", ui.accent);
  set("--accent-ink", ui.accent && inkOn(ui.accent));
  set("--bg-image", info.backgroundURL && `url("${info.backgroundURL}")`);
  // The panels' transparency counts only over a background image.
  const panel = info.backgroundURL ? (ui.panel ?? 0) : 0;
  set("--panel-a", panel ? `${100 - panel}%` : undefined);
  for (const [k, v] of Object.entries({ style: ui.style, corner: ui.corner, bg: ui.background, clear: panel ? "on" : "" })) {
    if (v) root.dataset[k] = v;
    else delete root.dataset[k];
  }
  root.style.setProperty("--veil", String((ui.veil ?? 0) / 100));
  root.style.setProperty("--blur", `${ui.blur ?? 0}px`);
}

export function renderSettings() {
  const info = state.settings;
  if (!info) return;
  const st = info.settings;
  const themes: [string, string][] = [
    ["", "跟随系统"],
    ["light", "浅色"],
    ["dark", "深色"],
  ];
  const ui = st.ui ?? {};
  const accent = ui.accent ?? "";
  const custom = accent !== "" && !accents.some(([c]) => c === accent);
  const styles: [string, string][] = [
    ["", "标准"],
    ["glass", "毛玻璃"],
    ["soft", "柔和"],
  ];
  const corners: [string, string][] = [
    ["small", "小"],
    ["", "中"],
    ["large", "大"],
  ];
  const zooms: [string, string][] = ["90", "100", "110", "120"].map((z) => [z, `${z}%`]);
  const segmented = (key: string, options: [string, string][], current: string) =>
    `<div class="segmented">${options
      .map(([v, label]) => `<button data-${key}="${v}" class="${current === v ? "active" : ""}">${label}</button>`)
      .join("")}</div>`;
  const range = (key: string, title: string, note: string, value: number, lo: number, hi: number, unit: string) => `<div class="setting">
      <span class="label"><strong>${title}</strong><small>${note}</small></span>
      <span class="range"><input type="range" data-ui="${key}" min="${lo}" max="${hi}" value="${value}" /><output>${value}${unit}</output></span></div>`;
  const check = (id: string, on: boolean, title: string, note: string) => `<label class="setting">
      <span class="label"><strong>${title}</strong><small>${note}</small></span>
      <input type="checkbox" data-setting="${id}" ${on ? "checked" : ""} /></label>`;
  const imp = st.import ?? {};
  const impCheck = (field: string, on: boolean, title: string, note: string, neg = false) => `<label class="setting">
      <span class="label"><strong>${title}</strong><small>${note}</small></span>
      <input type="checkbox" data-imp="${field}" ${neg ? "data-neg" : ""} ${on ? "checked" : ""} /></label>`;
  const impText = (field: keyof typeof imp, title: string, note: string, def: string) => `<label class="setting">
      <span class="label"><strong>${title}</strong><small>${note}</small></span>
      <input type="text" class="setting-text short" data-imp="${field}" value="${esc(String(imp[field] ?? ""))}" placeholder="${esc(def)}" /></label>`;
  const impNum = (field: keyof typeof imp, title: string, note: string, def: number, lo: number, hi: number, unit: string) => `<label class="setting">
      <span class="label"><strong>${title}</strong><small>${note}</small></span>
      <span class="row"><input type="number" class="num" data-imp="${field}" min="${lo}" max="${hi}" value="${imp[field] || ""}" placeholder="${def}" /> ${unit}</span></label>`;
  const impChoice = (field: keyof typeof imp, title: string, note: string, options: [string, string][]) => `<div class="setting">
      <span class="label"><strong>${title}</strong><small>${note}</small></span>
      <div class="segmented">${options
        .map(([v, label]) => `<button data-imp="${field}" data-v="${v}" class="${String(imp[field] ?? "") === v ? "active" : ""}">${label}</button>`)
        .join("")}</div></div>`;
  const coverSuffix = imp.coverSuffix || "_cover";
  const captionSuffix = imp.captionSuffix || "_caption";
  const imageCover = imp.imageCover || "cover";
  const settle = imp.settle || 5;
  view.innerHTML = `
    <div class="view-head"><h2>设置</h2></div>
    <div class="view-body">
      <div class="section">
        <h3>授权</h3>
        <div class="setting" id="license-row">${licenseRow()}</div>
      </div>
      <div class="section">
        <h3>常规</h3>
        ${check("openAtLogin", info.openAtLogin, "开机自启", "登录 Windows 后自动启动，并直接隐藏到托盘，定时发布照常进行")}
        ${check("tray", !st.quitOnClose, "关闭窗口时隐藏到托盘", "关掉后点窗口的关闭按钮会直接退出应用，定时发布也随之停止")}
      </div>
      <div class="section">
        <h3>外观</h3>
        <div class="setting">
          <span class="label"><strong>主题</strong><small>白天/夜晚模式，跟随系统时随 Windows 的深浅色设置切换</small></span>
          ${segmented("theme", themes, st.theme ?? "")}
        </div>
        <div class="setting">
          <span class="label"><strong>主题色</strong><small>按钮、选中项和标记的颜色；最后一个可以自己调</small></span>
          <div class="swatches">${accents
            .map(([c, name]) => `<button class="swatch ${accent === c ? "active" : ""}" style="--c:${c || "#fb7299"}" data-accent="${c}" title="${name}"></button>`)
            .join("")}<label class="swatch swatch-custom ${custom ? "active" : ""}" style="--c:${custom ? accent : "transparent"}" title="自定义颜色"><input type="color" data-ui="accent" value="${accent || "#fb7299"}" /></label></div>
        </div>
        <div class="setting">
          <span class="label"><strong>风格</strong><small>毛玻璃：面板半透明，配背景图片效果最好；柔和：用阴影代替边框</small></span>
          ${segmented("style", styles, ui.style ?? "")}
        </div>
        <div class="setting">
          <span class="label"><strong>圆角</strong><small>按钮、卡片和输入框的圆角大小</small></span>
          ${segmented("corner", corners, ui.corner ?? "")}
        </div>
        <div class="setting">
          <span class="label"><strong>界面缩放</strong><small>文字和控件整体放大或缩小</small></span>
          ${segmented("zoom", zooms, String(ui.zoom || 100))}
        </div>
        <div class="setting">
          <span class="label"><strong>背景图片</strong><small>${ui.background ? "图片已复制到数据目录，原文件移走也不影响" : "选一张图片铺满窗口背景"}</small></span>
          <span class="row-buttons">${ui.background ? `<span class="bg-preview" style="background-image:url('${esc(info.backgroundURL ?? "")}')"></span>` : ""}
            <button data-act="pick-bg">${ui.background ? "更换" : "选择图片"}</button>${ui.background ? `<button class="ghost" data-act="clear-bg">移除</button>` : ""}</span>
        </div>
        ${
          ui.background
            ? `${range("veil", "图片透明度", "越高图片越淡，文字越清楚", ui.veil ?? 0, 0, 95, "%")}
               ${range("panel", "面板透明度", "卡片、侧栏等面板透出背景的程度；太高时文字可能看不清", ui.panel ?? 0, 0, 90, "%")}
               ${range("blur", "模糊", "把图片虚化，减少干扰", ui.blur ?? 0, 0, 30, "px")}`
            : ""
        }
        <div class="setting">
          <span class="label"><strong>恢复默认外观</strong><small>主题色、风格、圆角、缩放和背景都回到默认，深浅色不变</small></span>
          <button data-act="reset-look">恢复默认</button>
        </div>
      </div>
      <div class="section">
        <h3>发布</h3>
        ${check("autoSync", !!st.autoSync, "定时发布前自动同步文件夹", `到点时先导入同步文件夹里新增的视频和文章，再按顺序发布；${settle} 分钟内还在改动的文件留到下一次（在下面「导入规则」里改）`)}
        ${check("closeBrowser", !st.keepBrowser, "全自动任务跑完后关闭浏览器", "仅限本轮任务才打开的浏览器；有确认模式任务、或你原本就开着浏览器时不会关")}
        ${state.accounts
          .filter((a) => a.collections)
          .map(
            (a) => `<label class="setting">
          <span class="label"><strong>${esc(a.name)}默认合集</strong><small>填平台上已建好的合集名，发布时自动加入；留空不加入，素材里可单独改</small></span>
          <input type="text" class="setting-text" data-collection="${a.id}" value="${esc(st.collections?.[a.id] ?? "")}" placeholder="不加入" /></label>`,
          )
          .join("")}
        ${check("original", !!st.original, "小红书声明原创", "发布笔记时打开「原创声明」并同意须知；视频短于 10 秒等平台不支持的笔记会跳过")}
        <label class="setting">
          <span class="label"><strong>小红书引用笔记</strong><small>填自己一篇笔记的标题，每篇笔记发布时都「引用」它；找不到时照常发布，任务步骤里会注明</small></span>
          <input type="text" class="setting-text" data-setting="quote" value="${esc(st.quote ?? "")}" placeholder="不引用" /></label>
        ${dailyLimitsSection(info)}
      </div>
      ${promoSection(info)}
      <div class="section">
        <div class="row"><h3>导入规则</h3><span class="spacer"></span><button class="ghost" data-act="reset-import">恢复默认</button></div>
        <div class="muted"><small>导入视频、文章和同步文件夹时按这些规则自动填写素材；只影响之后导入的，已导入的素材不会重新解析。留空的框用灰字的默认值。</small></div>
        <h4>视频</h4>
        ${impText("coverSuffix", "封面文件名后缀", `ep1.mp4 的封面是 ep1${esc(coverSuffix)}.jpg，没有就用同名的 ep1.jpg（jpg/png/webp 都行）；文章的封面同理，都没有时再用图片文件夹里的`, "_cover")}
        ${impCheck("noCaption", !imp.noCaption, "读取字幕文件", `读 ep1${esc(captionSuffix)}.txt 或 ep1.txt：正文作简介，只含 #标签 的行作标签；这类 .txt 不会被当成文章导入`, true)}
        ${
          imp.noCaption
            ? ""
            : `${impText("captionSuffix", "字幕文件名后缀", `ep1.mp4 的字幕是 ep1${esc(captionSuffix)}.txt，没有就用 ep1.txt`, "_caption")}
        ${impCheck("nameTitle", !imp.nameTitle, "从字幕推导标题", "取第一句，太短接下一句，太长按逗号、分号等分句截短；关掉时用视频文件名作标题", true)}
        ${imp.nameTitle ? "" : `${impNum("titleMin", "标题最短", "第一句不到这么多字时接上下一句", 10, 2, 30, "字")}
        ${impNum("titleMax", "标题最长", "超过时截到这个字数以内的完整分句（各平台发布时还会按自己的上限截断）", 30, 10, 100, "字")}`}`
        }
        ${impChoice("statement", "默认创作声明", "新导入视频的创作声明，素材里可单独改", [
          ["", "无需标注"],
          ["含AI生成内容", "含 AI 生成"],
          ["含虚构演绎内容", "含虚构演绎"],
        ])}
        <h4>文章</h4>
        ${impCheck("noHeading", !imp.noHeading, "开头的 # 标题作为标题", "Markdown 开头 “# 标题” 这一行作标题并从正文去掉；关掉时用文件名作标题，这一行留在正文", true)}
        ${impCheck("noImages", !imp.noImages, "读取同名图片文件夹", "文章.md 旁边的「文章」文件夹里的图片按文件名自然排序作为文章图片", true)}
        ${imp.noImages ? "" : impText("imageCover", "图片文件夹里的封面", `图片文件夹里名为 ${esc(imageCover)}.jpg（或 png/webp）的作封面，没有就用第一张`, "cover")}
        ${impChoice("weixin", "公众号发布形式", "新导入文章发到公众号的形式，素材里可单独改", [
          ["", "贴图"],
          ["article", "文章"],
        ])}
        <h4>视频和文章</h4>
        ${impCheck("noTags", !imp.noTags, "识别 #标签 行", "单独一行、只含 #标签 的行（如 “#AI #MCP”）作标签并从正文、简介里去掉；“# 标题”“## 小节” 和代码块里的不算", true)}
        <h4>同步文件夹</h4>
        ${impChoice("videoOrder", "视频顺序", "同步时视频按这个顺序导入、定时发布；文件名按数字大小排（ep42 在 ep100 前）", [
          ["", "文件名"],
          ["created", "创建时间"],
        ])}
        ${impChoice("articleOrder", "文章顺序", "同步时文章按这个顺序导入、定时发布", [
          ["", "创建时间"],
          ["name", "文件名"],
        ])}
        ${impNum("settle", "自动同步等待", "定时发布前自动同步时，这么久内改过的文件（含字幕、封面、图片文件夹）留到下一次，免得发出没写完的；手动「同步」不等", 5, 1, 120, "分钟")}
      </div>
      <div class="section">
        <h3>更新</h3>
        <div class="setting" id="update-row">${updateRow()}</div>
        ${check("updateCheck", !st.noUpdateCheck, "自动检查更新", "启动一分钟后和之后每六小时看一次网盘（Flow 每次构建都会传上去），有新版本时侧栏「设置」上显示「新」")}
      </div>
      <div class="section">
        <h3>作品数据</h3>
        ${check("stats", !st.noStats, "自动读取作品数据", "定时发布的任务跑完后（最多每三小时一次）顺便读取各平台的播放、点赞和粉丝数；一天都没读过时自己打开浏览器读一次。在「数据」页查看")}
      </div>
      <div class="section">
        <h3>数据</h3>
        <div class="setting">
          <span class="label"><strong>数据目录</strong><small class="path">${esc(info.dataDir)}</small></span>
          <button data-act="open-data-dir">打开</button>
        </div>
        <div class="muted"><small>素材、任务、设置都在 data.json 里；chrome-profile 是自动化浏览器的登录信息。</small></div>
      </div>
    </div>`;
}

const when = (ms: number) => new Date(ms).toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" });

// updateRow is the version line of the settings: what the last check of
// the cloud drive found, and the buttons to check and to update.
export function updateRow() {
  const u = state.update;
  const current = u?.current || state.settings?.version || "";
  let note = "Flow 每次构建都会把新版本传到网盘";
  if (u?.installing) note = `正在下载 ${u.latest}：${mb(u.done)}${u.size ? ` / ${mb(u.size)}` : ""}…`;
  else if (u?.checking) note = "正在检查网盘…";
  else if (u?.error) note = `<span class="err">${esc(u.error)}</span>`;
  else if (u?.newer) note = `有新版本 ${esc(u.latest ?? "")}（${u.published ? `${when(u.published)} 发布，` : ""}${mb(u.size ?? 0)}）`;
  else if (u?.checked) note = `已是最新（网盘最新 ${esc(u.latest ?? "")}，${when(u.checked)} 检查）`;
  const busy = u?.checking || u?.installing;
  if (u?.local && !u.installing && !u.checking && !u.error) note = `本地构建，不自动检查；${note}`;
  return `<span class="label"><strong>版本 ${esc(current || "开发版")}${u?.local ? ` <span class="pill">本地构建</span>` : ""}</strong><small>${note}</small></span>
    <span class="row-buttons"><button data-act="check-update" ${busy ? "disabled" : ""}>检查更新</button>${
      u?.newer ? `<button class="primary" data-act="install-update" ${busy ? "disabled" : ""}>${u.installing ? "正在更新…" : `更新到 ${esc(u.latest ?? "")}`}</button>` : ""
    }</span>`;
}

export async function saveSettings(change: (s: SettingsInfo) => void) {
  const next = structuredClone(state.settings!);
  change(next);
  const info = await attempt(() => Settings.save(next.settings, next.openAtLogin));
  if (info) {
    state.settings = info;
    state.dailyUsed = info.dailyUsed ?? state.dailyUsed;
    applyLook(info);
  }
  triggerRender();
}

export const saveImport = (change: Partial<SettingsInfo["settings"]["import"]>) =>
  saveSettings((s) => (s.settings.import = { ...s.settings.import, ...change }));

export const saveUI = (change: Partial<NonNullable<SettingsInfo["settings"]["ui"]>>) =>
  saveSettings((s) => (s.settings.ui = { ...s.settings.ui, ...change }));

export function previewSettingsInput(el: HTMLInputElement) {
  const key = el.dataset.ui;
  if (!key || !state.settings) return;
  const info = structuredClone(state.settings);
  info.settings.ui = { ...info.settings.ui, [key]: key === "accent" ? el.value : Number(el.value) };
  applyLook(info);
  const out = el.nextElementSibling;
  if (out?.tagName === "OUTPUT") out.textContent = `${el.value}${key === "blur" ? "px" : "%"}`;
}

export function handleSettingsChange(cb: HTMLInputElement) {
  if (state.view === "settings" && state.settings && promoChange(cb, state.settings)) return;
  const key = cb.dataset.ui;
  if (key) return void saveUI({ [key]: key === "accent" ? cb.value : Number(cb.value) });
  const platform = cb.dataset.collection;
  if (platform) {
    return void saveSettings((s) => (s.settings.collections = { ...s.settings.collections, [platform]: cb.value.trim() }));
  }
  const limitPlat = cb.dataset.dailyLimit;
  if (limitPlat) {
    const n = Math.max(0, Math.min(999, Math.round(Number(cb.value)) || 0));
    return void saveSettings((s) => {
      const next = { ...(s.settings.dailyLimits ?? {}) };
      if (n > 0) next[limitPlat] = n;
      else delete next[limitPlat];
      s.settings.dailyLimits = next;
    });
  }
  const field = cb.dataset.imp;
  if (field) {
    const v = cb.type === "checkbox" ? cb.checked !== ("neg" in cb.dataset) : cb.type === "number" ? Math.round(Number(cb.value)) || 0 : cb.value.trim();
    return void saveImport({ [field]: v });
  }
  const id = cb.dataset.setting;
  if (!id) return;
  void saveSettings((s) => {
    if (id === "openAtLogin") s.openAtLogin = cb.checked;
    else if (id === "tray") s.settings.quitOnClose = !cb.checked;
    else if (id === "closeBrowser") s.settings.keepBrowser = !cb.checked;
    else if (id === "original") s.settings.original = cb.checked;
    else if (id === "quote") s.settings.quote = cb.value.trim();
    else if (id === "autoSync") s.settings.autoSync = cb.checked;
    else if (id === "updateCheck") s.settings.noUpdateCheck = !cb.checked;
    else if (id === "stats") s.settings.noStats = !cb.checked;
  });
}
