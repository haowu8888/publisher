package platforms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-rod/rod"
)

// dayuVideoCover sets the video's cover (16:9, cropped from the picture)
// and, for an upright picture, its upright cover too.
func dayuVideoCover(ctx context.Context, page *rod.Page, path string) error {
	if err := dayuCrop(ctx, page, dayuCoverInput{input: `#coverImg input[type="file"]`, preview: `#form_main_cover_img`, path: path}); err != nil {
		return err
	}
	if wide(path) {
		return nil
	}
	const vertical = `.article-write_box-vertical-cover`
	return dayuCrop(ctx, page, dayuCoverInput{input: vertical + ` input[type="file"]`, preview: vertical + ` .article-write_box-form-coverImg > img`, path: path})
}

type dayuCoverInput struct {
	input   string
	preview string
	path    string
}

// dayuCrop uploads and crops a cover, then waits for its preview to update.
func dayuCrop(ctx context.Context, page *rod.Page, cover dayuCoverInput) error {
	in, err := find(page, cover.input, 10*time.Second)
	if err != nil {
		return errors.New("未找到封面上传框")
	}
	if err := in.SetFiles([]string{cover.path}); err != nil {
		return err
	}
	if err := dayuSave(ctx, page); err != nil {
		return err
	}
	return dayuWaitCover(ctx, page, cover.preview)
}

// dayuSave saves the cover crop dialog. The dialog ignores 保存 until it
// has drawn the picture, and shows no sign of having done so, then takes a
// few seconds to store the crop: click until it closes.
func dayuSave(ctx context.Context, page *rod.Page) error {
	const save = ".article-material-image-dialog_btn button"
	if _, err := page.Timeout(30 * time.Second).ElementByJS(rod.Eval(`(sel) => [...document.querySelectorAll(sel)].find((b) => b.offsetParent && b.textContent.trim() === "保存") ?? null`, save)); err != nil {
		return errors.New("封面裁剪框没出来")
	}
	if err := clickUntilGone(ctx, page, save, "^保存$", 3*time.Second, time.Minute); err != nil {
		return fmt.Errorf("封面裁剪框%w", err)
	}
	return nil
}

// dayuMiniCover sets the mini video's covers: the upright one, and the
// wide one it requires, both cropped from the picture at path.
func dayuMiniCover(ctx context.Context, page *rod.Page, path string) error {
	if err := dayuCrop(ctx, page, dayuCoverInput{input: `input[type="file"]:has(+ .minivideo-cover)`, preview: `.minivideo-cover img`, path: path}); err != nil {
		return err
	}
	const wide = `.minivideo_box-form_horizontal`
	return dayuCrop(ctx, page, dayuCoverInput{input: wide + ` input[type="file"]`, preview: wide + ` .minivideo_box-form-coverImg img`, path: path})
}

// dayuArticleCover sets a single cover (单封面) picked from the body: its
// first picture, which the dialog chooses first.
func dayuArticleCover(ctx context.Context, page *rod.Page) error {
	if _, err := page.Timeout(evalTimeout).Eval(`async () => {
		const opt = [...document.querySelectorAll(".article-write-article-cover_normal-option")].find((o) => o.textContent.includes("单封面"));
		if (!opt) throw new Error("未找到单封面选项");
		opt.querySelector(".w-radio").click();
		await new Promise((r) => setTimeout(r, 500));
		// 从正文中选择, shown on hovering the cover box.
		document.querySelector(".article-write-article-cover-cover-item_choose button").click();
	}`); err != nil {
		return err
	}
	const pop = `.widgets-pop`
	if err := clickVisible(ctx, page, pop+` .article-material-image_image-choose img`, ``, 15*time.Second); err != nil {
		return fmt.Errorf("选封面的对话框没出来: %w", err)
	}
	// 下一步 is ignored until the dialog has loaded the picture.
	if err := clickUntilGone(ctx, page, pop+` button`, `^下一步$`, 2*time.Second, 30*time.Second); err != nil {
		return fmt.Errorf("选封面的对话框%w", err)
	}
	if err := dayuSave(ctx, page); err != nil {
		return err
	}
	return dayuWaitCover(ctx, page, ".article-write-article-cover img")
}

// dayuWaitCover checks the uploaded image rather than the crop preview.
func dayuWaitCover(ctx context.Context, page *rod.Page, selector string) error {
	for deadline := time.Now().Add(30 * time.Second); ; {
		res, err := page.Timeout(evalTimeout).Eval(`(img) => !!document.querySelector(img)?.src.includes("/upload/")`, selector)
		if err == nil && res.Value.Bool() {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("封面没有更新")
		}
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
}
