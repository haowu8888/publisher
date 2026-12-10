package platforms

import (
	"context"
	"errors"
	"time"

	"publisher/internal/browser"

	"github.com/go-rod/rod"
)

// dayuVideo uploads a video. Its form shows once the file is chosen, with
// the file's name as title and description, and is filled while the video
// uploads.
func dayuVideo(ctx context.Context, b *browser.Browser, j Job) error {
	m := j.Material
	page, err := dayuOpen(ctx, b, j)
	if err != nil {
		return err
	}
	const titleSel = `.w-form-field-content-editable[placeholder*="标题"]`
	if err := startUpload(ctx, page, `input[type="file"][accept*=".mp4"]`, "dashboard/video", m.VideoPath, titleSel); err != nil {
		return err
	}
	dismissGuides(page)

	if err := dayuVideoFields(ctx, page, j); err != nil {
		return err
	}

	upright, err := dayuUploaded(ctx, page, j)
	if err != nil {
		return err
	}
	if upright {
		mini, err := dayuMiniRoute(ctx, page, j)
		if err != nil {
			return err
		}
		if mini {
			return dayuMini(ctx, page, j)
		}
	}
	note, err := setCover(ctx, page, j, dayuVideoCover)
	if err != nil {
		return err
	}
	return dayuComplete(ctx, page, dayuCompletion{job: j, note: note})
}

// dayuVideoFields fills the metadata while the upload is running.
func dayuVideoFields(ctx context.Context, page *rod.Page, j Job) error {
	m := j.Material
	const titleSel = `.w-form-field-content-editable[placeholder*="标题"]`
	j.Report("填写标题和简介")
	title, err := find(page, titleSel, 10*time.Second)
	if err != nil {
		return err
	}
	if err := fill(page, title, fitTitle(m.Title, dayuVideoLimits.Title)); err != nil {
		return err
	}
	desc, err := page.Timeout(10 * time.Second).ElementByJS(rod.Eval(`() => [...document.querySelectorAll(".w-form-field")]
		.find((f) => f.querySelector(":scope > label")?.textContent.includes("视频简介"))?.querySelector("textarea") ?? null`))
	if err != nil {
		return errors.New("未找到视频简介")
	}
	desc = desc.CancelTimeout()
	if err := fill(page, desc, truncate(m.Description, dayuVideoLimits.Text)); err != nil {
		return err
	}

	return dayuVideoMetadata(ctx, page, j)
}

// dayuVideoMetadata is shared by normal and mini video editors.
func dayuVideoMetadata(ctx context.Context, page *rod.Page, j Job) error {
	m := j.Material
	j.Report("选择分类")
	if err := dayuCategoryPick(ctx, page, dayuCategory); err != nil {
		return err
	}
	if len(m.Tags) > 0 {
		j.Report("填写标签")
		if err := dayuTags(ctx, page, m.Tags); err != nil {
			return err
		}
	}
	if err := dayuStatement(page, m.Statement); err != nil {
		return err
	}

	return nil
}
