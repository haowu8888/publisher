package stats

import "time"

// Snapshot contains cumulative counters plus any authoritative daily figures
// supplied by the platform. A negative Followers means no live total.
type Snapshot struct {
	Works     []Work
	Followers int64
	Daily     map[string]Gain
	Fans      map[string]int64
}

type ReadOptions struct {
	Now   time.Time
	Match func(Work) string
}

// Record takes in what a read of platform found at now: its works, and its
// followers unless negative. match names the material a work not matched
// before was published from, or "".
func (s *Store) Record(platform string, works []Work, followers int64, now time.Time, match func(Work) string) error {
	return s.RecordSnapshot(platform, Snapshot{Works: works, Followers: followers}, ReadOptions{Now: now, Match: match})
}

// RecordSnapshot commits a read and reconciles completed days atomically.
func (s *Store) RecordSnapshot(platform string, result Snapshot, opts ReadOptions) error {
	now := opts.Now
	s.mu.Lock()
	defer s.mu.Unlock()
	today := now.Format(time.DateOnly)
	if platform == "weibo" && s.d.WeiboPlaysFrom == "" {
		s.d.WeiboPlaysFrom = today
	}
	// The platform's very first read only sets the base.
	first := true
	for _, w := range s.d.Works {
		if w.Platform == platform {
			first = false
			break
		}
	}
	list := uniqueWorks(platform, result.Works)
	var gain Gain
	for _, w := range list {
		g := s.recordWork(w, opts, first)
		gain.Views += g.Views
		if w.Kind == "article" {
			gain.Reads += g.Views
		}
		gain.Likes += g.Likes
		gain.Comments += g.Comments
	}
	if gain != (Gain{}) {
		if s.d.Daily[platform] == nil {
			s.d.Daily[platform] = map[string]Gain{}
		}
		g := s.d.Daily[platform][today]
		g.Views += gain.Views
		g.Reads += gain.Reads
		g.Likes += gain.Likes
		g.Comments += gain.Comments
		s.d.Daily[platform][today] = g
	}
	s.mergeHistory(platform, result, today)
	s.d.Runs[platform] = Run{At: now, Works: len(list)}
	s.d.LastRun = now
	s.prune(now)
	return s.save()
}

func (s *Store) mergeHistory(platform string, result Snapshot, today string) {
	if len(result.Daily) > 0 && s.d.Daily[platform] == nil {
		s.d.Daily[platform] = map[string]Gain{}
	}
	for day, g := range result.Daily {
		if day < today {
			s.d.Daily[platform][day] = g
		}
	}
	if len(result.Fans) == 0 && result.Followers < 0 {
		return
	}
	if s.d.Followers[platform] == nil {
		s.d.Followers[platform] = map[string]int64{}
	}
	for day, n := range result.Fans {
		s.d.Followers[platform][day] = n
	}
	if result.Followers >= 0 {
		s.d.Followers[platform][today] = result.Followers
	}
}

func uniqueWorks(platform string, works []Work) []Work {
	// A work listed twice in one read (a pinned one, or a second list the
	// page fetched with the counts left out) counts once, with its higher
	// views; otherwise the lower one is kept and the next read gains it all
	// again.
	seen := map[string]int{}
	var list []Work
	for _, w := range works {
		w.Platform = platform
		if i, ok := seen[w.Key()]; ok {
			if w.Metrics.Views > list[i].Metrics.Views {
				list[i] = w
			}
			continue
		}
		seen[w.Key()] = len(list)
		list = append(list, w)
	}
	return list
}

func (s *Store) recordWork(w Work, opts ReadOptions, first bool) Metrics {
	now, match := opts.Now, opts.Match
	today := now.Format(time.DateOnly)
	old := s.previous(w)
	if old != nil && w.Metrics.Views < old.Metrics.Views {
		// Views do not go down; a read that shows fewer (as 0 on
		// 2026-12-12 on Kuaishou) is wrong and keeps the counts before.
		w.Metrics = old.Metrics
	}
	var g Metrics
	if old != nil {
		w.MaterialID, w.Marks, w.Gains = old.MaterialID, old.Marks, old.Gains
		g = Metrics{Views: max(0, w.Metrics.Views-old.Metrics.Views), Likes: max(0, w.Metrics.Likes-old.Metrics.Likes), Comments: max(0, w.Metrics.Comments-old.Metrics.Comments)}
		if old.ViewsPending {
			g.Views = 0
		}
	} else if !first && now.Sub(w.PublishedAt) <= freshAge {
		g = w.Metrics
	}
	if g.Views > 0 {
		if w.Gains == nil {
			w.Gains = map[string]int64{}
		}
		w.Gains[today] += g.Views
	}
	if w.MaterialID == "" && match != nil {
		w.MaterialID = match(w)
	}
	w.CheckedAt = now
	age := now.Sub(w.PublishedAt)
	for _, m := range Marks {
		if _, ok := w.Marks[m.Name]; !ok && age >= m.Age && age < m.Age+m.Grace {
			if w.Marks == nil {
				w.Marks = map[string]Metrics{}
			}
			w.Marks[m.Name] = w.Metrics
		}
	}
	s.d.Works[w.Key()] = &w
	return g
}

// Older clients substituted impressions for zero reads on Toutiao and
// reads for zero plays on Zhihu. Discard only disproven baselines.
func (s *Store) previous(w Work) *Work {
	old := s.d.Works[w.Key()]
	if old == nil || !old.RecheckViews || w.Metrics.Views >= old.Metrics.Views {
		return old
	}
	for date, n := range old.Gains {
		days := s.d.Daily[w.Platform]
		g, ok := days[date]
		if !ok {
			continue
		}
		g.Views = max(0, g.Views-n)
		if w.Kind == "article" {
			g.Reads = max(0, g.Reads-n)
		}
		days[date] = g
	}
	clean := *old
	clean.Metrics.Views = w.Metrics.Views
	clean.Gains, clean.Marks = nil, nil
	return &clean
}
