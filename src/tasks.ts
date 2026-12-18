// The 任务 view and task table helpers, supporting surgical row updates for
// frequent upload progress events without wiping the whole page DOM.
import type { Task } from "./mygo";
import { platformName, state, taskKind, taskTitle, view } from "./state";
import { busy, esc, statusPill, timeText } from "./util";

function taskRowCells(t: Task, showMaterial: boolean) {
  return `${showMaterial ? `<td>${esc(taskTitle(t))}</td>` : ""}
    <td>${esc(platformName(t.platform))}<div class="muted"><small>${t.mode === "auto" ? "全自动" : "人工确认"}</small></div></td>
    <td>${statusPill(t.status)}</td>
    <td>${esc(t.step)}${t.error ? `<div class="err">${esc(t.error)}</div>` : ""}</td>
    <td class="muted"><small>${timeText(t.updatedAt)}</small></td>
    <td class="actions">${taskActions(t)}</td>`;
}

export function taskTable(tasks: Task[], showMaterial: boolean) {
  return `<table><thead><tr>
    ${showMaterial ? "<th>素材</th>" : ""}<th>平台</th><th>状态</th><th>进度</th><th>更新时间</th><th></th></tr></thead>
    <tbody>${tasks
      .map((t) => `<tr data-task-row="${esc(t.id)}" data-show-mat="${showMaterial ? "1" : ""}">${taskRowCells(t, showMaterial)}</tr>`)
      .join("")}</tbody></table>`;
}

// patchTaskRow updates an existing task row in place when only its step or
// timestamp changed, preserving text selection, hover state and scroll offset.
export function patchTaskRow(t: Task): boolean {
  const rows = view.querySelectorAll<HTMLTableRowElement>(`tr[data-task-row="${CSS.escape(t.id)}"]`);
  if (!rows.length) return false;
  rows.forEach((row) => {
    row.innerHTML = taskRowCells(t, row.dataset.showMat === "1");
  });
  return true;
}

function taskActions(t: Task) {
  const b: string[] = [];
  if (t.status === "running" || t.status === "pending") b.push(`<button data-cancel="${t.id}">取消</button>`);
  if (t.status === "review") b.push(`<button class="primary" data-done="${t.id}">我已提交</button>`);
  const gone = !state.materials.some((m) => m.id === t.materialId);
  if (t.shot) b.push(`<button data-shot="${t.id}" title="失败时页面的样子">截图</button>`);
  if (t.status === "failed") b.push(`<button data-done="${t.id}" title="平台上其实已经发出去了">标为成功</button>`);
  if (!gone && (t.status === "failed" || t.status === "canceled" || t.status === "review"))
    b.push(`<button data-retry="${t.id}">重试</button>`);
  if (!busy(t)) b.push(`<button class="danger ghost" data-del-task="${t.id}">删除</button>`);
  return b.join(" ");
}

// retryable reports whether a failed task is worth another try: its
// material is still there and has not gone out to the platform since.
export const retryable = (t: Task) => {
  const m = state.materials.find((x) => x.id === t.materialId);
  return t.status === "failed" && !!m && !(t.platform in (m.published ?? {}));
};

// renderTasks lists the tasks of videos or of articles, as the library
// does its materials.
export function renderTasks() {
  const count = (k: string) => state.tasks.filter((t) => taskKind(t) === k).length;
  const tab = (k: string, label: string) =>
    `<button class="${state.kind === k ? "active" : ""}" data-act="kind" data-kind="${k}">${label} <small>${count(k)}</small></button>`;
  const kindTasks = state.tasks.filter((t) => taskKind(t) === state.kind);
  const matchStatus = (t: Task, st: string) =>
    !st || (st === "active" ? t.status === "pending" || t.status === "running" : t.status === st);
  const tasks = kindTasks.filter((t) => matchStatus(t, state.taskStatus));
  const failed = kindTasks.filter(retryable).length;
  const statusChip = (st: typeof state.taskStatus, label: string) => {
    const n = kindTasks.filter((t) => matchStatus(t, st)).length;
    return `<button class="chip ${state.taskStatus === st ? "on" : ""}" data-task-status="${st}">${label} <small>${n}</small></button>`;
  };
  view.innerHTML = `
    <div class="view-head"><h2>任务</h2>
      <div class="kind-tabs inline">${tab("video", "视频")}${tab("article", "文章")}</div>
      ${failed ? `<button data-act="retry-failed" title="把这一页失败的任务重新排队；已经在该平台发布成功的不会重发">重试失败的（${failed}）</button>` : ""}
      <button data-act="clear-tasks" title="清除已发布、失败和已取消的任务记录；待确认的会保留">清除已结束</button></div>
    <div class="view-body">${
      kindTasks.length === 0
        ? `<div class="empty"><strong>还没有${state.kind === "video" ? "视频" : "文章"}任务</strong><span>在素材库选好平台后点「开始发布」</span></div>`
        : `<div class="chips task-filters">${statusChip("", "全部")}${statusChip("review", "待确认")}${statusChip("failed", "失败")}${statusChip("active", "进行中")}${statusChip("success", "已发布")}</div>` +
          (tasks.length === 0 ? `<div class="empty"><strong>该状态下没有任务</strong></div>` : taskTable(tasks, true))
    }</div>`;
}
