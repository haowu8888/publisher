package platforms

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

const (
	dayuProcessWait = 20 * time.Minute
	dayuRoutePoll   = 3 * time.Second
)

type dayuRouteAction int

const (
	dayuRouteWaiting dayuRouteAction = iota
	dayuRouteVideo
	dayuRouteMini
	dayuRouteRedirect
	dayuRouteConfirm
)

// dayuReadVideoRoute distinguishes a cover recommendation from a required
// redirect. The form's standing "无需等待处理完成" hint is not upload status.
func dayuReadVideoRoute(page *rod.Page) (dayuRouteAction, error) {
	state, err := dayuReadVideoState(page)
	if err != nil {
		return dayuRouteWaiting, err
	}
	return dayuChooseVideoRoute(state), nil
}

func dayuChooseVideoRoute(state dayuVideoState) dayuRouteAction {
	if strings.Contains(state.path, "minivideo/write") {
		return dayuRouteMini
	}
	if state.confirmRedirect {
		return dayuRouteConfirm
	}
	if strings.Contains(state.text, "小视频】发布") {
		return dayuRouteRedirect
	}
	if strings.Contains(strings.ReplaceAll(state.upload, "无需等待处理完成", ""), "处理完成") {
		return dayuRouteVideo
	}
	return dayuRouteWaiting
}

// dayuMiniRoute waits for classification and only switches editors when
// Dayu asks for it. An upright video may stay in the normal video editor.
func dayuMiniRoute(ctx context.Context, page *rod.Page, j Job) (bool, error) {
	start := time.Now()
	for {
		action, err := dayuReadVideoRoute(page)
		if err != nil {
			return false, err
		}
		if action == dayuRouteVideo || action == dayuRouteMini {
			return action == dayuRouteMini, nil
		}
		if time.Since(start) >= dayuProcessWait {
			return false, errors.New("等待大鱼号视频处理或小视频跳转超时，请查看浏览器中的页面提示")
		}
		j.Report(fmt.Sprintf("竖版视频，等待大鱼号处理结果（已用 %s）", time.Since(start).Round(time.Second)))
		if err := dayuApplyVideoRoute(ctx, page, action); err != nil {
			return false, err
		}
		if err := sleep(ctx, dayuRoutePoll); err != nil {
			return false, err
		}
	}
}

func dayuApplyVideoRoute(ctx context.Context, page *rod.Page, action dayuRouteAction) error {
	// Both buttons listen for mousedown, so use a real mouse click.
	switch action {
	case dayuRouteConfirm:
		return mouseClick(ctx, page, ".widgets-pop button", "^确定跳转$", 0)
	case dayuRouteRedirect:
		if err := dayuCloseNotices(page); err != nil {
			return err
		}
		return mouseClick(ctx, page, "button.w-btn_primary", "^发表$", 0)
	case dayuRouteWaiting:
		return nil
	default:
		return fmt.Errorf("未知的大鱼号跳转动作: %d", action)
	}
}

// dayuFixMiniURL reloads the mini video editor with its URL fixed when the
// redirect put the title in its query unescaped: a bare "%" (a title such
// as "暴涨 245%") makes the editor fail to decode it and render nothing
// (2026-12-11). The uploaded video stays, as it goes by umsid.
func dayuFixMiniURL(page *rod.Page) error {
	info, err := page.Timeout(evalTimeout).Info()
	if err != nil {
		return err
	}
	fixed := escapeBarePercent(info.URL)
	if fixed == info.URL {
		return nil
	}
	loaded := page.WaitNavigation(proto.PageLifecycleEventNameLoad)
	if err := page.Navigate(fixed); err != nil {
		return fmt.Errorf("打开小视频发布页失败: %w", err)
	}
	loaded()
	return nil
}

// escapeBarePercent escapes each "%" in s that does not start an escape.
func escapeBarePercent(s string) string {
	isHex := func(c byte) bool {
		return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteByte(s[i])
		if s[i] == '%' && !(i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2])) {
			b.WriteString("25")
		}
	}
	return b.String()
}

// dayuMini fills the mini video form after Dayu explicitly required a
// redirect. It needs a wide cover besides the upright one.
func dayuMini(ctx context.Context, page *rod.Page, j Job) error {
	m := j.Material

	if err := dayuFixMiniURL(page); err != nil {
		return err
	}
	j.Report("填写小视频标题")
	title, err := waitElement(ctx, page, ".w-form-field-content-editable", "minivideo/write")
	if err != nil {
		return err
	}
	dismissGuides(page)
	if err := fill(page, title, fitTitle(m.Title, dayuVideoLimits.Title)); err != nil {
		return err
	}
	if err := dayuVideoMetadata(ctx, page, j); err != nil {
		return err
	}
	note, err := setCover(ctx, page, j, dayuMiniCover)
	if err != nil {
		return err
	}
	return dayuComplete(ctx, page, dayuCompletion{
		job: j, note: note, reviewDetail: "（竖版视频，已转到小视频发布）",
	})
}
