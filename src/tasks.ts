// The 任务 view and task table helpers, supporting surgical row updates for
// frequent upload progress events without wiping the whole page DOM.
import type { Task } from "./mygo";
import { platformName, state, taskKind, taskTitle, view } from "./state";
import { busy, esc, kindLabel, statusPill, timeText } from "./util";

type TaskTableMode = "overview" | "kind" | "material";

function taskRowCells(t: Task, mode: TaskTableMode) {
  const kind = mode === "overview" ? `<div class="muted"><small>${kindLabel(taskKind(t))}</small></div>` : "";
  return `${mode !== "material" ? `<td>${esc(taskTitle(t))}${kind}</td>` : ""}
    <td>${esc(platformName(t.platform))}<div class="muted"><small>${t.mode === "auto" ? "全自动" : "人工确认"}</small></div></td>
    <td>${statusPill(t.status)}</td>
    <td>${esc(t.step)}${t.error ? `<div class="err">${esc(t.error)}</div>` : ""}</td>
    <td class="muted"><small>${timeText(t.updatedAt)}</small></td>
    <td class="actions">${taskActions(t)}</td>`;
}

export function taskTable(tasks: Task[], mode: TaskTableMode) {
  return `<table><thead><tr>
    ${mode !== "material" ? "<th>素材</th>" : ""}<th>平台</th><th>状态</th><th>进度</th><th>更新时间</th><th></th></tr></thead>
    <tbody>${tasks
      .map((t) => `<tr data-task-row="${esc(t.id)}" data-task-table="${mode}">${taskRowCells(t, mode)}</tr>`)
      .join("")}</tbody></table>`;
}

// patchTaskRow updates an existing task row in place when only its step or
// timestamp changed, preserving text selection, hover state and scroll offset.
export function patchTaskRow(t: Task): boolean {
  const rows = view.querySelectorAll<HTMLTableRowElement>(`tr[data-task-row="${CSS.escape(t.id)}"]`);
  if (!rows.length) return false;
  rows.forEach((row) => {
    row.innerHTML = taskRowCells(t, row.dataset.taskTable as TaskTableMode);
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
const retryable = (t: Task) => {
  const m = state.materials.find((x) => x.id === t.materialId);
  return t.status === "failed" && !!m && !(t.platform in (m.published ?? {}));
};

function tasksInScope(scope = state.taskScope) {
  return scope === "all" ? state.tasks : state.tasks.filter((t) => taskKind(t) === scope);
}

export const retryableTasks = (tasks = tasksInScope()) => tasks.filter(retryable);

export function renderTasks() {
  const scopes = { all: state.tasks, video: tasksInScope("video"), article: tasksInScope("article") };
  const scope = state.taskScope;
  const scopedTasks = scopes[scope];
  const overview = scope === "all";
  const tab = (key: typeof scope, label: string) =>
    `<button class="${scope === key ? "active" : ""}" data-task-scope="${key}" aria-pressed="${scope === key}">${label} <small>${scopes[key].length}</small></button>`;
  const matchStatus = (t: Task, status: typeof state.taskStatus) =>
    !status || (status === "active" ? busy(t) : t.status === status);
  const tasks = scopedTasks.filter((t) => matchStatus(t, state.taskStatus));
  const failed = retryableTasks(scopedTasks).length;
  const statusChip = (status: typeof state.taskStatus, label: string) => {
    const count = scopedTasks.filter((t) => matchStatus(t, status)).length;
    const selected = state.taskStatus === status;
    return `<button class="chip ${selected ? "on" : ""}" data-task-status="${status}" aria-pressed="${selected}">${label} <small>${count}</small></button>`;
  };
  view.innerHTML = `
    <div class="view-head"><h2>任务</h2>
      <div class="kind-tabs inline" role="group" aria-label="任务类型">${tab("all", "总览")}${tab("video", "视频")}${tab("article", "文章")}</div>
      ${failed ? `<button data-act="retry-failed" title="把这一页失败的任务重新排队；已经在该平台发布成功的不会重发">重试失败的（${failed}）</button>` : ""}
      <button data-act="clear-tasks" title="清除视频和文章中已发布、失败和已取消的任务记录；待确认的会保留">清除已结束</button></div>
    <div class="view-body">
      <div class="chips task-filters" role="group" aria-label="任务状态">
        ${statusChip("", "全部")}${statusChip("review", "待确认")}${statusChip("failed", "失败")}${statusChip("active", "进行中")}${statusChip("success", "已发布")}${statusChip("canceled", "已取消")}
      </div>
      ${scopedTasks.length === 0
        ? `<div class="empty"><strong>还没有${overview ? "发布" : kindLabel(scope)}任务</strong><span>在素材库选好平台后点「开始发布」</span></div>`
        : tasks.length === 0 ? `<div class="empty"><strong>该状态下没有任务</strong></div>` : taskTable(tasks, overview ? "overview" : "kind")}
    </div>`;
}
