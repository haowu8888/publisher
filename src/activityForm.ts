import { Activities, type Campaign, type ActivityInfo, type Policy } from "./mygo";
import { toast } from "./state";
import { esc } from "./util";
import { loadActivities, supports } from "./activity";

function dialog(title:string, html:string, save:(form:FormData)=>Promise<void>){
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
  dlg.showModal();
}

export function policyDialog(p:Policy){
  dialog("活动助手设置",`
    <label><input name="enabled" type="checkbox" ${p.enabled?"checked":""}> 自动读取、匹配并关联符合条件的活动</label>
    <label>推荐分 <input type="number" name="suggest" min="1" max="100" required value="${p.suggest}"></label>
    <label>自动参与分 <input type="number" name="auto" min="1" max="100" required value="${p.auto}"></label>
    <small class="muted">使用选题打分模型分析视频标题、简介、标签和平台规则。每个平台选一个合适的活动。需要领取或报名的任务必须先确认规则，未核实的活动只推荐。</small>`,
    async f=>Activities.configure({enabled:f.has("enabled"),auto:Number(f.get("auto")),suggest:Number(f.get("suggest"))}));
}

function deadline(s?:number){
 if(!s)return "";
 const t=new Date(s*1000);
 return new Date(t.getTime()-t.getTimezoneOffset()*60000).toISOString().slice(0,16);
}

export function campaignDialog(d:ActivityInfo,a?:Campaign){
 const sources=d.sources.filter(s=>supports(s.platform)&&(!a||s.platform===a.platform));
 if(!sources.length)return toast("请先在定时发布中勾选支持话题关联的视频平台",true);
 const actions={...(a?.publishURL?{link:"从官方视频投稿入口关联"}:{}),topic:"带指定话题（含已自行报名）",claim:"领取免费任务后带话题",signup:"免费报名后带话题"};
 dialog("设置活动参加方式",`
    <small class="muted">先看官方详情，填好话题、截止时间和投稿要求。保存后供后续视频发布时使用，参与结果在「参与记录」里查看。</small>
    <div class="row"><label>平台<select name="platform">${sources.map(s=>`<option value="${s.platform}">${esc(s.name)}</option>`).join("")}</select></label>
    <label>参与方式<select name="method">${Object.entries(actions).map(([k,v])=>`<option value="${k}" ${a?.method===k?"selected":""}>${v}</option>`).join("")}</select></label></div>
    <label>活动名称<input required name="name" value="${esc(a?.name??"")}" maxlength="128"></label>
    <label>官方活动详情链接<input name="link" type="url" value="${esc(a?.link??"")}" placeholder="https://"></label>
    <div class="row"><label>指定话题<input required name="topic" value="${esc(a?.topic??"")}" placeholder="不含 #"></label>
    <label>截止时间<input required name="end" type="datetime-local" value="${deadline(a?.end)}"></label></div>
    <label>奖励<input name="reward" value="${esc(a?.reward??"")}"></label>
    <label>参与要求<textarea name="rules">${esc(a?.rules??"")}</textarea></label>
    <div class="row"><label>画幅<select name="aspect"><option value="">不限</option>${["横屏","竖屏","方形"].map(x=>`<option ${a?.aspect===x?"selected":""}>${x}</option>`).join("")}</select></label>
    <label>最短秒数<input type="number" min="0" name="min" value="${a?.minSeconds||""}"></label>
    <label>最长秒数<input type="number" min="0" name="max" value="${a?.maxSeconds||""}"></label></div>
    <label><input type="checkbox" name="original" ${a?.original?"checked":""}> 仅限原创（发布时人工确认）</label>
    <label><input type="checkbox" required> 我已核对账号资格、话题及活动规则，允许按上述方式参与。涉及商业、签约或额外授权的活动需先自行办理。</label>`,
   async f=>{
     const val=(k:string)=>String(f.get(k)??"");
     await Activities.save({id:a?.id??"",platform:val("platform"),name:val("name"),topic:val("topic"),link:val("link"),rules:val("rules"),reward:val("reward"),
       minSeconds:Number(f.get("min")),maxSeconds:Number(f.get("max")),aspect:val("aspect"),original:f.has("original"),method:val("method"),custom:true,
       start:a?.start??0,end:new Date(val("end")).getTime()/1000,blocked:"",participants:a?.participants??0,joined:a?.joined??false,remaining:a?.remaining});
   });
}
