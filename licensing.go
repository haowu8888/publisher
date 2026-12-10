package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"

	"publisher/internal/license"
)

// The license server (Haowu 通行证) and its public key; the private key
// never leaves the server.
const (
	licenseServer = "https://pass.haowu.fun"
	licenseApp    = "publisher"
	licensePubKey = "ptBKcvXO5pchaJk4N8EOviH2vV01jM2Wwcu7YoON8dQ="
	// licenseShop is where licenses are bought and devices unbound.
	licenseShop = licenseServer + "/#shop"
)

// licenseSyncEvery renews the license (it works offline for 14 days).
const licenseSyncEvery = 6 * time.Hour

// LicenseChanged is broadcast whenever the license state changes.
var LicenseChanged = mygo.NewEvent[LicenseInfo]("licenseChanged")

// LicenseInfo is the license state for the page: the lock screen when the
// app may not be used, and the settings page's 授权 section.
type LicenseInfo struct {
	license.Info
	ShopURL     string `json:"shopURL"`
	Fingerprint string `json:"fingerprint"`
}

// License is the 授权 service: the app may be used with a license or
// during the trial, not otherwise.
type License struct {
	mgr *license.Manager
	fp  string
	// err is why the license cannot be checked on this computer at all.
	err error
}

func newLicense(path string) *License {
	l := &License{}
	pub, _ := base64.StdEncoding.DecodeString(licensePubKey)
	fp, err := license.Fingerprint()
	if err != nil {
		l.err = fmt.Errorf("读不到这台电脑的标识，无法验证授权：%w", err)
		return l
	}
	l.fp = fp
	l.mgr, l.err = license.Open(license.Options{
		Path: path, Server: licenseServer, App: licenseApp, PublicKey: ed25519.PublicKey(pub),
		Fingerprint: fp, DeviceName: license.DeviceName(),
	})
	return l
}

func (l *License) status() license.Info {
	if l.mgr == nil {
		return license.Info{State: license.Free, Note: l.err.Error()}
	}
	return l.mgr.Status()
}

// Get returns the license state.
func (l *License) Get() LicenseInfo {
	return LicenseInfo{Info: l.status(), ShopURL: licenseShop, Fingerprint: l.fp}
}

func (l *License) changed() LicenseInfo {
	info := l.Get()
	LicenseChanged.Broadcast(info)
	return info
}

// Activate binds a license key to this computer.
func (l *License) Activate(ctx context.Context, key string) (LicenseInfo, error) {
	if l.mgr == nil {
		return l.Get(), l.err
	}
	_, err := l.mgr.Activate(ctx, key)
	return l.changed(), err
}

// Deactivate frees this computer's seat so the key can go on another one.
func (l *License) Deactivate(ctx context.Context) (LicenseInfo, error) {
	if l.mgr == nil {
		return l.Get(), l.err
	}
	_, err := l.mgr.Deactivate(ctx)
	return l.changed(), err
}

// Refresh asks the server again now (renewal, or the trial).
func (l *License) Refresh(ctx context.Context) (LicenseInfo, error) {
	if l.mgr == nil {
		return l.Get(), l.err
	}
	_, err := l.mgr.Sync(ctx)
	return l.changed(), err
}

// OpenShop opens the account center, where licenses are bought and
// computers unbound, in the system browser.
func (l *License) OpenShop() error { return mygo.Shell.OpenExternal(licenseShop) }

// watch renews the license (or gets the trial) at start and every few
// hours, and tells the page when the state changes, as when the trial
// ends while the app runs; offline is fine until the token's renewBefore.
func (l *License) watch() {
	if l.mgr == nil {
		return
	}
	last := l.mgr.Status()
	var synced time.Time
	for {
		if time.Since(synced) >= licenseSyncEvery {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			if _, err := l.mgr.Sync(ctx); err != nil {
				log.Println("license:", err)
			} else {
				synced = time.Now()
			}
			cancel()
		}
		now := l.mgr.Status()
		if now.State != last.State || now.Note != last.Note || !sameTime(now.Expires, last.Expires) {
			l.changed()
		}
		last = now
		time.Sleep(time.Minute)
	}
}

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// allowed refuses publishing when the app is not licensed: the page shows
// the lock screen then, this keeps tasks queued earlier or by the
// schedule from running.
func (l *License) allowed() error {
	if l.status().Pro {
		return nil
	}
	return errors.New("Publisher 还没有授权（试用已结束），请在授权界面输入授权码，或到 Haowu 通行证购买")
}
