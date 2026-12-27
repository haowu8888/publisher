package platforms

import (
	"context"
	"time"

	"publisher/internal/browser"
	"publisher/internal/stats"
)

// The profile counts reads of the post containing a video. Only the
// creator center reports how often the video itself was played.
func statsWeibo(ctx context.Context, b *browser.Browser, since time.Time) ([]stats.Work, int64, error) {
	posts, followers, err := evalStats(ctx, b, "https://weibo.com/", weiboPosts, since)
	if err != nil {
		return nil, -1, err
	}
	videos, _, err := evalStats(ctx, b, "https://me.weibo.com/content/video", weiboVideos, since)
	if err != nil {
		return nil, -1, err
	}
	return append(posts, videos...), followers, nil
}

const weiboPosts = `async (since) => {
	` + statsNum + `
	for (let i = 0; i < 20 && !window.$CONFIG?.user; i++) await new Promise((r) => setTimeout(r, 500));
	const uid = window.$CONFIG?.user?.idstr;
	if (!uid) throw new Error("没有读到微博的用户 id");
	const works = [];
	let sinceId = "";
	for (let page = 1; page <= 10; page++) {
		const r = await (await fetch("/ajax/statuses/mymblog?uid=" + uid + "&page=" + page + "&feature=0" + (sinceId ? "&since_id=" + sinceId : ""))).json();
		const list = r.data?.list;
		if (r.ok !== 1 || !Array.isArray(list)) throw new Error("微博作品列表读取失败");
		for (const m of list) {
			if (m.page_info?.object_type === "video") continue;
			const text = m.text_raw || "";
			const article = text.match(/《(.+?)》/);
			works.push({
				id: m.idstr, title: article && /头条文章/.test(text) ? article[1] : firstLine(text), text, kind: "article",
				url: "https://weibo.com/" + uid + "/" + m.mblogid, time: Math.floor(Date.parse(m.created_at) / 1000),
				views: m.reads_count || 0, likes: m.attitudes_count || 0, comments: m.comments_count || 0, shares: m.reposts_count || 0,
			});
		}
		if (!list.length || Date.parse(list.at(-1).created_at) < since * 1000) break;
		sinceId = r.data?.since_id || "";
	}
	const info = await (await fetch("/ajax/profile/info?uid=" + uid)).json();
	return JSON.stringify({works, followers: info.data?.user?.followers_count ?? window.$CONFIG.user.followers_count ?? -1});
}`

const weiboVideos = `async (since) => {
	const works = [];
	const seen = new Set();
	let cursor = "0";
	while (true) {
		if (seen.has(cursor)) throw new Error("微博视频列表分页重复");
		seen.add(cursor);
		const r = await (await fetch("/api/video/list?cursor=" + encodeURIComponent(cursor))).json();
		const videos = r.data?.videos;
		if (r.ok !== 1 || !Array.isArray(videos)) throw new Error("微博视频管理列表读取失败");
		for (const v of videos) {
			if (v.publishing) continue;
			const views = v.play_count;
			if (!v.mid_str || !Number.isSafeInteger(views) || views < 0 || !Number.isFinite(v.create_time))
				throw new Error("微博视频缺少作品 ID、播放量或发布时间");
			const counts = v.statistics;
			works.push({
				id: v.mid_str, title: v.titles.find(t => t.default)?.title || v.titles[0].title,
				kind: "video", url: "https://weibo.com/detail/" + v.mid_str, time: Math.floor(v.create_time / 1000),
				views, likes: counts.attitude_count, comments: counts.comment_count, shares: counts.reposts_count,
			});
		}
		if (!videos.length || videos.at(-1).create_time < since * 1000 || !r.data.next_cursor) break;
		cursor = String(r.data.next_cursor);
		if (cursor === "0") break;
	}
	return JSON.stringify({works, followers: -1});
}`
