package main

import (
	"slices"

	"publisher/internal/platforms"
	"publisher/internal/store"
	"publisher/internal/wording"
)

// Words is the 违禁词 tab of the 选题 page: the user's own words platforms
// forbid or hold back, the built-in ones (each can be turned off), the
// words suggested once, and a box to try a text. What is saved takes
// effect at once, for every check (wording.Configure).
type Words struct {
	store *store.Store
}

// WordsInfo is what the tab shows.
type WordsInfo struct {
	Config    wording.Config    `json:"config"`
	Builtin   []wording.Builtin `json:"builtin"`
	Suggested []wording.Rule    `json:"suggested"`
	Kinds     []string          `json:"kinds"`
	Platforms []WordsPlatform   `json:"platforms"`
}

// WordsPlatform is a platform a word can be limited to.
type WordsPlatform struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// WordsTry is what a text has by the words being edited; Error names the
// rules that cannot be used.
type WordsTry struct {
	Hits  []wording.Hit `json:"hits"`
	Error string        `json:"error,omitempty"`
}

// wordPlatforms are the platforms the words matter on: not YouTube.
func wordPlatforms() []WordsPlatform {
	var out []WordsPlatform
	for _, p := range platforms.All {
		if !slices.Contains(wording.Foreign, p.ID) {
			out = append(out, WordsPlatform{p.ID, p.Name})
		}
	}
	return out
}

func wordPlatformIDs() []string {
	var ids []string
	for _, p := range wordPlatforms() {
		ids = append(ids, p.ID)
	}
	return ids
}

// Info returns the words.
func (x *Words) Info() WordsInfo {
	c := x.store.Settings().Wording
	return WordsInfo{Config: c, Builtin: wording.Builtins(), Suggested: wording.Suggestions(c), Kinds: wording.Kinds(), Platforms: wordPlatforms()}
}

// Save checks and stores the words and uses them from now on. A bad
// regular expression is an error naming its row, and nothing changes.
func (x *Words) Save(c wording.Config) (WordsInfo, error) {
	c, err := wording.Clean(c, wordPlatformIDs())
	if err != nil {
		return WordsInfo{}, err
	}
	if _, err := x.store.UpdateSettings(func(s *store.Settings) { s.Wording = c }); err != nil {
		return WordsInfo{}, err
	}
	wording.Configure(c)
	return x.Info(), nil
}

// Try checks t by the words being edited, saved or not.
func (x *Words) Try(c wording.Config, t wording.Text) WordsTry {
	ch, err := wording.Compile(c)
	out := WordsTry{Hits: ch.Check(t)}
	if out.Hits == nil {
		out.Hits = []wording.Hit{}
	}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}
