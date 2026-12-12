package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func TestAccountsAreListedInGroupsWithoutATotal(t *testing.T) {
	a, tt := accountsShown(t)
	wantTexts(t, tt, "現金和銀行", "外幣", "電子票證", "Suica", "投資", "現金", "$-500", "玉山", "現金（JPY）", "¥50,000", "元大證券", "成本", "交割帳戶 玉山")
	noTexts(t, tt, "總資產")
	a.state.SetTodayRate("JPY", 0.2)
	tt.Frame()
	wantTexts(t, tt, "約 NT$10,000")
}

func TestArchivedAccountsOpenOnTheirOwnPage(t *testing.T) {
	_, tt := accountsShown(t)
	noTexts(t, tt, "舊帳戶")
	tap(t, tt, "已封存，1")
	wantTexts(t, tt, "舊帳戶")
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
