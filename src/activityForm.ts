import { Activities, type Campaign, type ActivityInfo, type Policy } from "./mygo";
import { toast } from "./state";
import { esc } from "./util";
import { loadActivities, supports, supportsArticle, supportsVideo } from "./activity";

function dialog(title:string, html:string, save:(form:FormData)=>Promise<void>, onOpen?:(dlg:HTMLDialogElement)=>void){
  const dlg=document.createElement("dialog");
  dlg.className="ac-dialog";
  dlg.innerHTML=`<form><h3>${title}</h3>${html}<p class="err"></p>
  <div class="row"><button type="button">取消</button><button class="primary" type="submit">保存</button></div></form>`;
  document.body.append(dlg);
  dlg.onclose=()=>dlg.remove();
  dlg.querySelector("button")!.onclick=()=>dlg.close();
  dlg.querySelector("form")!.onsubmit=async e=>{
    e.preventDefault();
    const btn=dlg.querySelector<HTMLButtonElement>('[type="submit"]')!;
    btn.disabled=true;
    try{
      await save(new FormData(e.target as HTMLFormElement));
      dlg.close();
      toast("已保存");
      await loadActivities();
    }catch(err){dlg.querySelector("p.err")!.textContent=String(err);btn.disabled=false}
  };
  const openEnded=dlg.querySelector<HTMLInputElement>('input[name="openEnded"]');
  const end=dlg.querySelector<HTMLInputElement>('input[name="end"]');
  if(openEnded&&end) {
    const updateDeadline=()=>{end.disabled=openEnded.checked;end.required=!openEnded.checked};
    openEnded.onchange=updateDeadline;
    updateDeadline();
  }
  onOpen?.(dlg);
  dlg.showModal();
}

export function policyDialog(p:Policy){
  dialog("活动助手设置",`
    <label><input name="enabled" type="checkbox" ${p.enabled?"checked":""}> 发布时自动关联已匹配的活动</label>
    <small class="muted">活动库和 AI 匹配仅在手动点击「刷新」或「匹配」时执行并保留到本地，后台和发布时均不会自动调用模型。</small>
    <label>视频号活动搜索词<input name="channelQueries" value="${esc((p.channelQueries??[]).join("、"))}" placeholder="留空按待发素材标签与 AI、人工智能搜索，多个词用逗号或空格分隔"></label>`,
    async f=>{
      const channelQueries=String(f.get("channelQueries")??"").split(/[,，、\s]+/).map(s=>s.trim()).filter(Boolean);
      return Activities.configure({enabled:f.has("enabled"),channelQueries});
    });
}

function deadline(s?:number){
 if(!s)return "";
 const t=new Date(s*1000);
 return new Date(t.getTime()-t.getTimezoneOffset()*60000).toISOString().slice(0,16);
}

function kindOptions(platform: string, selected: string) {
  const opts: [string, string][] = [];
  const hasV = supportsVideo(platform);
  const hasA = supportsArticle(platform);
  if (hasV) opts.push(["video", "视频"]);
  if (hasA) opts.push(["article", "图文"]);
  if (hasV && hasA) opts.push(["both", "视频和图文"]);
  const pick = opts.some(([k]) => k === selected) ? selected : (opts[0]?.[0] ?? "video");
  return opts.map(([k, v]) => `<option value="${k}" ${pick === k ? "selected" : ""}>${v}</option>`).join("");
}

export function campaignDialog(d:ActivityInfo,a?:Campaign,platform=""){
 const target=a?.platform || platform;
 const sources=d.sources.filter(s=>supports(s.platform)&&(!target||s.platform===target));
 if(!sources.length)return toast("请先在定时发布中勾选支持话题关联的平台",true);
 const initialPlatform = a?.platform || platform || sources[0]!.platform;
 const hasArticle = !!a?.kinds?.includes("article");
 const hasVideo = a ? (!a.kinds?.length || a.kinds.includes("video")) : supportsVideo(initialPlatform);
 const kindValue = hasVideo && hasArticle ? "both" : (hasArticle || !hasVideo) ? "article" : "video";
 const actions={...(a?.publishURL?{link:"从官方投稿入口关联"}:{}),topic:"带指定话题（含已自行报名）",claim:"领取免费任务后带话题",signup:"免费报名后带话题"};
 dialog("设置活动参加方式",`
    <small class="muted">先看官方详情，填好话题、截止时间和投稿要求。保存后供后续发布时使用，参与结果在「参与记录」里查看。</small>
    <div class="row"><label>平台<select name="platform">${sources.map(s=>`<option value="${s.platform}" ${s.platform===initialPlatform?"selected":""}>${esc(s.name)}</option>`).join("")}</select></label>
    <label>参与方式<select name="method">${Object.entries(actions).map(([k,v])=>`<option value="${k}" ${a?.method===k?"selected":""}>${v}</option>`).join("")}</select></label></div>
    <label>素材类型<select name="kind">${kindOptions(initialPlatform, kindValue)}</select></label>
    <label>活动名称<input required name="name" value="${esc(a?.name??"")}" maxlength="128"></label>
    <label>官方活动详情链接<input name="link" type="url" value="${esc(a?.link??"")}" placeholder="https://"></label>
    <div class="row"><label>指定话题<input required name="topic" value="${esc(a?.topic??"")}" placeholder="不含 #"></label>
    <label>截止时间<input name="end" type="datetime-local" value="${deadline(a?.end)}"></label></div>
    <label><input type="checkbox" name="openEnded" ${a?.openEnded?"checked":""}> 无固定截止时间</label>
    <label>奖励<input name="reward" value="${esc(a?.reward??"")}"></label>
    <label>参与要求<textarea name="rules">${esc(a?.rules??"")}</textarea></label>
    <div class="row"><label>画幅<select name="aspect"><option value="">不限</option>${["横屏","竖屏","方形"].map(x=>`<option ${a?.aspect===x?"selected":""}>${x}</option>`).join("")}</select></label>
    <label>最短秒数<input type="number" min="0" name="min" value="${a?.minSeconds||""}"></label>
    <label>最长秒数<input type="number" min="0" name="max" value="${a?.maxSeconds||""}"></label></div>
    <label><input type="checkbox" name="original" ${a?.original?"checked":""}> 仅限原创（发布时人工确认）</label>
    <label><input type="checkbox" required> 我已核对账号资格、话题及活动规则，允许按上述方式参与。涉及商业、签约或额外授权的活动需先自行办理。</label>`,
   async f=>{
     const val=(k:string)=>String(f.get(k)??"");
     const kind=val("kind");
     const kinds=kind==="both"?["video","article"]:kind==="article"?["article"]:["video"];
     const endMs=new Date(val("end")).getTime();
     const end=f.has("openEnded")||!Number.isFinite(endMs)?0:Math.floor(endMs/1000);
     await Activities.save({id:a?.id??"",platform:val("platform"),name:val("name"),topic:val("topic"),link:val("link"),rules:val("rules"),reward:val("reward"),
       minSeconds:Math.max(0,Math.trunc(Number(f.get("min"))||0)),maxSeconds:Math.max(0,Math.trunc(Number(f.get("max"))||0)),aspect:val("aspect"),original:f.has("original"),method:val("method"),custom:true,
       start:a?.start??0,kinds,openEnded:f.has("openEnded"),end,blocked:"",participants:a?.participants??0,joined:a?.joined??false,remaining:a?.remaining});
   },
   dlg=>{
     const platSel=dlg.querySelector<HTMLSelectElement>('select[name="platform"]');
     const kindSel=dlg.querySelector<HTMLSelectElement>('select[name="kind"]');
     if(!platSel||!kindSel)return;
     platSel.onchange=()=>{
       const prev=kindSel.value;
       kindSel.innerHTML=kindOptions(platSel.value, prev);
     };
   });
}
