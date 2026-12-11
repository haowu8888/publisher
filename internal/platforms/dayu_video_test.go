package platforms

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

const (
	dayuTestTimeout = 12 * time.Second
	dayuVideoReady  = `<div class="article-write_video-container">视频上传成功，处理完成
		检测为竖版视频，建议添加竖版封面</div>`
	dayuVideoBusy = `<div class="article-write_video-container">视频上传成功，处理中
		检测为竖版视频，建议添加竖版封面</div>
		<legend>无需等待处理完成，填写下方资料即可发表或保存</legend>`
)

func dayuTestBrowser(t *testing.T) *rod.Browser {
	t.Helper()
	bin, ok := launcher.LookPath()
	if !ok {
		t.Skip("no Chrome")
	}
	l := launcher.New().Bin(bin).UserDataDir(t.TempDir()).Headless(true).Leakless(false)
	u, err := l.Launch()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Kill)
	b := rod.New().ControlURL(u).NoDefaultDevice()
	if err := b.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

func dayuTestPage(t *testing.T, b *rod.Browser, content string) *rod.Page {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, err := w.Write([]byte(content)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	p, err := b.Page(proto.TargetCreateTarget{URL: server.URL + "/dashboard/video/write"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	if _, err := find(p, "body", dayuTestTimeout); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDayuReadVideoRoute(t *testing.T) {
	b := dayuTestBrowser(t)
	tests := []struct {
		name string
		html string
		want dayuRouteAction
		err  error
	}{
		{"upright cover recommendation", dayuVideoReady, dayuRouteVideo, nil},
		{"standing hint is not completion", dayuVideoBusy, dayuRouteWaiting, nil},
		{"required redirect wins over completion", dayuVideoReady + `<p>请前往【小视频】发布</p>`, dayuRouteRedirect, nil},
		{"upload container beats earlier video-upload wrapper", `<div class="video-upload-tip">上传中</div>` + dayuVideoReady, dayuRouteVideo, nil},
		{"standing hint inside upload container is ignored", `<div class="video-upload">处理中，无需等待处理完成</div>`, dayuRouteWaiting, nil},
		{"confirm redirect", `<div class="widgets-pop"><button>确定跳转</button></div>`, dayuRouteConfirm, nil},
		{"hidden dialog is ignored", dayuVideoReady + `<div class="widgets-pop" hidden><button>确定跳转</button></div>`, dayuRouteVideo, nil},
		{"expired login", `<p>登录过期</p>`, dayuRouteWaiting, ErrNotLoggedIn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := dayuTestPage(t, b, tt.html)
			got, err := dayuReadVideoRoute(page)
			if got != tt.want || !errors.Is(err, tt.err) {
				t.Fatalf("route = %v, %v; want %v, %v", got, err, tt.want, tt.err)
			}
		})
	}
}

func TestDayuMiniRoute(t *testing.T) {
	b := dayuTestBrowser(t)
	tests := []struct {
		name string
		html string
		mini bool
	}{
		{"processed upright stays in video", dayuVideoReady, false},
		{"processing finishes without redirect", dayuVideoBusy + `<script>
			setTimeout(() => document.querySelector('.article-write_video-container').textContent =
				'视频上传成功，处理完成，检测为竖版视频，建议添加竖版封面', 100);
		</script>`, false},
		{"explicit redirect reaches mini editor", dayuVideoReady + `<p>请前往【小视频】发布</p>
			<button class="w-btn_primary" onmousedown="document.querySelector('.widgets-pop').hidden=false">发表</button>
			<div class="widgets-pop" hidden><button onmousedown="location.href='/dashboard/minivideo/write'">确定跳转</button></div>`, true},
		{"notice covering publish is closed before redirect", dayuVideoReady + `<p>请前往【小视频】发布</p>
			<div class="widgets-pop notice" style="position:fixed;inset:0"><button class="widgets-pop_close" onclick="this.parentElement.hidden=true">×</button></div>
			<button class="w-btn_primary" onmousedown="document.querySelector('.confirm').hidden=false">发表</button>
			<div class="widgets-pop confirm" hidden><button onmousedown="location.href='/dashboard/minivideo/write'">确定跳转</button></div>`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := dayuTestPage(t, b, tt.html)
			ctx, cancel := context.WithTimeout(context.Background(), dayuTestTimeout)
			defer cancel()
			got, err := dayuMiniRoute(ctx, page.Context(ctx), Job{Report: func(string) {}})
			if err != nil || got != tt.mini {
				t.Fatalf("mini = %v, %v; want %v", got, err, tt.mini)
			}
		})
	}
}

func TestEscapeBarePercent(t *testing.T) {
	for in, want := range map[string]string{
		"?title=%E6%9A%B4%20245%":   "?title=%E6%9A%B4%20245%25",
		"?title=50%%E6%9A%B4":       "?title=50%25%E6%9A%B4",
		"?title=5%g&x=1":            "?title=5%25g&x=1",
		"?title=a%2":                "?title=a%252",
		"?title=%E6%9A%B4&umsid=ab": "?title=%E6%9A%B4&umsid=ab",
	} {
		if got := escapeBarePercent(in); got != want {
			t.Errorf("escapeBarePercent(%q) = %q, want %q", in, got, want)
		}
	}
}
