(async (since) => {
  const tick = () => new Promise(resolve => setTimeout(resolve, 100));
  const wait = async (read) => {
    for (;;) {
      const value = read();
      if (value) return value;
      await tick();
    }
  };
  const component = test => [...document.querySelectorAll("*")].map(x => x.__vue__).find(v => v && test(v));
  const named = name => wait(() => component(v => v.$options.name === name));
  const click = async label => {
    const el = await wait(() => [...document.querySelectorAll("span")].find(x => x.innerText.trim() === label));
    el.click();
  };
  const day = ms => new Date(ms + 8 * 3600000).toISOString().slice(0, 10);
  const dateValue = [day(since * 1000), day(Date.now())];
  // Each table uses the site's own request method. Keep page results local:
  // a failed request must not pass the previous page off as the next one.
  const pages = async read => {
    const rows = [];
    for (let page = 1; ; page++) {
      const {list, total} = await read(page);
      if (!Array.isArray(list) || !Number.isInteger(total) || (!list.length && rows.length < total))
        throw new Error("搜狐号数据列表不完整，第 " + page + " 页");
      rows.push(...list);
      if (rows.length >= total) return rows;
    }
  };
  const load = (v, method, state) => new Promise(resolve => {
    v.$options.methods[method].call({
      ...state, $nextTick: v.$nextTick, $refs: {},
      set loading(value) { if (!value) resolve(this); }
    }, "page");
  });
  const publishedPage = (v, pno, streamId) => new Promise((resolve, reject) => {
    const state = {
      pno, streamId, newsType: 0, statusType: 2, titleKeyWord: "",
      $emit: v.$emit.bind(v), highLightKey: v.highLightKey,
      $message: msg => reject(new Error("搜狐号已发布列表第 " + pno + " 页：" + msg.message)),
      set isLoading(value) { if (!value) resolve(this); }
    };
    v.$options.methods.getNews.call(state, {getStat: false, shouldLoading: true}).catch(reject);
  });
  const published = async () => {
    const v = await wait(() => component(x => x.getNews && x.articles && x.articleNum?.[2] != null));
    const byID = new Map();
    await wait(() => v.articles.length || v.totalCount === 0 && v.articleNum[1] === 0);
    let cursor = null;
    for (let pno = 1; ; pno++) {
      await new Promise(resolve => setTimeout(resolve, 500));
      const {articles, totalCount, streamId} = await publishedPage(v, pno, cursor);
      if (!Array.isArray(articles) || !Number.isInteger(totalCount))
        throw new Error("搜狐号已发布作品第 " + pno + " 页加载失败");
      const oldSize = byID.size;
      for (const a of articles) byID.set(String(a.id), {time:a.postTime, user:a.userId});
      if (byID.size >= totalCount) return byID;
      if (oldSize === byID.size) throw new Error("搜狐号已发布列表分页重复");
      if (day(articles.at(-1).postTime) < dateValue[0]) return byID;
      cursor = streamId;
    }
  };
  const table = (v, type) => pages(async pno => {
    const state = await load(v, "getTotalList", {pno, acticvTab:type, dateValue});
    return {list:state.dataList, total:state.total};
  });
  const times = await published();
  await click("内容分析");
  const totals = await named("TotalTable");
  const articles = await table(totals, "1");
  const videos = await table(totals, "2");
  await click("单篇");
  const entries = await table(await named("SingleTable"), "0");
  const works = entries.filter(x => [1,2,3,4].includes(x.type)).map(x => {
    const meta = times.get(String(x.newsId));
    if (!meta?.time || !meta.user) throw new Error("搜狐号已发布列表与分析页不一致，已读 " + times.size + " 条，缺少 " + x.newsId);
    return {...x, time: Math.floor(meta.time / 1000), user:meta.user};
  });
  await click("粉丝数据");
  const fans = await named("FansData");
  const state = await load(fans, "fetchFansPortrait", {timeRange:30, dateValue});
  if (!Array.isArray(state.trendList)) throw new Error("搜狐号粉丝数据未返回");
  return JSON.stringify({works, articles, videos, fans:state.trendList});
})
