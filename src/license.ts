// The license: with a license key or during the 7-day trial the app is
// used freely; otherwise the lock screen covers it, with the key box and
// the way to buy one. The settings page shows the license in its 授权
// section. The license itself is checked in Go (licensing.go).
import { License, events } from "./mygo";
import type { LicenseInfo } from "./mygo";
import { esc } from "./util";

type Host = {
  toast: (msg: string, bad?: boolean) => void;
  ask: (message: string, opts?: { title?: string; ok?: string; danger?: boolean }) => Promise<boolean>;
  // settingsShown redraws the 授权 section when the settings page is open.
  settingsShown: () => boolean;
};

let host: Host;
let info: LicenseInfo | null = null;
let busy = false;

const lock = document.getElementById("lock")!;
const day = (iso?: string | null) => (iso ? new Date(iso).toLocaleDateString("zh-CN") : "");

export async function initLicense(h: Host) {
  host = h;
  events.licenseChanged.on(show);
  lock.addEventListener("click", (e) => {
    const b = (e.target as HTMLElement).closest<HTMLButtonElement>("button[data-act]");
    if (b) void licenseAction(b.dataset.act!, lock);
  });
  lock.addEventListener("submit", (e) => {
    e.preventDefault();
    void licenseAction("license-activate", lock);
  });
  show(await License.get());
}

function show(next: LicenseInfo) {
  info = next;
  lock.hidden = info.pro;
  if (!info.pro) lock.innerHTML = lockCard(info);
  const row = document.getElementById("license-row");
  if (row && host.settingsShown()) row.innerHTML = licenseRow();
}

function lockCard(l: LicenseInfo) {
  const why = l.trialUsed
    ? "7 天试用已经结束，输入授权码后继续使用。"
    : "首次使用需要联网领取 7 天免费试用；联网后点「重新检查」。也可以直接输入授权码。";
  return `<div class="lock-card">
    <h2>Publisher 需要授权</h2>
    <p>${why}</p>
    ${l.note ? `<p class="note">${esc(l.note)}</p>` : ""}
    <form class="license-form">
      <input id="license-key" type="text" autocomplete="off" spellcheck="false" placeholder="PUB-XXXX-XXXX-XXXX-XXXX" aria-label="授权码" />
      <button class="primary" type="submit" ${busy ? "disabled" : ""}>${busy ? "正在激活…" : "激活"}</button>
    </form>
    <div class="row-buttons">
      <button data-act="license-shop">去 Haowu 通行证购买</button>
      <button data-act="license-refresh" ${busy ? "disabled" : ""}>重新检查</button>
    </div>
    <small>一个授权可以在 2 台电脑上使用；换电脑时先在这台电脑退出授权，或在通行证账号中心解绑。</small>
  </div>`;
}

// licenseRow is the settings page's 授权 line.
export function licenseRow() {
  const l = info;
  if (!l) return "";
  let title = "未授权";
  let note = l.note ? `<span class="err">${esc(l.note)}</span>` : "";
  if (l.state === "licensed") {
    title = `已授权 · ${esc(l.plan || "专业版")}`;
    note = `${esc(l.key)}，${l.expires ? `${day(l.expires)} 到期` : "永久有效"}；断网也能用到 ${day(l.renewBefore)}，联网后自动续期`;
  } else if (l.state === "trial") {
    title = "试用中";
    note = `试用到 ${day(l.expires)}，到期后需要授权码才能继续使用`;
  }
  const buttons =
    l.state === "licensed"
      ? `<button data-act="license-refresh" ${busy ? "disabled" : ""}>刷新</button><button data-act="license-deactivate" ${busy ? "disabled" : ""}>退出授权</button>`
      : `<input id="license-key" class="license-inline" type="text" autocomplete="off" spellcheck="false" placeholder="输入授权码" aria-label="授权码" /><button class="primary" data-act="license-activate" ${busy ? "disabled" : ""}>激活</button><button data-act="license-shop">购买</button>`;
  return `<span class="label"><strong>${title}</strong><small>${note}</small></span><span class="row-buttons">${buttons}</span>`;
}

// licenseAction handles the license buttons of the lock screen and the
// settings page (root is where the key box is). It reports whether act was
// one of them.
export async function licenseAction(act: string, root: ParentNode): Promise<boolean> {
  const run = async (fn: () => Promise<LicenseInfo>, done: string) => {
    busy = true;
    const buttons = [...root.querySelectorAll<HTMLButtonElement>("button")];
    buttons.forEach((b) => (b.disabled = true));
    try {
      const next = await fn();
      busy = false;
      show(next);
      host.toast(done);
    } catch (err) {
      // The typed key stays in its box for another try.
      host.toast(err instanceof Error ? err.message : String(err), true);
    } finally {
      busy = false;
      buttons.forEach((b) => (b.disabled = false));
    }
  };
  switch (act) {
    case "license-activate": {
      const key = root.querySelector<HTMLInputElement>("#license-key")?.value.trim() ?? "";
      if (!key) return host.toast("请输入授权码", true), true;
      await run(() => License.activate(key), "授权成功，感谢支持");
      return true;
    }
    case "license-refresh":
      await run(() => License.refresh(), "已重新检查授权");
      return true;
    case "license-deactivate":
      if (!(await host.ask("这台电脑退出授权后，授权码可以拿到另一台电脑上激活；这台电脑就不能再用了（试用期内除外）。", { title: "退出授权", ok: "退出授权", danger: true }))) return true;
      await run(() => License.deactivate(), "已退出授权");
      return true;
    case "license-shop":
      await License.openShop().catch((err) => host.toast(String(err), true));
      return true;
  }
  return false;
}
