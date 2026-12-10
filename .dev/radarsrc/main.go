// radarsrc reads one of the radar's sources as a run would and prints
// what it found: go run ./.dev/radarsrc <source id>.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"publisher/internal/radar"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: radarsrc <source id>")
		os.Exit(2)
	}
	var src *radar.Source
	settings := radar.Settings{}.Defaults()
	for _, s := range settings.Read() {
		if s.ID == os.Args[1] {
			src = &s
		}
	}
	if src == nil {
		fmt.Println("no source", os.Args[1])
		os.Exit(1)
	}
	start := time.Now()
	body, err := radar.Fetcher(radar.FindBrowser())(context.Background(), *src)
	fmt.Printf("%s: %d bytes, err %v, %.1fs\n", src.Name, len(body), err, time.Since(start).Seconds())
	items, err := radar.Parse(src.Kind, body)
	fmt.Printf("%d items, err %v\n", len(items), err)
	for i, it := range items {
		if i == 8 {
			break
		}
		fmt.Printf("  %s | %s\n", it.Time.Local().Format("01-02 15:04"), it.Title)
	}
	if len(items) == 0 && len(body) > 0 {
		fmt.Println(body[:min(len(body), 400)])
	}
}
