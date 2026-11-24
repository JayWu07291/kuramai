package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

type keypad interface{ Press(rules.CalcKey) }

func typeAmount(f keypad, keys string) {
	f.Press(rules.KeyClear)
	for _, k := range keys {
		f.Press(rules.CalcKey(string(k)))
	}
}

func typeOpening(f *screen.OpeningForm, orig, cost string) {
	f.CostActive = false
	typeAmount(f, orig)
	f.CostActive = true
	typeAmount(f, cost)
}

func TestAForeignOpeningBalanceIgnoresALeadingMinus(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenOpening("cash-jpy")
	typeOpening(a.OpeningForm, "−10000", "−2900")
	got := savedOpening(t, a).(rules.NewTransaction).Entry.(rules.OpeningBalance)
	if got.OrigAmount != 10_000_000 || got.Amount != 2_900_000 {
		t.Errorf("期初餘額 %+v，要 JPY 10,000 和台幣成本 2,900", got)
	}
}

func TestACashCountIgnoresALeadingMinus(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "−800")
	if a.CashCount.Actual.Expr != "800" {
		t.Errorf("實際金額 %q，要 800", a.CashCount.Actual.Expr)
	}
}

func TestACashCountAmountIsTypedOnTheCalculator(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "500+300")
	sub, ok := a.CashCountSave(noon())
	if !ok {
		t.Fatalf("不能儲存盤點：%s", a.CashCount.Change.Error)
	}
	if got := sub.Changes[0].(rules.NewTransaction).Entry.(rules.CashCount).ActualAmount; got != 800_000 {
		t.Errorf("實際金額 %d，要 800000", got)
	}
}

func TestAnUnfinishedCashCountAmountIsNotTried(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "800+")
	if trial, ok := a.CashCountWanted(); ok {
		t.Errorf("算式還沒結束就試算 %+v", trial)
	}
}

func TestAReadNegativeOpeningBalanceIsPrefilledWithAMinus(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.AccountsRead(syncer.Accounts{
		PaymentAccounts: []rules.PaymentAccount{{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true}},
		Openings:        map[string]syncer.Opening{"cash": {Date: "2026-11-01", Amount: -500_000, Version: 2}},
	}, nil)
	a.OpenOpening("cash")
	if got := a.OpeningForm.Amount.Expr; got != "−500" {
		t.Errorf("預先填入 %q，要 −500", got)
	}
}

func TestASuccessfulChangeClosesOnlyTheFormThatSentIt(t *testing.T) {
	s, _ := workerSync(t)
	a := newApp(screen.Preferences{})
	a.AccountsRead(s.ReadAccounts(t.Context()))
	a.OpenAccountForm("esun")
	sub, ok := a.AccountArchive(true)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "800")
	if !a.ChangeSending() {
		t.Fatal("封存沒有在送出中")
	}
	sendAccountChange(t, a, s, sub, ok)
	if a.AccountForm != nil {
		t.Error("封存送出成功後，帳戶表單沒有關閉")
	}
	if a.CashCount == nil || a.CashCount.Actual.Expr != "800" {
		t.Errorf("封存送出成功後，盤點表單是 %+v，要保留 800", a.CashCount)
	}
}

func TestAFailedChangeShowsItsErrorOnlyOnTheFormThatSentIt(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenAccountForm("esun")
	sub, _ := a.AccountArchive(true)
	a.OpenCashCount("cash")
	a.ChangeSent(sub.ID, errors.New("連不上"))
	if a.AccountForm.Change.Error == "" {
		t.Error("帳戶表單沒有顯示錯誤")
	}
	if c := a.CashCount.Change; c.Error != "" || c.State != screen.ChangeEditing {
		t.Errorf("盤點表單是 %+v，要沒有錯誤", c)
	}
}
