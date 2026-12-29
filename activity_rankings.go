package main

import (
	"maps"
	"slices"

	"publisher/internal/activity"
	"publisher/internal/store"
)

func (x *Activities) upgradeCatalogKinds() error {
	c := x.catalog.Read()
	changed := false
	items := slices.Clone(c.Items)
	both := []store.Kind{store.KindVideo, store.KindArticle}
	for i, a := range items {
		if a.Custom {
			continue
		}
		switch a.Platform {
		case "xiaohongshu", "douyin", "kuaishou", "zhihu":
			if len(a.Kinds) == 0 {
				items[i].Kinds = slices.Clone(both)
				changed = true
			}
		case "csdn", "dayu":
			if a.Blocked == "征文活动" && len(a.Kinds) == 0 {
				items[i].Blocked = ""
				items[i].Kinds = []store.Kind{store.KindArticle}
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	return x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Items = items
		return c, nil
	})
}

func (x *Activities) upgradeRanks() error {
	c := x.catalog.Read()
	if len(c.Matches) == 0 {
		return nil
	}
	sc := x.data.store.Schedule()
	available := map[store.Kind][]activity.Campaign{}
	for _, kind := range store.Kinds {
		available[kind] = activity.CandidatesFor(c, sc.Platforms[kind], kind)
	}
	changed := map[string]activity.Ranking{}
	for _, m := range x.data.store.Materials() {
		old := c.Matches[m.ID]
		if len(old.Platforms) > 0 || old.Fingerprint == "" {
			continue
		}
		upgraded := old.Split(activity.Summary(m), available[m.Kind])
		if len(upgraded.Platforms) > 0 {
			changed[m.ID] = upgraded
		}
	}
	if len(changed) == 0 {
		return nil
	}
	return x.catalog.Change(func(c activity.Catalog) (activity.Catalog, error) {
		c.Matches = maps.Clone(c.Matches)
		maps.Copy(c.Matches, changed)
		return c, nil
	})
}
