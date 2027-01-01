package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"publisher/internal/store"
)

// captions are the files the caption of the video at p may be in.
func (r rules) captions(p string) []string {
	stem := strings.TrimSuffix(p, filepath.Ext(p))
	return []string{stem + r.CaptionSuffix + ".txt", stem + ".txt"}
}

// siblingCover returns an image next to p with the same base name, or
// that plus the cover suffix, so a cover exported beside a video is picked
// up on import.
func (r rules) siblingCover(p string) string {
	stem := strings.TrimSuffix(p, filepath.Ext(p))
	for _, name := range []string{stem + r.CoverSuffix, stem} {
		for _, ext := range imageExts {
			if _, err := os.Stat(name + "." + ext); err == nil {
				return name + "." + ext
			}
		}
	}
	return ""
}

// materialFiles lists the files on disk that make up m: its video or
// article, its same-name sidecar files and an article's folder of pictures.
// A cover or pictures picked from elsewhere may serve others and are left out.
func materialFiles(m store.Material, r rules) []string {
	main := m.VideoPath
	if main == "" {
		main = m.ArticlePath
	}
	if main == "" {
		return []string{}
	}
	stem := strings.TrimSuffix(main, filepath.Ext(main))
	files := []string{main, r.siblingCover(main)}
	if m.Kind == store.KindVideo {
		files = append(files, r.videoSidecars(main)...)
	} else if info, err := os.Stat(stem); err == nil && info.IsDir() {
		files = append(files, stem)
	}
	if m.CoverPath != "" && filepath.Dir(m.CoverPath) == stem {
		files = append(files, m.CoverPath)
	}
	return existingMaterialFiles(stem, files)
}

func existingMaterialFiles(stem string, files []string) []string {
	out := []string{}
	for _, f := range files {
		if f == "" || slices.Contains(out, f) || strings.HasPrefix(f, stem+string(filepath.Separator)) && slices.Contains(out, stem) {
			continue
		}
		if _, err := os.Stat(f); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// videoSidecars lists captions, same-stem SRT subtitles and notes such as "x.来源.md".
func (r rules) videoSidecars(p string) []string {
	files := r.captions(p)
	dir, stem := filepath.Dir(p), baseName(p)
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		ext := filepath.Ext(name)
		switch {
		case strings.EqualFold(ext, ".srt") && baseName(name) == stem:
			files = append(files, filepath.Join(dir, name))
		case strings.EqualFold(ext, ".md") && strings.HasPrefix(name, stem+".") && isNote(name):
			files = append(files, filepath.Join(dir, name))
		}
	}
	return files
}

// articleImages returns the pictures in the folder beside the article at
// p with its name, in natural order, and its cover: the one named
// ImageCover, else the first.
func (r rules) articleImages(p string) (images []string, cover string) {
	dir := strings.TrimSuffix(p, filepath.Ext(p))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, ""
	}
	for _, e := range entries {
		if e.IsDir() || !isImage(e.Name()) {
			continue
		}
		f := filepath.Join(dir, e.Name())
		if strings.EqualFold(baseName(f), r.ImageCover) {
			cover = f
			continue
		}
		images = append(images, f)
	}
	slices.SortFunc(images, func(a, b string) int {
		if naturalLess(filepath.Base(a), filepath.Base(b)) {
			return -1
		}
		return 1
	})
	if cover == "" && len(images) > 0 {
		cover = images[0]
	}
	return images, cover
}

// isImage reports whether a file name is of a picture platforms take.
func isImage(name string) bool {
	return slices.Contains(imageExts, strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")))
}

var imageExts = []string{"jpg", "jpeg", "png", "webp"}

// isCaption reports whether the text file at p goes with a video beside
// it, and so is no article: its caption, where readCaption looks for one,
// or notes named after it, as "x.来源.md" for "x.mp4". Dropped on the
// window or synced with its video, it would be published as one. That
// holds with captions unread too.
func (r rules) isCaption(p string) bool {
	stem := strings.TrimSuffix(p, filepath.Ext(p))
	for _, video := range []string{stem, strings.TrimSuffix(stem, r.CaptionSuffix), strings.TrimSuffix(stem, filepath.Ext(stem))} {
		for _, ext := range videoExts {
			if _, err := os.Stat(video + "." + ext); err == nil {
				return true
			}
		}
	}
	return false
}
