package radar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
			return &Browser{Node: node, CLI: cli}
		}
	}
	return nil
}

func (b *Browser) run(ctx context.Context, timeout time.Duration, args ...string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.Node, append([]string{b.CLI}, args...)...)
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

func (b *Browser) eval(ctx context.Context, tab, script string) (string, error) {
	f, err := os.CreateTemp("", "radar-*.js")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.WriteString(script)
	f.Close()
	res, err := b.run(ctx, 90*time.Second, "exec", "--tab", tab, "--file", f.Name())
	if err != nil {
		return "", err
	}
	s, _ := find(res, "js_return").(string)
	return s, nil
}

// Read opens url in a background tab, waits until a script can run in it,
// and returns what script returns.
func (b *Browser) Read(ctx context.Context, url, script string) (string, error) {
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
		s, err := b.eval(ctx, tab, "return document.readyState")
		ready = err == nil && (s == "complete" || s == "interactive")
	}
	if !ready {
		return "", errors.New("浏览器标签页没有加载出来")
	}
	return b.eval(ctx, tab, script)
}

// FetchInPage is the script reading path in a page: the site's own fetch,
// with that browser's cookies, gets past Cloudflare.
func FetchInPage(path string) string {
	p, _ := json.Marshal(path)
	return `const r = await fetch(` + string(p) + `); if (!r.ok) throw new Error("HTTP " + r.status); return await r.text();`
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
for (let i = 0; i < 6; i++) {
  grab();
  window.scrollBy(0, window.innerHeight * 2);
  await new Promise((r) => setTimeout(r, 1800));
}
grab();
if (!seen.size && /login|i\/flow/.test(location.href)) throw new Error("X 没有登录");
return JSON.stringify([...seen.values()]);`

// Fetcher reads a source: through the browser when it needs one.
func Fetcher(b *Browser) func(ctx context.Context, s Source) (string, error) {
	return func(ctx context.Context, s Source) (string, error) {
		if !s.Browser {
			return FetchPage(ctx, s.URL)
		}
		if b == nil {
			return "", errors.New("没找到 agent-browser-cli，读不了需要浏览器的源")
		}
		script := XScript
		if s.Kind != "x" {
			script = FetchInPage(s.Feed)
		}
		return b.Read(ctx, s.URL, script)
	}
}
