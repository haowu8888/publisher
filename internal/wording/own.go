package wording

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Rule is a word the user added (违禁词 tab of the 选题 page).
type Rule struct {
	ID string `json:"id"`
	// Word is plain text, or with Regex a regular expression (RE2, not
	// case-sensitive).
	Word  string `json:"word"`
	Regex bool   `json:"regex,omitempty"`
	Kind  string `json:"kind"`
	// Block is a red line (see Hit); otherwise it may only cost reach.
	Block bool `json:"block,omitempty"`
	// Title only checks the title and tags.
	Title bool   `json:"title,omitempty"`
	Fix   string `json:"fix,omitempty"`
	// Platforms are the platform ids it matters on; empty is all.
	Platforms []string `json:"platforms,omitempty"`
	// Note is why it was added, as 「2026-12-16 闲鱼文章被判违规」.
	Note string `json:"note,omitempty"`
}

// Config is what the user changed: their own words, the built-in words
// turned off (a group's id, or a word's, see Builtin), and the suggested
// words turned down, by word.
type Config struct {
	Own     []Rule   `json:"own,omitempty"`
	Off     []string `json:"off,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
}

// Builtin is a group of built-in words, for the page.
type Builtin struct {
	ID        string        `json:"id"`
	Kind      string        `json:"kind"`
	Block     bool          `json:"block,omitempty"`
	Title     bool          `json:"title,omitempty"`
	Fix       string        `json:"fix"`
	Platforms []string      `json:"platforms,omitempty"`
	Terms     []BuiltinTerm `json:"terms"`
	// Note says what the group lets pass.
	Note string `json:"note,omitempty"`
}

// BuiltinTerm is a built-in word; its ID in Config.Off turns it off.
type BuiltinTerm struct {
	ID    string `json:"id"`
	Word  string `json:"word"`
	Regex bool   `json:"regex,omitempty"`
}

// Builtins lists the built-in words.
func Builtins() []Builtin {
	out := make([]Builtin, len(groups))
	for i, g := range groups {
		b := Builtin{ID: g.id, Kind: g.kind, Block: g.block, Title: g.title, Fix: g.fix, Platforms: g.only}
		if g.ok != nil {
			b.Note = "写成「中国台湾」「台湾地区」「台湾当局」「台湾海峡」等的不算"
		}
		for _, w := range g.words {
			b.Terms = append(b.Terms, BuiltinTerm{ID: termID(g.id, w.s), Word: w.s, Regex: w.regex})
		}
		out[i] = b
	}
	return out
}

// Kinds are the built-in kinds, for the page to offer.
func Kinds() []string {
	var out []string
	for _, g := range groups {
		if !slices.Contains(out, g.kind) {
			out = append(out, g.kind)
		}
	}
	return out
}

// known reports whether id is a built-in group's or word's.
func known(id string) bool {
	for _, g := range groups {
		if g.id == id {
			return true
		}
		for _, w := range g.words {
			if termID(g.id, w.s) == id {
				return true
			}
		}
	}
	return false
}

const (
	maxWord  = 200
	maxKind  = 20
	maxText  = 200
	ownKind  = "自定义"
	maxRules = 500
)

// compileRule is r's expression, or why it cannot be used: a bad regular
// expression, or one matching nothing at all (which would hit
// everywhere).
func compileRule(r Rule) (term, error) {
	x, err := pattern(r.Word, r.Regex)
	if err != nil {
		msg := strings.TrimPrefix(err.Error(), "error parsing regexp: ")
		msg = strings.ReplaceAll(msg, "`(?i)", "`")
		return term{}, fmt.Errorf("正则写错了：%s", msg)
	}
	if x.MatchString("") {
		return term{}, errors.New("正则能匹配空文字，会处处命中")
	}
	return term{id: r.ID, re: x}, nil
}

// Clean checks c and tidies it: trims the fields, drops rows with no
// word, gives new rules ids, and drops built-in ids that do not exist.
// platforms are the ids a rule may name (nil: any). A bad regular
// expression, a duplicate word or an unknown platform is an error naming
// the row.
func Clean(c Config, platforms []string) (Config, error) {
	var out Config
	if len(c.Own) > maxRules {
		return out, fmt.Errorf("自定义词最多 %d 条", maxRules)
	}
	ids := map[string]bool{}
	for i, r := range c.Own {
		n := i + 1
		r.Word = strings.TrimSpace(r.Word)
		if r.Word == "" {
			continue
		}
		r.Kind = strings.TrimSpace(r.Kind)
		r.Fix = strings.TrimSpace(r.Fix)
		r.Note = strings.TrimSpace(r.Note)
		if r.Kind == "" {
			r.Kind = ownKind
		}
		switch {
		case utf8.RuneCountInString(r.Word) > maxWord:
			return out, fmt.Errorf("第 %d 条「%s」太长，最多 %d 字", n, r.Word, maxWord)
		case utf8.RuneCountInString(r.Kind) > maxKind:
			return out, fmt.Errorf("第 %d 条「%s」的类别太长，最多 %d 字", n, r.Word, maxKind)
		case utf8.RuneCountInString(r.Fix) > maxText || utf8.RuneCountInString(r.Note) > maxText:
			return out, fmt.Errorf("第 %d 条「%s」的建议或备注太长，最多 %d 字", n, r.Word, maxText)
		}
		if _, err := compileRule(r); err != nil {
			return out, fmt.Errorf("第 %d 条「%s」%v", n, r.Word, err)
		}
		if j := slices.IndexFunc(out.Own, func(o Rule) bool { return o.Regex == r.Regex && strings.EqualFold(o.Word, r.Word) }); j >= 0 {
			return out, fmt.Errorf("第 %d 条「%s」重复了", n, r.Word)
		}
		var ps []string
		for _, p := range r.Platforms {
			if p = strings.TrimSpace(p); p == "" || slices.Contains(ps, p) {
				continue
			}
			if platforms != nil && !slices.Contains(platforms, p) {
				return out, fmt.Errorf("第 %d 条「%s」：没有平台 %q", n, r.Word, p)
			}
			ps = append(ps, p)
		}
		r.Platforms = ps
		if r.ID == "" || ids[r.ID] || known(r.ID) {
			r.ID = newID()
		}
		ids[r.ID] = true
		out.Own = append(out.Own, r)
	}
	for _, id := range c.Off {
		if known(id) && !slices.Contains(out.Off, id) {
			out.Off = append(out.Off, id)
		}
	}
	for _, w := range c.Skipped {
		if w = strings.TrimSpace(w); w != "" && !slices.Contains(out.Skipped, w) {
			out.Skipped = append(out.Skipped, w)
		}
	}
	return out, nil
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return "own-" + hex.EncodeToString(b)
}

// Compile makes a Checker of the built-in words c leaves on and c's own.
// Own rules that cannot be used are left out and named in the error; the
// Checker works either way.
func Compile(c Config) (*Checker, error) {
	ch := &Checker{}
	for i, g := range groups {
		if slices.Contains(c.Off, g.id) {
			continue
		}
		r := builtins[i]
		r.terms = slices.DeleteFunc(slices.Clone(r.terms), func(t term) bool { return slices.Contains(c.Off, t.id) })
		if len(r.terms) > 0 {
			ch.rules = append(ch.rules, r)
		}
	}
	var errs []error
	for i, o := range c.Own {
		if strings.TrimSpace(o.Word) == "" {
			continue
		}
		t, err := compileRule(o)
		if err != nil {
			errs = append(errs, fmt.Errorf("第 %d 条「%s」%v", i+1, o.Word, err))
			continue
		}
		kind := o.Kind
		if kind == "" {
			kind = ownKind
		}
		fix := o.Fix
		if fix == "" {
			fix = "自己加的词"
		}
		ch.rules = append(ch.rules, rule{kind: kind, block: o.Block, title: o.Title, only: o.Platforms, fix: fix, own: true, terms: []term{t}})
	}
	return ch, errors.Join(errs...)
}

// Configure makes Check use c from now on: the app calls it at start and
// when the user saves. Own rules that cannot be used are left out (and
// named in the error).
func Configure(c Config) error {
	ch, err := Compile(c)
	current.Store(ch)
	return err
}

// Suggestions are the suggested words c neither has nor turned down.
func Suggestions(c Config) []Rule {
	var out []Rule
	for _, s := range Suggested {
		if slices.Contains(c.Skipped, s.Word) ||
			slices.ContainsFunc(c.Own, func(o Rule) bool { return o.Regex == s.Regex && strings.EqualFold(o.Word, s.Word) }) {
			continue
		}
		out = append(out, s)
	}
	return out
}
