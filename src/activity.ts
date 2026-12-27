import { Activities, type ActivityInfo, type Campaign, type Material } from "./mygo";
import { ask, navigateTo, platformName, state, toast, triggerRender, view } from "./state";
import { esc } from "./util";
import { campaignDialog, policyDialog } from "./activityForm";
import "./activity.css";

let data: ActivityInfo | undefined;
let poll = 0;
let platform = "", query = "", filter = "video", section = "catalog";
const now = () => Date.now() / 1000;
const active = (a: Campaign) => a.start <= now() && (!a.end || now() < a.end);
const date = (s: number) => new Date(s * 1000).toLocaleDateString("zh-CN");
const ignored = (a: Campaign) => !!data?.ignored?.[a.id];
const configured = (a: Campaign) => (a.custom || (a.platform==="baijiahao"&&a.method==="topic")) && !!a.topic && !a.blocked && !!a.end;
const automatic = (a: Campaign) => configured(a) && !!data?.policy.enabled && !a.original && !ignored(a) && a.remaining !== 0;
const method = (a: Campaign) => a.blocked || ({claim:"先领任务",signup:"先报名",track:"平台自动统计",link:"官方投稿入口",topic:"指定话题",manual:"需核对规则"}[a.method] ?? "待确认");
export const campaignData = () => data;

export async function loadActivities() {
  clearTimeout(poll);
  try {
    data = await Activities.info();
    const m=state.materials.find(m=>m.id===state.selected);
    const current=document.querySelector("#material-activities");
    if (state.view==="library" && current && m) updateMaterialActivity(current,m);
    if (state.view === "activities" || state.view === "topics" || state.view === "reports") triggerRender();
    if (data.stage) poll = window.setTimeout(loadActivities, 3000);
  } catch (e) { toast(String(e), true); }
}

function candidates(a: Campaign) {
  const d = data!;
  return state.materials.flatMap(m => {
    if (m.kind !== "video" || m.published?.[a.platform]) return [];
    const match = d.matches[m.id]?.find(x => x.id === a.id);
    return match && match.score >= d.policy.suggest ? [{m, ...match}] : [];
  }).sort((a,b) => b.score - a.score);
}

function card(a: Campaign) {
  const matches = candidates(a);
  const soon = a.end && a.end - now() < 3 * 86400;
  const hidden = ignored(a);
  const badge = hidden ? "已隐藏" : a.original ? "需逐条核对原创" : automatic(a) ? "发布时可自动尝试参加" : method(a);
  const details = [a.topic && "#" + a.topic, a.participants && a.participants.toLocaleString() + " 人参与",
    a.remaining != null && "剩余 " + a.remaining, a.joined && "已参与", a.aspect,
    a.minSeconds && "至少 " + a.minSeconds + " 秒", a.maxSeconds && "至多 " + a.maxSeconds + " 秒", a.original && "仅原创"].filter(Boolean);
  return `<article class="ac-card">
    <div class="r-sec-head"><span class="pill info">${esc(platformName(a.platform))}</span>
    <small class="${soon ? "ac-soon" : "muted"}">${a.end ? date(a.end) + " 截止" : "截止时间待核对"}</small></div>
    <h3>${esc(a.name)}</h3>
    <div class="row"><span class="pill ${automatic(a) ? "ok" : ""}" title="${automatic(a)?"视频匹配达标后，发布前会核对活动条件，再添加话题或走官方投稿入口。":"请查看活动要求"}">${esc(badge)}</span><small>${esc(a.reward)}</small></div>
    <small class="muted">${esc(details.join(" · "))}</small>
    ${a.rules ? `<details><summary>查看要求</summary><div class="ac-rules">${esc(a.rules)}</div></details>` : ""}
    ${matches.length ? `<details><summary>可匹配 ${matches.length} 条视频 · 最高 ${matches[0]!.score}%</summary>
      ${matches.map(x=>`<div class="ac-match"><button class="link" data-open="${esc(x.m.id)}">${x.score}% · ${esc(x.m.title)}</button><small class="muted">${esc(x.reason)}</small></div>`).join("")}</details>` : ""}
    <div class="row ac-actions">
      ${a.link ? `<button class="link" data-rlink="${esc(a.link)}">官方详情 ↗</button>` : ""}
      ${!hidden && !a.blocked && a.method !== "track" && supports(a.platform) ? `<button class="ghost sm" data-ac="edit" data-id="${esc(a.id)}">设置参加方式</button>` : ""}
      ${a.custom && !hidden ? `<button class="ghost sm danger" data-ac="remove" data-id="${esc(a.id)}">移除</button>` : ""}
      <button class="ghost sm" data-ac="${hidden ? "restore" : "ignore"}" data-id="${esc(a.id)}" title="${hidden ? "恢复显示和参与设置" : "隐藏此活动，后续发布跳过它"}">${hidden ? "恢复" : "不参加"}</button>
    </div></article>`;
}

export const supports = (id: string) => ["bilibili","douyin","kuaishou","xiaohongshu","weixin-channels","sohu","sohuhao","csdn","baijiahao","zhihu"].includes(id);

function filtered() {
  const list = data!.items.filter(a=>(filter==="hidden" ? ignored(a) : active(a) && !ignored(a)) && (!platform || a.platform===platform))
    .filter(a=>!query || [a.name,a.topic,a.rules,a.reward].join(" ").toLowerCase().includes(query.toLowerCase()))
    .filter(a=>filter==="hidden" || filter==="all" || (!a.blocked && (filter==="video" || filter==="auto" && automatic(a) || filter==="match" && candidates(a).length || filter==="soon" && a.end && a.end-now()<3*86400)));
  const ranked=list.map(a=>({a,score:candidates(a)[0]?.score ?? 0}));
  ranked.sort((x,y)=>y.score-x.score || Number(automatic(y.a))-Number(automatic(x.a)) || (x.a.end||Infinity)-(y.a.end||Infinity));
  return ranked.length ? ranked.map(({a})=>card(a)).join("") : '<p class="muted">暂无符合筛选的活动</p>';
}

function tools(d: ActivityInfo){
  const opts = {video:"视频候选",match:"匹配素材",auto:"发布时可自动参加",soon:"三天内截止",all:"全部可见活动",hidden:`已隐藏（${Object.keys(d.ignored ?? {}).length}）`};
  return `<div class="row ac-filter"><input type="search" id="ac-search" placeholder="搜索活动、话题或奖励" value="${esc(query)}">
    <select id="ac-platform"><option value="">全部平台</option>${d.sources.map(s=>`<option value="${s.platform}" ${s.platform===platform?"selected":""}>${esc(s.name)}</option>`).join("")}</select>
    <select id="ac-filter">${Object.entries(opts).map(([k,v])=>`<option value="${k}" ${filter===k?"selected":""}>${v}</option>`).join("")}</select></div>
    <div class="ac-grid" id="ac-grid">${filtered()}</div>`;
}

function sources(d: ActivityInfo){
  return `<div class="section">${d.sources.map(s=>`<div class="ac-line">
    <button class="link" data-rlink="${esc(s.url)}">${esc(s.name)} ↗</button><span>${esc(s.note)}</span>
    ${s.error ? `<small class="err">${esc(s.error)}</small>` : `<small class="muted">${s.checked ? date(s.checked)+" · "+d.items.filter(a=>a.platform===s.platform&&active(a)).length+" 条" : "未自动读取"}</small>`}
  </div>`).join("")}</div>`;
}

function history(d: ActivityInfo){
  return `<div class="section"><p class="muted">在平台活动页确认作品收录后，点「确认收录」计入周报。</p>
   ${[...d.entries].reverse().map(historyRow).join("") || "<p>暂无活动投稿</p>"}</div>`;
}

function historyRow(e: ActivityInfo["entries"][number]){
  const a=data!.items.find(a=>a.id===e.campaign);
  const task=state.tasks.find(t=>t.id===e.task);
  const status=e.status==="skipped" ? "已跳过活动"+(task?.status==="success"?" · 视频已发布":"") :
    ({failed:"任务失败",submitted:"已投稿，待查收录",linked:"话题已核实，待查收录",review:"等待手动提交",confirmed:"已收录",rejected:"未收录"}[e.status] ?? e.status);
  const legacy=e.note==="活动含额外条件，请人工核实";
  const note=legacy?"旧版未记录触发的具体条件，可打开官方详情核对。":e.note;
  return `<div class="ac-line"><strong>${esc(platformName(e.platform))} · ${esc(e.name)}</strong>
   <span>${esc(e.title)}<br><small class="muted">${date(e.at)} · ${esc(status)}<br>${esc(note)}</small></span>
   <div class="row">${a?.link?`<button class="link" data-rlink="${esc(a.link)}">官方详情 ↗</button>`:""}
   ${["submitted","linked","review","confirmed","rejected"].includes(e.status)?`<button data-ac="yes" data-id="${esc(e.task)}">确认收录</button> <button class="ghost" data-ac="no" data-id="${esc(e.task)}">未收录</button>`:""}
   ${a && !ignored(a)?`<button class="ghost sm" data-ac="ignore" data-id="${esc(a.id)}">以后不参加</button>`:""}</div></div>`;
}

export function renderActivities(){
  const d=data;
  if(!d) return void (view.innerHTML='<div class="empty">正在读取活动…</div>');
  const list=d.items.filter(a=>active(a)&&!ignored(a));
  const stats=[["进行中",list.length],["已匹配视频",Object.values(d.matches).filter(ms=>ms?.some(m=>m.score>=d.policy.suggest)).length],["确认收录",d.entries.filter(e=>e.status==="confirmed").length],["三天内截止",list.filter(a=>a.end&&a.end-now()<3*86400).length]];
  const errors=d.sources.filter(s=>s.error).length;
  view.innerHTML=`<div class="view-head"><h2>活动助手</h2><small class="muted">${esc(d.stage || (d.updated ? new Date(d.updated*1000).toLocaleString("zh-CN") : "等待首次读取"))}</small>
    <button data-ac="policy">设置</button><button data-ac="edit">添加活动</button><button data-ac="match" ${d.stage?"disabled":""}>匹配素材</button><button class="primary" data-ac="refresh" ${d.stage?"disabled":""}>刷新活动</button></div>
    <div class="view-body">
    <div class="stat-cards kpis kpis-4">${stats.map(([k,n])=>`<div class="stat-card"><div class="stat-name">${k}</div><div class="stat-num">${n}</div></div>`).join("")}</div>
    <div class="ac-bar"><div class="segmented">${[["catalog","活动库"],["history","参与记录"],["sources","来源"+(errors?" · "+errors+" 个异常":"")]].map(([k,v])=>`<button class="${section===k?"active":""}" data-ac="tab" data-id="${k}">${v}</button>`).join("")}</div>
    <small class="muted">${d.policy.enabled?"匹配 "+d.policy.auto+"% 起，发布前检查能否参加":"自动参与已关闭"} · ${d.sources.length} 个视频平台</small></div>
    ${d.error?`<p class="err">${esc(d.error)}</p>`:""}
    ${section==="sources"?sources(d):section==="history"?history(d):tools(d)}</div>`;
  for(const id of ["ac-platform","ac-filter","ac-search"]) document.getElementById(id)?.addEventListener("input",updateGrid);
}

function updateGrid(){
  const val=(id:string)=>(document.getElementById(id) as HTMLInputElement).value;
  platform=val("ac-platform");filter=val("ac-filter");query=val("ac-search");
  document.getElementById("ac-grid")!.innerHTML=filtered();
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
  if(ac==="go"||ac==="records"){section=ac==="records"?"history":"catalog";return navigateTo("activities");}
  if(!data)return;
  try {
    if(ac==="tab"){section=id;return triggerRender()}
    if(ac==="edit")return campaignDialog(data,data.items.find(x=>x.id===id));
    if(ac==="policy")return policyDialog(data.policy);
    if(ac==="refresh")await Activities.refresh();
    if(ac==="match")await Activities.match(id);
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
  const list=d?.sources.filter(s=>supports(s.platform))??[];
  const matches=(d?.matches[m.id]??[]).filter(x=>x.score>=(d?.policy.suggest??75));
  return `<div class="field" id="material-activities"><label>活动参与</label><details class="ac-material"><summary>${matches.length?matches.length+" 个推荐":d?.policy.enabled?"自动匹配":"暂无推荐"} · ${Object.values(m.activities??{}).filter(x=>x&&x!=="off").length} 个平台已指定</summary>
    <small class="muted">自动模式匹配失败仍会正常发布。手动指定的活动未关联成功时停止提交。只调整该平台发布时的话题。</small>
    ${list.map(s=>{
      const pick=m.activities?.[s.platform]??"";
      const available=d!.items.filter(a=>a.platform===s.platform&&active(a)&&!ignored(a)&&configured(a));
      const recommended=matches.filter(x=>x.score>=d!.policy.suggest&&d!.items.some(a=>a.platform===s.platform&&a.id===x.id));
      return `<div class="ac-choice"><span>${esc(s.name)}</span><select data-activity="${s.platform}"><option value="">跟随设置</option><option value="off" ${pick==="off"?"selected":""}>不参加</option>
        ${pick && pick!=="off" && !available.some(a=>a.id===pick)?`<option selected value="${esc(pick)}">${d!.ignored?.[pick]?"活动已隐藏，会跳过":"活动已不可用"}</option>`:""}
        ${available.map(a=>`<option value="${esc(a.id)}" ${a.id===pick?"selected":""}>必须参加 · ${esc(a.name)}</option>`).join("")}</select></div>
        ${recommended.map(x=>`<small class="muted">${x.score}% · ${esc(d!.items.find(a=>a.id===x.id)!.name)} · ${esc(x.reason)}</small>`).join("")}`;
    }).join("")}
    ${d?.stage || d?.error ? `<small class="muted">${esc(d.stage || d.error)}</small>` : ""}
    <div class="row"><button data-ac="go">管理活动</button><button data-ac="match" data-id="${esc(m.id)}" ${d?.stage?"disabled":""}>保存并重新匹配</button></div></details></div>`;
}
