package stats

// NeedsBaseline refreshes all visible works after a change in metrics.
func (s *Store) NeedsBaseline(platform string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if platform == "weibo" {
		return s.d.WeiboPlaysFrom == ""
	}
	if platform == "sohuhao" {
		return len(s.d.Daily[platform]) == 0
	}
	if platform == "csdn" {
		for _, w := range s.d.Works {
			if w.Platform == platform && w.Kind == "video" {
				return false
			}
		}
		return true
	}
	if platform != "toutiao" && platform != "zhihu" {
		return false
	}
	for _, w := range s.d.Works {
		if w.Platform == platform && w.RecheckViews {
			return true
		}
	}
	return false
}

// Rebuild the article portion while per-work day records are available.
// Old Weibo video views and age marks measured post reads, so none can
// be used to infer plays, even when the old value happened to be zero.
func (s *Store) restoreArticleReads() {
	type key struct{ platform, day string }
	split := map[key]Gain{}
	for _, w := range s.d.Works {
		if w.Platform == "weibo" && w.Kind == "video" {
			w.Metrics.Views = 0
			w.ViewsPending = true
			w.Marks, w.Gains = nil, nil
			continue
		}
		for day, views := range w.Gains {
			k := key{w.Platform, day}
			g := split[k]
			g.Views += views
			if w.Kind == "article" {
				g.Reads += views
			}
			split[k] = g
		}
	}
	for platform, days := range s.d.Daily {
		for day, g := range days {
			known := split[key{platform, day}]
			if platform == "weibo" {
				g.Views = known.Reads
			}
			g.Reads = known.Reads
			g.Unsplit = g.Views != known.Views
			days[day] = g
		}
	}
}
