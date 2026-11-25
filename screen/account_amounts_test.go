package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

type keypad interface{ Press(screen.CalcKey) }

func typeAmount(f keypad, keys string) {
	f.Press(screen.KeyClear)
	for _, k := range keys {
		f.Press(screen.CalcKey(string(k)))
	}
}

func typeOpening(f *screen.OpeningForm, orig, cost string) {
	f.CostActive = false
	typeAmount(f, orig)
	f.CostActive = true
	typeAmount(f, cost)
}

func TestACashCountAmountIsTypedOnTheCalculator(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "500+300=")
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

func TestAReadNegativeOpeningBalanceIsPrefilledAsANegativeNumber(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.AccountsRead(syncer.Accounts{
		PaymentAccounts: []rules.PaymentAccount{{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true}},
		Openings:        map[string]syncer.Opening{"cash": {Date: "2026-11-01", Amount: -500_000, Version: 2}},
	}, nil)
	a.OpenOpening("cash")
	if got := a.OpeningForm.Amount.Display(); got != "-500" {
		t.Errorf("預先填入 %q，要 -500", got)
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
	if a.CashCount == nil || a.CashCount.Actual.Display() != "800" {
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

func TestAForeignOpeningBalanceNeedsItsTWDCost(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenOpening("cash-jpy")
	a.OpeningForm.CostActive = false
	typeAmount(a.OpeningForm, "10000")
	if _, ok := a.OpeningSave(noon()); ok {
		t.Fatal("沒有輸入台幣成本就儲存了")
	}
	if got := a.OpeningForm.Change.Error; got != "請輸入期初的台幣成本" {
		t.Errorf("錯誤 %q，要「請輸入期初的台幣成本」", got)
	}
}
