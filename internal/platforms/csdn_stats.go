package platforms

// CSDN's video manager paginates independently of its article manager.
// Use its own loading method and select the public tab (status 1).
const csdnVideos = `async (since) => {
  const findList = () => [...document.querySelectorAll("*")].map(x => x.__vue__)
    .find(v => v?.$options.name === "videoList" && v.$store.state.user.userName);
  while (!findList()) await new Promise(resolve => setTimeout(resolve, 100));
  const v = findList();
  const read = pageNo => new Promise((resolve, reject) => {
    const state = {
      $store: v.$store, listnum: v.listnum,
      $message: msg => reject(new Error("CSDN 视频管理：" + msg)),
      pageData: {...v.pageData, pageNo, pageSize: 30, status: "1"},
      set dataList(rows) { resolve({rows, total: this.pageData.totalCount}); }
    };
    v.$options.methods.getVideoList.call(state);
  });
  const works = [];
  const seen = new Set();
  for (let page = 1; ; page++) {
    const {rows, total} = await read(page);
    for (const x of rows) {
      const time = Date.parse(x.time.replace(" ", "T") + "+08:00") / 1000;
      if (!x.id || seen.has(x.id) || !Number.isFinite(time) || !Number.isSafeInteger(x.playCount))
        throw new Error("CSDN 视频作品数据不完整或分页重复");
      seen.add(x.id);
      works.push({id:"video/" + x.id, title:x.title, text:x.description, kind:"video", time, views:x.playCount});
    }
    if (works.length >= total || works.at(-1)?.time < since) break;
    if (!rows.length) throw new Error("CSDN 视频列表提前结束");
  }
  return JSON.stringify({works, followers:-1});
}`
