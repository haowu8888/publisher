package platforms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"publisher/internal/browser"
	"publisher/internal/stats"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// StatsFunc reads from the platform's creator center the works published
// since since (a few older ones may come along), and the account's
// followers, or -1 when it shows none. The browser must be logged in.
type StatsFunc func(ctx context.Context, b *browser.Browser, since time.Time) (works []stats.Work, followers int64, err error)

// statsTimeout bounds one platform's read: a page that hangs must not
// hold up the others, nor the queue behind them.
const statsTimeout = 2 * time.Minute

// statsPage opens url in a new tab for reading stats. Unlike Browser.Page
// it leaves Browser.Last alone, which is the task's page to screenshot.
func statsPage(ctx context.Context, b *browser.Browser, url string) (*rod.Page, error) {
	rb, err := b.Get()
	if err != nil {
		return nil, err
	}
	page, err := rb.Page(proto.TargetCreateTarget{URL: url})
	if err != nil {
		return nil, err
	}
	page = page.Context(ctx)
	page.Timeout(30 * time.Second).WaitLoad()
	return page, nil
}

// jsWork is a work as the stats scripts return it; time is in seconds.
type jsWork struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Text      string `json:"text"`
	Kind      string `json:"kind"`
	URL       string `json:"url"`
	Time      int64  `json:"time"`
	Views     int64  `json:"views"`
	Likes     int64  `json:"likes"`
	Comments  int64  `json:"comments"`
	Shares    int64  `json:"shares"`
	Favorites int64  `json:"favorites"`
}

func (w jsWork) work() stats.Work {
	return stats.Work{
		ID: w.ID, Title: statsTitle(w.Title), Text: w.Text, Kind: w.Kind, URL: w.URL,
		PublishedAt: time.Unix(w.Time, 0),
		Metrics:     stats.Metrics{Views: w.Views, Likes: w.Likes, Comments: w.Comments, Shares: w.Shares, Favorites: w.Favorites},
	}
}

// statsTitle makes a title of what a platform shows as one, which for
// those without titles is the start of the text: its first line, without
// the tags after it, and cut after its first sentence when long.
func statsTitle(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if i := strings.Index(s, "#"); i > 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 40 {
		if i := strings.IndexAny(s, "。！？!?"); i > 0 && len([]rune(s[:i])) <= 40 {
			return s[:i]
		}
		return string(r[:40]) + "…"
	}
	return s
}

// evalStats opens url and runs script, an async function of the since
// time in seconds that resolves to the JSON of {works, followers}.
func evalStats(ctx context.Context, b *browser.Browser, url, script string, since time.Time) ([]stats.Work, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	page, err := statsPage(ctx, b, url)
	if err != nil {
		return nil, -1, err
	}
	defer page.Close()
	res, err := page.Eval(script, since.Unix())
	if err != nil {
		return nil, -1, err
	}
	var out struct {
		Works     []jsWork `json:"works"`
		Followers int64    `json:"followers"`
	}
	if err := json.Unmarshal([]byte(res.Value.Str()), &out); err != nil {
		return nil, -1, err
	}
	works := make([]stats.Work, len(out.Works))
	for i, w := range out.Works {
		works[i] = w.work()
	}
	return works, out.Followers, nil
}

func statsBilibili(ctx context.Context, b *browser.Browser, since time.Time) ([]stats.Work, int64, error) {
	return evalStats(ctx, b, "https://member.bilibili.com/platform/home", `async (since) => {
		const get = async (u) => {
			const r = await (await fetch(u, {credentials: "include"})).json();
			if (r.code !== 0) throw new Error(r.message || "code " + r.code);
			return r.data;
		};
		const works = [];
		for (let pn = 1; pn <= 10; pn++) {
			const list = (await get("https://member.bilibili.com/x/web/archives?status=is_pubing%2Cpubed%2Cnot_pubed&ps=20&pn=" + pn)).arc_audits || [];
			for (const {Archive: v, stat: s} of list) works.push({
				id: v.bvid, title: v.title, text: v.desc, kind: "video", url: "https://www.bilibili.com/video/" + v.bvid,
				time: v.ptime || v.ctime, views: s.view, likes: s.like, comments: s.reply, shares: s.share, favorites: s.favorite,
			});
			if (list.length < 20 || (works.at(-1).time < since)) break;
		}
		const st = await get("https://member.bilibili.com/x/web/index/stat");
		return JSON.stringify({works, followers: st.total_fans ?? -1});
	}`, since)
}

func statsDouyin(ctx context.Context, b *browser.Browser, since time.Time) ([]stats.Work, int64, error) {
	return evalStats(ctx, b, "https://creator.douyin.com/creator-micro/home", `async (since) => {
		const works = [];
		let cursor = 0;
		for (let i = 0; i < 10; i++) {
			const r = await (await fetch("/janus/douyin/creator/pc/work_list?status=0&count=20&scene=star_atlas&device_platform=android&aid=1128&max_cursor=" + cursor)).json();
			if (r.status_code !== 0) throw new Error(r.status_msg || "status " + r.status_code);
			for (const w of r.aweme_list || []) {
				const s = w.statistics || {};
				// Image posts (图文) are articles; their title is the text's first line.
				const images = (w.images || []).length > 0 || w.aweme_type === 2 || w.aweme_type === 68;
				works.push({
					id: w.aweme_id, title: w.item_title || w.desc || "", text: w.desc,
					kind: images ? "article" : "video",
					url: "https://www.douyin.com/" + (images ? "note/" : "video/") + w.aweme_id,
					time: w.create_time, views: s.play_count, likes: s.digg_count, comments: s.comment_count,
					shares: s.share_count, favorites: s.collect_count,
				});
			}
			if (!r.has_more || !works.length || works.at(-1).time < since) break;
			cursor = r.max_cursor;
		}
		const info = await (await fetch("/aweme/v1/creator/user/info/")).text();
		const m = info.match(/"follower_count":(\d+)/);
		return JSON.stringify({works, followers: m ? +m[1] : -1});
	}`, since)
}

func statsChannels(ctx context.Context, b *browser.Browser, since time.Time) ([]stats.Work, int64, error) {
	return evalStats(ctx, b, "https://channels.weixin.qq.com/platform/post/list", `async (since) => {
		const call = async (path, body) => {
			const r = await (await fetch("/cgi-bin/mmfinderassistant-bin/" + path, {
				method: "POST", headers: {"content-type": "application/json"},
				body: JSON.stringify({timestamp: String(Date.now()), _log_finder_uin: "", _log_finder_id: "", rawKeyBuff: null, pluginSessionId: null, scene: 7, reqScene: 7, ...body}),
			})).json();
			if (r.errCode !== 0) throw new Error(r.errMsg || "errCode " + r.errCode);
			return r.data;
		};
		const works = [];
		for (let page = 1; page <= 10; page++) {
			// userpageType 16 lists videos and picture posts (图文) both.
			const list = (await call("post/post_list", {pageSize: 20, currentPage: page, userpageType: 16, stickyOrder: false})).list || [];
			for (const w of list) {
				const d = w.desc || {};
				const text = d.description || "";
				works.push({
					// The short title is cut to 16 characters; the text starts with the title.
					id: w.objectId, title: text || (d.shortTitle || [])[0]?.shortTitle || "", text,
					kind: (d.media || [])[0]?.mediaType === 2 ? "article" : "video",
					time: w.createTime, views: w.readCount, likes: w.likeCount, comments: w.commentCount,
					shares: w.forwardCount, favorites: w.favCount,
				});
			}
			if (list.length < 20 || works.at(-1).time < since) break;
		}
		const auth = JSON.stringify(await call("auth/auth_data", {}));
		const m = auth.match(/"fansCount":(\d+)/);
		return JSON.stringify({works, followers: m ? +m[1] : -1});
	}`, since)
}

func statsWeixinMP(ctx context.Context, b *browser.Browser, since time.Time) ([]stats.Work, int64, error) {
	return evalStats(ctx, b, "https://mp.weixin.qq.com/", `async (since) => {
		// The home page takes a moment to land on its URL with the token.
		for (let i = 0; i < 20 && !/token=\d+/.test(location.href); i++) await new Promise((r) => setTimeout(r, 500));
		const token = (location.href.match(/token=(\d+)/) || [])[1];
		if (!token) throw new Error("没有找到公众号的 token，可能未登录");
		const works = [];
		for (let begin = 0; begin < 100; begin += 10) {
			const r = await (await fetch("/cgi-bin/appmsgpublish?sub=list&count=10&lang=zh_CN&f=json&ajax=1&token=" + token + "&begin=" + begin)).json();
			if (r.base_resp?.ret !== 0) throw new Error(r.base_resp?.err_msg || "ret " + r.base_resp?.ret);
			const list = JSON.parse(r.publish_page).publish_list || [];
			let oldest = Infinity;
			for (const p of list) {
				if (!p.publish_info) continue;
				const info = JSON.parse(p.publish_info);
				const time = info.sent_info?.time || 0;
				oldest = Math.min(oldest, time);
				// One send may carry several articles.
				for (const a of info.appmsg_info || []) {
					if (a.is_deleted) continue;
					works.push({
						id: a.appmsgid + "_" + a.itemidx, title: a.title, text: a.digest, kind: "article", url: a.content_url,
						time, views: a.read_num, likes: a.like_num + (a.old_like_num || 0), comments: a.comment_num, shares: a.share_num,
					});
				}
			}
			if (list.length < 10 || oldest < since) break;
		}
		const m = document.body.innerText.match(/总用户数\s*([\d,]+)/);
		return JSON.stringify({works, followers: m ? +m[1].replace(/,/g, "") : -1});
	}`, since)
}

// capture opens url and gathers the bodies of the responses whose URLs
// contain one of matches, by match. Lists that load more as the page
// scrolls are scrolled until enough reports true, or nothing new comes.
// Platforms that sign their requests in ways a script cannot repeat are
// read this way.
func capture(ctx context.Context, b *browser.Browser, url string, matches []string, enough func(map[string][]string) bool) (map[string][]string, error) {
	ctx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	rb, err := b.Get()
	if err != nil {
		return nil, err
	}
	page, err := rb.Page(proto.TargetCreateTarget{})
	if err != nil {
		return nil, err
	}
	defer page.Close()
	page = page.Context(ctx)
	if err := (proto.NetworkEnable{}).Call(page); err != nil {
		return nil, err
	}
	var mu sync.Mutex
	want := map[proto.NetworkRequestID]string{}
	got := map[string][]string{}
	arrived := make(chan struct{}, 1)
	go page.EachEvent(func(e *proto.NetworkResponseReceived) {
		for _, m := range matches {
			if strings.Contains(e.Response.URL, m) {
				mu.Lock()
				want[e.RequestID] = m
				mu.Unlock()
			}
		}
	}, func(e *proto.NetworkLoadingFinished) {
		mu.Lock()
		m, ok := want[e.RequestID]
		mu.Unlock()
		if !ok {
			return
		}
		go func() {
			body, err := proto.NetworkGetResponseBody{RequestID: e.RequestID}.Call(page)
			if err != nil {
				return
			}
			mu.Lock()
			got[m] = append(got[m], body.Body)
			mu.Unlock()
			select {
			case arrived <- struct{}{}:
			default:
			}
		}()
	})()
	if err := page.Navigate(url); err != nil {
		return nil, err
	}
	snapshot := func() map[string][]string {
		mu.Lock()
		defer mu.Unlock()
		c := make(map[string][]string, len(got))
		for k, v := range got {
			c[k] = append([]string(nil), v...)
		}
		return c
	}
	// The first page of the list comes with the page itself.
	wait := 20 * time.Second
	for range 15 {
		select {
		case <-arrived:
			// Let what loads alongside it come in too.
			time.Sleep(time.Second)
		case <-time.After(wait):
			return snapshot(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if enough(snapshot()) {
			return snapshot(), nil
		}
		// Scroll whatever scrolls to its end: the window, or the list's own box.
		page.Timeout(10 * time.Second).Eval(`() => {
			for (const el of [document.scrollingElement, ...document.querySelectorAll("div, main, section, ul")]) {
				if (el && el.scrollHeight > el.clientHeight + 20 && (el === document.scrollingElement || /auto|scroll/.test(getComputedStyle(el).overflowY))) el.scrollTop = el.scrollHeight;
			}
		}`)
		wait = 6 * time.Second
	}
	return snapshot(), nil
}

func statsKuaishou(ctx context.Context, b *browser.Browser, since time.Time) ([]stats.Work, int64, error) {
	type photo struct {
		WorkID       string `json:"workId"`
		Title        string `json:"title"`
		UploadTime   int64  `json:"uploadTime"`
		PlayCount    int64  `json:"playCount"`
		LikeCount    int64  `json:"likeCount"`
		CommentCount int64  `json:"commentCount"`
		ShowAtlas    bool   `json:"showAtlasIcon"`
	}
	type list struct {
		Result int `json:"result"`
		Data   struct {
			List []photo `json:"list"`
		} `json:"data"`
	}
	parse := func(bodies []string) []photo {
		var out []photo
		for _, s := range bodies {
			var l list
			if json.Unmarshal([]byte(s), &l) == nil && l.Result == 1 {
				out = append(out, l.Data.List...)
			}
		}
		return out
	}
	const listURL, infoURL = "/works/v2/video/pc/photo/list", "/pc/home/infoV2"
	got, err := capture(ctx, b, "https://cp.kuaishou.com/article/manage/video", []string{listURL, infoURL}, func(got map[string][]string) bool {
		photos := parse(got[listURL])
		// A page shorter than the 30 asked for is the last.
		return len(got[infoURL]) > 0 && len(photos) > 0 && (photos[len(photos)-1].UploadTime < since.UnixMilli() || len(photos)%30 != 0)
	})
	if err != nil {
		return nil, -1, err
	}
	if len(got[listURL]) == 0 {
		return nil, -1, errors.New("作品管理页没有载入作品列表")
	}
	var works []stats.Work
	for _, p := range parse(got[listURL]) {
		kind := "video"
		if p.ShowAtlas {
			kind = "article"
		}
		works = append(works, stats.Work{
			ID: p.WorkID, Title: statsTitle(p.Title), Text: p.Title, Kind: kind,
			URL:         "https://www.kuaishou.com/short-video/" + p.WorkID,
			PublishedAt: time.UnixMilli(p.UploadTime),
			Metrics:     stats.Metrics{Views: p.PlayCount, Likes: p.LikeCount, Comments: p.CommentCount},
		})
	}
	followers := int64(-1)
	for _, s := range got[infoURL] {
		var info struct {
			Data struct {
				FansCnt *int64 `json:"fansCnt"`
			} `json:"data"`
		}
		if json.Unmarshal([]byte(s), &info) == nil && info.Data.FansCnt != nil {
			followers = *info.Data.FansCnt
		}
	}
	return works, followers, nil
}

func statsXiaohongshu(ctx context.Context, b *browser.Browser, since time.Time) ([]stats.Work, int64, error) {
	type note struct {
		ID        string `json:"id"`
		Title     string `json:"display_title"`
		Type      string `json:"type"`
		Time      string `json:"time"`
		Views     int64  `json:"view_count"`
		Likes     int64  `json:"likes"`
		Comments  int64  `json:"comments_count"`
		Shares    int64  `json:"shared_count"`
		Favorites int64  `json:"collected_count"`
	}
	type page struct {
		Code int `json:"code"`
		Data struct {
			Page  int    `json:"page"`
			Notes []note `json:"notes"`
		} `json:"data"`
	}
	parse := func(bodies []string) (notes []note, last bool) {
		for _, s := range bodies {
			var p page
			if json.Unmarshal([]byte(s), &p) == nil && p.Code == 0 {
				notes = append(notes, p.Data.Notes...)
				// The next page's number, or -1 after the last.
				last = last || p.Data.Page < 0
			}
		}
		return notes, last
	}
	when := func(n note) time.Time {
		t, _ := time.ParseInLocation("2006-01-02 15:04", n.Time, time.Local)
		return t
	}
	const listURL = "/creator/note/user/posted"
	got, err := capture(ctx, b, "https://creator.xiaohongshu.com/new/note-manager", []string{listURL}, func(got map[string][]string) bool {
		notes, last := parse(got[listURL])
		// The pinned note comes first, whatever its age.
		return last || len(notes) > 1 && when(notes[len(notes)-1]).Before(since)
	})
	if err != nil {
		return nil, -1, err
	}
	notes, _ := parse(got[listURL])
	if len(notes) == 0 {
		return nil, -1, errors.New("笔记管理页没有载入笔记列表")
	}
	var works []stats.Work
	for _, n := range notes {
		kind := "article"
		if n.Type == "video" {
			kind = "video"
		}
		works = append(works, stats.Work{
			ID: n.ID, Title: statsTitle(n.Title), Kind: kind, URL: "https://www.xiaohongshu.com/explore/" + n.ID,
			PublishedAt: when(n),
			Metrics:     stats.Metrics{Views: n.Views, Likes: n.Likes, Comments: n.Comments, Shares: n.Shares, Favorites: n.Favorites},
		})
	}
	followers, err := xhsFollowers(ctx, b)
	if err != nil {
		followers = -1
	}
	return works, followers, nil
}

func xhsFollowers(ctx context.Context, b *browser.Browser) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	page, err := statsPage(ctx, b, "https://creator.xiaohongshu.com/new/home")
	if err != nil {
		return -1, err
	}
	defer page.Close()
	res, err := page.Eval(`async () => (await (await fetch("/api/galaxy/creator/home/personal_info")).json()).data?.fans_count ?? -1`)
	if err != nil {
		return -1, err
	}
	n := res.Value.Int()
	if n < 0 {
		return -1, fmt.Errorf("没有读到小红书粉丝数")
	}
	return int64(n), nil
}
