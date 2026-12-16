package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"publisher/internal/pass"
	"publisher/internal/platforms"
	"publisher/internal/promo"
	"publisher/internal/store"
)

// Promo is the settings page's 引流 section beyond what Settings saves:
// making the platforms' codes at the pass and reading how often each was
// used. The line itself goes in as tasks run (promoLine).
type Promo struct {
	store *store.Store
}

// PromoDefaults are what the 引流 section starts from: the built-in lines
// and each platform's channel and default code.
type PromoDefaults struct {
	Video     []string        `json:"video"`
	Article   []string        `json:"article"`
	Off       []string        `json:"off"`
	PassURL   string          `json:"passUrl"`
	Platforms []PromoPlatform `json:"platforms"`
}

// PromoPlatform is a platform's channel and default code.
type PromoPlatform struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Channel string `json:"channel"`
	Code    string `json:"code"`
}

func promoDefaults() PromoDefaults {
	d := PromoDefaults{Video: promo.DefaultVideo, Article: promo.DefaultArticle, Off: promo.DefaultOff, PassURL: promo.DefaultPass}
	for _, p := range platforms.All {
		d.Platforms = append(d.Platforms, PromoPlatform{p.ID, p.Name, promo.Channel(p.ID), promo.DefaultCode(p.ID)})
	}
	return d
}

// promoLine adds the promo line to a task's copy of its material (see
// queue.Promo), each publish taking the next line in turn.
func promoLine(s *store.Store) func(m store.Material, platform string) (store.Material, string) {
	return func(m store.Material, platform string) (store.Material, string) {
		cfg := s.Settings().Promo
		p := platforms.Get(platform)
		if p == nil || !promo.Enabled(cfg, platform) {
			return m, ""
		}
		return promo.Apply(cfg, m, p, s.NextPromoTurn())
	}
}

// passClient is the pass of the settings, with its ops token.
func passClient(s *store.Store) pass.Client {
	cfg := s.Settings().Promo
	return pass.Client{Base: promo.PassURL(cfg), Token: cfg.PassToken}
}

// PromoCode is a platform's code and how the pass knows it.
type PromoCode struct {
	Platform string `json:"platform"`
	Name     string `json:"name"`
	Code     string `json:"code"`
	Channel  string `json:"channel"`
	// Found is whether the pass has the code; Uses how often it was
	// redeemed, Active whether it still can be; Error why making it
	// failed.
	Found  bool   `json:"found"`
	Uses   int    `json:"uses"`
	Active bool   `json:"active"`
	Error  string `json:"error,omitempty"`
}

// promoPlatforms are the platforms that carry the line.
func (x *Promo) promoPlatforms() []*platforms.Platform {
	cfg := x.store.Settings().Promo
	var out []*platforms.Platform
	for _, p := range platforms.All {
		if !slices.Contains(promo.Off(cfg), p.ID) {
			out = append(out, p)
		}
	}
	return out
}

// CreateCodes makes the codes of the platforms that carry the line at
// the pass (an existing code is left as it is, so this can be pressed
// again), then reads how often each was used.
func (x *Promo) CreateCodes(ctx context.Context) ([]PromoCode, error) {
	c := passClient(x.store)
	cfg := x.store.Settings().Promo
	list := x.promoPlatforms()
	if len(list) == 0 {
		return nil, errors.New("没有开着引流语的平台")
	}
	failed := map[string]string{}
	for _, p := range list {
		code := promo.Code(cfg, p.ID)
		if _, err := c.CreatePromo(ctx, code, promo.Channel(p.ID), p.Name+"引流"); err != nil {
			if errors.Is(err, pass.ErrNoToken) || strings.Contains(err.Error(), "运维令牌") || strings.Contains(err.Error(), "连不上") {
				return nil, err
			}
			failed[p.ID] = err.Error()
		}
	}
	codes, err := x.Codes(ctx)
	for i := range codes {
		if e, ok := failed[codes[i].Platform]; ok {
			codes[i].Error = e
		}
	}
	return codes, err
}

// Codes reads how often each platform's code was used at the pass.
func (x *Promo) Codes(ctx context.Context) ([]PromoCode, error) {
	items, err := passClient(x.store).Promos(ctx)
	if err != nil {
		return nil, err
	}
	return matchCodes(x.store.Settings().Promo, x.promoPlatforms(), items), nil
}

// matchCodes pairs the platforms' codes with the pass's, ignoring case as
// the pass does.
func matchCodes(cfg store.Promo, list []*platforms.Platform, items []pass.Promo) []PromoCode {
	out := []PromoCode{}
	for _, p := range list {
		pc := PromoCode{Platform: p.ID, Name: p.Name, Code: promo.Code(cfg, p.ID), Channel: promo.Channel(p.ID)}
		for _, it := range items {
			if strings.EqualFold(it.Code, pc.Code) {
				pc.Found, pc.Uses, pc.Active = true, it.Uses, it.Active
				if it.Channel != "" && it.Channel != pc.Channel {
					pc.Error = fmt.Sprintf("通行证上这个口令记在渠道 %s 名下", it.Channel)
				}
			}
		}
		out = append(out, pc)
	}
	return out
}

// ClearToken forgets the pass's ops token.
func (x *Promo) ClearToken() error {
	st := x.store.Settings()
	st.Promo.PassToken = ""
	return x.store.SetSettings(st)
}
