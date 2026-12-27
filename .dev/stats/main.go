// Command stats runs one platform's stats read against the app's automation
// Chrome, as try does a publish, and prints what it found:
//
//	go run ./.dev/stats <platform> [days back, default 35]
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"publisher/internal/browser"
	"publisher/internal/platforms"
)

func main() {
	p := platforms.Get(os.Args[1])
	if p == nil || p.Stats == nil {
		panic("no stats for " + os.Args[1])
	}
	days := 35
	if len(os.Args) > 2 {
		days, _ = strconv.Atoi(os.Args[2])
	}
	b := browser.New(filepath.Join(os.Getenv("APPDATA"), "Publisher", "chrome-profile"))
	start := time.Now()
	result, err := p.ReadStats(context.Background(), b, time.Now().AddDate(0, 0, -days))
	works, followers := result.Works, result.Followers
	fmt.Printf("daily: %d, fans: %d\n", len(result.Daily), len(result.Fans))
	fmt.Printf("%s: %d works, followers %d, err %v, %.1fs\n", p.Name, len(works), followers, err, time.Since(start).Seconds())
	for i, w := range works {
		if i < 6 || i == len(works)-1 {
			fmt.Printf("  %s %-7s %s | %s | %+v\n", w.PublishedAt.Format("01-02 15:04"), w.Kind, w.ID, w.Title, w.Metrics)
		}
	}
}
