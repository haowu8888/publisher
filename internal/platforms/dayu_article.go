package platforms

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"publisher/internal/browser"
	"publisher/internal/store"

	"github.com/go-rod/rod"
)

// dayuArticle writes an article. Its cover can only be picked from the
// body's pictures, so the material's cover goes first in the body when the
// body does not show it already.
func dayuArticle(ctx context.Context, b *browser.Browser, j Job) error {
	m := j.Material
	page, err := dayuOpen(ctx, b, j)
	if err != nil {
		return err
	}
	j.Report("填写标题和正文")
	title, err := waitElement(ctx, page, "input.article-write_box-title-input", "dashboard/article")
	if err != nil {
		return err
	}
	dismissGuides(page)
	if err := fill(page, title, fitTitle(m.Title, dayuArticleLimits.Title)); err != nil {
		return err
	}
	pics, err := dayuBody(ctx, page, j)
	if err != nil {
		return err
	}

	switch {
	case pics > 0:
		j.Report("设置封面（正文第一张图）")
		if err := dayuArticleCover(ctx, page); err != nil {
			return fmt.Errorf("设置封面失败: %w", err)
		}
	case j.Mode == store.ModeAuto:
		return errDayuNoCover
	}
	if err := dayuStatement(page, m.Statement); err != nil {
		return err
	}
	return dayuComplete(ctx, page, dayuCompletion{job: j})
}

// dayuArticleHTML prepares local images and prepends the cover when needed.
func dayuArticleHTML(m store.Material) (string, error) {
	content, err := inlineImages(spreadImages(markdownHTML(articleBody(m)), bodyImages(m)), articleDirs(m)...)
	if err != nil {
		return "", err
	}
	if m.CoverPath != "" {
		cover, err := inlineImages(`<p><img src="`+html.EscapeString(m.CoverPath)+`"></p>`, articleDirs(m)...)
		if err != nil {
			return "", err
		}
		if src := imgSrc.FindStringSubmatch(cover); src != nil && !strings.Contains(content, src[2]) {
			content = cover + content
		}
	}
	return content, nil
}

// dayuBody writes the article's HTML into the UEditor body and returns how
// many pictures it has. The editor drops pictures given as data URLs, but
// uploads pasted picture files: each picture is first a marker paragraph,
// which a paste of the picture then replaces.
func dayuBody(ctx context.Context, page *rod.Page, j Job) (int, error) {
	content, err := dayuArticleHTML(j.Material)
	if err != nil {
		return 0, err
	}
	srcs := imgSrc.FindAllStringSubmatch(content, -1)
	n := 0
	marked := imgPara.ReplaceAllStringFunc(content, func(string) string {
		n++
		return fmt.Sprintf("<p>〔图%d〕</p>", n)
	})
	if err := dayuSetBody(ctx, page, marked); err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	for i := 1; i <= n; i++ {
		j.Report(fmt.Sprintf("上传正文图片 %d/%d", i, n))
		if err := dayuPasteImage(page, fmt.Sprintf("〔图%d〕", i), srcs[min(i, len(srcs))-1][2]); err != nil {
			return 0, err
		}
		if err := dayuImagesStored(ctx, page, i); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// dayuSetBody waits for UEditor before replacing its body.
func dayuSetBody(ctx context.Context, page *rod.Page, content string) error {
	// The editor exists a while before its document does, and setContent
	// throws until then.
	for deadline := time.Now().Add(30 * time.Second); ; {
		res, err := page.Timeout(evalTimeout).Eval(`() => !!window.UE?.instants?.ueditorInstant0?.body`)
		if err == nil && res.Value.Bool() {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("正文编辑器没有加载出来")
		}
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return err
		}
	}
	if _, err := page.Timeout(evalTimeout).Eval(`(html) => UE.instants.ueditorInstant0.setContent(html)`, content); err != nil {
		return fmt.Errorf("未找到正文编辑器，发布页可能已改版: %w", err)
	}
	return nil
}

func dayuPasteImage(page *rod.Page, marker, source string) error {
	if _, err := page.Timeout(evalTimeout).Eval(`async (mark, src) => {
		const ed = UE.instants.ueditorInstant0;
		const p = [...ed.document.querySelectorAll("p")].find((e) => e.textContent.trim() === mark);
		if (!p) throw new Error("正文里找不到" + mark);
		p.innerHTML = "<br>";
		ed.focus();
		const r = ed.document.createRange();
		r.setStart(p, 0);
		r.collapse(true);
		const s = ed.window.getSelection();
		s.removeAllRanges();
		s.addRange(r);
		const blob = await (await fetch(src)).blob();
		const dt = new DataTransfer();
		dt.items.add(new File([blob], "image." + (blob.type.split("/")[1] || "png"), { type: blob.type }));
		ed.body.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
	}`, marker, source); err != nil {
		return fmt.Errorf("粘贴正文图片失败: %w", err)
	}
	return nil
}

// imgPara is a paragraph of a picture alone, as markdownHTML and
// spreadImages write them, or a bare picture.
var imgPara = regexp.MustCompile(`<p>\s*<img[^>]*>\s*</p>|<img[^>]*>`)

// dayuImagesStored waits until the body shows n pictures stored by Dayu,
// not the placeholder (spacer.gif) shown while one uploads.
func dayuImagesStored(ctx context.Context, page *rod.Page, n int) error {
	for deadline := time.Now().Add(time.Minute); ; {
		res, err := page.Timeout(evalTimeout).Eval(`() => [...UE.instants.ueditorInstant0.document.querySelectorAll("img")].filter((i) => i.src.includes("/dayu/image") && i.naturalWidth > 1).length`)
		if err == nil && res.Value.Int() >= n {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("正文第 %d 张图片没有上传成功", n)
		}
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
}

var errDayuNoCover = errors.New("大鱼号文章的封面只能从正文图片里选：素材没有封面，正文里也没有图片")

// dayuTitleMin is the fewest characters Dayu takes in an article's title.
const dayuTitleMin = 5

// checkDayu refuses, before the form is filled, an article to submit by
// itself that Dayu would turn down: one without a picture for its cover,
// or with too short a title. A review leaves those to the user.
func checkDayu(m store.Material, mode store.Mode) error {
	if m.Kind != store.KindArticle || mode != store.ModeAuto {
		return nil
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(m.Title)); n < dayuTitleMin {
		return fmt.Errorf("大鱼号文章标题至少 %d 个字，「%s」只有 %d 个字", dayuTitleMin, m.Title, n)
	}
	if !hasPicture(m) {
		return errDayuNoCover
	}
	return nil
}
