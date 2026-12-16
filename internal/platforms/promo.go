package platforms

import (
	"strings"
	"unicode/utf8"

	"publisher/internal/store"
)

// promoSlack is room kept beside the promo line for the blank lines and
// newlines some editors count twice (Kuaishou counts an empty line as 2).
const promoSlack = 4

// AddPromo returns m with line at the end of the text it goes out with on
// p: a video's description, an article's body (or, for the picture posts
// that take the article as a short text, that text). Where p's limit
// would cut the text, the text is cut first so the line stays whole. It
// reports false, leaving m as it was, when p takes no text for m (Baijiahao's
// and NetEase's videos) or has no room for the line. m is the task's copy
// of the material, loaded afresh for each run, so a retry adds it once.
func (p *Platform) AddPromo(m store.Material, line string) (store.Material, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return m, false
	}
	key := string(m.Kind)
	if m.Kind == store.KindArticle && m.WeixinType == "images" {
		if _, ok := p.Limits["images"]; ok {
			key = "images"
		}
	}
	l, has := p.Limits[key]
	need := utf8.RuneCountInString(line)
	// room is how much of the text p keeps, -1 for all of it.
	room := -1
	if has && l.Text > 0 {
		room = l.textRoom(m.Tags) - promoSlack
		if l.Title == 0 {
			// The title goes first in the text (Kuaishou, micro posts).
			room -= utf8.RuneCountInString(m.Title) + 1
		}
	}
	join := func(text, sep string) string {
		text = strings.TrimSpace(text)
		if text == "" {
			return line
		}
		return text + sep + line
	}
	if m.Kind == store.KindVideo {
		if has && l.Text == 0 {
			return m, false
		}
		desc := m.Description
		if room >= 0 {
			keep := room - need - 2
			if keep < 0 {
				return m, false
			}
			desc = cutText(strings.TrimSpace(desc), keep)
		}
		m.Description = join(desc, "\n\n")
		return m, true
	}
	if room < 0 {
		m.Body = join(m.Body, "\n\n") + "\n"
		return m, true
	}
	keep := room - need - 1
	if keep < 0 {
		return m, false
	}
	// The picture posts take the description when there is one, and the
	// body as plain paragraphs otherwise.
	if strings.TrimSpace(m.Description) != "" {
		m.Description = join(cutText(strings.TrimSpace(m.Description), keep), "\n")
		return m, true
	}
	text := paragraphs(articleBody(m))
	if utf8.RuneCountInString(text) <= keep {
		m.Body = join(m.Body, "\n\n") + "\n"
		return m, true
	}
	m.Description = join(cutText(text, keep), "\n")
	return m, true
}

// PromoText is the text of m the promo line goes after on p, to tell
// whether m already carries it.
func PromoText(m store.Material) string { return m.Description + "\n" + m.Body }
