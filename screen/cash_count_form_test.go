package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

const exampleCountID = "6e2a9c47-1f3b-4d8e-a5c2-9b7d0e4f1a36"

func TestACashCountNeedsOnlyTheActualAmountAndTheCountDate(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "800")
	sub, ok := a.CashCountSave(noon())
	if !ok {
		t.Fatalf("不能儲存盤點：%s", a.AccountsState.CashCount.Get().Change.Get().Error)
	}
	got := sub.Changes[0].(rules.NewTransaction)
	if want := (rules.CashCount{Date: today, PaymentAccountID: "cash", ActualAmount: 800_000}); got.Entry != want || !got.CreatedAt.Equal(noon()) {
		t.Errorf("送出 %+v，要 %+v", got, want)
	}
}

func TestCashCountShowsTheBookBalanceAndTheDifferenceBeforeItIsRecorded(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	if f := a.AccountsState.CashCount.Get(); f.BookBalance() != screen.Unknown || f.Difference() != screen.Unknown {
		t.Errorf("試算前 %+v，要「—」", f)
	}
	typeAmount(a.AccountsState.CashCount.Get(), "800")
	trial, ok := a.CashCountWanted()
	if !ok {
		t.Fatal("沒有要試算的盤點")
	}
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 700_000}, nil)
	if f := a.AccountsState.CashCount.Get(); f.BookBalance() != "$700" || f.Difference() != "$100" {
		t.Errorf("帳上餘額 %q，差額 %q，要 $700 和 $100", f.BookBalance(), f.Difference())
	}
	if _, again := a.CashCountWanted(); again {
		t.Error("同一個盤點又要試算")
	}
}

func TestAnotherActualAmountKeepsTheBookBalance(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "800")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 900_000}, nil)
	typeAmount(a.AccountsState.CashCount.Get(), "700")
	if _, again := a.CashCountWanted(); again {
		t.Error("只改實際金額又要讀帳上餘額")
	}
	if f := a.AccountsState.CashCount.Get(); f.Difference() != "$-200" {
		t.Errorf("改了實際金額後，差額 %q，要 $-200", f.Difference())
	}
}

func TestAnotherDateReadsTheBookBalanceAgain(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 900_000}, nil)
	a.AccountsState.CashCount.Get().Date.Set("2026-11-01")
	if next, ok := a.CashCountWanted(); !ok || next.Date != "2026-11-01" {
		t.Errorf("改了盤點日，要讀 %+v", next)
	}
}

func TestAForeignDifferenceWithoutATWDAmountShowsADash(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash-jpy")
	typeAmount(a.AccountsState.CashCount.Get(), "48000")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 47_000_000}, nil)
	if f := a.AccountsState.CashCount.Get(); f.Difference() != "¥1,000" || f.HomeDifference() != screen.Unknown {
		t.Errorf("差額 %q，台幣 %q，要 ¥1,000 和「—」", f.Difference(), f.HomeDifference())
	}
}

func countHome(t *testing.T) *screen.App {
	t.Helper()
	tx := stored(t, exampleCountID, rules.CashCount{Date: "2026-11-11", PaymentAccountID: "cash", ActualAmount: 900_000})
	a := homeApp(t, monthOf(tx))
	a.OpenTransaction(exampleCountID)
	if a.AccountsState.CashCount.Get() == nil {
		t.Fatal("點盤點沒有打開盤點表單")
	}
	return a
}

func TestARecordedCashCountOpensForEditing(t *testing.T) {
	a := countHome(t)
	if f := a.AccountsState.CashCount.Get(); !f.Editing() || f.Actual.Display() != "900" || f.Date.Get() != "2026-11-11" || f.AccountID != "cash" {
		t.Fatalf("表單 %+v，要修改 2026-11-11 的 900", f)
	}
	typeAmount(a.AccountsState.CashCount.Get(), "950")
	trial, _ := a.CashCountWanted()
	if trial.TxID != exampleCountID {
		t.Errorf("試算 %+v，要修改這一筆", trial)
	}
	sub, _ := a.CashCountSave(noon())
	want := rules.EditTransaction{TxID: exampleCountID, Entry: rules.CashCount{Date: "2026-11-11", PaymentAccountID: "cash", ActualAmount: 950_000}}
	if got := sub.Changes[0]; !sameEntry(got, want) {
		t.Errorf("送出 %+v，要 %+v", got, want)
	}
}

func TestDeletingACashCountSendsItsDeletion(t *testing.T) {
	a := countHome(t)
	sub, ok := a.CashCountDelete()
	want := rules.DeleteTransaction{TxID: exampleCountID}
	if !ok || sub.Changes[0] != want {
		t.Errorf("送出 %+v（%v），要 %+v", sub.Changes, ok, want)
	}
}

func TestAFailedTrialIsNotWantedAgain(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "800")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, screen.CashCountResult{}, errors.New("帳戶的交易讀不到"))
	if _, again := a.CashCountWanted(); again {
		t.Error("失敗的試算又要了一次")
	}
	if f := a.AccountsState.CashCount.Get(); f.TrialError() == "" || f.Difference() != screen.Unknown {
		t.Errorf("試算失敗後，說明 %q，差額 %q", f.TrialError(), f.Difference())
	}
}

func TestAForeignCashCountShowsTheBookBalanceInTWD(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash-jpy")
	typeAmount(a.AccountsState.CashCount.Get(), "40000")
	trial, _ := a.CashCountWanted()
	rate := rules.Rate(0.2)
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 50_000_000, Rate: &rate}, nil)
	if got := a.AccountsState.CashCount.Get().HomeBook(); got != "≈ NT$10,000" {
		t.Errorf("帳上餘額的台幣 %q", got)
	}
	if got := a.AccountsState.CashCount.Get().HomeDifferenceNote(); got != "≈ NT$-2,000" {
		t.Errorf("差額的台幣 %q", got)
	}
}

func TestABlankCashCountShowsTheBookBalanceButNoDifference(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	trial, ok := a.CashCountWanted()
	if !ok {
		t.Fatal("還沒輸入實際金額就不讀帳上餘額")
	}
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 900_000}, nil)
	if f := a.AccountsState.CashCount.Get(); f.BookBalance() != "$900" || f.Difference() != screen.Unknown || f.HasDifference() {
		t.Errorf("空白時帳上餘額 %q、差額 %q，要 $900 和「—」", f.BookBalance(), f.Difference())
	}
	typeAmount(a.AccountsState.CashCount.Get(), "0")
	if got := a.AccountsState.CashCount.Get().Difference(); got != "$-900" {
		t.Errorf("輸入 0 以後差額 %q，要 $-900", got)
	}
}

func TestACashCountSaysWhetherItHasADifference(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "100")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 100_000}, nil)
	if a.AccountsState.CashCount.Get().HasDifference() {
		t.Error("差額 0 被當成有差額")
	}
	typeAmount(a.AccountsState.CashCount.Get(), "150")
	if !a.AccountsState.CashCount.Get().HasDifference() {
		t.Error("有差額卻說沒有")
	}
}

func TestABookBalanceBeingReadIsNotAskedForAgain(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	if _, ok := a.CashCountWanted(); !ok {
		t.Fatal("沒有要讀的帳上餘額")
	}
	typeAmount(a.AccountsState.CashCount.Get(), "5")
	if _, again := a.CashCountWanted(); again {
		t.Error("還在讀的帳上餘額又要讀一次")
	}
}
