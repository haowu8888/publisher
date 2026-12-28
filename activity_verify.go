package main

import (
	"log"
	"regexp"
	"slices"
	"strings"
	"time"

	"publisher/internal/activity"
	"publisher/internal/stats"
)

var postHashtag = regexp.MustCompile(`[#＃]([\p{L}\p{N}_·-]+)`)

// A visible tag on the published work proves that it survived submission,
// not that the platform accepted it for a reward.
func (x *Activities) verifyPosts() {
	c := x.catalog.Read()
	if !slices.ContainsFunc(c.Entries, func(e activity.Entry) bool { return e.Status == "submitted" || e.Status == "review" }) {
		return
	}
	works := x.data.stats.Data().Works
	updated := false
	err := x.catalog.Change(func(current activity.Catalog) (activity.Catalog, error) {
		rows := slices.Clone(current.Entries)
		for i, e := range rows {
			if e.Status != "submitted" && e.Status != "review" {
				continue
			}
			if matchesPost(works, e) {
				rows[i].Status = "linked"
				rows[i].Note = "已在发布作品中核实话题，待确认活动收录"
				updated = true
			}
		}
		current.Entries = rows
		return current, nil
	})
	if err != nil {
		log.Println("verify activity:", err)
		return
	}
	if updated {
		x.notify()
	}
}

func matchesPost(works map[string]*stats.Work, e activity.Entry) bool {
	if e.Topic == "" || e.Material == "" {
		return false
	}
	wantKind := string(e.Kind)
	if wantKind == "" {
		wantKind = "video"
	}
	for _, w := range works {
		if w.Platform != e.Platform || w.MaterialID != e.Material || w.Kind != wantKind {
			continue
		}
		if w.PublishedAt.Before(time.Unix(e.At, 0).Add(-time.Hour)) {
			continue
		}
		for _, m := range postHashtag.FindAllStringSubmatch(w.Title+" "+w.Text, -1) {
			if strings.EqualFold(m[1], e.Topic) {
				return true
			}
		}
	}
	return false
}

func (x *Activities) watchReads() {
	previous := x.data.onRead
	x.data.onRead = func() {
		x.verifyPosts()
		if previous != nil {
			previous()
		}
	}
}
