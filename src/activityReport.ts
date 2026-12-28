import type { TopicView, WeekStats, Work } from "./mygo";
import { campaignData } from "./activity";
import { esc } from "./util";
import { platformName, state } from "./state";

const day = 86400000;
function words(t:string) {
  return new Set(t.toLowerCase().match(/[a-z][a-z0-9.]{2,}|人工智能|智能体|大模型|机器人|开源|数码|编程|科技|芯片|软件|硬件|算力|手机|相机|摄影|电脑|电脑游戏|游戏|新能源|汽车|自媒体|互联网|电商|绘画|动画|剪辑/g)??[]);
}

function overlap(a:Set<string>,b:string){
  return [...words(b)].some(w=>a.has(w));
}

const hints = (t:TopicView) => {
  const tokens = words(t.title+" "+t.summary+" "+(t.tag??""));
  const now = Date.now()/1000;
  const data = campaignData();
  return (data?.items??[]).filter(a=>!data?.ignored?.[a.id] && !a.blocked && a.method!=="track" && a.start<=now && (!a.end || a.end>now) && overlap(tokens,a.topic+" "+a.name));
};

export const activityPlatforms = (t:TopicView) => new Set(hints(t).map(a=>a.platform)).size;

export function activityHints(t:TopicView){
  const relevant=hints(t);
  if(!relevant.length)return "";
  const names=[...new Set(relevant.map(a=>platformName(a.platform)))];
  return `<button class="link" data-ac="go" data-id="${esc(relevant[0]!.platform)}" title="${esc(relevant.map(a=>a.name).join("、"))}">相关活动 · ${esc(names.join("、"))}（${relevant.length}）</button>`;
}

type Pair = { mark: string; yes: number[]; other: number[] };

function means(p:Pair){
  const avg=(v:number[])=>v.length ? Math.round(v.reduce((a,b)=>a+b,0)/v.length) : undefined;
  const a=avg(p.yes),b=avg(p.other);
  const delta=a!=null && b ? Math.round((a-b)*100/b) : undefined;
  return `<td class="num">${a??"—"} / ${b??"—"}<br><small class="muted">${delta==null?"样本不足":(delta>=0?"+":"")+delta+"%"} · ${p.yes.length} / ${p.other.length} 条</small></td>`;
}

function comparison(id:string,kind:"video"|"article",works:Work[],confirmed:Set<string>,exclude:Set<string>){
  const joined=works.filter(w=>w.materialId&&confirmed.has(w.materialId));
  const similar=words(joined.map(w=>w.title).join(" "));
  const others=works.filter(w=>w.materialId&&!exclude.has(w.materialId)&&overlap(similar,w.title));
  const values=(rows:Work[],key:string)=>rows.flatMap(w=>w.marks?.[key]?[w.marks[key]!.views]:[]);
  const cells=["1d","7d"].map(mark=>means({mark,yes:values(joined,mark),other:values(others,mark)})).join("");
  const label=kind==="article"?`${platformName(id)}（图文）`:platformName(id);
  return `<tr><td>${esc(label)}</td><td class="num">${confirmed.size}</td>${cells}</tr>`;
}

export function activityWeek(st:WeekStats) {
  const start=Date.parse(st.from+"T00:00:00"),end=Date.parse(st.until+"T00:00:00")+day;
  const entries=campaignData()?.entries.filter(e=>e.at*1000>=start&&e.at*1000<end)??[];
  if(!entries.length)return "";
  const pending=entries.filter(e=>["submitted","review","linked"].includes(e.status)).length;
  const rows=st.platforms.flatMap(p=>{
    const log=entries.filter(e=>e.platform===p.id);
    return (["video","article"] as const).flatMap(kind=>{
      const kindLog=log.filter(e=>(e.kind||"video")===kind);
      const ids=new Set(kindLog.filter(e=>e.status==="confirmed").map(e=>e.material));
      if(!ids.size)return [];
      const works=(state.stats?.groups??[]).flatMap(g=>g.works[p.id]?[g.works[p.id]!]:[])
        .filter(w=>w.kind===kind&&Date.parse(w.publishedAt)>=start&&Date.parse(w.publishedAt)<end);
      return [comparison(p.id,kind,works,ids,new Set(kindLog.map(e=>e.material)))];
    });
  });
  return `<div class="section"><div class="r-sec-head"><h4>活动效果 · ${pending} 条待确认</h4><button class="link" data-ac="records">核对收录</button></div>
    ${rows.length?`<table class="stats-table"><thead><tr><th>平台</th><th class="num">确认收录</th><th class="num">首日均播</th><th class="num">7 天均播</th></tr></thead><tbody>${rows.join("")}</tbody></table>
    <small class="muted">收录作品 / 同平台同周同类型同题材普通作品，限关联到素材且有对应时间点记录的作品。差异不代表活动带来的净增量。</small>`:"暂无确认收录的作品"}</div>`;
}
