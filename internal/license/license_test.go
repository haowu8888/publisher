package license

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fp = "mg:0123456789abcdef0123456789abcdef"

var t0 = time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)

// fakePass signs tokens like the real server and remembers the bound
// computers of one key.
type fakePass struct {
	priv    ed25519.PrivateKey
	key     string
	bound   map[string]bool
	trialAt time.Time
	revoked bool
	calls   []string
}

func (f *fakePass) sign(p map[string]any) string {
	raw, _ := json.Marshal(p)
	body := base64.RawURLEncoding.EncodeToString(raw)
	return body + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(f.priv, []byte(body)))
}

func (f *fakePass) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	json.NewDecoder(r.Body).Decode(&in)
	f.calls = append(f.calls, r.URL.Path)
	fail := func(status int, code, msg string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
	}
	ok := func(v any) { json.NewEncoder(w).Encode(v) }
	exp := t0.AddDate(1, 0, 0)
	licToken := func() string {
		return f.sign(map[string]any{"lic": f.key, "app": "publisher", "plan": "专业版", "fp": in["fingerprint"], "iat": t0, "exp": exp, "renewBefore": t0.AddDate(0, 0, 14)})
	}
	switch r.URL.Path {
	case "/api/license/trial":
		if f.trialAt.IsZero() {
			f.trialAt = t0
		}
		end := f.trialAt.AddDate(0, 0, 7)
		ok(map[string]any{"token": f.sign(map[string]any{"lic": nil, "app": in["app"], "plan": "trial", "fp": in["fingerprint"], "iat": t0, "exp": end, "renewBefore": end})})
	case "/api/license/activate":
		if in["key"] != f.key {
			fail(404, "LICENSE_NOT_FOUND", "授权码不存在")
			return
		}
		f.bound[in["fingerprint"]] = true
		ok(map[string]any{"token": licToken()})
	case "/api/license/refresh":
		if f.revoked || !f.bound[in["fingerprint"]] {
			fail(403, "DEVICE_REMOVED", "这台电脑已被解绑，请重新激活")
			return
		}
		ok(map[string]any{"token": licToken()})
	case "/api/license/deactivate":
		delete(f.bound, in["fingerprint"])
		ok(map[string]any{"ok": true})
	}
}

func setup(t *testing.T) (*fakePass, *httptest.Server, func(now *time.Time) *Manager) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	f := &fakePass{priv: priv, key: "PUB-AAAA-BBBB-CCCC-DDDD", bound: map[string]bool{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "license.json")
	open := func(now *time.Time) *Manager {
		m, err := Open(Options{Path: path, Server: srv.URL, App: "publisher", PublicKey: pub, Fingerprint: fp, DeviceName: "pc", Now: func() time.Time { return *now }})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	return f, srv, open
}

func TestTrialThenFree(t *testing.T) {
	_, _, open := setup(t)
	now := t0
	m := open(&now)
	if s := m.Status(); s.State != Free || s.Pro || s.TrialUsed {
		t.Fatalf("before trial: %+v", s)
	}
	s, err := m.Sync(context.Background())
	if err != nil || s.State != Trial || !s.Pro {
		t.Fatalf("trial: %+v %v", s, err)
	}
	now = t0.AddDate(0, 0, 8)
	// Reopened offline after the trial: free, and the page knows the trial was used.
	if s := open(&now).Status(); s.State != Free || s.Pro || !s.TrialUsed {
		t.Fatalf("after trial: %+v", s)
	}
}

func TestActivateRefreshDeactivate(t *testing.T) {
	f, _, open := setup(t)
	now := t0
	m := open(&now)
	if _, err := m.Activate(context.Background(), "pub-0000-0000-0000-0000"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("wrong key: %v", err)
	}
	s, err := m.Activate(context.Background(), " pub-aaaa-bbbb-cccc-dddd ")
	if err != nil || s.State != Licensed || s.Key != "PUB-AAAA-****-****-DDDD" {
		t.Fatalf("activate: %+v %v", s, err)
	}
	// Offline within 14 days still licensed; after it needs the server.
	now = t0.AddDate(0, 0, 13)
	if s := open(&now).Status(); s.State != Licensed {
		t.Fatalf("offline: %+v", s)
	}
	now = t0.AddDate(0, 0, 15)
	if s := open(&now).Status(); s.State != Free || s.Note == "" {
		t.Fatalf("stale: %+v", s)
	}
	// Unbound in the account center: the next refresh drops the license.
	delete(f.bound, fp)
	now = t0
	s, err = open(&now).Sync(context.Background())
	if err == nil || s.State == Licensed || !strings.Contains(s.Note, "解绑") {
		t.Fatalf("unbound: %+v %v", s, err)
	}
	if _, err := m.Activate(context.Background(), f.key); err != nil {
		t.Fatal(err)
	}
	s, err = m.Deactivate(context.Background())
	if err != nil || s.Key != "" || f.bound[fp] {
		t.Fatalf("deactivate: %+v %v", s, err)
	}
}

func TestForgedOrCopiedTokens(t *testing.T) {
	f, _, open := setup(t)
	now := t0
	m := open(&now)
	if _, err := m.Activate(context.Background(), f.key); err != nil {
		t.Fatal(err)
	}
	// Another computer's token, or one signed by someone else, is no license.
	other := f.sign(map[string]any{"lic": f.key, "app": "publisher", "plan": "专业版", "fp": "mg:other", "iat": t0, "exp": nil, "renewBefore": t0.AddDate(1, 0, 0)})
	m.f.Token = other
	if s := m.Status(); s.State == Licensed {
		t.Fatal("copied token accepted")
	}
	_, priv, _ := ed25519.GenerateKey(nil)
	forger := &fakePass{priv: priv}
	m.f.Token = forger.sign(map[string]any{"lic": f.key, "app": "publisher", "plan": "专业版", "fp": fp, "iat": t0, "exp": nil, "renewBefore": t0.AddDate(1, 0, 0)})
	if s := m.Status(); s.State == Licensed {
		t.Fatal("forged token accepted")
	}
	// A permanent license (exp null) from the real key is fine.
	m.f.Token = f.sign(map[string]any{"lic": f.key, "app": "publisher", "plan": "永久版", "fp": fp, "iat": t0, "exp": nil, "renewBefore": t0.AddDate(0, 0, 14)})
	if s := m.Status(); s.State != Licensed || s.Expires != nil {
		t.Fatalf("permanent: %+v", s)
	}
}
