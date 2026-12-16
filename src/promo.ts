// The settings page's 引流 section: the promo line added at the end of
// what goes out, a code per platform, and the pass where the codes are
// made and counted. main.ts draws it into the settings and passes its
// changes and clicks on.
import { Promo } from "./mygo";
import type { Promo as PromoSettings, PromoCode, SettingsInfo } from "./mygo";
import { esc } from "./util";

type Host = {
  toast: (msg: string, bad?: boolean) => void;
  render: () => void;
  save: (change: (s: SettingsInfo) => void) => Promise<void>;
};
let host: Host = { toast: () => {}, render: () => {}, save: async () => {} };

const s = {
  codes: null as PromoCode[] | null,
  busy: "" as "" | "create" | "read",
  error: "",
};

export function initPromo(h: Host) {
  host = h;
}

const lines = (v?: string[]) => (v ?? []).join("\n");

// Which folds of the section are open; kept across redraws (the settings
// page redraws on every save) for as long as the app runs.
const folds: Record<string, boolean> = { platforms: false, uses: true };
document.addEventListener(
  "toggle",
  (e) => {
    const el = e.target as HTMLDetailsElement;
    if (el.dataset?.promoFold) folds[el.dataset.promoFold] = el.open;
  },
  true,
);
const fold = (id: string, summary: string, body: string) =>
  `<details class="promo-fold" data-promo-fold="${id}" ${folds[id] ? "open" : ""}><summary>${summary}</summary><div class="promo-scroll">${body}</div></details>`;

export function promoSection(info: SettingsInfo) {
  const p = info.settings.promo ?? ({} as PromoSettings);
  const d = info.promoDefaults;
  const enabled = (id: string) => p.platforms?.[id] ?? !d.off.includes(id);
  const on = !!p.on;
  const setting = (title: string, note: string, html: string) => `<div class="setting">
      <span class="label"><strong>${title}</strong><small>${note}</small></span>${html}</div>`;
  const rows = d.platforms
    .map((x) => {
      const on = enabled(x.id);
      return `<label class="promo-row ${on ? "" : "off"}">
        <input type="checkbox" data-promo-on="${x.id}" ${on ? "checked" : ""} />
        <span class="n">${esc(x.name)}</span>
        <input type="text" class="promo-code" data-promo-code="${x.id}" value="${esc(p.codes?.[x.id] ?? "")}" placeholder="${esc(x.code)}" maxlength="24" ${on ? "" : "disabled"} /></label>`;
    })
    .join("");
  const codes = s.codes;
  const table = codes
    ? fold("uses", `领取情况 <small class="muted">${codes.length} 个口令，共领 ${codes.reduce((n, c) => n + (c.found ? c.uses : 0), 0)} 次</small>`, `<table class="stats-table promo-uses"><thead><tr><th>平台</th><th>口令</th><th>渠道</th><th class="num">领取次数</th><th>状态</th></tr></thead><tbody>${codes
        .map(
          (c) => `<tr><td>${esc(c.name)}</td><td><code>${esc(c.code)}</code></td><td class="muted">${esc(c.channel)}</td><td class="num">${c.found ? c.uses : "—"}</td><td>${
            c.error ? `<span class="err">${esc(c.error)}</span>` : c.found ? (c.active ? `<span class="pill ok">可领取</span>` : `<span class="pill warn">已停用</span>`) : `<span class="muted">通行证上还没有</span>`
          }</td></tr>`,
        )
        .join("")}</tbody></table>`)
    : "";
  return `<div class="section" id="promo-sec">
      <h3>引流</h3>
      <label class="setting">
        <span class="label"><strong>发布时加引流语</strong><small>在视频简介、文章结尾加一句引流语，口令按平台区分，通行证按口令统计读者从哪来；平台字数不够时先截短正文，放不下就不加。重试、续跑也只加一次</small></span>
        <input type="checkbox" data-promo="on" ${on ? "checked" : ""} /></label>
      ${
        on
          ? `<div class="promo-lines">
        <label class="r-field"><span>视频简介结尾（一行一条，按发布轮换）</span><textarea data-promo="video" rows="3" spellcheck="false" placeholder="${esc(lines(d.video))}">${esc(lines(p.video))}</textarea></label>
        <label class="r-field"><span>文章结尾（一行一条，按发布轮换）</span><textarea data-promo="article" rows="3" spellcheck="false" placeholder="${esc(lines(d.article))}">${esc(lines(p.article))}</textarea></label>
        <small class="muted">留空用灰字的内置引流语。<b>{口令}</b> 换成下面各平台的口令。别写网址、微信、私信这类，平台会当成站外导流；保存和发布时都会查违禁词，命中红线的不加，在任务步骤里注明。</small>
      </div>
      ${fold(
        "platforms",
        `各平台口令 <small class="muted">${d.platforms.filter((x) => enabled(x.id)).length}/${d.platforms.length} 个平台加引流语；点开改</small>`,
        `<small class="muted">关掉的平台不加；口令 2–24 位字母、数字或汉字，各平台不能重复，留空用灰字的默认</small><div class="promo-grid">${rows}</div>`,
      )}`
          : ""
      }
      <h4>通行证</h4>
      ${setting(
        "通行证地址",
        "口令建在这里，读者在通行证账号中心「兑换码」里输入口令领取",
        `<input type="text" class="setting-text" data-promo="passUrl" value="${esc(p.passUrl ?? "")}" placeholder="${esc(d.passUrl)}" />`,
      )}
      ${setting(
        "运维令牌",
        p.hasToken ? "已设置（只存在这台电脑上，不会显示出来）；要换就直接填新的" : "在通行证后台「运维令牌」生成后填这里，只存在这台电脑上",
        `<span class="row-buttons"><input type="password" class="setting-text" data-promo="passToken" autocomplete="off" value="" placeholder="${p.hasToken ? "已设置，留空不改" : "粘贴运维令牌"}" />${
          p.hasToken ? `<button class="ghost" data-promo-act="clear-token">清除</button>` : ""
        }</span>`,
      )}
      ${setting(
        "口令",
        s.error ? `<span class="err">${esc(s.error)}</span>` : "按上面开着的平台在通行证建口令（已有的不动，可以反复点），再显示每个口令被领了几次",
        `<span class="row-buttons"><button data-promo-act="create" ${s.busy || !p.hasToken ? "disabled" : ""}>${s.busy === "create" ? "正在创建…" : "在通行证创建这些口令"}</button><button class="ghost" data-promo-act="read" ${s.busy || !p.hasToken ? "disabled" : ""}>${s.busy === "read" ? "正在读取…" : "刷新领取次数"}</button></span>`,
      )}
      ${table}
    </div>`;
}

// promoChange saves a change in the section; it reports whether el was
// one of its controls.
export function promoChange(el: HTMLInputElement | HTMLTextAreaElement, info: SettingsInfo): boolean {
  const d = el.dataset;
  const merge = (change: (p: PromoSettings) => void) =>
    void host.save((next) => {
      const p = { ...(next.settings.promo ?? {}) } as PromoSettings;
      change(p);
      next.settings.promo = p;
    });
  if (d.promo) {
    const v = el.value;
    merge((p) => {
      if (d.promo === "on") p.on = (el as HTMLInputElement).checked;
      else if (d.promo === "video" || d.promo === "article") p[d.promo] = v.split("\n").map((x) => x.trim()).filter(Boolean);
      else if (d.promo === "passUrl") p.passUrl = v.trim();
      else if (d.promo === "passToken") p.passToken = v.trim();
    });
    return true;
  }
  if (d.promoOn) {
    const id = d.promoOn;
    const checked = (el as HTMLInputElement).checked;
    merge((p) => (p.platforms = { ...(p.platforms ?? {}), [id]: checked }));
    return true;
  }
  if (d.promoCode) {
    const id = d.promoCode;
    merge((p) => (p.codes = { ...(p.codes ?? {}), [id]: el.value.trim() }));
    return true;
  }
  return false;
}

// promoClick runs the section's buttons; it reports whether target was one.
export async function promoClick(target: HTMLElement): Promise<boolean> {
  const act = target.dataset.promoAct;
  if (!act) return false;
  if (act === "clear-token") {
    await Promo.clearToken();
    s.codes = null;
    await host.save(() => {});
    host.toast("已清除运维令牌");
    return true;
  }
  s.busy = act === "create" ? "create" : "read";
  s.error = "";
  host.render();
  try {
    s.codes = act === "create" ? await Promo.createCodes() : await Promo.codes();
    if (act === "create") host.toast("口令已在通行证建好");
  } catch (err) {
    s.error = err instanceof Error ? err.message : String(err);
  } finally {
    s.busy = "";
  }
  host.render();
  return true;
}
