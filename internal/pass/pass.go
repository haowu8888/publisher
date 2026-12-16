// Package pass calls the Haowu pass's ops API (/api/ops/*) with the ops
// token (运维令牌) the pass's admin page makes: the promo codes the
// platforms' lines name (A2).
package pass

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is the pass at Base, with the ops token.
type Client struct {
	Base  string
	Token string
	// HTTP is the client used, http.DefaultClient when nil.
	HTTP *http.Client
}

// Promo is a promo code at the pass.
type Promo struct {
	Code    string `json:"code"`
	Channel string `json:"channel"`
	Uses    int    `json:"uses"`
	Active  bool   `json:"active"`
}

// ErrNoToken is a client without a token.
var ErrNoToken = errors.New("还没填通行证运维令牌（设置 → 引流）")

const timeout = 20 * time.Second

func (c Client) call(ctx context.Context, method, path string, in, out any) error {
	if strings.TrimSpace(c.Token) == "" {
		return ErrNoToken
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Token))
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("连不上通行证：%w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(data, &e)
		switch {
		case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
			return errors.New("通行证不认这个运维令牌（在通行证后台「运维令牌」重新生成后填到设置里）")
		case res.StatusCode == http.StatusNotFound && e.Error.Message == "":
			return errors.New("通行证上没有这个接口（通行证还没更新到带运维接口的版本？）")
		case e.Error.Message != "":
			return fmt.Errorf("通行证：%s", e.Error.Message)
		}
		return fmt.Errorf("通行证返回 %d：%s", res.StatusCode, cut(string(data), 160))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("通行证返回的不是 JSON：%s", cut(string(data), 160))
	}
	return nil
}

// CreatePromo makes the code for channel, or returns the one there is:
// the pass matches codes ignoring case and leaves an existing one alone.
func (c Client) CreatePromo(ctx context.Context, code, channel, note string) (Promo, error) {
	var out struct {
		Promo Promo `json:"promo"`
	}
	err := c.call(ctx, http.MethodPost, "/api/ops/promos", map[string]string{"code": code, "channel": channel, "note": note}, &out)
	return out.Promo, err
}

// Promos lists the codes at the pass.
func (c Client) Promos(ctx context.Context) ([]Promo, error) {
	var out struct {
		Items []Promo `json:"items"`
	}
	err := c.call(ctx, http.MethodGet, "/api/ops/promos", nil, &out)
	if out.Items == nil {
		out.Items = []Promo{}
	}
	return out.Items, err
}

func cut(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}
