package radar

import (
	"encoding/json"
	"fmt"
	"html"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Item is a story as a source lists it. Time is zero when it has none.
type Item struct {
	Title   string
	URL     string
	Summary string
	Time    time.Time
}

var (
	cdata   = regexp.MustCompile(`(?s)<!\[CDATA\[(.*?)\]\]>`)
	tags    = regexp.MustCompile(`<[^>]+>`)
	spaces  = regexp.MustCompile(`\s+`)
	rssItem = regexp.MustCompile(`(?is)<item\b.*?</item>`)
	atomEnt = regexp.MustCompile(`(?is)<entry\b.*?</entry>`)
	linkTag = regexp.MustCompile(`(?is)<link\b([^>]*)/?>`)
	hrefRe  = regexp.MustCompile(`(?i)href=["']([^"']+)["']`)
	relRe   = regexp.MustCompile(`(?i)rel=["']([^"']+)["']`)
)

// Text makes plain text of markup: CDATA unwrapped, tags dropped, entities
// decoded, spaces collapsed.
func Text(s string) string {
	s = cdata.ReplaceAllString(s, "$1")
	s = tags.ReplaceAllString(s, " ")
	s = html.UnescapeString(html.UnescapeString(s))
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

// tag returns the content of the first element named name in block.
func tag(block, name string) string {
	re := regexp.MustCompile(`(?is)<` + regexp.QuoteMeta(name) + `(?:\s[^>]*)?>(.*?)</` + regexp.QuoteMeta(name) + `>`)
	if m := re.FindStringSubmatch(block); m != nil {
		return m[1]
	}
	return ""
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05Z0700", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	if t, err := mail.ParseDate(s); err == nil {
		return t
	}
	return time.Time{}
}

// ParseFeed reads an RSS or Atom feed.
func ParseFeed(xml string) []Item {
	blocks := rssItem.FindAllString(xml, -1)
	atom := len(blocks) == 0
	if atom {
		blocks = atomEnt.FindAllString(xml, -1)
	}
	var out []Item
	for _, b := range blocks {
		title := Text(tag(b, "title"))
		var link string
		if atom {
			for _, m := range linkTag.FindAllStringSubmatch(b, -1) {
				rel := relRe.FindStringSubmatch(m[1])
				if h := hrefRe.FindStringSubmatch(m[1]); h != nil && (rel == nil || rel[1] == "alternate") {
					link = html.UnescapeString(h[1])
					break
				}
			}
		} else {
			link = Text(tag(b, "link"))
		}
		if link == "" {
			link = Text(tag(b, "guid"))
		}
		when := ""
		for _, n := range []string{"pubDate", "published", "updated", "dc:date"} {
			if when = Text(tag(b, n)); when != "" {
				break
			}
		}
		summary := ""
		for _, n := range []string{"description", "summary", "content"} {
			if summary = Text(tag(b, n)); summary != "" {
				break
			}
		}
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		out = append(out, Item{Title: title, URL: link, Summary: cut(summary, 400), Time: parseTime(when)})
	}
	return out
}

var newsLink = regexp.MustCompile(`(?is)<a[^>]+href="(/news/[a-z0-9-]+)"[^>]*>(.*?)</a>`)

// ParseAnthropic reads anthropic.com/news, which has no feed: each story is
// a link to /news/<slug> with its title (category links are one word). Its
// dates do not sit reliably by their links, so a story has none: the radar
// takes it as new when first seen.
func ParseAnthropic(page string) []Item {
	seen := map[string]bool{}
	var out []Item
	for _, m := range newsLink.FindAllStringSubmatch(page, -1) {
		if seen[m[1]] {
			continue
		}
		var parts []string
		for _, p := range tags.Split(m[2], -1) {
			if t := Text(p); len([]rune(t)) >= 12 && strings.Contains(t, " ") {
				parts = append(parts, t)
			}
		}
		if len(parts) == 0 {
			continue
		}
		seen[m[1]] = true
		it := Item{Title: parts[0], URL: "https://www.anthropic.com" + m[1]}
		if len(parts) > 1 {
			it.Summary = parts[1]
		}
		out = append(out, it)
	}
	return out
}

// ParseHFPapers reads Hugging Face's daily papers API.
func ParseHFPapers(body string) ([]Item, error) {
	var papers []struct {
		Title       string `json:"title"`
		Summary     string `json:"summary"`
		PublishedAt string `json:"publishedAt"`
		Paper       struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Summary string `json:"summary"`
			Upvotes int    `json:"upvotes"`
		} `json:"paper"`
	}
	if err := json.Unmarshal([]byte(body), &papers); err != nil {
		return nil, err
	}
	var out []Item
	for _, p := range papers {
		title, summary := p.Title, p.Summary
		if title == "" {
			title = p.Paper.Title
		}
		if summary == "" {
			summary = p.Paper.Summary
		}
		if title == "" || p.Paper.ID == "" {
			continue
		}
		out = append(out, Item{Title: title, URL: "https://huggingface.co/papers/" + p.Paper.ID, Summary: cut(fmt.Sprintf("%d 赞 · %s", p.Paper.Upvotes, summary), 400), Time: parseTime(p.PublishedAt)})
	}
	return out, nil
}

// ParseX reads the posts xScript (browser.go) gathered from X's search:
// each a story, its title the author and its text's first line.
func ParseX(body string) ([]Item, error) {
	var posts []struct {
		User, Time, Link, Text string
	}
	if err := json.Unmarshal([]byte(body), &posts); err != nil {
		return nil, err
	}
	var out []Item
	for _, p := range posts {
		if p.Text == "" || p.Link == "" {
			continue
		}
		line := ""
		for _, l := range strings.Split(p.Text, "\n") {
			if line = strings.TrimSpace(l); line != "" {
				break
			}
		}
		if r := []rune(line); len(r) > 90 {
			line = string(r[:90]) + "…"
		}
		out = append(out, Item{Title: p.User + "：" + line, URL: "https://x.com" + p.Link, Summary: cut(p.Text, 400), Time: parseTime(p.Time)})
	}
	return out, nil
}

// Parse reads a source's page by its kind.
func Parse(kind, body string) ([]Item, error) {
	switch kind {
	case "anthropic":
		return ParseAnthropic(body), nil
	case "hf-papers":
		return ParseHFPapers(body)
	case "x":
		return ParseX(body)
	}
	return ParseFeed(body), nil
}

var trackers = regexp.MustCompile(`(?i)^(utm_|ref$|src$|source$|guccounter|cmpid|mod$)`)

// Canonical strips what makes one story's link differ between feeds.
func Canonical(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	q := u.Query()
	for k := range q {
		if trackers.MatchString(k) {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	u.Fragment = ""
	u.Host = strings.TrimPrefix(u.Host, "www.")
	return strings.TrimSuffix(u.String(), "/")
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
