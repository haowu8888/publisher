// Shared frontend state, modal dialog, toast notifications and navigation hooks.
import type { AccountInfo, FolderInfo, Material, ScheduleInfo, SettingsInfo, StatsInfo, SyncInfo, Task, UpdateState } from "./mygo";
import { $, esc } from "./util";

export type View = "library" | "accounts" | "tasks" | "schedule" | "topics" | "activities" | "data" | "reports" | "settings";

export const state = {
  view: "library" as View,
  materials: [] as Material[],
  accounts: [] as AccountInfo[],
  tasks: [] as Task[],
  selected: "" as string,
  // Which kind of material the library lists.
  kind: "video" as "video" | "article",
  // What the library's search box holds.
  query: "",
  // Platforms ticked per material, kept while switching between them.
  picks: {} as Record<string, string[]>,
  mode: "auto" as "review" | "auto",
  // Platforms whose login, or login check, is in progress.
  loggingIn: new Set<string>(),
  checking: new Set<string>(),
  sync: null as SyncInfo | null,
  schedule: null as ScheduleInfo | null,
  // The folders the library syncs from, and whether their list is open.
  folders: [] as FolderInfo[],
  showFolders: false,
  settings: null as SettingsInfo | null,
  dailyUsed: {} as Record<string, number>,
  update: null as UpdateState | null,
  stats: null as StatsInfo | null,
  // How the 数据 page orders and filters its works.
  statsSort: "time" as "time" | "views",
  statsQuery: "",
  statsDays: 0,
  statsHideEmpty: true,
  dataCardsOpen: true,
  dataDailyOpen: true,
  dataWorksOpen: true,
  dataHideIdle: false,
  // How the 任务 page filters by kind and status.
  taskScope: "all" as "all" | "video" | "article",
  taskStatus: "" as "" | "active" | "review" | "success" | "failed" | "canceled",
};

export const view = $("#view");

let navRender: () => void = () => {};
let navSetView: (v: View) => void = () => {};

export function registerNav(fn: { render: () => void; setView: (v: View) => void }) {
  navRender = fn.render;
  navSetView = fn.setView;
}

export const triggerRender = () => navRender();
export const navigateTo = (v: View) => navSetView(v);

let toastTimer = 0;
export function toast(msg: string, error = false) {
  const el = $("#toast");
  el.textContent = msg;
  el.className = error ? "toast error" : "toast";
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => (el.hidden = true), error ? 6000 : 2500);
}

export interface AskOptions {
  title?: string;
  ok?: string;
  cancel?: string;
  // danger paints the confirming button red, for deleting.
  danger?: boolean;
  // detail lists what the action touches, in a box that scrolls.
  detail?: string[];
}

// ask asks the user to confirm in a dialog of the app's own look, in place
// of the browser's confirm(). Escape, the cancel button or a click beside
// the dialog says no.
export function ask(message: string, opts: AskOptions = {}): Promise<boolean> {
  const dlg = $<HTMLDialogElement>("#ask");
  // One question at a time: a second one while the first is open, as from
  // a double click, is answered no (showModal would throw).
  if (dlg.open) return Promise.resolve(false);
  dlg.innerHTML = `<form method="dialog">
      ${opts.title ? `<h3>${esc(opts.title)}</h3>` : ""}
      <p>${esc(message)}</p>
      ${opts.detail?.length ? `<ul class="ask-detail">${opts.detail.map((d) => `<li>${esc(d)}</li>`).join("")}</ul>` : ""}
      <div class="ask-buttons">
        <button value="no" type="submit">${esc(opts.cancel ?? "取消")}</button>
        <button value="yes" type="submit" class="${opts.danger ? "danger-fill" : "primary"}" autofocus>${esc(opts.ok ?? "确定")}</button>
      </div>
    </form>`;
  return new Promise((resolve) => {
    dlg.returnValue = "";
    dlg.onclose = () => resolve(dlg.returnValue === "yes");
    dlg.onclick = (e) => {
      if (e.target === dlg) dlg.close("no"); // the backdrop
    };
    dlg.showModal();
  });
}

// Runs an action, showing its error instead of throwing.
export async function attempt<T>(fn: () => Promise<T>): Promise<T | undefined> {
  try {
    return await fn();
  } catch (err) {
    toast(err instanceof Error ? err.message : String(err), true);
  }
}

export const platformName = (id: string) => state.accounts.find((a) => a.id === id)?.name ?? id;

// taskTitle is the title of the material a task publishes, kept on the
// task for one since deleted.
export const taskTitle = (t: Task) => state.materials.find((m) => m.id === t.materialId)?.title ?? `${t.title || "（无标题）"}（已删除）`;

// taskKind is the kind of material a task publishes.
export const taskKind = (t: Task) => state.materials.find((m) => m.id === t.materialId)?.kind ?? t.kind ?? "video";

export function putMaterial(m: Material) {
  const i = state.materials.findIndex((x) => x.id === m.id);
  if (i >= 0) state.materials[i] = m;
}

export function putAccount(a: AccountInfo) {
  const i = state.accounts.findIndex((x) => x.id === a.id);
  if (i >= 0) state.accounts[i] = a;
}

export function renderBadge() {
  const n = state.tasks.filter((t) => t.status === "running" || t.status === "pending").length;
  const el = $("#running-badge");
  el.hidden = n === 0;
  el.textContent = String(n);
  $("#schedule-on").hidden = !state.schedule?.schedule.enabled;
  $("#update-badge").hidden = !state.update?.newer;
}

export function renderStatsBadge() {
  $("#stats-badge").hidden = !state.stats?.running;
}
