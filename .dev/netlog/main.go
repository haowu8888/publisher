// Command netlog opens a page in the app's automation Chrome and prints the
// JSON responses it fetches, to find a platform's data APIs:
//
//	go run ./.dev/netlog <url> [seconds] [url substring filter]
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

func main() {
	wait := 12
	if len(os.Args) > 2 {
		wait, _ = strconv.Atoi(os.Args[2])
	}
	filter := ""
	if len(os.Args) > 3 {
		filter = os.Args[3]
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("APPDATA"), "Publisher", "chrome-profile", "DevToolsActivePort"))
	if err != nil {
		panic(err)
	}
	port, path, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	b := rod.New().ControlURL("ws://127.0.0.1:" + strings.TrimSpace(port) + strings.TrimSpace(path)).NoDefaultDevice().MustConnect()
	page := b.MustPage("")
	defer page.Close()
	var mu sync.Mutex
	urls := map[proto.NetworkRequestID]string{}
	go page.EachEvent(func(e *proto.NetworkRequestWillBeSent) {
		if filter != "" && strings.Contains(e.Request.URL, filter) {
			fmt.Printf(">> %s %s\n%s\n", e.Request.Method, e.Request.URL, e.Request.PostData)
		}
	}, func(e *proto.NetworkResponseReceived) {
		if strings.Contains(e.Response.MIMEType, "json") || strings.Contains(e.Response.MIMEType, "javascript") && strings.Contains(e.Response.URL, "callback") {
			mu.Lock()
			urls[e.RequestID] = e.Response.URL
			mu.Unlock()
		}
	}, func(e *proto.NetworkLoadingFinished) {
		mu.Lock()
		u, ok := urls[e.RequestID]
		mu.Unlock()
		if !ok || filter != "" && !strings.Contains(u, filter) {
			return
		}
		body, err := proto.NetworkGetResponseBody{RequestID: e.RequestID}.Call(page)
		if err != nil {
			return
		}
		s := body.Body
		if n := 700 + 3000*min(len(filter), 1); len(s) > n {
			s = s[:n]
		}
		fmt.Printf("== %s\n%s\n\n", u, s)
	})()
	proto.NetworkEnable{}.Call(page)
	page.MustNavigate(os.Args[1])
	time.Sleep(time.Duration(wait) * time.Second)
	fmt.Println("final url:", page.MustInfo().URL)
}
