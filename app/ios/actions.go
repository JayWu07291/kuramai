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

// app 是 iPhone APP：畫面狀態、登入套件和讀 Worker 的 API。
// a.state 只在 main thread 改：背景的網路工作用 a.background，結果經 win.Update 送回 main thread。
type app struct {
	win   *mygo.Window
	state screen.App
	about about
	auth  *auth.Client
	api   screen.API
	// early 是視窗建立前收到的網址（APP 被回呼網址冷啟動）。
	early []string
}

// background 在 goroutine 執行 work，再在 main thread 執行 done。
// 沒有視窗時（ui.NewTester 的測試）不執行：測試直接設定畫面狀態。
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

// login 註冊 client（第一次）並打開 Safari。登入在 callback 完成。
func (a *app) login() {
	a.state.AuthStarted()
	a.background(a.auth.Login, a.state.BrowserOpened)
}

// openURL 依網址的 host 分派 APP 收到的網址。目前只有 oauth（登入的回呼）。在 main thread 呼叫。
func (a *app) openURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	switch u.Host {
	case "oauth":
		// 已登入時的回呼是舊的（例如重複按了登入），state 必定不符，不處理。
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

// logout 刪除登入資料。畫面快取和佇列還沒有（同步套件的 ticket）。
func (a *app) logout() {
	a.state.AuthStarted()
	a.background(a.auth.Logout, a.state.LogoutFinished)
}

// mygoSecrets 把 mygo.Secrets 接到登入套件：mygo.ErrSecretNotFound 換成 auth.ErrNoSecret。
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
