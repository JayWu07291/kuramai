package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func TestForeignAccountShowsItsOriginalCurrencyBalance(t *testing.T) {
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	a.state.Accounts.Loaded = true
	a.state.Accounts.Content = screen.Accounts{Active: []screen.AccountRow{
		{ID: "esun", Name: "玉山", Balance: "TWD -14,500"},
		{ID: "cash-jpy", Name: "現金（JPY）", Balance: "TWD 14,210", Orig: "JPY 49,000"},
	}}
	wantTexts(t, tester(a), "玉山", "TWD -14,500", "現金（JPY）", "TWD 14,210", "JPY 49,000")
}

func TestRejectedWorkerReadShowsLoginRequired(t *testing.T) {
	a := offlineApp(t)
	a.state.Phase = screen.PhaseRelogin
	tt := tester(a)
	wantTexts(t, tt, "需要重新登入")
	if _, ok := tt.Find("用瀏覽器登入"); !ok {
		t.Error("沒有登入的按鈕")
	}
}

func TestFirstLaunchShowsLoginWithoutLoginRequired(t *testing.T) {
	a := &app{state: screen.New(false, true, today, screen.Preferences{})}
	tt := tester(a)
	if _, ok := tt.Find("用瀏覽器登入"); !ok {
		t.Errorf("沒有登入的按鈕：texts %q", tt.Texts())
	}
	noTexts(t, tt, "需要重新登入")
}

func TestSettingsTabShowsVersionAndLogout(t *testing.T) {
	a := offlineApp(t)
	a.about = about{version: "0.1.0", build: "12"}
	tt := tester(a)
	click(t, tt, "設定")
	wantTexts(t, tt, "版本 0.1.0（build 12）")
	if _, ok := tt.Find("登出"); !ok {
		t.Error("沒有「登出」")
	}
}

func TestManyAccountsLeaveTheTabsInReach(t *testing.T) {
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	var many []rules.PaymentAccount
	for range 40 {
		many = append(many, rules.PaymentAccount{ID: syncer.NewID(), Name: "帳戶", Currency: "TWD"})
	}
	a.state.AccountsRead(syncer.Accounts{PaymentAccounts: many}, nil)
	click(t, tester(a), "設定")
}
