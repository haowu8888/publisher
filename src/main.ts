// Application entry point: coordinates view navigation, delegated DOM actions
// and Go backend event subscriptions across the page modules.
import { activityClick, applyActivities, loadActivities, renderActivities } from "./activity";
import { onFileDrop } from "mygo-runtime";
import { check, checkAll, login, loginAll, renderAccounts } from "./accounts";
import { drawDaily, patchStatsProgress, refreshStats, renderData, statsTableMarkup } from "./data";
import {
  importWith,
  keepEdits,
  matches,
  materialItems,
  published,
  refreshFolders,
  refreshLibraryTasks,
  renderLibrary,
  saveSelected,
  showFolders,
  shownMaterials,
} from "./library";
import { initLicense, licenseAction } from "./license";
import { Accounts, Data, Library, Publisher, Scheduler, Settings, Updates, events } from "./mygo";
import { initPromo, promoClick } from "./promo";
import {
  initRadar,
  invalidateReports,
  loadRadar,
  loadReports,
  radarClick,
  radarInput,
  reportsPage,
  takeRadar,
  takeRadarProgress,
  topicsPage,
  updateRadarStatus,
} from "./radar";
import { bindDragDrop, moveMaterial, pendingSection, readSchedule, refreshSchedule, renderSchedule } from "./schedule";
import {
  applyLook,
  handleSettingsChange,
  openDailyLimits,
  previewSettingsInput,
  renderSettings,
  saveImport,
  saveSettings,
  saveUI,
  updateRow,
} from "./settings";
import {
  ask,
  attempt,
  platformName,
  putAccount,
  putMaterial,
  registerNav,
  renderBadge,
  renderStatsBadge,
  state,
  taskTitle,
  toast,
  view,
} from "./state";
import type { View } from "./state";
import { patchTaskRow, renderTasks, retryableTasks } from "./tasks";
import { $, busy, mb } from "./util";

// ---- Navigation ----

let renderedView: View | "" = "";

function render() {
  const body = view.querySelector<HTMLElement>(".view-body");
  const top = renderedView === state.view ? (body?.scrollTop ?? 0) : 0;
  const scrolls = new Map<string, [number, number]>();
  if (renderedView === state.view) {
    view.querySelectorAll<HTMLElement>("[data-scroll]").forEach((el) => scrolls.set(el.dataset.scroll!, [el.scrollTop, el.scrollLeft]));
  }
  const focusedId = document.activeElement instanceof HTMLInputElement ? document.activeElement.id : "";
  const selStart = document.activeElement instanceof HTMLInputElement ? document.activeElement.selectionStart : null;
  if (state.view === "library") renderLibrary();
  else if (state.view === "accounts") renderAccounts();
  else if (state.view === "schedule") renderSchedule();
  else if (state.view === "activities") renderActivities();
  else if (state.view === "settings") renderSettings();
  else if (state.view === "data") renderData();
  else if (state.view === "topics") view.innerHTML = topicsPage();
  else if (state.view === "reports") view.innerHTML = reportsPage();
  else renderTasks();
  renderedView = state.view;
  const again = view.querySelector<HTMLElement>(".view-body");
  if (again) again.scrollTop = top;
  view.querySelectorAll<HTMLElement>("[data-scroll]").forEach((el) => {
    const pos = scrolls.get(el.dataset.scroll!);
    if (pos) {
      el.scrollTop = pos[0];
      el.scrollLeft = pos[1];
    }
  });
  if (focusedId) {
    const inp = document.querySelector<HTMLInputElement>(`#${focusedId}`);
    if (inp && (focusedId === "stats-search" || focusedId === "r-search" || focusedId === "mat-search" || focusedId === "ac-search")) {
      inp.focus();
      if (selStart != null) inp.setSelectionRange(selStart, selStart);
    }
  }
  if (state.view === "data") drawDaily();
  renderBadge();
}

const typingInEditor = () => {
  const el = document.activeElement;
  return !!el?.closest("#editor") && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT");
};

async function refreshDailyUsed() {
  const prev = JSON.stringify(state.dailyUsed);
  state.dailyUsed = (await Publisher.dailyUsed()) ?? {};
  return JSON.stringify(state.dailyUsed) !== prev;
}

function setView(v: View) {
  state.view = v;
  document.querySelectorAll<HTMLButtonElement>(".nav-item").forEach((b) => b.classList.toggle("active", b.dataset.view === v));
  render();
  view.animate(
    [
      { opacity: 0, transform: "translateY(4px)" },
      { opacity: 1, transform: "none" },
    ],
    { duration: 160, easing: "ease-out" },
  );
  if (v === "schedule") void refreshSchedule();
  if (v === "activities" || v === "topics" || v === "reports" || v === "library") void loadActivities();
  if (v === "data" || v === "settings") void refreshStats();
  if (v === "settings") {
    void Settings.get().then((info) => {
      state.settings = info;
      state.dailyUsed = info.dailyUsed ?? {};
      if (state.view === "settings") render();
    });
  }
  if (v === "topics") void attempt(loadRadar).then(() => state.view === "topics" && render());
  if (v === "reports") void attempt(async () => {
    await loadReports();
    state.stats = await Data.info();
  }).then(() => state.view === "reports" && render());
  if (v === "library") {
    void refreshFolders();
    void refreshDailyUsed().then((changed) => {
      if (changed && state.view === "library" && !typingInEditor()) render();
    });
  }
}

registerNav({ render, setView });

document.querySelectorAll<HTMLButtonElement>(".nav-item").forEach((b) =>
  b.addEventListener("click", async () => (await keepEdits()) && setView(b.dataset.view as View)),
);

// Files may have been added to or deleted from the sync folders while the
// window was in the background.
window.addEventListener("focus", () => state.view === "library" && void refreshFolders());

onFileDrop(({ paths }) => importWith(() => Library.importPaths(paths)));
bindDragDrop(keepEdits);

// ---- Events ----

events.taskUpdated.on((t) => {
  const i = state.tasks.findIndex((x) => x.id === t.id);
  const moved = i < 0 || state.tasks[i]?.status !== t.status;
  if (i >= 0) state.tasks[i] = t;
  else state.tasks.unshift(t);
  // An auto task goes to review when the platform needs the user, as Weibo's slider check.
  if (moved && t.status === "review") toast(`${platformName(t.platform)}：${t.mode === "auto" ? t.step : "已填好，请到浏览器确认提交"}`, t.mode === "auto");
  if (moved && t.status === "failed") toast(`${platformName(t.platform)} 发布失败：${t.error}`, true);
  if (moved && t.status === "success") {
    toast(`${platformName(t.platform)} 发布成功`);
    const m = state.materials.find((x) => x.id === t.materialId);
    if (m && !m.published?.[t.platform]) m.published = { ...m.published, [t.platform]: t.updatedAt };
  }
  if (moved) {
    void refreshDailyUsed().then((changed) => {
      if (!changed) return;
      if (state.view === "settings") {
        if (state.settings) state.settings.dailyUsed = state.dailyUsed;
        render();
      } else if (state.view === "library" && !typingInEditor()) {
        render();
      }
    });
  }
  if (state.view === "library") {
    if (moved || !patchTaskRow(t)) refreshLibraryTasks();
  } else if (state.view === "tasks") {
    if (moved || !patchTaskRow(t)) render();
  } else if (state.view === "schedule" && moved) {
    void refreshSchedule();
  }
  renderBadge();
});

events.cookiesSynced.on((r) => {
  if (r.platforms.length === 0) return toast("你的 Chrome 里没有找到这些平台的登录信息", true);
  r.platforms.forEach((p) => p.status !== "checking" && putAccount({ ...state.accounts.find((a) => a.id === p.id)!, loggedIn: p.status === "loggedIn" }));
  const label: Record<string, string> = { loggedIn: "已登录", loggedOut: "登录已失效", checking: "检测中" };
  toast(`已从 Chrome 同步：${r.platforms.map((p) => `${p.name}（${label[p.status] ?? p.status}）`).join("、")}`);
  if (state.view === "accounts") render();
});

events.accountUpdated.on((a) => {
  putAccount(a);
  if (state.view === "accounts") render();
});

events.scheduleRan.on(async (sc) => {
  toast(`定时发布：${sc.lastResult}`);
  state.materials = await Library.list();
  if (state.view === "library") refreshLibraryTasks();
  void refreshSchedule();
});

events.statsProgress.on((p) => {
  patchStatsProgress(p);
});

events.statsUpdated.on((info) => {
  const was = state.stats?.running;
  state.stats = info;
  if (was && !info.running) {
    const failed = info.platforms.filter((p) => p.run.error);
    toast(failed.length ? `数据读取完成，${failed.map((p) => p.name).join("、")}失败` : "数据读取完成", failed.length > 0);
  }
  if (state.view === "data") render();
  renderStatsBadge();
});

events.showView.on(async (v) => {
  if (await keepEdits()) setView(v as View);
});

events.radarProgress.on((p) => {
  const patched = takeRadarProgress(p);
  if (state.view === "topics" && !patched) render();
});

events.radarUpdated.on((info) => {
  const progressOnly = takeRadar(info);
  if (state.view === "topics" && !(progressOnly && updateRadarStatus())) render();
});

events.activitiesUpdated.on((info) => {
  applyActivities(info);
});

events.updateChanged.on((u) => {
  state.update = u;
  renderBadge();
  const row = document.getElementById("update-row");
  if (row) row.innerHTML = updateRow();
});

// ---- Delegated Inputs & Actions ----

view.addEventListener("input", (e) => {
  if (state.view === "topics" && radarInput(e)) return;
  const el = e.target as HTMLInputElement;
  if (el.id === "mat-search") {
    state.query = el.value;
    const list = document.querySelector(".mat-list");
    if (list) list.innerHTML = materialItems(shownMaterials());
    return;
  }
  if (el.id === "stats-search") {
    state.statsQuery = el.value;
    const wrap = document.querySelector("#stats-table-wrap");
    if (wrap && state.stats) wrap.innerHTML = statsTableMarkup(state.stats);
    return;
  }
  if (el.id === "stats-days") {
    state.statsDays = Number(el.value) || 0;
    return render();
  }
  if (el.id === "stats-hide-empty") {
    state.statsHideEmpty = el.checked;
    return render();
  }
  previewSettingsInput(el);
});

view.addEventListener("change", (e) => {
  handleSettingsChange(e.target as HTMLInputElement);
});

view.addEventListener("click", async (e) => {
  const link = (e.target as HTMLElement).closest<HTMLElement>("[data-rlink]");
  if (link) {
    e.preventDefault();
    return void radarClick(link);
  }
  const target = (e.target as HTMLElement).closest<HTMLButtonElement>("button");
  if (!target) return;
  const d = target.dataset;
  if (d.ac) {
    if (state.view === "library" && !(await keepEdits())) return;
    return activityClick(target);
  }
  if ((state.view === "topics" || state.view === "reports") && (await radarClick(target))) return;
  if (d.act?.startsWith("license-") && (await licenseAction(d.act, view))) return;
  if (state.view === "settings" && (await promoClick(target))) return;

  const keeps = ["save", "publish", "reveal", "delete", "pick-images", "clear-images", "pick-cover", "clear-cover"];
  if (state.view === "library" && !keeps.includes(d.act ?? "") && !(await keepEdits())) return;

  if (d.select) {
    state.selected = d.select;
    return render();
  }
  if (d.open) {
    state.selected = d.open;
    return setView("library");
  }
  if (d.theme !== undefined) return saveSettings((s) => (s.settings.theme = d.theme));
  if (d.accent !== undefined) return saveUI({ accent: d.accent });
  if (d.style !== undefined) return saveUI({ style: d.style });
  if (d.corner !== undefined) return saveUI({ corner: d.corner });
  if (d.imp !== undefined && d.v !== undefined) return saveImport({ [d.imp]: d.v });
  if (d.zoom !== undefined) return saveUI({ zoom: d.zoom === "100" ? 0 : Number(d.zoom) });
  if (d.statsSort) {
    state.statsSort = d.statsSort as "time" | "views";
    return render();
  }
  if (d.taskScope) {
    state.taskScope = d.taskScope as typeof state.taskScope;
    return render();
  }
  if (d.taskStatus !== undefined) {
    state.taskStatus = d.taskStatus as typeof state.taskStatus;
    return render();
  }
  if (d.login) return login(d.login);
  if (d.check) {
    const a = await check(d.check);
    if (a) toast(`${a.name}：${a.loggedIn ? "已登录" : "未登录"}`);
    return;
  }
  if (d.cancel) return void attempt(() => Publisher.cancel(d.cancel!));
  if (d.retry) return void attempt(() => Publisher.retry(d.retry!));
  if (d.shot) return void attempt(() => Publisher.openShot(d.shot!));
  if (d.unpub) {
    e.preventDefault();
    const m = state.materials.find((x) => x.id === state.selected);
    if (!m) return;
    const name = platformName(d.unpub);
    if (
      !(await ask(`只在${name}上其实没发出去时这样做（如成功被误判）：素材在${name}显示为未发布，那里的成功任务改成失败，可以重试。`, {
        title: `撤销${name}的「已发布」？`,
        ok: "撤销",
        danger: true,
      }))
    )
      return;
    const saved = await attempt(() => Library.unpublish(m.id, d.unpub!));
    if (!saved) return;
    putMaterial(saved);
    state.tasks = await Publisher.tasks();
    await refreshDailyUsed();
    return render();
  }
  if (d.done) {
    const failed = state.tasks.find((t) => t.id === d.done)?.status === "failed";
    if (
      failed &&
      !(await ask("只在平台上确实已经发出去时这样做：素材会显示为已发布，「重试失败的」也不会再发它。", {
        title: "把这条失败的任务标为成功？",
        ok: "标为成功",
      }))
    )
      return;
    return void attempt(() => Publisher.markDone(d.done!));
  }
  if (d.delTask) {
    const waiting = state.tasks.find((t) => t.id === d.delTask)?.status === "review";
    const sure = waiting
      ? await ask(
          "这条任务还在等你确认提交。如果已经在浏览器里提交了，请先点「我已提交」；直接删除的话，素材会算作没发过，定时发布可能再发一次。",
          { title: "删除待确认的任务", ok: "仍要删除", danger: true },
        )
      : await ask("已发布的状态会保留。", { title: "删除这条任务记录？", ok: "删除", danger: true });
    if (!sure) return;
    if (!(await attempt(() => Publisher.delete(d.delTask!).then(() => true)))) return;
    state.tasks = state.tasks.filter((t) => t.id !== d.delTask);
    await refreshDailyUsed();
    if (state.view === "library") refreshLibraryTasks();
    else render();
    return renderBadge();
  }
  if (d.collectOne) {
    if (await attempt(async () => (await Data.collectOne(d.collectOne!), true))) toast(`开始读取 ${platformName(d.collectOne)} 数据`);
    return;
  }

  const sel = state.materials.find((m) => m.id === state.selected);
  switch (d.act) {
    case "collect":
      if (await attempt(async () => (await Data.collect(), true))) toast("开始读取各平台数据，浏览器会打开一会儿");
      return;
    case "collect-failed":
      if (await attempt(async () => (await Data.collectFailed(), true))) toast("开始补读失败或未读取的平台");
      return;
    case "cancel-collect":
      await attempt(() => Data.cancelCollect());
      toast("已请求取消读取，正在收尾…");
      return;
    case "toggle-data-cards":
      state.dataCardsOpen = !state.dataCardsOpen;
      return render();
    case "toggle-data-idle":
      state.dataHideIdle = !state.dataHideIdle;
      return render();
    case "toggle-data-daily":
      state.dataDailyOpen = !state.dataDailyOpen;
      return render();
    case "toggle-data-works":
      state.dataWorksOpen = !state.dataWorksOpen;
      return render();
    case "kind":
      state.kind = d.kind as "video" | "article";
      if (state.view === "schedule") return void ($("#pending").innerHTML = pendingSection(state.schedule!));
      return render();
    case "import-video":
      return importWith(() => Library.importVideos());
    case "import-article":
      return importWith(() => Library.importArticles());
    case "toggle-folders":
      state.showFolders = !state.showFolders;
      showFolders();
      return refreshFolders();
    case "add-folder": {
      const before = state.folders.length;
      const fs = await attempt(() => Library.addFolder());
      if (!fs) return;
      state.folders = fs;
      render();
      const f = fs.length > before ? fs.at(-1)! : undefined;
      if (!f?.new || !(await ask(`${f.dir} 里有 ${f.new} 个新文件，现在导入吗？`, { title: "导入新文件", ok: "导入" }))) return;
      await importWith(() => Library.syncFolders(), "没有新文件");
      return refreshFolders();
    }
    case "remove-folder":
      if (!(await ask(`不再同步 ${d.dir}，已导入的素材会保留。`, { title: "移除同步文件夹", ok: "移除", danger: true }))) return;
      state.folders = (await attempt(() => Library.removeFolder(d.dir!))) ?? state.folders;
      return render();
    case "sync-folders":
      target.disabled = true;
      await importWith(() => Library.syncFolders(), "没有新文件");
      return refreshFolders();
    case "save":
      if (await saveSelected()) toast("已保存");
      return render();
    case "delete":
      if (!sel || !(await ask(`「${sel.title}」会从素材库移除，不会删除文件。`, { title: "删除素材", ok: "删除", danger: true }))) return;
      if (!(await attempt(() => Library.delete(sel.id).then(() => true)))) return;
      state.materials = state.materials.filter((m) => m.id !== sel.id);
      state.selected = "";
      void refreshSchedule();
      return render();
    case "purge": {
      if (!sel) return;
      const files = await attempt(() => Library.files(sel.id));
      if (!files) return;
      const msg = files.length
        ? `「${sel.title}」会从素材库移除，下面 ${files.length} 个本地文件移到回收站（可以从回收站还原）。`
        : `「${sel.title}」的本地文件已经不在了，只从素材库移除。`;
      if (!(await ask(msg, { title: "彻底删除", ok: "彻底删除", danger: true, detail: files }))) return;
      const failed = await attempt(() => Library.purge(sel.id));
      if (!failed) return;
      state.materials = state.materials.filter((m) => m.id !== sel.id);
      state.selected = "";
      if (failed.length) toast(`已从素材库移除，有 ${failed.length} 个文件没能移到回收站（可能正被占用）：${failed.join("、")}`, true);
      else toast(files.length ? `已删除，${files.length} 个文件已移到回收站` : "已删除");
      void refreshSchedule();
      return render();
    }
    case "delete-all": {
      const shown = shownMaterials().filter((m) => matches(m, state.query));
      const list = shown.filter((m) => !state.tasks.some((t) => t.materialId === m.id && busy(t)));
      const what = state.kind === "video" ? "视频" : "文章";
      if (list.length === 0) return toast(shown.length ? `这些${what}都有正在发布的任务，先取消任务` : `没有可删除的${what}`, true);
      const kept = shown.length - list.length;
      const scope = state.query.trim() ? `搜索「${state.query.trim()}」找到的` : "";
      if (
        !(await ask(
          `删除${scope}全部 ${list.length} 个${what}素材？不会删除文件；没发布过的，同步文件夹时会重新导入。${kept ? `另有 ${kept} 个有正在发布的任务，保留。` : ""}`,
          { title: "全部删除", ok: "删除", danger: true, detail: list.map((m) => m.title) },
        ))
      )
        return;
      const ids = await attempt(() => Library.deleteMany(list.map((m) => m.id)));
      if (!ids) return;
      state.materials = state.materials.filter((m) => !ids.includes(m.id));
      if (ids.includes(state.selected)) state.selected = "";
      toast(`已删除 ${ids.length} 个素材`);
      void refreshSchedule();
      return render();
    }
    case "delete-published": {
      const done = state.materials.filter(published);
      if (done.length === 0) return toast("没有全部发布成功的素材", true);
      if (
        !(await ask(`删除 ${done.length} 个已全部发布成功的素材？不会删除文件；任务记录保留，可在任务页「清除已结束」。`, {
          title: "清理已发布",
          ok: "删除",
          danger: true,
          detail: done.map((m) => m.title),
        }))
      )
        return;
      const ids = await attempt(() => Library.deletePublished());
      if (!ids) return;
      state.materials = state.materials.filter((m) => !ids.includes(m.id));
      toast(`已删除 ${ids.length} 个素材`);
      void refreshSchedule();
      return render();
    }
    case "save-schedule": {
      const info = await attempt(() => Scheduler.save(readSchedule()));
      if (!info) return;
      state.schedule = info;
      state.stats = null;
      invalidateReports();
      void loadActivities();
      toast(info.schedule.enabled ? "已保存，定时发布已启用" : "已保存，定时发布未启用");
      return render();
    }
    case "move":
      if (d.id && d.target) await moveMaterial(d.id, d.target, !!d.after);
      return;
    case "run-schedule": {
      if (!(await ask("现在就全自动发布下一批素材？", { title: "立即发布下一批", ok: "发布" }))) return;
      const info = await attempt(() => Scheduler.runNow());
      if (info) state.schedule = info;
      return render();
    }
    case "reveal":
      return void (sel && attempt(() => Library.reveal(sel.id)));
    case "pick-images":
    case "clear-images": {
      if (!sel) return;
      await saveSelected();
      const m = await attempt(() => (d.act === "pick-images" ? Library.pickImages(sel.id) : Library.clearImages(sel.id)));
      if (m) putMaterial(m);
      return render();
    }
    case "pick-cover":
    case "clear-cover": {
      if (!sel) return;
      await saveSelected();
      const m = await attempt(() => (d.act === "pick-cover" ? Library.pickCover(sel.id) : Library.clearCover(sel.id)));
      if (m) putMaterial(m);
      return render();
    }
    case "publish": {
      if (!sel) return;
      const picks = state.picks[sel.id] ?? [];
      if (picks.length === 0) return toast("请先勾选要发布的平台", true);
      const m = await saveSelected();
      if (!m) return;
      if (!m.title.trim()) return toast("标题不能为空", true);
      const offline = picks.filter((id) => !state.accounts.find((a) => a.id === id)?.loggedIn);
      if (offline.length && !(await ask(`${offline.map(platformName).join("、")} 可能未登录，仍要继续吗？`, { title: "平台可能未登录", ok: "继续" })))
        return;
      const tasks = await attempt(() => Publisher.publish(m.id, picks, state.mode));
      if (tasks) toast(`已加入 ${tasks.length} 个发布任务`);
      return;
    }
    case "open-ext":
      return void attempt(() => Accounts.openExtensionDir());
    case "copy-ext-url":
      await navigator.clipboard.writeText("chrome://extensions");
      return toast("已复制，粘贴到 Chrome 地址栏打开");
    case "open-data-dir":
      return void attempt(() => Settings.openDataDir());
    case "pick-bg":
    case "clear-bg": {
      const info = await attempt(() => (d.act === "pick-bg" ? Settings.pickBackground() : Settings.clearBackground()));
      if (info) {
        state.settings = info;
        applyLook(info);
        render();
      }
      return;
    }
    case "open-daily-limits":
      openDailyLimits();
      return;
    case "reset-daily-limits":
      if (!(await ask("清空所有平台的每日发布上限，全部恢复为不限制？", { title: "清空每日发布上限", ok: "全部清空" }))) return;
      return saveSettings((s) => (s.settings.dailyLimits = {}));
    case "reset-look":
      if (!(await ask("主题色、风格、圆角、缩放和背景图片都恢复默认，深浅色不变。", { title: "恢复默认外观", ok: "恢复默认" }))) return;
      await attempt(() => Settings.clearBackground());
      return saveSettings((s) => (s.settings.ui = {}));
    case "reset-import":
      if (!(await ask("导入规则全部恢复默认，已导入的素材不受影响。", { title: "恢复默认导入规则", ok: "恢复默认" }))) return;
      return saveSettings((s) => (s.settings.import = {}));
    case "check-update":
      return void Updates.check().catch(() => {});
    case "install-update": {
      const u = state.update;
      if (!u) return;
      const how = u.portable ? "覆盖当前文件夹里的程序" : "静默运行新安装包";
      const notes = [`下载 ${mb(u.size ?? 0)} 后 Publisher 会退出，${how}，装好后自动重新打开。`];
      const review = state.tasks.filter((t) => t.status === "review").length;
      if (review) notes.push(`还有 ${review} 个「待确认」的任务，浏览器里填好的页面会随应用一起关闭，没提交的需要重新发布。`);
      if (u.local) notes.push(`当前是本地构建（${u.current}），网盘上的 ${u.latest} 不一定比本地代码新，更新会用它覆盖当前文件夹。`);
      if (!(await ask(notes.join("\n\n"), { title: `更新到 ${u.latest}`, ok: "下载并更新", danger: review > 0 || u.local }))) return;
      return void attempt(() => Updates.install());
    }
    case "check-all":
      return checkAll();
    case "login-all":
      return loginAll();
    case "close-browser":
      await attempt(() => Accounts.closeBrowser());
      return toast("已关闭自动化浏览器");
    case "retry-failed": {
      const failed = retryableTasks();
      const names = failed.map((t) => `${platformName(t.platform)}：${taskTitle(t)}`);
      if (!failed.length || !(await ask(`把 ${failed.length} 个失败的任务重新排队发布？`, { title: "重试失败的任务", ok: "重新排队", detail: names }))) return;
      for (const t of failed) await attempt(() => Publisher.retry(t.id));
      return;
    }
    case "clear-tasks":
      await attempt(() => Publisher.clearFinished());
      state.tasks = await Publisher.tasks();
      await refreshDailyUsed();
      return render();
  }
});

// ---- Start ----

[state.materials, state.accounts, state.tasks, state.sync, state.schedule, state.folders, state.settings] = await Promise.all([
  Library.list(),
  Accounts.list(),
  Publisher.tasks(),
  Accounts.syncInfo(),
  Scheduler.get(),
  Library.folders(),
  Settings.get(),
]);
state.dailyUsed = state.settings?.dailyUsed ?? state.schedule?.dailyUsed ?? {};
state.update = await Updates.state();
await loadActivities();
await initLicense({ toast, ask, settingsShown: () => state.view === "settings" });
applyLook(state.settings);
setView("library");

initRadar({ toast, render, ask });
initPromo({ toast, render, save: saveSettings });
