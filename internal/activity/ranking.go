package activity

import (
	"maps"
	"slices"
)

type PlatformRanking struct {
	Fingerprint string  `json:"fingerprint"`
	Matches     []Match `json:"matches"`
}

func ByPlatform(items []Campaign) map[string][]Campaign {
	groups := map[string][]Campaign{}
	for _, a := range items {
		groups[a.Platform] = append(groups[a.Platform], a)
	}
	return groups
}

// Split upgrades a still-current ranking from older builds before a
// single-platform refresh changes its combined fingerprint.
func (r Ranking) Split(v Video, items []Campaign) Ranking {
	if len(r.Platforms) != 0 || r.Fingerprint != Version(v, items) {
		return r
	}
	r.Platforms = map[string]PlatformRanking{}
	for id, group := range ByPlatform(items) {
		matches := matchesIn(r.Matches, group)
		r.Platforms[id] = PlatformRanking{Version(v, group), matches}
	}
	return r
}

func matchesIn(matches []Match, items []Campaign) []Match {
	byID := make(map[string]bool, len(items))
	for _, c := range items {
		byID[c.ID] = true
	}
	return slices.DeleteFunc(slices.Clone(matches), func(m Match) bool { return !byID[m.ID] })
}

func (r Ranking) Current(v Video, items []Campaign) bool {
	for id, group := range ByPlatform(items) {
		if r.Platforms[id].Fingerprint != Version(v, group) {
			return len(r.Platforms) == 0 && r.Fingerprint == Version(v, items)
		}
	}
	return true
}

// Matched reports whether this material has ever been evaluated for every
// platform present in items, even if cached fingerprints have since gone stale.
func (r Ranking) Matched(items []Campaign) bool {
	if len(items) == 0 {
		return true
	}
	if len(r.Platforms) == 0 {
		return r.Fingerprint != ""
	}
	for id := range ByPlatform(items) {
		if r.Platforms[id].Fingerprint == "" {
			return false
		}
	}
	return true
}

func (r Ranking) Visible(v Video, items []Campaign) ([]Match, bool) {
	if len(r.Platforms) == 0 && r.Fingerprint == Version(v, items) {
		return r.Matches, true
	}
	current := []Match{}
	known := false
	for id, group := range ByPlatform(items) {
		rank := r.Platforms[id]
		if rank.Fingerprint != Version(v, group) {
			continue
		}
		known = true
		current = append(current, rank.Matches...)
	}
	slices.SortStableFunc(current, func(a, b Match) int { return b.Score - a.Score })
	return current, known
}

func (r Ranking) Merge(update Ranking) Ranking {
	platforms := maps.Clone(r.Platforms)
	if platforms == nil {
		platforms = map[string]PlatformRanking{}
	}
	maps.Copy(platforms, update.Platforms)
	// The old aggregate no longer represents the independent results.
	return Ranking{Platforms: platforms}
}
