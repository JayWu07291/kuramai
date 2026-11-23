package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo/ui"
)

const today = "2026-11-12"

func noon() time.Time { return time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC) }

func newApp(t *testing.T, worker, cacheDir, dataDir string) *app {
	t.Helper()
	return &app{
		state:   screen.New(true, true, today, screen.LoadPreferences(dataDir)),
		sync:    syncer.New(syncer.Config{BaseURL: worker, HTTP: http.DefaultClient, CacheDir: cacheDir, Now: noon, Sleep: func(context.Context, time.Duration) error { return nil }, Actor: "iphone"}),
		dataDir: dataDir,
	}
}

func accountsApp(t *testing.T, worker string) *app {
	t.Helper()
	a := newApp(t, worker, t.TempDir(), t.TempDir())
	a.state.Open(screen.TabAccounts)
	acc, err := a.sync.ReadAccounts(t.Context())
	a.state.AccountsRead(acc, err)
	return a
}

func TestForeignAccountShowsItsOriginalCurrencyBalance(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	tt := ui.NewTester(a.view, 402, 874)
	for _, want := range []string{"現金（JPY）", "TWD 14,210", "JPY 49,000"} {
		if !tt.HasText(want) {
			t.Errorf("沒有 %q：texts %q", want, tt.Texts())
		}
	}
}

func TestHomeCurrencyAccountShowsOnlyItsBalance(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	tt := ui.NewTester(a.view, 402, 874)
	for _, want := range []string{"玉山", "TWD -14,500", "現金", "TWD 0"} {
		if !tt.HasText(want) {
			t.Errorf("沒有 %q：texts %q", want, tt.Texts())
		}
	}
}

func TestAnAccountWithoutAReadBalanceShowsADash(t *testing.T) {
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	a.state.Open(screen.TabAccounts)
	a.state.AccountsRead(syncer.Accounts{PaymentAccounts: []rules.PaymentAccount{{ID: "new", Name: "新帳戶", Currency: "TWD"}}}, nil)
	tt := ui.NewTester(a.view, 402, 874)
	if !tt.HasText("—") || tt.HasText("TWD 0") {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestRejectedWorkerReadShowsLoginRequired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	a := accountsApp(t, srv.URL)

	tt := ui.NewTester(a.view, 402, 874)
	if !tt.HasText("需要重新登入") {
		t.Errorf("texts %q", tt.Texts())
	}
	if _, ok := tt.Find("用瀏覽器登入"); !ok {
		t.Error("沒有登入的按鈕")
	}
}

func TestFirstLaunchShowsLoginWithoutLoginRequired(t *testing.T) {
	a := &app{state: screen.New(false, true, today, screen.Preferences{})}
	tt := ui.NewTester(a.view, 402, 874)
	if _, ok := tt.Find("用瀏覽器登入"); !ok {
		t.Errorf("沒有登入的按鈕：texts %q", tt.Texts())
	}
	if tt.HasText("需要重新登入") {
		t.Error("第一次打開就顯示「需要重新登入」")
	}
}

func TestSettingsTabShowsVersionAndLogout(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.about = about{version: "0.1.0", build: "12"}
	tt := ui.NewTester(a.view, 402, 874)
	if err := tt.Click("設定"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("版本 0.1.0（build 12）") {
		t.Errorf("texts %q", tt.Texts())
	}
	if _, ok := tt.Find("登出"); !ok {
		t.Error("沒有「登出」")
	}
}

func TestAccountsReadThatEndsAfterLogoutKeepsTheLoginScreen(t *testing.T) {
	a := &app{state: screen.New(true, true, today, screen.Preferences{})}
	a.state.AccountsLoading()
	a.state.AuthStarted()
	a.state.LogoutFinished(nil)
	a.state.AccountsRead(syncer.Accounts{}, auth.ErrLoginRequired)

	tt := ui.NewTester(a.view, 402, 874)
	if tt.HasText("需要重新登入") {
		t.Error("登出後顯示「需要重新登入」")
	}
}

func TestManyAccountsLeaveTheTabsInReach(t *testing.T) {
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	a.state.Open(screen.TabAccounts)
	var many []rules.PaymentAccount
	for range 40 {
		many = append(many, rules.PaymentAccount{ID: syncer.NewID(), Name: "帳戶", Currency: "TWD"})
	}
	a.state.AccountsRead(syncer.Accounts{PaymentAccounts: many}, nil)
	click(t, ui.NewTester(a.view, 402, 874), "設定")
}
