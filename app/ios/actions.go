package main

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo"
)

type app struct {
	win   *mygo.Window
	state screen.App
	about about
	auth  *auth.Client
	sync  *syncer.Sync
	early []string

	dataDir string
}

func (a *app) background(work func(ctx context.Context) error, done func(err error)) {
	if a.win == nil || a.auth == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := work(ctx)
		a.win.Update(func() { done(err) })
	}()
}

func (a *app) send(sub syncer.Submission) {
	if a.win == nil {
		return
	}
	go func() {
		version, err := a.sync.Send(context.Background(), sub)
		a.win.Update(func() { a.entrySent(sub, version, err) })
	}()
}

func (a *app) login() {
	a.state.AuthStarted()
	a.background(a.auth.Login, a.state.BrowserOpened)
}

func (a *app) openURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	switch u.Host {
	case "oauth":
		if a.state.Phase == screen.PhaseReady {
			return
		}
		a.state.AuthStarted()
		a.background(func(ctx context.Context) error { return a.auth.HandleCallback(ctx, raw) }, a.state.LoginFinished)
	}
}

func (a *app) readHome() {
	month := a.state.Month
	a.state.HomeCached(a.sync.CachedMonth(month))
	if a.win == nil {
		return
	}
	a.state.HomeLoading()
	var m syncer.Month
	a.background(func(ctx context.Context) (err error) {
		m, err = a.sync.ReadMonth(ctx, month)
		return err
	}, func(err error) { a.state.HomeRead(month, m, err) })
}

func (a *app) readAccounts() {
	a.state.AccountsCached(a.sync.CachedAccounts())
	if a.win == nil {
		return
	}
	a.state.AccountsLoading()
	var acc syncer.Accounts
	a.background(func(ctx context.Context) (err error) {
		acc, err = a.sync.ReadAccounts(ctx)
		return err
	}, func(err error) { a.state.AccountsRead(acc, err) })
}

func (a *app) readEntrySettings() {
	a.state.EntrySettingsCached(a.sync.CachedSettings())
	if a.win == nil {
		return
	}
	a.state.EntrySettingsLoading()
	var s rules.Settings
	a.background(func(ctx context.Context) (err error) {
		s, err = a.sync.ReadSettings(ctx)
		return err
	}, func(err error) { a.state.EntrySettingsRead(s, err) })
}

func (a *app) saveEntry() {
	if sub, ok := a.state.EntrySave(time.Now(), a.savePreferences); ok {
		a.send(sub)
	}
}

func (a *app) deleteEntry() {
	if sub, ok := a.state.EntryDelete(); ok {
		a.send(sub)
	}
}

func (a *app) entrySent(sub syncer.Submission, version int, err error) {
	p, ok := a.state.EntrySent(sub.ID, version, err)
	if !ok {
		return
	}
	m, cached := a.sync.CachedMonth(a.state.Month)
	a.state.SentMonthCached(p, m, cached)
}

func (a *app) dropFailed(o *screen.Outgoing) {
	a.state.DropFailed(o)
	if o.Unconfirmed {
		a.rereadHome()
	}
}

func (a *app) savePreferences(p screen.Preferences) error { return p.Save(a.dataDir) }

func (a *app) rereadHome() {
	a.sync.ExpireCache()
	a.readHome()
}

func (a *app) rereadAccounts() {
	a.sync.ExpireCache()
	a.readAccounts()
}

func (a *app) reopen() {
	a.sync.ExpireCache()
	a.win.Update(func() { a.state.Reopen(a.sync.Today()) })
}

func (a *app) logout() {
	a.state.AuthStarted()
	a.background(a.endLogin, a.state.LogoutFinished)
}

func (a *app) endLogin(ctx context.Context) error {
	if err := a.auth.Logout(ctx); err != nil {
		return err
	}
	return a.sync.ClearCache()
}

func (a *app) toggleBalance() {
	a.state.ToggleBalance(a.savePreferences)
}

type mygoSecrets struct{}

func (mygoSecrets) Get(key string) ([]byte, error) {
	b, err := mygo.Secrets.Get(key)
	return b, secretErr(err)
}

func (mygoSecrets) Set(key string, v []byte) error { return mygo.Secrets.Set(key, v) }

func (mygoSecrets) Delete(key string) error { return secretErr(mygo.Secrets.Delete(key)) }

func secretErr(err error) error {
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return auth.ErrNoSecret
	}
	return err
}
