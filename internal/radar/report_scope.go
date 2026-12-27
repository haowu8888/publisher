package radar

// ReportsFor leaves stored snapshots intact. A past review may quote
// excluded platforms or obsolete totals, so only show it with its original
// figures. Topic decisions are independent of the platform selection.
func (r *Radar) ReportsFor(d WeekData) []*Report {
	reports := r.Reports()
	for i, saved := range reports {
		if saved.SplitViews && samePlatforms(saved.Stats.Platforms, d.Names) {
			continue
		}
		rep := *saved
		rep.Stats = r.weekStats(saved.Stats.From, saved.Stats.Until, d)
		rep.Stats.Topics = saved.Stats.Topics
		rep.Adjusted = true
		rep.Review = nil
		reports[i] = &rep
	}
	return reports
}

func samePlatforms(rows []PlatformWeek, names map[string]string) bool {
	if len(rows) != len(names) {
		return false
	}
	for _, row := range rows {
		if _, ok := names[row.ID]; !ok {
			return false
		}
	}
	return true
}
