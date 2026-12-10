package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func TestForeignAccountShowsItsOriginalCurrencyBalance(t *testing.T) {
	a := offlineApp(t)
	a.state.Open(screen.TabAccounts)
	a.state.Accounts = screen.Accounts{Ready: true, Active: []screen.AccountRow{
		{ID: "esun", Name: "玉山", Balance: "$-14,500"},
		{ID: "cash-jpy", Name: "現金（JPY）", Balance: "$14,210", Orig: "¥49,000"},
	}}
	wantTexts(t, tester(a), "玉山", "$-14,500", "現金（JPY）", "$14,210", "¥49,000")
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
	var many []view.AccountSummary
	for range 40 {
		many = append(many, view.AccountSummary{Account: rules.PaymentAccount{ID: screen.NewID(), Name: "帳戶", Currency: "TWD"}})
	}
	a.state.SetAccounts(view.AccountsData{CashAndBank: many})
	click(t, tester(a), "設定")
}
