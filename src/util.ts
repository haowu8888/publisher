// Helpers the page's modules share.
import type { Task } from "./mygo";

export const $ = <T extends HTMLElement>(sel: string, root: ParentNode = document) => root.querySelector<T>(sel)!;

export const esc = (s: string) => s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);

export const timeText = (iso: string) => {
  const d = new Date(iso);
  return d.getFullYear() < 2000 ? "从未" : d.toLocaleString("zh-CN", { hour12: false });
};

// whenText is a coming time as 今天 20:00, 明天 12:00 or 11/28 09:30.
export function whenText(iso: string) {
  const d = new Date(iso);
  const days = Math.round((new Date(d).setHours(0, 0, 0, 0) - new Date().setHours(0, 0, 0, 0)) / 86400000);
  const hm = d.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", hour12: false });
  const day = ["今天", "明天", "后天"][days] ?? d.toLocaleDateString("zh-CN", { month: "numeric", day: "numeric" });
  return `${day} ${hm}`;
}

export const statusText: Record<string, [string, string]> = {
  pending: ["排队中", ""],
  running: ["进行中", "info"],
  review: ["待确认", "warn"],
  success: ["已发布", "ok"],
  failed: ["失败", "bad"],
  canceled: ["已取消", ""],
};

export const statusPill = (s: string) => {
  const [text, cls] = statusText[s] ?? [s, ""];
  return `<span class="pill ${cls}">${text}</span>`;
};

// The creation statements Bilibili offers, in its words, as services.go lists them.
export const statements = ["内容无需标注", "含AI生成内容", "含虚构演绎内容"];

export const kindLabel = (k: string) => (k === "video" ? "视频" : "文章");

export const busy = (t: Task) => t.status === "pending" || t.status === "running";

export const mb = (n: number) => `${(n / 1048576).toFixed(1)} MB`;

// moveButton puts the material id just before target in import order,
// the order the schedule publishes in, or after it.
export function moveButton(id: string, target: string | undefined, after: boolean, on: boolean, label: string, title: string) {
  return `<button class="ghost" data-act="move" data-id="${id}" data-target="${target ?? ""}" ${after ? `data-after="1"` : ""} title="${title}" ${on ? "" : "disabled"}>${label}</button>`;
}
