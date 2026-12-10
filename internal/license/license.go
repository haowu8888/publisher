// Package license checks the app's Haowu 通行证 license: a token the
// server signs with Ed25519 for this computer, verified here with the
// public key built into the app, so it works offline until renewBefore.
//
// States: a license key activated on this computer (licensed), the 7-day
// trial the server gives each computer once (trial), or neither (free,
// which the app limits to a few platforms). The token file lives in the
// data folder; editing it breaks the signature, copying it to another
// computer breaks the fingerprint.
package license

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// States of Info.State.
const (
	Licensed = "licensed"
	Trial    = "trial"
	Free     = "free"
)

// Payload is what the server signs.
type Payload struct {
	Lic         string     `json:"lic"`
	App         string     `json:"app"`
	Plan        string     `json:"plan"`
	Fp          string     `json:"fp"`
	Iat         time.Time  `json:"iat"`
	Exp         *time.Time `json:"exp"`
	RenewBefore time.Time  `json:"renewBefore"`
}

// Info is the license state the app shows and gates features on.
type Info struct {
	State string `json:"state"`
	// Pro is a valid license or a running trial: every feature on.
	Pro  bool   `json:"pro"`
	Plan string `json:"plan"`
	// Key is the license key with the middle hidden.
	Key string `json:"key"`
	// Expires is when the license or trial ends; nil for a permanent
	// license (or no trial yet).
	Expires *time.Time `json:"expires"`
	// RenewBefore is when the app must reach the server again.
	RenewBefore *time.Time `json:"renewBefore"`
	// TrialUsed: this computer had its trial (so Free means it ended).
	TrialUsed bool `json:"trialUsed"`
	// Note explains a lost license or a failed check, for the settings page.
	Note string `json:"note"`
}

// file is what is saved in the data folder.
type file struct {
	Key   string `json:"key,omitempty"`
	Token string `json:"token,omitempty"`
	Trial string `json:"trial,omitempty"`
	Note  string `json:"note,omitempty"`
}

// Options configure a Manager.
type Options struct {
	Path      string // the token file
	Server    string // e.g. https://pass.haowu.fun
	App       string // the app id on the server
	PublicKey ed25519.PublicKey
	// Fingerprint identifies this computer; DeviceName is shown in the
	// user's account center.
	Fingerprint, DeviceName string
	Client                  *http.Client
	Now                     func() time.Time
}

// Manager holds this computer's license.
type Manager struct {
	opt Options
	mu  sync.Mutex
	f   file
}

// Open reads the token file (a missing one is fine).
func Open(opt Options) (*Manager, error) {
	if len(opt.PublicKey) != ed25519.PublicKeySize {
		return nil, errors.New("授权公钥不对")
	}
	if opt.Client == nil {
		opt.Client = &http.Client{Timeout: 15 * time.Second}
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	m := &Manager{opt: opt}
	data, err := os.ReadFile(opt.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(data) > 0 {
		// A broken file only loses the license until it is activated again.
		_ = json.Unmarshal(data, &m.f)
	}
	return m, nil
}

// Status is the current state, from the saved tokens alone.
func (m *Manager) Status() Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status()
}

func (m *Manager) status() Info {
	now := m.opt.Now()
	info := Info{State: Free, Key: mask(m.f.Key), Note: m.f.Note}
	if p, err := m.verify(m.f.Trial); err == nil {
		info.TrialUsed = true
		info.Expires = p.Exp
		if p.Exp != nil && now.Before(*p.Exp) {
			info.State, info.Pro, info.Plan = Trial, true, "试用"
		}
	}
	if m.f.Key == "" {
		return info
	}
	p, err := m.verify(m.f.Token)
	switch {
	case err != nil:
		if info.Note == "" {
			info.Note = "授权需要联网验证，请检查网络"
		}
	case p.Exp != nil && !now.Before(*p.Exp):
		info.Expires, info.Plan = p.Exp, p.Plan
		info.Note = "授权已于 " + p.Exp.Local().Format("2006-01-02") + " 到期，续费后会自动恢复"
	case !now.Before(p.RenewBefore):
		info.Plan = p.Plan
		info.Note = "已经很久没联网验证授权了，请联网后在设置里点「刷新」"
	default:
		renew := p.RenewBefore
		info.State, info.Pro, info.Plan, info.Expires, info.RenewBefore = Licensed, true, p.Plan, p.Exp, &renew
	}
	return info
}

// verify checks a token's signature, app and computer.
func (m *Manager) verify(token string) (Payload, error) {
	var p Payload
	body, sig, ok := strings.Cut(token, ".")
	if !ok {
		return p, errors.New("没有授权")
	}
	raw, err1 := base64.RawURLEncoding.DecodeString(body)
	s, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil || !ed25519.Verify(m.opt.PublicKey, []byte(body), s) {
		return p, errors.New("授权签名不对")
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	if p.App != m.opt.App || p.Fp != m.opt.Fingerprint {
		return p, errors.New("授权不是这台电脑的")
	}
	return p, nil
}

// Sync talks to the server: renews the license, or gets this computer's
// trial when it has neither. Network errors leave the saved state alone.
func (m *Manager) Sync(ctx context.Context) (Info, error) {
	m.mu.Lock()
	key, trial := m.f.Key, m.f.Trial
	m.mu.Unlock()
	var err error
	if trial == "" {
		err = m.fetchTrial(ctx)
	}
	if key != "" {
		err = errors.Join(err, m.refresh(ctx, key))
	}
	return m.Status(), err
}

func (m *Manager) fetchTrial(ctx context.Context) error {
	var out struct {
		Token string `json:"token"`
	}
	if err := m.post(ctx, "/api/license/trial", map[string]string{"app": m.opt.App, "fingerprint": m.opt.Fingerprint}, &out); err != nil {
		return err
	}
	return m.save(func(f *file) { f.Trial = out.Token })
}

func (m *Manager) refresh(ctx context.Context, key string) error {
	var out struct {
		Token string `json:"token"`
	}
	err := m.post(ctx, "/api/license/refresh", map[string]string{"key": key, "fingerprint": m.opt.Fingerprint}, &out)
	var se *ServerError
	switch {
	case err == nil:
		return m.save(func(f *file) { f.Token, f.Note = out.Token, "" })
	case errors.As(err, &se) && se.Status < 500 && se.Status != http.StatusTooManyRequests:
		// The server says no: unbound from this computer, revoked or the
		// key is gone. Keep the key so the page can say which one.
		return errors.Join(err, m.save(func(f *file) { f.Token, f.Note = "", se.Message }))
	default:
		return err
	}
}

// Activate binds key to this computer.
func (m *Manager) Activate(ctx context.Context, key string) (Info, error) {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return m.Status(), errors.New("请输入授权码")
	}
	var out struct {
		Token string `json:"token"`
	}
	body := map[string]string{"key": key, "fingerprint": m.opt.Fingerprint, "deviceName": m.opt.DeviceName, "app": m.opt.App}
	if err := m.post(ctx, "/api/license/activate", body, &out); err != nil {
		return m.Status(), err
	}
	if _, err := m.verify(out.Token); err != nil {
		return m.Status(), fmt.Errorf("服务器返回的授权校验不通过：%w", err)
	}
	err := m.save(func(f *file) { f.Key, f.Token, f.Note = key, out.Token, "" })
	return m.Status(), err
}

// Deactivate frees this computer's seat on the server and forgets the key.
func (m *Manager) Deactivate(ctx context.Context) (Info, error) {
	m.mu.Lock()
	key := m.f.Key
	m.mu.Unlock()
	if key == "" {
		return m.Status(), nil
	}
	err := m.post(ctx, "/api/license/deactivate", map[string]string{"key": key, "fingerprint": m.opt.Fingerprint}, nil)
	var se *ServerError
	// Already unbound or gone on the server: forget it here too.
	if err != nil && !(errors.As(err, &se) && se.Status < 500) {
		return m.Status(), err
	}
	err = m.save(func(f *file) { f.Key, f.Token, f.Note = "", "", "" })
	return m.Status(), err
}

func (m *Manager) save(change func(*file)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&m.f)
	data, err := json.MarshalIndent(m.f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.opt.Path), 0o755); err != nil {
		return err
	}
	tmp := m.opt.Path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.opt.Path)
}

// ServerError is the server's answer to a refused request.
type ServerError struct {
	Status        int
	Code, Message string
}

func (e *ServerError) Error() string { return e.Message }

func (m *Manager) post(ctx context.Context, path string, body any, out any) error {
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(m.opt.Server, "/")+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.opt.Client.Do(req)
	if err != nil {
		return fmt.Errorf("连不上授权服务器，请检查网络：%w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error.Message == "" {
			e.Error.Message = fmt.Sprintf("授权服务器返回 %d", resp.StatusCode)
		}
		return &ServerError{Status: resp.StatusCode, Code: e.Error.Code, Message: e.Error.Message}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// mask hides the middle of a license key: PUB-7KQM-****-****-H8RD.
func mask(key string) string {
	parts := strings.Split(key, "-")
	if len(parts) < 3 {
		return key
	}
	for i := 2; i < len(parts)-1; i++ {
		parts[i] = strings.Repeat("*", len(parts[i]))
	}
	return strings.Join(parts, "-")
}
