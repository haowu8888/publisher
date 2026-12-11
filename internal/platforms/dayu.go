package platforms

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"publisher/internal/browser"
	"publisher/internal/store"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
)

// publishDayu publishes a video or an article through Dayu's (大鱼号,
// UC's) creator platform. Selectors as of November 2026.
func publishDayu(ctx context.Context, b *browser.Browser, j Job) error {
	if j.Material.Kind == store.KindArticle {
		return dayuArticle(ctx, b, j)
	}
	return dayuVideo(ctx, b, j)
}

// dayuOpen opens the material's editor without the
// draft it keeps in the browser's storage (wmdraft_<account>), which it
// would fill the form with.
func dayuOpen(ctx context.Context, b *browser.Browser, j Job) (*rod.Page, error) {
	kind := "video"
	if j.Material.Kind == store.KindArticle {
		kind = "article"
	}
	return openFresh(ctx, b, "https://mp.dayu.com/404.html",
		"https://mp.dayu.com/dashboard/"+kind+"/write", `^wmdraft_`, j)
}

// dayuCategory is the category (分类) videos go in, which Dayu requires and
// materials do not have: the user's videos are on AI.
const dayuCategory = "科技"

// dayuStatements are Dayu's information sources (信息来源), by the
// material's statements, which are in Bilibili's words.
var dayuStatements = map[string]string{
	"内容无需标注":  "无需标注",
	"含AI生成内容": "AI生成",
	"含虚构演绎内容": "虚构演绎",
}

// dayuCategoryPick opens the category select and picks name. The mini video
// form shows its other fields a few seconds after its title.
func dayuCategoryPick(ctx context.Context, page *rod.Page, name string) error {
	res, err := page.Timeout(evalTimeout).Eval(`async (name) => {
		let field;
		for (const end = Date.now() + 10000; !field && Date.now() < end; await new Promise((r) => setTimeout(r, 500))) {
			field = [...document.querySelectorAll(".w-form-field")].find((f) => f.querySelector(":scope > label")?.textContent.includes("视频分类"));
		}
		if (!field) return "未找到视频分类";
		field.querySelector(".widgets-selects_container").click();
		await new Promise((r) => setTimeout(r, 500));
		const opt = [...field.querySelectorAll(".widgets-selects_select_container a")].find((a) => a.textContent.trim() === name);
		if (!opt) return "视频分类里没有「" + name + "」";
		opt.click();
		await new Promise((r) => setTimeout(r, 500));
		return field.querySelector(".widgets-selects_container").textContent.trim() === name ? "" : "视频分类没选上";
	}`, name)
	if err != nil {
		return err
	}
	if msg := res.Value.Str(); msg != "" {
		return errors.New(msg)
	}
	return nil
}

// dayuTags types tags into the current video editor, each ended with Enter,
// which leaves the tag as an input of its own and adds a new one for the
// next. A tag takes 10 characters at most; longer ones are left out.
func dayuTags(ctx context.Context, page *rod.Page, tags []string) error {
	const sel = ":is(.article-write_video-tags, .minivideo-tags)"
	box, err := find(page, sel, 5*time.Second)
	if err != nil {
		return errors.New("未找到视频标签")
	}
	if err := jsClick(box); err != nil {
		return err
	}
	for _, t := range tags {
		if len([]rune(t)) > 10 {
			continue
		}
		in, err := page.Timeout(5 * time.Second).ElementByJS(rod.Eval(`(sel) => [...document.querySelectorAll(sel + " input")].pop() ?? null`, sel))
		if err != nil {
			return errors.New("未找到视频标签输入框")
		}
		if err := focus(in.CancelTimeout()); err != nil {
			return err
		}
		if err := page.InsertText(t); err != nil {
			return err
		}
		if err := sleep(ctx, 300*time.Millisecond); err != nil {
			return err
		}
		if err := page.Keyboard.Type(input.Enter); err != nil {
			return err
		}
		if err := sleep(ctx, 300*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

// dayuStatement picks the information source (信息来源) for the
// material's statement. It is required, so a material without one, as
// articles mostly are, gets 无需标注. The video, mini video and article
// forms lay the choices out differently.
func dayuStatement(page *rod.Page, statement string) error {
	s, ok := dayuStatements[statement]
	if !ok {
		s = "无需标注"
	}
	res, err := page.Timeout(evalTimeout).Eval(`(s) => {
		const radio = document.querySelector(['.source-remark-detail', '.source-remark', '.article-write-source-remark'].map((f) => f + ' input[value="' + s + '"]').join(", "));
		if (radio && !radio.checked) radio.closest("label").click();
		return !!radio && radio.checked;
	}`, s)
	if err != nil {
		return err
	}
	if !res.Value.Bool() {
		return fmt.Errorf("信息来源「%s」没选上", s)
	}
	return nil
}

// dayuCloseNotices closes the notices Dayu may pop over the form, such as
// 「您在近7天内发布的视频中存在不合规边框…」 on the mini video form
// (2026-12-10): they cover 发表, so a real click on it waits for ever.
func dayuCloseNotices(page *rod.Page) error {
	_, err := page.Timeout(evalTimeout).Eval(`() => [...document.querySelectorAll(".widgets-pop")]
		.filter((p) => p.getClientRects().length)
		.forEach((p) => p.querySelector(".widgets-pop_close")?.click())`)
	if err != nil {
		return fmt.Errorf("关闭大鱼号提示框失败: %w", err)
	}
	return nil
}

type dayuCompletion struct {
	job          Job
	note         string
	reviewDetail string
}

// dayuComplete leaves a filled editor for review or submits it.
func dayuComplete(ctx context.Context, page *rod.Page, completion dayuCompletion) error {
	if err := dayuCloseNotices(page); err != nil {
		return err
	}
	if completion.job.Mode == store.ModeReview {
		completion.job.Report(strings.Replace(reviewNote, "发布", "发表", 1) + completion.reviewDetail + completion.note)
		return nil
	}
	return dayuSubmit(ctx, page, completion)
}

// dayuSubmit publishes the filled form (发表).
func dayuSubmit(ctx context.Context, page *rod.Page, completion dayuCompletion) error {
	completion.job.Report("提交发表")
	startNotes(page)
	// 发表 listens for mousedown.
	if err := mouseClick(ctx, page, "button.w-btn_primary", "^发表$", 10*time.Second); err != nil {
		return err
	}
	// 发表 may first ask to confirm, e.g. 「视频画质过低提醒」 for a low
	// bitrate, or that no location was added: go on with the material as it
	// is. Then it shows a preview to 确认发表.
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		if info, err := page.Info(); err == nil && regexp.MustCompile(`dashboard/(contents|works)`).MatchString(info.URL) {
			break
		}
		if res, err := page.Timeout(evalTimeout).Eval(`() => /发表成功|发布成功|提交成功/.test(document.body.innerText)`); err == nil && res.Value.Bool() {
			break
		}
		mouseClick(ctx, page, ".widgets-pop button", "^(继续上传|继续发表|确认发表)$", 0)
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
	if err := waitPublished(ctx, page, []string{"dashboard/contents", "dashboard/works"}, "发表成功|发布成功|提交成功"); err != nil {
		return err
	}
	return finish(page, completion.job, "发表成功"+completion.note)
}
