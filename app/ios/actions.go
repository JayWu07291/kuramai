package main

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo"
)

type app struct {
	win   *mygo.Window
	state screen.App
	about about
	auth  *auth.Client
	api   screen.API
	early []string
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

func (a *app) readAccounts() {
	if a.win == nil || a.state.Accounts.Loading {
		return
	}
	a.state.AccountsLoading()
	var acc screen.Accounts
	a.background(func(ctx context.Context) (err error) {
		acc, err = screen.ReadAccounts(ctx, a.api)
		return err
	}, func(err error) { a.state.AccountsRead(acc, err) })
}

func (a *app) logout() {
	a.state.AuthStarted()
	a.background(a.auth.Logout, a.state.LogoutFinished)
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
