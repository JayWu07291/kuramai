package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

type keypad interface{ Press(screen.CalcKey) }

func typeAmount(f keypad, keys string) {
	f.Press(screen.KeyClear)
	for _, k := range keys {
		f.Press(screen.CalcKey(string(k)))
	}
}

func TestACashCountAmountIsTypedOnTheCalculator(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "500+300=")
	sub, ok := a.CashCountSave(noon())
	if !ok {
		t.Fatalf("不能儲存盤點：%s", a.AccountsState.CashCount.Get().Change.Get().Error)
	}
	if got := sub.Changes[0].(rules.NewTransaction).Entry.(rules.CashCount).ActualAmount; got != 800_000 {
		t.Errorf("實際金額 %d，要 800000", got)
	}
}

func TestAnUnfinishedCashCountAmountHasNoDifference(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 900_000}, nil)
	typeAmount(a.AccountsState.CashCount.Get(), "800+")
	if got := a.AccountsState.CashCount.Get().Difference(); got != screen.Unknown {
		t.Errorf("算式還沒結束，差額 %q，要「—」", got)
	}
}

func TestAReadNegativeOpeningBalanceIsPrefilledAsANegativeNumber(t *testing.T) {
	a := newApp(screen.Preferences{})
	summary := view.AccountSummary{Account: rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash}, OpeningDate: "2026-11-01"}
	a.SetAccounts(view.AccountsData{CashAndBank: []view.AccountSummary{summary}})
	opening := stored(t, rules.OpeningTxID("cash"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: -500_000})
	a.SetAccountDetail(view.AccountDetailData{Summary: summary, OpeningRow: &view.TransactionView{Row: opening}})
	a.OpenOpening("cash")
	if got := a.AccountsState.OpeningForm.Get().Amount.Display(); got != "-500" {
		t.Errorf("預先填入 %q，要 -500", got)
	}
}

func TestASuccessfulChangeClosesOnlyTheFormThatSentIt(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("esun")
	sub, ok := a.AccountArchive(true)
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "800")
	if !ok || !a.ChangeSending() {
		t.Fatal("封存沒有在送出中")
	}
	a.ChangeSent(sub.ID, nil)
	if a.AccountsState.AccountForm.Get() != nil {
		t.Error("封存送出成功後，帳戶表單沒有關閉")
	}
	if a.AccountsState.CashCount.Get() == nil || a.AccountsState.CashCount.Get().Actual.Display() != "800" {
		t.Errorf("封存送出成功後，盤點表單是 %+v，要保留 800", a.AccountsState.CashCount.Get())
	}
}

func TestAFailedChangeShowsItsErrorOnlyOnTheFormThatSentIt(t *testing.T) {
	a := accountsApp(t)
	a.OpenAccountForm("esun")
	sub, _ := a.AccountArchive(true)
	a.OpenCashCount("cash")
	a.ChangeSent(sub.ID, errors.New("寫入失敗"))
	if a.AccountsState.AccountForm.Get().Change.Get().Error == "" {
		t.Error("帳戶表單沒有顯示錯誤")
	}
	if c := a.AccountsState.CashCount.Get().Change.Get(); c.Error != "" || c.State != screen.ChangeEditing {
		t.Errorf("盤點表單是 %+v，要沒有錯誤", c)
	}
}

func TestAForeignOpeningBalanceIsTypedInItsOwnCurrency(t *testing.T) {
	a := accountsApp(t)
	a.OpenOpening("cash-jpy")
	typeAmount(a.AccountsState.OpeningForm.Get(), "10000")
	sub, ok := a.OpeningSave(noon())
	if !ok {
		t.Fatalf("不能儲存：%s", a.AccountsState.OpeningForm.Get().Change.Get().Error)
	}
	if got := sub.Changes[0].(rules.NewTransaction).Entry.(rules.OpeningBalance).Amount; got != 10_000_000 {
		t.Errorf("期初餘額 %d，要 ¥10,000", got)
	}
}
