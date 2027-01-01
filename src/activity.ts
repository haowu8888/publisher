import { Activities, Library, type ActivityInfo, type Campaign, type Material } from "./mygo";
import { ask, navigateTo, platformName, putMaterial, state, toast, triggerRender, view } from "./state";
import { esc } from "./util";
import { campaignDialog, policyDialog } from "./activityForm";
import "./activity.css";

let data: ActivityInfo | undefined;
const overviewTab = "all";
const platformPreference = "activities.platform";
let platform = localStorage.getItem(platformPreference) ?? overviewTab;
let section = "catalog";
const filters = new Map<string, { query: string; filter: string }>();
const currentFilters = () => filters.get(platform) ?? { query: "", filter: "eligible" };
const isOverview = () => platform === overviewTab;
const currentItems = (d: ActivityInfo) => isOverview() ? d.items : d.items.filter(a => a.platform === platform);
const now = () => Date.now() / 1000;
const active = (a: Campaign) => a.start <= now() && (!a.end || now() < a.end);
const date = (s: number) => new Date(s * 1000).toLocaleDateString("zh-CN");
const ignored = (a: Campaign) => !!data?.ignored?.[a.id];
const configured = (a: Campaign) => !!data?.available?.[a.id];
const automatic = (a: Campaign) => configured(a) && !!data?.policy.enabled && !a.original && !ignored(a) && a.remaining !== 0;
const method = (a: Campaign) => a.blocked || a.ruleNote || ({claim:"先领任务",signup:"先报名",track:"平台自动统计",link:"官方投稿入口",topic:"指定话题",manual:"需核对规则","channel-event":"发布页选择活动","juejin-theme":"发布页选择创作话题"}[a.method] ?? "待确认");
const kinds = (a: Campaign) => a.kinds?.length ? a.kinds : ["video"] as const;
export const campaignData = () => data;

function contentFingerprint(info?: ActivityInfo) {
  if (!info) return "";
  const { stage: _, ...rest } = info;
  return JSON.stringify(rest);
}

function patchActivityStage(info: ActivityInfo) {
  const label = document.getElementById("ac-stage");
  if (!label) return false;
  label.textContent = info.stage || (info.updated ? new Date(info.updated * 1000).toLocaleString("zh-CN") : "等待首次读取");
  const cancelBtn = document.getElementById("ac-cancel");
  if (cancelBtn) cancelBtn.hidden = !info.stage;
  view.querySelectorAll<HTMLButtonElement>("[data-ac-busy]").forEach((btn) => {
    btn.disabled = !!info.stage || btn.dataset.acUnsupported === "1" || btn.dataset.acEmpty === "1";
  });
  return true;
}

export function applyActivities(info: ActivityInfo) {
  const stageOnly = !!data && contentFingerprint(data) === contentFingerprint(info);
  data = info;
  const m = state.materials.find((m) => m.id === state.selected);
  const current = document.querySelector("#material-activities");
  if (state.view === "library" && current && m) updateMaterialActivity(current, m);
  if (state.view === "activities") {
    if (stageOnly && patchActivityStage(info)) return;
    triggerRender();
  } else if (!stageOnly && (state.view === "topics" || state.view === "reports")) {
    triggerRender();
  }
}

export async function loadActivities() {
  try {
    applyActivities(await Activities.info());
  } catch (e) { toast(String(e), true); }
}

function candidates(a: Campaign) {
  const d = data!;
  return state.materials.flatMap(m => {
    if (!kinds(a).some(kind=>kind===m.kind) || m.published?.[a.platform]) return [];
    const match = d.matches[m.id]?.find(x => x.id === a.id);
    return match ? [{m, ...match}] : [];
  }).sort((a,b) => b.score - a.score);
}

function card(a: Campaign, showPlatform = false) {
  const matches = candidates(a);
  const expired = !active(a);
  const soon = a.end && !expired && a.end - now() < 3 * 86400;
  const hidden = ignored(a);
  const badge = hidden ? (expired ? "已隐藏 · 已截止" : "已隐藏") : a.original ? "需逐条核对原创" : automatic(a) ? "发布时可自动尝试参加" : method(a);
  const canPin = !hidden && !expired && configured(a);
  const details = [kinds(a).map(kind=>kind==="article"?"图文":"视频").join(" / "),a.organizer && "发起方 " + a.organizer,a.topic && "#" + a.topic, a.participants && a.participants.toLocaleString() + " 人参与",
    a.remaining != null && "剩余 " + a.remaining, a.joined && "已参与", a.aspect,
    a.minSeconds && "至少 " + a.minSeconds + " 秒", a.maxSeconds && "至多 " + a.maxSeconds + " 秒", a.original && "仅原创"].filter(Boolean);
  return `<article class="ac-card">
    <div class="r-sec-head"><h3>${esc(a.name)}</h3>
    <small class="${soon ? "ac-soon" : "muted"}">${a.end ? date(a.end) + (expired ? " 已截止" : " 截止") : a.openEnded ? "无固定截止时间" : "截止时间待核对"}</small></div>
    <div class="row">${showPlatform ? `<button type="button" class="pill ac-plat-pill" data-ac="platform" data-id="${esc(a.platform)}" title="切换到${esc(platformName(a.platform))}">${esc(platformName(a.platform))}</button>` : ""}<span class="pill ${automatic(a) ? "ok" : ""}" title="${automatic(a)?"发布时按内容相关性排序，检查通过后参加其中一项。":"请查看活动要求"}">${esc(badge)}</span><small>${esc(a.reward)}</small></div>
    <small class="muted">${esc(details.join(" · "))}</small>
    ${a.rules ? `<details><summary>查看要求</summary><div class="ac-rules">${esc(a.rules)}</div></details>` : ""}
    ${matches.length ? `<details><summary>匹配到 ${matches.length} 条素材</summary>
      ${matches.map(x=>{
        const pinned = x.m.activities?.[a.platform] === a.id;
        return `<div class="ac-match"><div class="ac-match-head"><button class="link" data-open="${esc(x.m.id)}">${esc(x.m.title)}</button>${canPin ? `<button class="ghost sm" data-ac="${pinned ? "unpin" : "pin"}" data-id="${esc(a.id)}" data-material="${esc(x.m.id)}">${pinned ? "已指定 · 取消" : "设为必须参加"}</button>` : ""}</div><small class="muted">${esc(x.reason)}</small></div>`;
      }).join("")}</details>` : ""}
    <div class="row ac-actions">
      ${a.link ? `<button class="link" data-rlink="${esc(a.link)}">官方详情 ↗</button>` : ""}
      ${!hidden && !a.blocked && !["track","channel-event","juejin-theme"].includes(a.method) && supports(a.platform) ? `<button class="ghost sm" data-ac="edit" data-id="${esc(a.id)}">设置参加方式</button>` : ""}
      ${a.custom && !hidden ? `<button class="ghost sm danger" data-ac="remove" data-id="${esc(a.id)}">移除</button>` : ""}
      <button class="ghost sm" data-ac="${hidden ? "restore" : "ignore"}" data-id="${esc(a.id)}" title="${hidden ? (expired ? "恢复后因活动已截止，不会出现在进行中列表" : "恢复显示和参与设置") : "隐藏此活动，后续发布跳过它"}">${hidden ? "恢复" : "不参加"}</button>
    </div></article>`;
}

export const supports = (id: string) => ["bilibili","douyin","kuaishou","xiaohongshu","weixin-channels","sohu","sohuhao","csdn","baijiahao","zhihu","juejin"].includes(id);
export const supportsVideo = (id: string) => supports(id) && id !== "juejin";
export const supportsArticle = (id:string) => ["xiaohongshu","douyin","kuaishou","weixin-channels","sohu","sohuhao","zhihu","csdn","juejin"].includes(id);

function filtered(items: Campaign[], showPlatform = false) {
  const { query, filter } = currentFilters();
  const list = items.filter(a=>filter==="hidden" ? ignored(a) : active(a) && !ignored(a))
    .filter(a=>!query || [showPlatform ? platformName(a.platform) : "",a.name,a.topic,a.rules,a.reward].join(" ").toLowerCase().includes(query.toLowerCase()))
    .filter(a=>filter==="hidden" || filter==="all" || (!a.blocked && (filter==="eligible" || kinds(a).some(k=>k===filter) || filter==="auto" && automatic(a) || filter==="match" && candidates(a).length || filter==="soon" && a.end && a.end-now()<3*86400)));
  const ranked=list.map(a=>({a,score:candidates(a)[0]?.score ?? 0}));
  ranked.sort((x,y)=>y.score-x.score || Number(automatic(y.a))-Number(automatic(x.a)) || (x.a.end||Infinity)-(y.a.end||Infinity));
  return ranked.length ? ranked.map(({a})=>card(a, showPlatform)).join("") : '<p class="muted">暂无符合筛选的活动</p>';
}

function tools(items: Campaign[], showPlatform = false){
  const { query, filter } = currentFilters();
  const opts = {eligible:"视频和图文候选",video:"视频活动",article:"图文活动",match:"匹配素材",auto:"发布时可自动参加",soon:"三天内截止",all:"全部可见活动",hidden:`已隐藏（${items.filter(ignored).length}）`};
  const label = showPlatform ? "搜索全部平台的活动、话题或奖励" : "搜索当前平台的活动、话题或奖励";
  return `<div class="row ac-filter"><input type="search" id="ac-search" aria-label="${label}" placeholder="${label}" value="${esc(query)}">
    <select id="ac-filter">${Object.entries(opts).map(([k,v])=>`<option value="${k}" ${filter===k?"selected":""}>${v}</option>`).join("")}</select></div>
    <div class="ac-grid" id="ac-grid">${filtered(items, showPlatform)}</div>`;
}

function sourceRow(s: ActivityInfo["sources"][number], activeCount: number, showJump = false){
  const busy = !!data?.stage;
  return `<div class="ac-line">
    <button class="link" data-rlink="${esc(s.url)}">${esc(s.name)} ↗</button><span>${esc(s.note)}</span>
    ${s.error ? `<small class="err">${esc(s.error)}</small>` : `<small class="muted">${s.checked ? date(s.checked)+" · "+activeCount+" 条" : "未自动读取"}</small>`}
    ${showJump ? `<div class="row">${s.canRefresh ? `<button class="ghost sm" data-ac="refresh-platform" data-ac-busy data-id="${esc(s.platform)}" ${busy ? "disabled" : ""} title="只读取${esc(s.name)}活动">刷新</button>` : ""}<button class="ghost sm" data-ac="platform" data-id="${esc(s.platform)}">查看</button></div>` : ""}
  </div>`;
}

function sourcePanel(s: ActivityInfo["sources"][number], activeCount: number){
  return `<div class="section">${sourceRow(s, activeCount)}</div>`;
}

function overviewSourcesPanel(d: ActivityInfo){
  return `<div class="section">${d.sources.map(s => {
    const count = d.items.filter(a => a.platform === s.platform && active(a) && !ignored(a)).length;
    return sourceRow(s, count, true);
  }).join("")}</div>`;
}

function history(entries: ActivityInfo["entries"], showPlatform = false){
  return `<div class="section"><p class="muted">在平台活动页确认作品收录后，点「确认收录」计入周报。</p>
   ${[...entries].reverse().map(e => historyRow(e, showPlatform)).join("") || `<p>${showPlatform ? "暂无活动投稿" : "该平台暂无活动投稿"}</p>`}</div>`;
}

function historyRow(e: ActivityInfo["entries"][number], showPlatform = false){
  const a=data!.items.find(a=>a.id===e.campaign);
  const task=state.tasks.find(t=>t.id===e.task);
  const status=e.status==="skipped" ? "已跳过活动"+(task?.status==="success"?(e.kind==="article"?" · 图文已发布":" · 视频已发布"):"") :
    ({failed:"任务失败",submitted:"已投稿，待查收录",linked:"话题已核实，待查收录",review:"等待手动提交",confirmed:"已收录",rejected:"未收录"}[e.status] ?? e.status);
  const legacy=e.note==="活动含额外条件，请人工核实";
  const note=legacy?"旧版未记录触发的具体条件，可打开官方详情核对。":e.note;
  const meta=[showPlatform ? platformName(e.platform) : "", date(e.at), status].filter(Boolean).join(" · ");
  return `<div class="ac-line"><strong>${esc(e.name)}</strong>
   <span>${esc(e.title)}<br><small class="muted">${esc(meta)}<br>${esc(note)}</small></span>
   <div class="row">${a?.link?`<button class="link" data-rlink="${esc(a.link)}">官方详情 ↗</button>`:""}
   ${["submitted","linked","review","confirmed","rejected"].includes(e.status)?`<button data-ac="yes" data-id="${esc(e.task)}">确认收录</button> <button class="ghost" data-ac="no" data-id="${esc(e.task)}">未收录</button>`:""}
   ${a && !ignored(a)?`<button class="ghost sm" data-ac="ignore" data-id="${esc(a.id)}">以后不参加</button>`:""}</div></div>`;
}

function platformTabs(sources: ActivityInfo["sources"]){
  return `<div class="ac-platforms" role="group" aria-label="活动平台" data-scroll="activity-platforms">
    <button type="button" class="ac-platform-tab" data-ac="platform"
      data-id="${overviewTab}" aria-pressed="${platform === overviewTab}">总览</button>
    ${sources.map(source => `<button type="button" class="ac-platform-tab" data-ac="platform"
      data-id="${esc(source.platform)}" aria-pressed="${source.platform === platform}">${esc(source.name)}</button>`).join("")}
  </div>`;
}

function overviewSummary(d: ActivityInfo) {
  const rows = d.sources.map(s => {
    const visible = d.items.filter(a => a.platform === s.platform && active(a) && !ignored(a));
    const autoCount = visible.filter(automatic).length;
    const matched = visible.filter(a => candidates(a).length > 0).length;
    return { s, total: visible.length, autoCount, matched };
  });
  return `<div class="ac-overview-grid">${rows.map(({ s, total, autoCount, matched }) => `
    <button type="button" class="ac-overview-item${s.error ? " err-border" : ""}" data-ac="platform" data-id="${esc(s.platform)}">
      <div class="ac-overview-head"><strong>${esc(s.name)}</strong><span class="muted">${total} 条</span></div>
      <small class="${s.error ? "err" : "muted"}">${s.error ? "读取异常" : autoCount ? `可自动 ${autoCount} · 已匹 ${matched}` : s.checked ? "需核对规则" : "尚未读取"}</small>
    </button>`).join("")}</div>`;
}

function platformPanel(d: ActivityInfo) {
  if (!d.sources.length) return '<div class="empty"><strong>定时发布还没勾选平台</strong></div>';
  if (platform !== overviewTab && !d.sources.some(s => s.platform === platform)) {
    platform = overviewTab;
  }
  const overview = isOverview();
  const source = overview ? undefined : d.sources.find(s => s.platform === platform)!;
  const items = currentItems(d);
  const entries = overview ? d.entries : d.entries.filter(e => e.platform === platform);
  const stats = platformStats(d, items, entries);
  const failedSources = d.sources.filter(s => s.error).length;
  const sourceLabel = overview
    ? (failedSources ? `来源 · ${failedSources} 异常` : "来源")
    : (source!.error ? "来源 · 读取异常" : "来源");
  const sections = [["catalog", "活动库"], ["history", "参与记录"], ["sources", sourceLabel]];
  const body = section === "sources"
    ? (overview ? overviewSourcesPanel(d) : sourcePanel(source!, stats[0]![1]))
    : section === "history"
      ? history(entries, overview)
      : tools(items, overview);
  const showError = d.error && (overview || !d.errorPlatform || d.errorPlatform === source!.platform);
  const errText = overview && d.errorPlatform ? `${platformName(d.errorPlatform)}：${d.error}` : d.error;
  const platUnmatched = overview ? 0 : (d.platformUnmatched?.[source!.platform] ?? 0);
  const headerBar = overview
    ? `<div class="ac-platform-actions">
        <small class="muted">共 ${d.sources.length} 个平台 · 点击下方平台可进入独立视图</small>
      </div>
      ${overviewSummary(d)}`
    : `<div class="ac-platform-actions">
      <small class="muted">${source!.error?"本平台最近一次读取失败":source!.checked ? "本平台读取于 "+new Date(source!.checked*1000).toLocaleString("zh-CN") : "本平台尚未自动读取"}</small>
      <div class="row">
        <button data-ac="refresh-platform" data-ac-busy data-ac-unsupported="${source!.canRefresh?"0":"1"}" data-id="${esc(source!.platform)}" ${d.stage || !source!.canRefresh ? "disabled" : ""} title="${source!.canRefresh?`只读取${esc(source!.name)}活动`:"当前平台尚未接入活动读取入口"}">刷新当前平台</button>
        <button data-ac="match-platform-unmatched" data-ac-busy data-ac-empty="${platUnmatched?"0":"1"}" data-id="${esc(source!.platform)}" ${d.stage || !platUnmatched ? "disabled" : ""} title="${platUnmatched?"只匹配当前平台从未匹配过的待发素材":"当前平台没有未匹配过的待发素材"}">匹配未匹配素材${platUnmatched?`（${platUnmatched}）`:""}</button>
        <button data-ac="match-platform" data-ac-busy data-id="${esc(source!.platform)}" ${d.stage?"disabled":""} title="只匹配未缓存或有变化的待发素材，节省 Token">匹配本平台</button>
        <button class="ghost" data-ac="rematch-platform" data-ac-busy data-id="${esc(source!.platform)}" ${d.stage?"disabled":""} title="忽略已有缓存，用大模型重新匹配当前平台全部待发素材">强制重算</button>
      </div>
    </div>`;
  return `${platformTabs(d.sources)}
    ${headerBar}
    <div class="stat-cards kpis kpis-4">${stats.map(([name, total]) => `<div class="stat-card"><div class="stat-name">${name}</div><div class="stat-num">${total}</div></div>`).join("")}</div>
    <div class="ac-bar"><div class="segmented">${sections.map(([key, name]) => `<button class="${section===key?"active":""}" data-ac="tab" data-id="${key}">${name}</button>`).join("")}</div>
    <small class="muted">${d.policy.enabled?"发布时优先参加最合适的活动":"自动参与已关闭"}</small></div>
    ${showError ? `<p class="err">${esc(errText)}</p>` : ""}
    ${body}`;
}

function platformStats(d: ActivityInfo, items: Campaign[], entries: ActivityInfo["entries"]): [string, number][] {
  const visible = items.filter(a => active(a) && !ignored(a));
  const campaignByID = new Map(visible.map(a => [a.id, a]));
  const matchedMaterials = state.materials.filter(m =>
    d.matches[m.id]?.some(match => {
      const a = campaignByID.get(match.id);
      return !!a && !m.published?.[a.platform] && kinds(a).some(kind => kind === m.kind);
    }),
  ).length;
  return [
    ["进行中", visible.length],
    ["已匹配素材", matchedMaterials],
    ["确认收录", entries.filter(e => e.status === "confirmed").length],
    ["三天内截止", visible.filter(a => a.end && a.end - now() < 3 * 86400).length],
  ];
}

export function renderActivities(){
  const d = data;
  if (!d) return void (view.innerHTML = '<div class="empty">正在读取活动…</div>');
  const panel = platformPanel(d);
  const overview = isOverview();
  const source = overview ? undefined : d.sources.find(s => s.platform === platform);
  const canAdd = overview
    ? d.sources.some(s => supports(s.platform))
    : !!source && supports(source.platform);
  const addLabel = overview ? "添加活动" : "添加本平台活动";
  const refreshButtons = source
    ? `<button data-ac="refresh" data-ac-busy ${d.stage?"disabled":""}>刷新全部平台</button><button class="primary" data-ac="refresh-platform" data-ac-busy data-ac-unsupported="${source.canRefresh?"0":"1"}" data-id="${esc(source.platform)}" ${d.stage || !source.canRefresh ? "disabled" : ""} title="${source.canRefresh?`只读取${esc(source.name)}活动`:"当前平台尚未接入活动读取入口"}">刷新当前平台</button>`
    : `<button class="primary" data-ac="refresh" data-ac-busy ${d.stage?"disabled":""}>刷新全部平台</button>`;
  view.innerHTML = `<div class="view-head"><h2>活动助手</h2><small class="muted" id="ac-stage">${esc(d.stage || (d.updated ? new Date(d.updated*1000).toLocaleString("zh-CN") : "等待首次读取"))}</small>
    <button class="ghost sm" data-ac="cancel" id="ac-cancel" ${d.stage?"":"hidden"}>取消</button>
    <button data-ac="policy">设置</button>
    ${canAdd ? `<button data-ac="edit">${addLabel}</button>` : ''}
    <button data-ac="match-unmatched" data-ac-busy data-ac-empty="${d.unmatched?"0":"1"}" ${d.stage || !d.unmatched ? "disabled" : ""} title="${d.unmatched?"只匹配从未匹配过的待发素材，跳过已匹配过的素材":"当前没有未匹配过的待发素材"}">匹配未匹配素材${d.unmatched?`（${d.unmatched}）`:""}</button>
    <button data-ac="match" data-ac-busy ${d.stage?"disabled":""} title="匹配未缓存或活动/内容有变化的全部待发素材">匹配全部素材</button>${refreshButtons}</div>
    <div class="view-body">${panel}</div>`;
  for (const id of ["ac-filter", "ac-search"]) document.getElementById(id)?.addEventListener("input", updateGrid);
}

function updateGrid(){
  const val = (id:string) => (document.getElementById(id) as HTMLInputElement).value;
  filters.set(platform, { query: val("ac-search"), filter: val("ac-filter") });
  document.getElementById("ac-grid")!.innerHTML = filtered(currentItems(data!), isOverview());
}

function updateMaterialActivity(current:Element,m:Material){
  const selections=Object.fromEntries([...current.querySelectorAll<HTMLSelectElement>("[data-activity]")].map(el=>[el.dataset.activity!,el.value]));
  const open=current.querySelector("details")?.open;
  current.outerHTML=activityField({...m,activities:{...m.activities,...selections}});
  const details=document.querySelector<HTMLDetailsElement>("#material-activities details");
  if(details) details.open=!!open;
}

export async function activityClick(el:HTMLButtonElement){
  const {ac,id=""}=el.dataset;
  if (ac === "go" || ac === "records") {
    section = ac === "records" ? "history" : "catalog";
    if (id) platform = id;
    else if (ac === "records" && !isOverview() && !data?.entries.some(e => e.platform === platform)) {
      platform = overviewTab;
    }
    return navigateTo("activities");
  }
  if(!data)return;
  try {
    if (ac === "platform") {
      platform = id;
      localStorage.setItem(platformPreference, id);
      triggerRender();
      view.querySelector<HTMLButtonElement>('.ac-platform-tab[aria-pressed="true"]')?.focus({ preventScroll: true });
      return;
    }
    if(ac==="tab"){section=id;return triggerRender()}
    if(ac==="edit")return campaignDialog(data,data.items.find(x=>x.id===id),isOverview()?"":platform);
    if(ac==="policy")return policyDialog(data.policy);
    if(ac==="cancel"){await Activities.cancel();toast("已请求取消…");return}
    if(ac==="refresh")await Activities.refresh();
    if(ac==="match")await Activities.match(id);
    if(ac==="match-unmatched")await Activities.matchUnmatched();
    if(ac==="refresh-platform")await Activities.refreshPlatform(id);
    if(ac==="match-platform")await Activities.matchPlatform(id);
    if(ac==="match-platform-unmatched")await Activities.matchUnmatchedPlatform(id);
    if(ac==="rematch-platform")await Activities.rematchPlatform(id);
    if(ac==="pin"||ac==="unpin"){
      const materialId = el.dataset.material ?? "";
      const m = state.materials.find(x => x.id === materialId);
      const a = data.items.find(x => x.id === id);
      if (!m || !a) return;
      const saved = await Library.update({ ...m, activities: { ...m.activities, [a.platform]: ac === "pin" ? a.id : "" } });
      putMaterial(saved);
      toast(ac === "pin" ? `已为「${m.title}」指定参加该活动` : `已取消「${m.title}」的活动指定`);
      return triggerRender();
    }
    if(ac==="ignore"||ac==="restore"){
      await Activities.ignore(id, ac==="ignore");
      toast(ac==="ignore"?"已隐藏，后续发布会跳过此活动":"已恢复");
    }
    if(ac==="remove"&&await ask("移除活动配置？已指定该活动的视频将暂停自动提交。"))await Activities.remove(id);
    if(ac==="yes"||ac==="no")await Activities.confirm(id,ac==="yes");
    await loadActivities();
  }catch(e){toast(String(e),true)}
}

export function activityField(m:Material){
  const d=data;
  const scheduled = state.schedule?.schedule.platforms[m.kind] ?? [];
  const list=d?.sources.filter(s=>scheduled.includes(s.platform) && (m.kind==="article" ? supportsArticle(s.platform) : supportsVideo(s.platform)))??[];
  if (!list.length) return "";
  const matches=d?.matches[m.id]??[];
  const summary=matches.length?`${matches.length} 个候选活动`:d?.matches[m.id]?"暂无符合条件的活动":d?.policy.enabled?"尚未手动匹配":"自动参与已关闭";
  return `<div class="field" id="material-activities"><label>活动参与</label><details class="ac-material"><summary>${summary} · ${Object.values(m.activities??{}).filter(x=>x&&x!=="off").length} 个平台已指定</summary>
    <small class="muted">自动模式匹配失败仍会正常发布。手动指定的活动未关联成功时停止提交。只调整该平台发布时的话题。</small>
    ${list.map(s=>{
      const pick=m.activities?.[s.platform]??"";
      const available=d!.items.filter(a=>a.platform===s.platform&&kinds(a).some(k=>k===m.kind)&&active(a)&&!ignored(a)&&configured(a));
      const recommended=matches.filter(x=>d!.items.some(a=>a.platform===s.platform&&a.id===x.id));
      return `<div class="ac-choice"><span>${esc(s.name)}</span><select data-activity="${s.platform}"><option value="">跟随设置</option><option value="off" ${pick==="off"?"selected":""}>不参加</option>
        ${pick && pick!=="off" && !available.some(a=>a.id===pick)?`<option selected value="${esc(pick)}">${d!.ignored?.[pick]?"活动已隐藏，会跳过":"活动已不可用"}</option>`:""}
        ${available.map(a=>`<option value="${esc(a.id)}" ${a.id===pick?"selected":""}>必须参加 · ${esc(a.name)}</option>`).join("")}</select></div>
        ${recommended.map(x=>`<small class="muted">${esc(d!.items.find(a=>a.id===x.id)!.name)} · ${esc(x.reason)}</small>`).join("")}`;
    }).join("")}
    ${d?.stage || d?.error ? `<small class="muted">${esc(d.stage || d.error)}</small>` : ""}
    <div class="row"><button data-ac="go">管理活动</button><button data-ac="match" data-id="${esc(m.id)}" ${d?.stage?"disabled":""}>保存并重新匹配</button></div></details></div>`;
}
