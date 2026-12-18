package radar

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"publisher/internal/wording"
)

// Overview is everything the topics page and the API show.
type Overview struct {
	Digest    *Digest      `json:"digest"`
	Topics    []TopicView  `json:"topics"`
	Picked    []TopicView  `json:"picked"`
	Done      []TopicView  `json:"done"`
	Dismissed []TopicView  `json:"dismissed"`
	Sources   []SourceView `json:"sources"`
	LastRun   time.Time    `json:"lastRun,omitzero"`
	LastError string       `json:"lastError,omitempty"`
	Running   bool         `json:"running"`
	// Progress is the step a run is at, Started when it began, Detail
	// what it waits on.
	Progress string    `json:"progress,omitempty"`
	Started  time.Time `json:"started,omitzero"`
	Detail   []string  `json:"detail,omitempty"`
	Scoring  bool      `json:"scoring"`
	// Tags are how the account's works of each tag played (各类选题表现).
	Tags *TagStats `json:"tags"`
}

// Overview gathers the topics of the last three days, the day's picks,
// the topics picked and done, and the sources' states.
func (r *Radar) Overview(now time.Time) Overview {
	last, lastErr := r.LastRun()
	progress, started, detail := r.Progress(now)
	// Made before the topics' views, which read it for their peers.
	tags := r.TagStats(now)
	return Overview{
		Tags:     tags,
		Progress: progress, Started: started, Detail: detail,
		Digest: r.Digest(now.Format(time.DateOnly), now, false), Topics: r.Topics(now, 72), Picked: r.Picked(now), Done: r.Done(now), Dismissed: r.Dismissed(now),
		Sources: r.SourceStates(), LastRun: last, LastError: lastErr, Running: r.Running(), Scoring: r.asker("scoring") != nil,
	}
}

// Handler is the radar's HTTP API, for the writing skills (in a container,
// through radar.haowu.fun) and the toolbox (on this machine), which send
// the settings' token: the topics, the day's picks, the topics picked,
// marking one, a run now, checking a text for words platforms forbid
// (wording), and showing the app's 选题 page (onShow, for the
// toolbox's reminder). onChange hears of a mark or a run.
func (r *Radar) Handler(onChange, onShow func()) http.Handler {
	send := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !allowedPeer(req) {
			send(w, http.StatusForbidden, map[string]string{"error": "只允许本机或本机容器访问"})
			return
		}
		if req.URL.Path == "/health" {
			send(w, 200, map[string]bool{"ok": true})
			return
		}
		// The radar had a web page before it moved into the app; links to it
		// (the toolbox's reminder, until it is restarted) now bring up the
		// app's 选题 page. Only from a direct top-level navigation on this
		// machine (not subresource embeds like <img> from arbitrary websites).
		if req.URL.Path == "/" && req.Method == http.MethodGet {
			dest := req.Header.Get("Sec-Fetch-Dest")
			if !isLoopbackPeer(req.RemoteAddr) || req.Header.Get("X-Forwarded-For") != "" || (dest != "" && dest != "document") {
				send(w, 404, map[string]string{"error": "没有这个页面"})
				return
			}
			onShow()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>创作雷达</title><body style="font:15px system-ui;padding:40px;color:#555">已在 Publisher 中打开「选题」页，可以关掉这个标签页。</body>`)
			return
		}
		token := r.Settings().Token
		got, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
		if token == "" || !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			send(w, 401, map[string]string{"error": "令牌不对"})
			return
		}
		now := time.Now()
		switch {
		case req.URL.Path == "/api/topics" && req.Method == http.MethodGet:
			send(w, 200, r.Overview(now))
		case req.URL.Path == "/api/topics/picked" && req.Method == http.MethodGet:
			send(w, 200, map[string]any{"topics": r.Picked(now)})
		case req.URL.Path == "/api/digest" && req.Method == http.MethodGet:
			send(w, 200, map[string]any{"digest": r.Digest(now.Format(time.DateOnly), now, false)})
		case req.URL.Path == "/api/check" && req.Method == http.MethodPost:
			var t wording.Text
			if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20)).Decode(&t); err != nil {
				send(w, 400, map[string]string{"error": "请求格式不对"})
				return
			}
			send(w, 200, map[string]any{"hits": wording.Check(t)})
		case req.URL.Path == "/api/show" && req.Method == http.MethodPost:
			onShow()
			send(w, 200, map[string]bool{"ok": true})
		case req.URL.Path == "/api/radar/run" && req.Method == http.MethodPost:
			started := !r.Running()
			if started {
				go func() {
					r.Run(context.Background(), time.Now())
					onChange()
				}()
			}
			send(w, 202, map[string]bool{"started": started})
		case strings.HasPrefix(req.URL.Path, "/api/topics/") && req.Method == http.MethodPost:
			id, err := strconv.Atoi(strings.TrimPrefix(req.URL.Path, "/api/topics/"))
			if err != nil {
				send(w, 404, map[string]string{"error": "没有这个接口"})
				return
			}
			// Title, with done, is what was made (C2).
			var body struct{ Status, Pick, Title string }
			if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<16)).Decode(&body); err != nil {
				send(w, 400, map[string]string{"error": "请求格式不对"})
				return
			}
			t, err := r.Mark(id, body.Status, body.Pick, body.Title, now)
			switch {
			case errors.Is(err, ErrNoTopic):
				send(w, 404, map[string]string{"error": err.Error()})
			case err != nil:
				send(w, 400, map[string]string{"error": err.Error()})
			default:
				onChange()
				send(w, 200, map[string]any{"topic": t})
			}
		default:
			send(w, 404, map[string]string{"error": "没有这个接口"})
		}
	})
}

var containerNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, cidr := range []string{"172.16.0.0/12", "192.168.65.0/24"} {
		_, n, _ := net.ParseCIDR(cidr)
		out = append(out, n)
	}
	return out
}()

func isLoopbackPeer(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// allowedPeer restricts the radar HTTP server (:14180) to loopback, this
// host's own interface addresses (for Docker Desktop's host.docker.internal
// proxy on Windows), and local Docker/WSL virtual networks, while rejecting
// cross-origin browser requests and other LAN/Tailscale peers.
func allowedPeer(req *http.Request) bool {
	if req.Header.Get("Origin") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = req.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, n := range containerNets {
		if n.Contains(ip) {
			return true
		}
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		var local net.IP
		switch v := a.(type) {
		case *net.IPNet:
			local = v.IP
		case *net.IPAddr:
			local = v.IP
		}
		if local != nil && local.Equal(ip) {
			return true
		}
	}
	return false
}
