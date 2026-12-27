package platforms

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"publisher/internal/browser"
	"publisher/internal/stats"
)

//go:embed sohuhao_stats.js
var sohuhaoScript string

type shCounts struct {
	Date                                string
	PV, PVValid                         *int64
	LikeCount, CommentCount, ShareCount int64
}

type shEntry struct {
	shCounts
	NewsID, User, Time int64
	Title              string
	Type               int
}

type shResults struct {
	Works            []shEntry
	Articles, Videos []shCounts
	Fans             []struct {
		Date      string
		TotalFans *int64
	}
}

func statsSohuhao(ctx context.Context, b *browser.Browser, since time.Time) (stats.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	page, err := statsPage(ctx, b, shHome+"first/page")
	if err != nil {
		return stats.Snapshot{}, err
	}
	defer page.Close()
	if p := statsPlatform(ctx); p != nil && p.pageRedirectedToLogin(page) {
		return stats.Snapshot{}, ErrNotLoggedIn
	}
	res, err := page.Eval(sohuhaoScript, since.Unix())
	if err != nil {
		return stats.Snapshot{}, fmt.Errorf("搜狐号数据分析: %w", err)
	}
	var raw shResults
	if err := json.Unmarshal([]byte(res.Value.Str()), &raw); err != nil {
		return stats.Snapshot{}, err
	}
	return raw.snapshot()
}

const shVideoType = 4

func (x shCounts) views(video bool) (int64, error) {
	n := x.PV
	if video {
		n = x.PVValid
	}
	if n == nil || *n < 0 {
		return 0, fmt.Errorf("搜狐号 %s 缺少阅读或播放数据", x.Date)
	}
	return *n, nil
}

func (x shEntry) work() (stats.Work, error) {
	if x.NewsID <= 0 || x.Time <= 0 || x.Title == "" || x.User <= 0 {
		return stats.Work{}, errors.New("搜狐号单篇作品信息不完整")
	}
	video := x.Type == shVideoType
	views, err := x.views(video)
	if err != nil {
		return stats.Work{}, err
	}
	kind := "article"
	if video {
		kind = "video"
	}
	return jsWork{ID: strconv.FormatInt(x.NewsID, 10), Kind: kind, Time: x.Time, Title: x.Title,
		URL:   fmt.Sprintf("https://www.sohu.com/a/%d_%d", x.NewsID, x.User),
		Views: views, Likes: x.LikeCount, Comments: x.CommentCount, Shares: x.ShareCount}.work(), nil
}

func (r shResults) snapshot() (stats.Snapshot, error) {
	out := stats.Snapshot{Followers: -1, Daily: map[string]stats.Gain{}, Fans: map[string]int64{}}
	for _, x := range r.Works {
		w, err := x.work()
		if err != nil {
			return stats.Snapshot{}, err
		}
		out.Works = append(out.Works, w)
	}
	for _, x := range r.Fans {
		if _, err := time.Parse(time.DateOnly, x.Date); err != nil {
			return stats.Snapshot{}, err
		}
		if x.TotalFans == nil || *x.TotalFans < 0 {
			return stats.Snapshot{}, errors.New("搜狐号粉丝总量缺失")
		}
		out.Fans[x.Date] = *x.TotalFans
	}
	if err := addSohuDays(out.Daily, r.Articles, false); err != nil {
		return stats.Snapshot{}, err
	}
	if err := addSohuDays(out.Daily, r.Videos, true); err != nil {
		return stats.Snapshot{}, err
	}
	return out, nil
}

func addSohuDays(days map[string]stats.Gain, rows []shCounts, video bool) error {
	seen := map[string]bool{}
	for _, x := range rows {
		if _, err := time.Parse(time.DateOnly, x.Date); err != nil {
			return err
		}
		if seen[x.Date] {
			return fmt.Errorf("搜狐号数据分析日期重复 %s", x.Date)
		}
		seen[x.Date] = true
		views, err := x.views(video)
		if err != nil {
			return err
		}
		g := days[x.Date]
		if !video {
			g.Reads = views
		}
		g.Views += views
		g.Likes += x.LikeCount
		g.Comments += x.CommentCount
		days[x.Date] = g
	}
	return nil
}
