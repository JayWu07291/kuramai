package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/sync"
)

func ledgerAt(a *screen.App, version int64) {
	a.SetSyncState(true, sync.SyncState{SyncedLedgerVersion: version}, version)
}

func TestASyncedChangeReadsTheBookBalanceAgain(t *testing.T) {
	a := accountsApp(t)
	ledgerAt(a, 4)
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "800")
	before, _ := a.CashCountWanted()
	a.CashCountTried(before, screen.CashCountResult{BookBalance: 700_000}, nil)
	ledgerAt(a, 4)
	if _, again := a.CashCountWanted(); again {
		t.Error("帳本沒變也重讀帳上餘額")
	}
	ledgerAt(a, 5)
	after, ok := a.CashCountWanted()
	if !ok {
		t.Fatal("同步帶進新交易後，沒有重讀帳上餘額")
	}
	a.CashCountTried(after, screen.CashCountResult{BookBalance: 600_000}, nil)
	if f := a.AccountsState.CashCount.Get(); f.BookBalance() != "$600" || f.Difference() != "$200" {
		t.Errorf("重讀後帳上餘額 %q，差額 %q，要 $600 和 $200", f.BookBalance(), f.Difference())
	}
}

func TestABookBalanceReadBeforeASyncIsDropped(t *testing.T) {
	a := accountsApp(t)
	ledgerAt(a, 4)
	a.OpenCashCount("cash")
	before, _ := a.CashCountWanted()
	ledgerAt(a, 5)
	after, _ := a.CashCountWanted()
	a.CashCountTried(before, screen.CashCountResult{BookBalance: 999_000}, nil)
	if got := a.AccountsState.CashCount.Get().BookBalance(); got != screen.Unknown {
		t.Errorf("同步前讀到的帳上餘額 %q 被拿來顯示", got)
	}
	a.CashCountTried(after, screen.CashCountResult{BookBalance: 700_000}, nil)
	if got := a.AccountsState.CashCount.Get().BookBalance(); got != "$700" {
		t.Errorf("帳上餘額 %q，要 $700", got)
	}
}

func TestASyncedChangeReadsTheSaleCostAgain(t *testing.T) {
	a := sellOpened(t)
	ledgerAt(a, 4)
	before, _ := a.SellCostWanted()
	ledgerAt(a, 5)
	after, ok := a.SellCostWanted()
	if !ok {
		t.Fatal("同步帶進新交易後，沒有重讀賣出日的成本")
	}
	a.SellCostRead(before, 10_000_000, nil)
	a.SellCostRead(after, 150_000_000, nil)
	typeSale(a, "32000", "30000")
	if hint, bad := a.AccountsState.SellForm.Get().CostHint(); bad || hint != "賣出日的成本 $150,000" {
		t.Errorf("成本提示 %q（%v），要用同步後的成本 $150,000", hint, bad)
	}
}

func TestAFailedReadShowsTheAccountsError(t *testing.T) {
	a := accountsApp(t)
	a.AccountsFailed(errors.New("disk I/O error"))
	if a.AccountsState.Accounts.Get().Error == "" {
		t.Fatal("讀不到帳戶時沒有錯誤")
	}
	a.SetAccounts(view.AccountsData{})
	if a.AccountsState.Accounts.Get().Error != "" {
		t.Errorf("重讀成功後還有錯誤 %q", a.AccountsState.Accounts.Get().Error)
	}
}

func TestSavingAfterAFailedSaleCostReadReadsItAgain(t *testing.T) {
	a := sellOpened(t)
	trial, _ := a.SellCostWanted()
	a.SellCostRead(trial, 0, errors.New("disk I/O error"))
	typeSale(a, "32000", "30000")
	if _, ok := a.SellSave(noon()); ok {
		t.Fatal("沒讀到賣出日的成本也送出")
	}
	if _, again := a.SellCostWanted(); !again {
		t.Error("讀取失敗後再按賣出，沒有重讀賣出日的成本")
	}
}

func TestATodayRateKeepsTheAccountsError(t *testing.T) {
	a := accountsApp(t)
	a.AccountsFailed(errors.New("disk I/O error"))
	a.SetTodayRate("JPY", 0.2)
	if a.AccountsState.Accounts.Get().Error == "" {
		t.Error("匯率回來後，讀不到帳戶的錯誤不見了")
	}
}
