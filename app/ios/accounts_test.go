package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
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

func TestSettingsTabShowsVersionAndBuild(t *testing.T) {
	a := offlineApp(t)
	a.about = about{version: "0.1.0", build: "12", channel: "test"}
	tt := tester(a)
	click(t, tt, "設定")
	wantTexts(t, tt, "版本 0.1.0（build 12）", "test")
}

func TestManyAccountsLeaveTheTabsInReach(t *testing.T) {
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	var many []rules.PaymentAccount
	for range 40 {
		many = append(many, rules.PaymentAccount{ID: screen.NewID(), Name: "帳戶", Currency: "TWD"})
	}
	a.state.AccountsRead(screen.AccountsData{PaymentAccounts: many}, nil)
	click(t, tester(a), "設定")
}
