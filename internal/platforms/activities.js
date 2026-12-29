(async platform => {
  const all = selector => [...document.querySelectorAll(selector)];
  const text = node => node?.innerText?.trim() || "";
  const components = () => all("*").map(x => x.__vue__).filter(Boolean);
  const wait = async read => {
    const until = Date.now() + 20000;
    do {
      const value = read();
      if (value) return value;
      await new Promise(done => setTimeout(done, 250));
    } while (Date.now() < until);
    throw new Error("未找到活动列表，请检查登录状态或页面变化");
  };
  const anchors = (selector, title) => all(selector).map(a => ({
    id: a.href.split("?")[0] + "/" + text(a.querySelector(title)),
    name: text(a.querySelector(title)) || text(a).split("\n")[0], link: a.href
  }));
  const sohu = async () => {
    const v = await wait(() => components().find(x => x.getAllActivity && !x.isLoading && x.activityData?.length));
    return v.activityData.map(x => {
      const body = new DOMParser().parseFromString(x.detail, "text/html").body.textContent;
      const hasVideo = /视频/.test(body);
      const hasArticle = /征文|文章|图文/.test(body);
      const kinds = hasArticle && !hasVideo ? ["article"] : !hasArticle && hasVideo ? ["video"] : ["video", "article"];
      const explicitTopic =
        body.match(/(?:带上?|携带|添加)(?:主|活动|指定)?话题\s*[#＃]([^#＃\s，。、；！]{2,40})[#＃]?/)?.[1] ||
        body.match(/(?:主|活动|指定|参与)?话题\s*[：:]\s*[#＃]([^#＃\s，。、；！]{2,40})/)?.[1];
      const topicRoute = !!explicitTopic &&
        !/(?:必须|先|请先)(?:报名|填写表单)|投稿表单|独家|转授权/.test(body);
      return {id: String(x.id), name:x.title, rules:body.slice(0, 3200), start:x.startDate?Math.floor(x.startDate/1000):0, end:x.endDate?Math.floor(x.endDate/1000):0,
        kinds, method:topicRoute?"topic":"manual", rulesChecked:topicRoute,
        participants:x.currentNumber, topic:explicitTopic || body.match(/[#＃]([^#＃\s，。、；！]{2,40})/)?.[1] || ""};
    });
  };
  const iqiyi = async () => {
    await wait(() => document.querySelector(".task-item .join-task"));
    return all(".task-item").map(el => {
      const v = el.__vue__, x = v.task;
      return {id:String(x.missionId),name:x.title,start:x.startTime?Math.floor(x.startTime/1000):0,end:x.endTime?Math.floor(x.endTime/1000):0,
        link:new URL(v.$router.resolve(v.taskDetailRoute).href, location.origin).href,
        rules:x.desp, reward:x.awardBrief, participants:x.participantsNum, topic:x.tag,
        blocked:x.videoType!=="VIDEO" ? "不适用普通视频" : "", remaining:Math.max(0,x.maxNum-x.finishNum)};
    });
  };
  const readers = {
    sohuhao:sohu, iqiyi,
    zhihu:async () => {
      const rows=()=>all("a[aria-label]").filter(el=>/年.*月.*日.*年.*月.*日/.test(text(el)));
      await wait(()=>rows().length);
      return rows().map(a=>{
        const [y,m,d,Y,M,D]=text(a).match(/\d+/g).map(Number);
        const start=Math.floor(Date.UTC(y,m-1,d,-8)/1000), end=Math.floor(Date.UTC(Y,M-1,D+1,-8)/1000);
        return {id:a.pathname,name:a.getAttribute("aria-label"),link:a.href,start,end,kinds:["video","article"]};
      });
    },
    bilibili:async () => {
      await wait(() => all(".home-v2-card").some(x => text(x).includes("热门活动") && x.querySelectorAll("a").length > 1));
      return anchors(".home-v2-card a[href*='/blackboard/']", ".activity-banner__title")
        .filter(x => x.name!=="查看更多" && !x.link.includes("activity-list-page"));
    },
    csdn:async () => {
      await wait(() => document.querySelector("a[href*='activity.csdn.net/'] .title"));
      return anchors("a[href*='activity.csdn.net/']", ".title").map(x=>({...x,kinds:x.link.includes("/writing")?["article"]:["video","article"]}));
    },
    yidian:async () => {
      await wait(() => document.querySelector(".topic-item .hot-clock-title"));
      const end = new Date(); end.setDate(1); end.setMonth(end.getMonth()+1); end.setHours(0,0,0,0);
      return all(".topic-item").filter(x => /视频/.test(text(x))).map(x => {
        const name=text(x.querySelector(".hot-clock-title")).split("（")[0];
        return {id:name+end.getTime(),name, end:Math.floor(end.getTime()/1000), rules:text(x.querySelector(".hot-topic-type")),
          reward:text(x.querySelector(".package")),method:"track",joined:/已完成|已领取/.test(text(x))};
      });
    },
    dayu:async () => {
      await wait(() => text(document.body).includes("有奖征文"));
      return anchors("a[href*='collect/']", ".title").map(x=>({...x,kinds:["article"]}));
    }
  };
  return JSON.stringify(await readers[platform]());
})
