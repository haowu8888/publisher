package platforms

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"publisher/internal/browser"
	"publisher/internal/store"

	"github.com/go-rod/rod"
)

// publishIqiyi uploads a video through iQiyi's creator platform (爱奇艺号).
// The form, an Element UI one, shows once the file is chosen and is filled
// while the video uploads. It has a title and a description but no tags,
// and wants a tall (3:4) cover, from which it makes the wide ones.
// Selectors as of November 2026.
func publishIqiyi(ctx context.Context, b *browser.Browser, j Job) error {
	m := j.Material
	page, err := openForm(ctx, b, "https://creator.iqiyi.com/publish/video/wemedia", j)
	if err != nil {
		return err
	}
	const fileSel = `input[type="file"][accept*=".mp4"]`
	if _, err := waitElement(ctx, page, fileSel, "creator.iqiyi.com"); err != nil {
		return err
	}
	// The page says how many more videos it takes today, 10 a day.
	if res, err := page.Timeout(evalTimeout).Eval(`() => document.body.innerText`); err == nil && iqiyiNoneLeft.MatchString(res.Value.Str()) {
		return errors.New("爱奇艺号今天的上传次数已用完（每天 10 个），明天再试")
	}
	const titleSel = `input[placeholder^="标题字数"]`
	if err := startUpload(ctx, page, fileSel, "creator.iqiyi.com", m.VideoPath, titleSel); err != nil {
		return err
	}
	dismissGuides(page)

	j.Report("填写标题")
	title, err := find(page, titleSel, 10*time.Second)
	if err != nil {
		return errors.New("未找到标题输入框")
	}
	if err := fill(page, title, fitTitle(iqiyiText(m.Title), iqiyiLimits.Title)); err != nil {
		return err
	}
	if m.Description != "" {
		j.Report("填写简介")
		desc, err := find(page, iqiyiDescSel, 10*time.Second)
		if err != nil {
			return errors.New("未找到简介输入框")
		}
		if err := fill(page, desc, truncate(iqiyiText(m.Description), iqiyiLimits.Text)); err != nil {
			return err
		}
	}
	if err := iqiyiStatement(page, m.Statement); err != nil {
		return err
	}

	if err := iqiyiUploaded(ctx, page, j); err != nil {
		return err
	}
	note, err := iqiyiCovers(ctx, page, j)
	if err != nil {
		return err
	}
	if j.Mode == store.ModeReview {
		j.Report(iqiyiReviewNote + note)
		return nil
	}
	fixedDesc := false
	if iqiyiHasDescSensitive(iqiyiFormErrors(page)) {
		descNote, err := iqiyiFixSensitiveDesc(ctx, page, j)
		if err != nil {
			return err
		}
		note += descNote
		fixedDesc = true
	}
	if errs := iqiyiFormErrors(page); len(errs) > 0 {
		return fmt.Errorf("爱奇艺表单校验未通过：%s", strings.Join(errs, "；"))
	}
	for attempt := 0; attempt < 2; attempt++ {
		j.Report("提交发布")
		startNotes(page)
		if err := clickVisible(ctx, page, "button.el-button--success", "^发布作品$", 10*time.Second); err != nil {
			return err
		}
		err := waitPublishedWith(ctx, page, publishCheck{
			urlMarks: []string{"/wemedia/video/index", "/content", "manage"},
			text:     "发布成功|提交成功",
			wait:     90 * time.Second,
			prompt: func(p *rod.Page) error {
				errs := iqiyiFormErrors(p)
				if len(errs) == 0 {
					return nil
				}
				if iqiyiHasDescSensitive(errs) {
					return errIqiyiDescSensitive
				}
				return fmt.Errorf("爱奇艺表单校验未通过：%s", strings.Join(errs, "；"))
			},
		})
		if err == nil {
			return finish(page, j, "发布成功"+note)
		}
		if errors.Is(err, errIqiyiDescSensitive) && !fixedDesc {
			descNote, ferr := iqiyiFixSensitiveDesc(ctx, page, j)
			if ferr != nil {
				return ferr
			}
			note += descNote
			fixedDesc = true
			continue
		}
		return err
	}
	return errors.New("提交后未看到成功提示，请在浏览器中查看")
}

// iqiyiText keeps of s only what iQiyi's form lets through: Chinese,
// kana, ASCII and the punctuation in iqiyiPunct. Others, such as emoji,
// get 简介文字中含有1个特殊字符 or 简介不允许输入emoji表情哦~.
func iqiyiText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r < utf8.RuneSelf && (unicode.IsPrint(r) || unicode.IsSpace(r)),
			r >= 0x4E00 && r <= 0x9FA5, r >= 0xF900 && r <= 0xFA2D, r >= 0x3040 && r <= 0x30FF,
			strings.ContainsRune(iqiyiPunct, r):
			return r
		}
		return -1
	}, s))
}

// iqiyiPunct is the full-width punctuation iQiyi's form takes.
const iqiyiPunct = "。—？＜＞…：，；！￥（）【】《》、”“’‘·＠＃＆＾＊＿＋｜～¨％"

const iqiyiReviewNote = "已填写完成，请在浏览器中检查后点「发布作品」"

const iqiyiDescSel = `textarea[placeholder^="添加作品简介"]`

// iqiyiNoneLeft is what the upload page says once the day's uploads are
// used up.
var iqiyiNoneLeft = regexp.MustCompile(`还可上传\s*0\s*个`)

// iqiyiDescSensitive matches the form validation error iQiyi shows when
// the optional description fails its antispam check.
var iqiyiDescSensitive = regexp.MustCompile(`简介含有(敏感|不适宜展现)内容`)

var errIqiyiDescSensitive = errors.New("爱奇艺表单校验未通过：简介含有敏感内容，请修改")

// iqiyiFormErrors returns the visible Element UI validation messages on the form.
func iqiyiFormErrors(page *rod.Page) []string {
	res, err := page.Timeout(evalTimeout).Eval(`() => {
		const out = [];
		for (const e of document.querySelectorAll(".el-form-item__error")) {
			if (!e.getClientRects().length) continue;
			const t = (e.innerText || "").trim().replace(/\s+/g, " ");
			if (t && !out.includes(t)) out.push(t);
		}
		return out;
	}`)
	if err != nil {
		return nil
	}
	var errs []string
	for _, v := range res.Value.Arr() {
		errs = append(errs, v.Str())
	}
	return errs
}

func iqiyiHasDescSensitive(errs []string) bool {
	for _, e := range errs {
		if iqiyiDescSensitive.MatchString(e) {
			return true
		}
	}
	return false
}

// iqiyiFixSensitiveDesc resolves a sensitive-word error on iQiyi's optional
// description: it strips the words flagged by iQiyi's antispam endpoint,
// falling back to clearing the description if they cannot be isolated or
// the form error stays.
func iqiyiFixSensitiveDesc(ctx context.Context, page *rod.Page, j Job) (string, error) {
	j.Report("简介触发敏感词，正在自动处理")
	var cur string
	if res, err := page.Timeout(evalTimeout).Eval(`(sel) => document.querySelector(sel)?.value ?? ""`, iqiyiDescSel); err == nil {
		cur = res.Value.Str()
	}
	if cur != "" {
		checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		cleaned, removed, ok := iqiyiStripSensitive(checkCtx, cur, func(s string) (bool, error) {
			return iqiyiAntispamBad(page, s)
		})
		cancel()
		if ok && cleaned != "" && len(removed) > 0 {
			if err := iqiyiSetDesc(ctx, page, cleaned); err != nil {
				return "", err
			}
			if iqiyiWaitDescCleared(ctx, page) {
				return "（简介已去掉爱奇艺敏感词：" + strings.Join(removed, "、") + "）", nil
			}
		}
	}
	if err := iqiyiSetDesc(ctx, page, ""); err != nil {
		return "", err
	}
	if !iqiyiWaitDescCleared(ctx, page) {
		return "", errors.New("清空简介后爱奇艺仍提示敏感内容")
	}
	return "（简介触发爱奇艺敏感词，已清空简介）", nil
}

// iqiyiStripSensitive locates up to 5 short sensitive phrases in text via
// binary search against bad and removes them. It returns ok=false when bad
// errors, a minimal bad span is too long to be a keyword, or the text is
// still flagged after 5 removals.
func iqiyiStripSensitive(ctx context.Context, text string, bad func(string) (bool, error)) (cleaned string, removed []string, ok bool) {
	const (
		maxWords   = 5
		maxWordLen = 20
	)
	cur := strings.TrimSpace(text)
	for i := 0; i < maxWords; i++ {
		if cur == "" {
			return "", removed, true
		}
		if ctx.Err() != nil {
			return "", removed, false
		}
		hit, err := bad(cur)
		if err != nil {
			return "", removed, false
		}
		if !hit {
			return cur, removed, true
		}
		r := []rune(cur)
		lo, hi := 1, len(r)
		for lo < hi {
			if ctx.Err() != nil {
				return "", removed, false
			}
			mid := (lo + hi) / 2
			h, err := bad(string(r[:mid]))
			if err != nil {
				return "", removed, false
			}
			if h {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		end := lo
		l, rr := 0, end-1
		for l < rr {
			if ctx.Err() != nil {
				return "", removed, false
			}
			mid := (l + rr + 1) / 2
			h, err := bad(string(r[mid:end]))
			if err != nil {
				return "", removed, false
			}
			if h {
				l = mid
			} else {
				rr = mid - 1
			}
		}
		word := string(r[l:end])
		if word == "" || word == cur || utf8.RuneCountInString(word) > maxWordLen {
			return "", removed, false
		}
		next := strings.TrimSpace(strings.ReplaceAll(cur, word, ""))
		if next == cur {
			return "", removed, false
		}
		cur = next
		removed = append(removed, word)
	}
	if cur == "" {
		return "", removed, true
	}
	if ctx.Err() != nil {
		return "", removed, false
	}
	hit, err := bad(cur)
	if err != nil || hit {
		return "", removed, false
	}
	return cur, removed, true
}

// iqiyiAntispamBad asks iQiyi's own description validator whether text is
// flagged as sensitive or unsuitable.
func iqiyiAntispamBad(page *rod.Page, text string) (bool, error) {
	if strings.TrimSpace(text) == "" {
		return false, nil
	}
	res, err := page.Timeout(evalTimeout).Eval(`async (content) => {
		const u = "https://mp-api.iqiyi.com/v-tool/api/1.0/illegalword/check?content=" + encodeURIComponent(content) + "&useType=2&resultType=3";
		const r = await fetch(u, { credentials: "include" });
		if (!r.ok) throw new Error("HTTP " + r.status);
		const j = await r.json();
		if (j.code !== 0) return false;
		const d = j.data || {};
		const hits = Array.isArray(d.hitting) ? d.hitting : [];
		if (hits.some((n) => n && n.level == 1 && n.originalWord)) return true;
		const md = Array.isArray(d.multid) ? d.multid : (Array.isArray(d["multi-d"]) ? d["multi-d"] : []);
		return md.some((n) => n && n.score > 4);
	}`, text)
	if err != nil {
		return false, err
	}
	return res.Value.Bool(), nil
}

func iqiyiSetDesc(ctx context.Context, page *rod.Page, text string) error {
	desc, err := find(page, iqiyiDescSel, 10*time.Second)
	if err != nil {
		return errors.New("未找到简介输入框")
	}
	if err := fill(page, desc, text); err != nil {
		return err
	}
	_, _ = desc.Eval(`() => this.blur()`)
	return nil
}

func iqiyiWaitDescCleared(ctx context.Context, page *rod.Page) bool {
	if err := sleep(ctx, 500*time.Millisecond); err != nil {
		return false
	}
	for deadline := time.Now().Add(6 * time.Second); ; {
		if !iqiyiHasDescSensitive(iqiyiFormErrors(page)) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		if err := sleep(ctx, 300*time.Millisecond); err != nil {
			return false
		}
	}
}

// iqiyiStatement picks the material's statement (创作声明), which iQiyi
// words as Bilibili does; a material without one gets 内容无需标注, which
// the form asks for.
func iqiyiStatement(page *rod.Page, statement string) error {
	if statement == "" {
		statement = "内容无需标注"
	}
	res, err := page.Timeout(evalTimeout).Eval(`async (s) => {
		const radio = [...document.querySelectorAll(".form-declare-group label.el-radio")].find((r) => r.textContent.trim() === s);
		if (!radio) return "创作声明里没有「" + s + "」";
		if (!radio.classList.contains("is-checked")) radio.click();
		await new Promise((r) => setTimeout(r, 300));
		return radio.classList.contains("is-checked") ? "" : "创作声明「" + s + "」没选上";
	}`, statement)
	if err != nil {
		return err
	}
	if msg := res.Value.Str(); msg != "" {
		return errors.New(msg)
	}
	return nil
}

// iqiyiUploaded waits until the video is uploaded: the progress card by
// the form, with its percentage, then gives way to the video's preview.
func iqiyiUploaded(ctx context.Context, page *rod.Page, j Job) error {
	start := time.Now()
	var watch uploadWatch
	for {
		res, err := page.Timeout(evalTimeout).Eval(`() => ({
			text: document.body.innerText,
			uploading: !!document.querySelector(".uploadProgress-wrap"),
			done: !!document.querySelector("aside .vp-video"),
			pct: document.querySelector(".up-progress-percent")?.textContent.trim() ?? "",
		})`)
		if err != nil {
			return fmt.Errorf("页面无响应: %w", err)
		}
		if err := watch.check(page, res.Value.Get("text").Str()); err != nil {
			if m := iqiyiFailed.FindString(res.Value.Get("text").Str()); m != "" {
				return errors.New(m)
			}
			return err
		}
		if !res.Value.Get("uploading").Bool() && res.Value.Get("done").Bool() {
			return nil
		}
		j.Report(fmt.Sprintf("上传视频中 %s（已用 %s）", res.Value.Get("pct").Str(), time.Since(start).Round(time.Second)))
		if err := sleep(ctx, 2*time.Second); err != nil {
			return err
		}
	}
}

// iqiyiFailed is the page's own word on a failed upload, as 上传失败：视频
// 时长过短，无法上传.
var iqiyiFailed = regexp.MustCompile(`上传失败[：:][^\n]*`)

// iqiyiCovers sets the cover, which iQiyi requires: the material's, or
// without one, or when it does not take, the frame of the video that the
// cover editor starts on. The note returned says when the cover did not
// take.
func iqiyiCovers(ctx context.Context, page *rod.Page, j Job) (string, error) {
	if cover := j.Material.CoverPath; cover != "" {
		j.Report("设置封面")
		err := iqiyiCover(ctx, page, cover)
		if err == nil {
			return "", nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		iqiyiCloseEditor(page)
		note := "（封面没设上，用的是视频画面：" + err.Error() + "）"
		j.Report("设置视频画面封面")
		if err := iqiyiCover(ctx, page, ""); err != nil {
			return "", fmt.Errorf("设置封面失败: %w", err)
		}
		return note, nil
	}
	j.Report("设置视频画面封面")
	if err := iqiyiCover(ctx, page, ""); err != nil {
		return "", fmt.Errorf("设置封面失败: %w", err)
	}
	return "", nil
}

// iqiyiCover opens the cover editor (选择封面, or 编辑封面 once there is a
// cover), on its tall cover's tab, puts the picture at path in it, or
// without one keeps the frame it starts on, and takes it with 完成. An
// uploaded picture shows from pan.iqiyi.com.
func iqiyiCover(ctx context.Context, page *rod.Page, path string) error {
	const dialog = `.image-crop-dialog`
	if _, err := page.Timeout(evalTimeout).Eval(`() => document.querySelector(".image-crop-wrap .main-edit-bar, .image-crop-wrap .edit-bar").click()`); err != nil {
		return errors.New("未找到「选择封面」")
	}
	for deadline := time.Now().Add(15 * time.Second); ; {
		res, err := page.Timeout(evalTimeout).Eval(`(d) => {
			const dlg = document.querySelector(d);
			const img = dlg?.querySelector(".canvas-img");
			return !!dlg?.getClientRects().length && !!img?.src;
		}`, dialog)
		if err == nil && res.Value.Bool() {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("封面编辑框没出来")
		}
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return err
		}
	}
	if path != "" {
		// The first input is the tall cover's tab, the one it opens on.
		in, err := find(page, dialog+` .crop-area input[type=file]`, 10*time.Second)
		if err != nil {
			return errors.New("未找到封面上传框")
		}
		if err := in.SetFiles([]string{path}); err != nil {
			return err
		}
		for deadline := time.Now().Add(time.Minute); ; {
			res, err := page.Timeout(evalTimeout).Eval(`(d) => document.querySelector(d + " .canvas-img")?.src.startsWith("https://pan.iqiyi.com/")`, dialog)
			if err == nil && res.Value.Bool() {
				break
			}
			if time.Now().After(deadline) {
				return errors.New("封面图片没有上传成功")
			}
			if err := sleep(ctx, time.Second); err != nil {
				return err
			}
		}
	}
	if err := clickUntilGone(ctx, page, dialog+` button`, `^完成$`, 2*time.Second, 30*time.Second); err != nil {
		return fmt.Errorf("封面编辑框%w", err)
	}
	for deadline := time.Now().Add(15 * time.Second); ; {
		res, err := page.Timeout(evalTimeout).Eval(`() => !!document.querySelector(".image-crop-wrap .img-card img")`)
		if err == nil && res.Value.Bool() {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("表单上没有显示封面")
		}
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
}

// iqiyiCloseEditor closes the cover editor a failed try may have left
// open, with its 取消.
func iqiyiCloseEditor(page *rod.Page) {
	page.Timeout(evalTimeout).Eval(`() => {
		const dlg = document.querySelector(".image-crop-dialog");
		if (dlg?.getClientRects().length) [...dlg.querySelectorAll("button")].find((b) => b.textContent.trim() === "取消")?.click();
	}`)
}
