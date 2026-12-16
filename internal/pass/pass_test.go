package pass

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fake is the pass's ops API as agreed (A2).
func fake(t *testing.T, got *[]string) *httptest.Server {
	codes := map[string]Promo{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":"unauthorized","message":"令牌无效"}}`))
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		*got = append(*got, r.Method+" "+r.URL.Path+" "+string(b))
		switch r.Method + " " + r.URL.Path {
		case "POST /api/ops/promos":
			code := body["code"].(string)
			k := strings.ToLower(code)
			if _, ok := codes[k]; !ok {
				codes[k] = Promo{Code: code, Channel: body["channel"].(string), Active: true}
			}
			json.NewEncoder(w).Encode(map[string]any{"promo": codes[k]})
		case "GET /api/ops/promos":
			items := []Promo{}
			for _, p := range codes {
				p.Uses = 3
				items = append(items, p)
			}
			json.NewEncoder(w).Encode(map[string]any{"items": items})
		case "POST /api/ops/bad":
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"code":"bad","message":"请求不对"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestPromos(t *testing.T) {
	var got []string
	srv := fake(t, &got)
	defer srv.Close()
	c := Client{Base: srv.URL + "/", Token: "tok"}
	ctx := context.Background()
	if p, err := c.CreatePromo(ctx, "XHS", "xhs", "小红书引流"); err != nil || p.Code != "XHS" || !p.Active {
		t.Fatalf("create = %+v %v", p, err)
	}
	if p, _ := c.CreatePromo(ctx, "xhs", "other", ""); p.Channel != "xhs" {
		t.Fatalf("second create changed it: %+v", p)
	}
	if got[0] != `POST /api/ops/promos {"channel":"xhs","code":"XHS","note":"小红书引流"}` {
		t.Fatalf("request = %s", got[0])
	}
	items, err := c.Promos(ctx)
	if err != nil || len(items) != 1 || items[0].Uses != 3 {
		t.Fatalf("list = %+v %v", items, err)
	}
	if _, err := (Client{Base: srv.URL, Token: "bad"}).Promos(ctx); err == nil || !strings.Contains(err.Error(), "运维令牌") {
		t.Fatalf("bad token = %v", err)
	}
	if _, err := (Client{Base: srv.URL}).Promos(ctx); err != ErrNoToken {
		t.Fatalf("no token = %v", err)
	}
	if err := c.call(ctx, "POST", "/api/ops/bad", map[string]string{}, nil); err == nil || err.Error() != "通行证：请求不对" {
		t.Fatalf("error = %v", err)
	}
}
