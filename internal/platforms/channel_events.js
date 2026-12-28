(async (queries, selection) => {
  const scope = () => document.querySelector("wujie-app")?.shadowRoot;
  const awaitValue = async (read, problem) => {
    const end = Date.now() + 12000;
    do {
      const value = read();
      if (value) return value;
      await new Promise(resolve => setTimeout(resolve, 150));
    } while (Date.now() < end);
    throw new Error(problem);
  };
  const click = el => el.dispatchEvent(new MouseEvent("click", {bubbles:true, composed:false}));
  const wrap = await awaitValue(() => scope()?.querySelector(".post-activity-wrap"), "视频号发布页没有加载活动入口");
  const picker = wrap.querySelector(".activity-filter-wrap");
  const toggle = wrap.querySelector(".activity-display-wrap");
  if (getComputedStyle(picker).display === "none") click(toggle);
  await awaitValue(()=>getComputedStyle(picker).display!=="none","视频号活动搜索没有打开");
  const input = picker.querySelector("input[placeholder='搜索活动']");
  const button = picker.querySelector(".weui-desktop-search__btn");
  const loading = () => {
    const spinner = picker.querySelector(".search-loading");
    return spinner && getComputedStyle(spinner).display !== "none";
  };
  const rows = () => [...picker.querySelectorAll(".activity-item")].flatMap(node => {
    const name = node.querySelector(".name")?.textContent.trim();
    const organizer = node.querySelector(".creator-name")?.textContent.replace(/\s*·\s*$/, "").trim() ?? "";
    return name && name!=="不参与活动" ? [{name,organizer,node}] : [];
  });
  const search = async keyword => {
    if (input.value===keyword && rows().length) return rows();
    const before = JSON.stringify(rows().map(({name,organizer})=>[name,organizer]));
    input.value=keyword;
    input.dispatchEvent(new Event("input", {bubbles:true}));
    click(button);
    let seenLoading = !!loading();
    const quietAt = Date.now() + 2000;
    return await awaitValue(() => {
      seenLoading ||= !!loading();
      const result = rows();
      const after = JSON.stringify(result.map(({name,organizer})=>[name,organizer]));
      if (loading()) return undefined;
      if (seenLoading || before !== after) return result;
      if (Date.now() >= quietAt) return result;
      return undefined;
    }, "视频号活动搜索未返回结果：" + keyword);
  };
  if (selection) {
    try {
      const result = await search(selection.name);
      const hits = result.filter(x=>x.name===selection.name && x.organizer===selection.organizer);
      if (hits.length!==1) {
        return hits.length ? "视频号返回了多个同名活动，未自动选择" : "视频号已无法搜索到这个活动";
      }
      click(hits[0].node);
      const wanted = selection.organizer ? selection.organizer+" · "+selection.name : selection.name;
      await awaitValue(()=>wrap.querySelector(".activity-display .activity-name")?.textContent.trim()===wanted,
        "视频号发布页未保留选择的活动");
      return "";
    } finally {
      if (getComputedStyle(picker).display!=="none") click(toggle);
    }
  }
  const results = new Map();
  for (const term of queries) {
    for (const {name,organizer} of await search(term)) {
      results.set(JSON.stringify([name,organizer]), {name,organizer});
    }
  }
  return JSON.stringify([...results.values()]);
})
