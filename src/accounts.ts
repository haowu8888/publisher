// The 账号 view: login checks, QR logins and Chrome extension sync instructions.
import { Accounts } from "./mygo";
import type { AccountInfo } from "./mygo";
import { ask, attempt, platformName, putAccount, state, toast, triggerRender, view } from "./state";
import { esc, timeText } from "./util";

export function renderAccounts() {
  const kindText: Record<string, string> = { video: "视频", article: "文章" };
  const grid = `
    <div class="acc-grid">
    ${state.accounts
      .map((a) => {
        const busy = state.loggingIn.has(a.id);
        const checking = state.checking.has(a.id);
        return `<div class="acc">
          <div class="head"><strong>${esc(a.name)} ${a.kinds.map((k) => `<span class="pill">${kindText[k] ?? k}</span>`).join(" ")}</strong>
            ${a.loggedIn ? `<span class="pill ok">已登录</span>` : `<span class="pill warn">未登录</span>`}</div>
          <div class="muted"><small>上次检测：${timeText(a.checkedAt)}</small>
            ${a.ready ? "" : ` · <span class="pill">自动发布开发中</span>`}</div>
          ${a.loginNote ? `<div class="muted"><small>${esc(a.loginNote)}</small></div>` : ""}
          <div class="row">
            <button class="${a.loggedIn ? "" : "primary"}" data-login="${a.id}" ${busy ? "disabled" : ""}>${busy ? "等待扫码登录…" : a.loggedIn ? "重新登录" : "登录"}</button>
            <button class="ghost" data-check="${a.id}" ${checking ? "disabled" : ""}>${checking ? "检测中…" : "检测"}</button>
          </div></div>`;
      })
      .join("")}</div>`;
  view.innerHTML = `
    <div class="view-head"><h2>账号</h2>
      <div class="row">
        <button data-act="check-all" ${state.checking.size ? "disabled" : ""}>${state.checking.size ? "检测中…" : "一键检测"}</button>
        <button data-act="login-all">一键重新登录</button>
        <button class="ghost" data-act="close-browser">关闭自动化浏览器</button>
      </div></div>
    <div class="view-body">
      <div class="section sync">
        <h3>从日常 Chrome 同步登录（免扫码）</h3>
        <div class="muted">你平时用的 Chrome 里已经登录过的平台，可以用配套扩展一键把登录状态复制过来：</div>
        <ol>
          <li>在 Chrome 地址栏打开 <code>chrome://extensions</code>，打开右上角「开发者模式」</li>
          <li>点「加载已解压的扩展程序」，选择扩展目录 <span class="path">${esc(state.sync?.extensionDir ?? "")}</span></li>
          <li>保持本应用打开，点 Chrome 工具栏里的「Publisher 登录同步」扩展 →「一键同步全部」，或勾选平台后「同步所选」（已装旧版扩展的，在扩展页点它的刷新按钮更新）</li>
        </ol>
        ${state.sync?.error ? `<div class="err">${esc(state.sync.error)}</div>` : ""}
        <div class="row">
          <button data-act="open-ext">打开扩展目录</button>
          <button class="ghost" data-act="copy-ext-url">复制 chrome://extensions</button>
        </div>
      </div>
      <div class="notice">也可以点平台的「登录」，在本应用的<strong>独立 Chrome 窗口</strong>里扫码登录。登录状态保存在本应用的浏览器配置里，一般长期有效；发布前若提示未登录，回到这里重新同步或登录。</div>
      ${grid}
    </div>`;
}

export async function login(id: string) {
  if (state.loggingIn.has(id)) return;
  state.loggingIn.add(id);
  triggerRender();
  const a = await attempt(() => Accounts.login(id));
  state.loggingIn.delete(id);
  if (a) {
    putAccount(a);
    toast(`${a.name} 登录成功`);
  }
  triggerRender();
}

export async function check(id: string) {
  state.checking.add(id);
  triggerRender();
  const a = await attempt(() => Accounts.check(id));
  state.checking.delete(id);
  if (a) putAccount(a);
  triggerRender();
  return a;
}

// Checks every platform, one at a time as they share the browser.
export async function checkAll() {
  const ids = state.accounts.map((a) => a.id);
  ids.forEach((id) => state.checking.add(id));
  const out: AccountInfo[] = [];
  for (const id of ids) {
    const a = await check(id);
    if (a) out.push(a);
  }
  const offline = out.filter((a) => !a.loggedIn).map((a) => a.name);
  toast(offline.length ? `检测完成，未登录：${offline.join("、")}` : `检测完成，${out.length} 个平台都已登录`, offline.length > 0);
}

// Opens the login page of every platform that is logged out, or of every
// one when all are logged in, each in its own tab.
export async function loginAll() {
  let ids = state.accounts.filter((a) => !a.loggedIn).map((a) => a.id);
  if (ids.length === 0) {
    if (!(await ask("所有平台都显示已登录，要全部重新登录吗？", { title: "全部重新登录", ok: "全部重新登录" }))) return;
    ids = state.accounts.map((a) => a.id);
  } else if (
    !(await ask(`在自动化浏览器里打开 ${ids.map(platformName).join("、")} 的登录页，请逐个扫码登录。`, { title: "打开登录页", ok: "打开" }))
  )
    return;
  ids.forEach((id) => void login(id));
}
