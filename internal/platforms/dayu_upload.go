package platforms

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/go-rod/rod"
)

const (
	dayuUploadPoll     = 2 * time.Second
	dayuDetectionGrace = 10 * time.Second
)

type dayuVideoState struct {
	path            string
	text            string
	upload          string
	confirmRedirect bool
}

// dayuReadVideoState is the DOM boundary shared by upload and routing.
func dayuReadVideoState(page *rod.Page) (dayuVideoState, error) {
	res, err := page.Timeout(evalTimeout).Eval(`() => {
		const uploadText = () => {
			for (const sel of [".article-write_video-container", "[class*=upload-progress]", "[class*=video-upload]"]) {
				const texts = [...document.querySelectorAll(sel)]
					.filter((e) => e.getClientRects().length)
					.map((e) => e.innerText.trim())
					.filter(Boolean);
				if (texts.length) return texts.join("\n");
			}
			return "";
		};
		return {
			url: location.pathname,
			text: document.body.innerText,
			upload: uploadText(),
			confirm: [...document.querySelectorAll(".widgets-pop button")]
				.some((b) => b.getClientRects().length && b.textContent.trim() === "确定跳转")
		};
	}`)
	if err != nil {
		return dayuVideoState{}, fmt.Errorf("读取大鱼号视频处理状态失败: %w", err)
	}
	state := dayuVideoState{
		path: res.Value.Get("url").Str(), text: res.Value.Get("text").Str(),
		upload: res.Value.Get("upload").Str(), confirmRedirect: res.Value.Get("confirm").Bool(),
	}
	if loginLost.MatchString(state.text) {
		return state, ErrNotLoggedIn
	}
	if uploadFailed.MatchString(state.text) {
		return state, dayuUploadError(page)
	}
	return state, nil
}

func dayuUploadError(page *rod.Page) error {
	if notes := pageNotes(page); notes != "" {
		return fmt.Errorf("视频上传失败，页面显示：%s", notes)
	}
	return errors.New("视频上传失败，请在浏览器中查看页面提示后重试")
}

// dayuUploading reads a video upload's progress, as "45%".
var dayuUploading = regexp.MustCompile(`(\d{1,3}(?:\.\d+)?%)`)

// dayuUploaded waits until the video is uploaded: the page then says 视频上传
// 成功 while Dayu processes it, which a submit need not wait for. The form
// has no 上传失败 of its own, so one already there when it first looks is
// news too: an expired login fails the upload at once, before the form is
// filled, and shows 登录过期 dialogs. It tells whether Dayu found the video
// upright (检测为竖版视频). Its processing result decides whether the
// normal video editor accepts it or requires the mini video editor.
func dayuUploaded(ctx context.Context, page *rod.Page, j Job) (upright bool, err error) {
	start := time.Now()
	var done time.Time
	for {
		state, err := dayuReadVideoState(page)
		if err != nil {
			return false, err
		}
		if strings.Contains(state.text, "上传成功") {
			// 检测为横版/竖版视频 shows with it, or just after.
			if dayuDetectionReady(state, done) {
				return strings.Contains(state.text, "竖版视频") || strings.Contains(state.text, "小视频】发布"), nil
			}
			if done.IsZero() {
				done = time.Now()
			}
		} else {
			j.Report(dayuUploadProgress(state, time.Since(start)))
		}
		if err := sleep(ctx, dayuUploadPoll); err != nil {
			return false, err
		}
	}
}

func dayuDetectionReady(state dayuVideoState, uploadedAt time.Time) bool {
	return strings.Contains(state.text, "检测为") ||
		!uploadedAt.IsZero() && time.Since(uploadedAt) > dayuDetectionGrace
}

func dayuUploadProgress(state dayuVideoState, elapsed time.Duration) string {
	if pct := dayuUploading.FindString(state.upload); pct != "" {
		return fmt.Sprintf("上传视频中 %s（已用 %s）", pct, elapsed.Round(time.Second))
	}
	return fmt.Sprintf("上传视频中（已用 %s）", elapsed.Round(time.Second))
}
