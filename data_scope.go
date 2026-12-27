package main

import (
	"maps"
	"strings"

	"publisher/internal/platforms"
	"publisher/internal/stats"
	"publisher/internal/store"
)

// A check in either schedule keeps the platform visible, even while
// scheduled publishing is paused. Collection history stays intact.
func (d *Data) selectedPlatforms() map[string]string {
	sc := d.store.Schedule()
	names := map[string]string{}
	for _, kind := range store.Kinds {
		for _, id := range sc.Platforms[kind] {
			if p := platforms.Get(id); p != nil && p.Stats != nil {
				names[id] = p.Name
			}
		}
	}
	return names
}

func (d *Data) visibleStats() (stats.Data, map[string]string) {
	names := d.selectedPlatforms()
	data := d.stats.Data()
	maps.DeleteFunc(data.Works, func(_ string, w *stats.Work) bool { return names[w.Platform] == "" })
	maps.DeleteFunc(data.Daily, func(id string, _ map[string]stats.Gain) bool { return names[id] == "" })
	maps.DeleteFunc(data.Followers, func(id string, _ map[string]int64) bool { return names[id] == "" })
	return data, names
}

// Caller holds d.mu. The schedule may change during a read.
func (d *Data) progress(names map[string]string) StatsProgressInfo {
	p := StatsProgressInfo{Running: d.running}
	var active []string
	for _, id := range d.activeIDs {
		if name, ok := names[id]; ok {
			p.Active = append(p.Active, id)
			active = append(active, name)
		}
	}
	p.Platform = strings.Join(active, "、")
	return p
}
