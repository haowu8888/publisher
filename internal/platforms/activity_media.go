package platforms

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"

	"publisher/internal/activity"
)

const secondsPerMinute = 60

var (
	durationLimits  = regexp.MustCompile(`(?:投稿|参赛)?(?:作品|视频)?时长(?:须|应|必须|为|要求|[：:])*(至少|不低于|不少于|≥|至多|不得超过|不超过|≤)([0-9]+)(秒|分钟|分|s|S)`)
	orientationRule = regexp.MustCompile(`(?:(?:仅限|必须|须为|需为)(横屏|竖屏)|(横屏|竖屏)视频(?:才能|方可))`)
)

func bxMediaRules(body string) (activity.Campaign, string, error) {
	var rules activity.Campaign
	remaining := durationLimits.ReplaceAllStringFunc(body, func(fragment string) string {
		group := durationLimits.FindStringSubmatch(fragment)
		n, err := strconv.Atoi(group[2])
		if err != nil || n <= 0 || n > math.MaxInt/secondsPerMinute {
			return fragment
		}
		if strings.HasPrefix(group[3], "分") {
			n *= secondsPerMinute
		}
		switch group[1] {
		case "至少", "不低于", "不少于", "≥":
			rules.MinSeconds = max(rules.MinSeconds, n)
		default:
			if rules.MaxSeconds == 0 {
				rules.MaxSeconds = n
			} else {
				rules.MaxSeconds = min(rules.MaxSeconds, n)
			}
		}
		return "；"
	})
	remaining = orientationRule.ReplaceAllStringFunc(remaining, func(fragment string) string {
		group := orientationRule.FindStringSubmatch(fragment)
		aspect := group[1] + group[2]
		if rules.Aspect != "" && rules.Aspect != aspect {
			return fragment
		}
		rules.Aspect = aspect
		return "；"
	})
	if rules.MaxSeconds > 0 && rules.MinSeconds > rules.MaxSeconds {
		return rules, remaining, errors.New("页面列出的时长要求互相冲突")
	}
	return rules, remaining, nil
}
