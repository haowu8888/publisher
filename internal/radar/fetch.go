package radar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// fetchTimeout bounds reading one page.
const fetchTimeout = 25 * time.Second

var client = &http.Client{Timeout: fetchTimeout}

// FetchPage reads a page directly.
func FetchPage(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; radar/1.0)")
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml, */*")
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	return string(data), err
}

// Browser reads pages through the user's own Chrome: agent-browser-cli, a
// bridge extension in that Chrome, opens the page in a background tab, a
// script runs in it, and the tab closes. Chrome must be running with the
// extension connected.
type Browser struct {
	// Node runs CLI, the agent-browser-cli.js its npm shim starts.
	Node, CLI string
	// turn lets one page be read at a time: X, searched in four background
	// tabs at once, showed none of them any posts.
	turn chan struct{}
}

// FindBrowser finds agent-browser-cli beside its npm shim on the PATH, or
// returns nil.
func FindBrowser() *Browser {
	node, err := exec.LookPath("node")
	if err != nil {
		return nil
	}
	for _, name := range []string{"agent-browser-cli.cmd", "agent-browser-cli"} {
		shim, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		cli := filepath.Join(filepath.Dir(shim), "node_modules", "@sleepinsummer", "agent-browser-cli", "npm", "bin", "agent-browser-cli.js")
		if _, err := os.Stat(cli); err == nil {
			return &Browser{Node: node, CLI: cli, turn: make(chan struct{}, 1)}
		}
	}
	return nil
}

func (b *Browser) run(ctx context.Context, timeout time.Duration, args ...string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.Node, append([]string{b.CLI}, args...)...)
	// Killed on the timeout, the CLI may leave a child holding its output
	// open, and Output would wait for it for good (a run stuck at Linux.do
	// for half an hour, 2026-12-10).
	cmd.WaitDelay = 3 * time.Second
	hide(cmd)
	out, err := cmd.Output()
	s := string(out)
	var res struct {
		OK     bool           `json:"ok"`
		Error  string         `json:"error"`
		Result map[string]any `json:"result"`
	}
	if i := strings.Index(s, "{"); i >= 0 && json.Unmarshal([]byte(s[i:]), &res) == nil {
		if res.OK {
			return res.Result, nil
		}
		if res.Error != "" {
			// A script's own error comes as JSON: {"error":{"message":…}}.
			var e struct {
				Error struct{ Message string } `json:"error"`
			}
			if json.Unmarshal([]byte(res.Error), &e) == nil && e.Error.Message != "" {
				return nil, errors.New(e.Error.Message)
			}
			return nil, errors.New("浏览器：" + res.Error)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("浏览器没有响应：%w", err)
	}
	return nil, errors.New("浏览器没有响应")
}

// find returns the first value of key anywhere in v.
func find(v any, key string) any {
	switch t := v.(type) {
	case map[string]any:
		if x, ok := t[key]; ok {
			return x
		}
		for _, x := range t {
			if r := find(x, key); r != nil {
				return r
			}
		}
	case []any:
		for _, x := range t {
			if r := find(x, key); r != nil {
				return r
			}
		}
	}
	return nil
}

func (b *Browser) eval(ctx context.Context, tab, script string, timeout time.Duration) (string, error) {
	f, err := os.CreateTemp("", "radar-*.js")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.WriteString(script)
	f.Close()
	res, err := b.run(ctx, timeout, "exec", "--tab", tab, "--file", f.Name())
	if err != nil {
		return "", err
	}
	s, _ := find(res, "js_return").(string)
	return s, nil
}

// browserLimit bounds reading a page through the browser: a script that
// never came back (Linux.do's fetch, 2026-12-10) held the run up for most
// of half an hour.
const browserLimit = 2 * time.Minute

// Read opens url in a background tab, waits until a script can run in it,
// and returns what script returns.
func (b *Browser) Read(ctx context.Context, url, script string) (string, error) {
	if b.turn != nil {
		select {
		case b.turn <- struct{}{}:
			defer func() { <-b.turn }()
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	ctx, cancel := context.WithTimeout(ctx, browserLimit)
	defer cancel()
	res, err := b.run(ctx, time.Minute, "open", url, "--background")
	if err != nil {
		return "", err
	}
	tab := fmt.Sprint(find(res, "opened_tab_id"))
	if tab == "" || tab == "<nil>" {
		return "", errors.New("浏览器没有打开标签页")
	}
	defer b.run(context.Background(), 20*time.Second, "close", "--tab", tab)
	// The tab takes a few seconds to join the bridge, and the page to load.
	ready := false
	for i := 0; i < 15 && !ready; i++ {
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return "", ctx.Err()
		}
		s, err := b.eval(ctx, tab, "return document.readyState", 15*time.Second)
		ready = err == nil && (s == "complete" || s == "interactive")
	}
	if !ready {
		return "", errors.New("浏览器标签页没有加载出来")
	}
	s, err := b.eval(ctx, tab, script, 90*time.Second)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("浏览器读了 %d 分钟没读完", int(browserLimit.Minutes()))
	}
	return s, err
}

// FetchInPage is the script reading path in a page: the site's own fetch,
// with that browser's cookies, gets past Cloudflare.
func FetchInPage(path string) string {
	p, _ := json.Marshal(path)
	return `const r = await fetch(` + string(p) + `, { signal: AbortSignal.timeout(30000) }); if (!r.ok) throw new Error("HTTP " + r.status); return await r.text();`
}

// XScript gathers the posts on X's search results, scrolling a few times,
// as JSON. Text a translation extension added is left out.
const XScript = `
const seen = new Map();
const grab = () => {
  for (const a of document.querySelectorAll('article[data-testid="tweet"]')) {
    const t = a.querySelector("time");
    const link = t && t.closest("a") ? t.closest("a").getAttribute("href") : "";
    if (!link || seen.has(link)) continue;
    const box = a.querySelector('[data-testid="tweetText"]');
    let text = "";
    if (box) {
      const c = box.cloneNode(true);
      c.querySelectorAll('[class*="immersive-translate"]').forEach((e) => e.remove());
      text = c.innerText.trim();
    }
    const name = a.querySelector('[data-testid="User-Name"]');
    const user = name ? name.innerText.split("\n").find((s) => s.startsWith("@")) || "" : "";
    seen.set(link, { user, time: t.getAttribute("datetime"), link, text });
  }
};
// X answers a search made too often with "出错了。请尝试重新加载。" and a
// 重试 button. Trying again only adds to the count: say so and stop.
const failing = () => /出错了。请尝试重新加载|Something went wrong/.test(document.body.innerText) && !document.querySelector('article[data-testid="tweet"]');
await new Promise((r) => setTimeout(r, 3000));
if (failing()) throw new Error("X 搜索出错：多半是搜得太频繁被 X 限流，过一阵会恢复");
for (let i = 0; i < 6; i++) {
  grab();
  window.scrollBy(0, window.innerHeight * 2);
  await new Promise((r) => setTimeout(r, 1800));
}
grab();
if (!seen.size && /login|i\/flow/.test(location.href)) throw new Error("X 没有登录");
if (!seen.size && failing()) throw new Error("X 搜索出错：多半是搜得太频繁被 X 限流，过一阵会恢复");
return JSON.stringify([...seen.values()]);`

// ErrXLimited is X refusing searches for having been asked too often.
var ErrXLimited = errors.New("X 搜索被限流")

// xRest is how long X is left alone once it refuses a search: its limit
// lifts after a while, and every search before that only extends it.
const xRest = time.Hour

// Fetcher reads a source: through the browser when it needs one.
func Fetcher(b *Browser) func(ctx context.Context, s Source) (string, error) {
	var mu sync.Mutex
	var xUntil time.Time
	return func(ctx context.Context, s Source) (string, error) {
		if s.Kind == "x" {
			mu.Lock()
			until := xUntil
			mu.Unlock()
			if time.Now().Before(until) {
				return "", fmt.Errorf("%w（搜得太频繁），%s 之前不再搜", ErrXLimited, until.Format("15:04"))
			}
		}
		body, err := fetchSource(ctx, b, s)
		if err != nil && s.Kind == "x" && strings.Contains(err.Error(), "限流") {
			mu.Lock()
			xUntil = time.Now().Add(xRest)
			mu.Unlock()
			return "", fmt.Errorf("%w（搜得太频繁），%s 之前不再搜", ErrXLimited, xUntil.Format("15:04"))
		}
		return body, err
	}
}

func fetchSource(ctx context.Context, b *Browser, s Source) (string, error) {
	if !s.Browser {
		return FetchPage(ctx, s.URL)
	}
	if b == nil {
		return "", errors.New("没找到 agent-browser-cli，读不了需要浏览器的源")
	}
	if s.Kind == "x" {
		return b.Read(ctx, s.URL, XScript)
	}
	// A feed of the user's own read through the browser (one behind
	// Cloudflare, as Linux.do's) is fetched from its site's home page.
	page, feed := s.URL, s.Feed
	if feed == "" {
		if u, err := neturl.Parse(s.URL); err == nil {
			page, feed = u.Scheme+"://"+u.Host+"/", s.URL
		}
	}
	return b.Read(ctx, page, FetchInPage(feed))
}
