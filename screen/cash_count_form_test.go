package screen_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

const exampleCountID = "6e2a9c47-1f3b-4d8e-a5c2-9b7d0e4f1a36"

func countApp(t *testing.T) (*screen.App, *syncer.Sync) {
	t.Helper()
	s, _ := workerSync(t)
	a := newApp(screen.Preferences{})
	a.Open(screen.TabAccounts)
	a.AccountsRead(s.ReadAccounts(t.Context()))
	return a, s
}

func tryCount(t *testing.T, a *screen.App, s *syncer.Sync) {
	t.Helper()
	trial, ok := a.CashCountWanted()
	if !ok {
		t.Fatalf("沒有要試算的盤點：%+v", a.CashCount)
	}
	r, err := s.TryCashCount(t.Context(), trial)
	a.CashCountTried(trial, r, err)
}

func TestACashCountNeedsOnlyTheActualAmountAndTheCountDate(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "800")
	sub, ok := a.CashCountSave(noon())
	if !ok {
		t.Fatalf("不能儲存盤點：%s", a.CashCount.Change.Error)
	}
	got := sub.Changes[0].(rules.NewTransaction)
	if want := (rules.CashCount{Date: today, PaymentAccountID: "cash", ActualAmount: 800_000}); got.Entry != want || !got.CreatedAt.Equal(noon()) {
		t.Errorf("送出 %+v，要 %+v", got, want)
	}
}

func TestCashCountShowsTheBookBalanceAndTheDifferenceBeforeItIsRecorded(t *testing.T) {
	a, s := countApp(t)
	a.OpenCashCount("cash")
	if f := a.CashCount; f.BookBalance() != screen.Unknown || f.Difference() != screen.Unknown {
		t.Errorf("試算前 %+v，要「—」", f)
	}
	typeAmount(a.CashCount, "800")
	tryCount(t, a, s)
	if f := a.CashCount; f.BookBalance() != "TWD 900" || f.Difference() != "TWD 100" {
		t.Errorf("帳上餘額 %q，差額 %q，要 TWD 900 和 TWD 100", f.BookBalance(), f.Difference())
	}
	if _, again := a.CashCountWanted(); again {
		t.Error("同一個盤點又要試算")
	}
}

func TestAnotherActualAmountHidesTheEarlierTrial(t *testing.T) {
	a, s := countApp(t)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "800")
	tryCount(t, a, s)
	typeAmount(a.CashCount, "700")
	if f := a.CashCount; f.Difference() != screen.Unknown {
		t.Errorf("改了實際金額後，差額 %q，要「—」", f.Difference())
	}
}

func ratedSync(t *testing.T, jpy string) *syncer.Sync {
	t.Helper()
	rates := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"jpy":{"twd":` + jpy + `}}`))
	}))
	t.Cleanup(rates.Close)
	return syncer.New(syncer.Config{
		BaseURL: fakeworker.New(t).URL, HTTP: http.DefaultClient, CacheDir: t.TempDir(), Now: noon,
		Sleep: func(context.Context, time.Duration) error { return nil }, Actor: "iphone",
		RateURLs: []string{rates.URL + "/{tag}/{code}.json"},
	})
}

func triedForeignCount(t *testing.T, actual string) *screen.CashCountForm {
	t.Helper()
	s := ratedSync(t, "0.21")
	a := newApp(screen.Preferences{})
	a.AccountsRead(s.ReadAccounts(t.Context()))
	a.OpenCashCount("cash-jpy")
	typeAmount(a.CashCount, actual)
	tryCount(t, a, s)
	return a.CashCount
}

func TestForeignCashCountShortfallIsAtTheFxCost(t *testing.T) {
	if f := triedForeignCount(t, "48000"); f.BookBalance() != "JPY 49,000" || f.Difference() != "JPY 1,000" || f.HomeDifference() != "TWD 290" {
		t.Errorf("帳上餘額 %q，差額 %q，台幣 %q，要 JPY 49,000、JPY 1,000、TWD 290", f.BookBalance(), f.Difference(), f.HomeDifference())
	}
}

func TestForeignCashCountSurplusIsAtTheMarketRate(t *testing.T) {
	if f := triedForeignCount(t, "50000"); f.Difference() != "JPY -1,000" || f.HomeDifference() != "TWD -210" {
		t.Errorf("差額 %q，台幣 %q，要 JPY -1,000 和 TWD -210", f.Difference(), f.HomeDifference())
	}
}

func TestAForeignDifferenceWithoutATWDAmountShowsADash(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenCashCount("cash-jpy")
	typeAmount(a.CashCount, "48000")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, syncer.CashCountResult{BookBalance: 49_000_000, Difference: 1_000_000}, nil)
	if f := a.CashCount; f.Difference() != "JPY 1,000" || f.HomeDifference() != screen.Unknown {
		t.Errorf("差額 %q，台幣 %q，要 JPY 1,000 和「—」", f.Difference(), f.HomeDifference())
	}
}

func countHome(t *testing.T) *screen.App {
	t.Helper()
	a := homeApp(t, syncer.Month{Transactions: exampleTransactions(t, "account-transactions-200.json")})
	a.OpenTransaction(exampleCountID)
	if a.CashCount == nil {
		t.Fatal("點盤點沒有打開盤點表單")
	}
	return a
}

func TestARecordedCashCountOpensForEditing(t *testing.T) {
	a := countHome(t)
	if f := a.CashCount; !f.Editing() || f.Actual.Display() != "900" || f.Date != "2026-11-11" || f.AccountID != "cash" {
		t.Fatalf("表單 %+v，要修改 2026-11-11 的 900", f)
	}
	typeAmount(a.CashCount, "950")
	trial, _ := a.CashCountWanted()
	if trial.TxID != exampleCountID || trial.SeenVersion != 1 {
		t.Errorf("試算 %+v，要修改這一筆", trial)
	}
	sub, _ := a.CashCountSave(noon())
	want := rules.EditTransaction{TxID: exampleCountID, SeenVersion: 1, Entry: rules.CashCount{Date: "2026-11-11", PaymentAccountID: "cash", ActualAmount: 950_000}}
	if got := sub.Changes[0]; !sameEntry(got, want) {
		t.Errorf("送出 %+v，要 %+v", got, want)
	}
}

func TestDeletingACashCountSendsItsDeletion(t *testing.T) {
	a := countHome(t)
	sub, ok := a.CashCountDelete()
	want := rules.DeleteTransaction{TxID: exampleCountID, SeenVersion: 1}
	if !ok || sub.Changes[0] != want {
		t.Errorf("送出 %+v（%v），要 %+v", sub.Changes, ok, want)
	}
}

func TestCashCountIsDisabledOffline(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "800")
	a.CameOnline(false)
	if _, ok := a.CashCountWanted(); ok {
		t.Error("離線時要試算盤點")
	}
	if _, ok := a.CashCountSave(noon()); ok || a.CashCount.Change.Error == "" {
		t.Errorf("離線時可以記入盤點（%q）", a.CashCount.Change.Error)
	}
	if _, ok := a.CashCountDelete(); ok {
		t.Error("離線時可以刪除盤點")
	}
}

func TestAFailedTrialIsNotWantedAgain(t *testing.T) {
	a := accountsApp(t, fakeworker.New(t).URL)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "800")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, syncer.CashCountResult{}, errors.New("帳戶的交易讀不到"))
	if _, again := a.CashCountWanted(); again {
		t.Error("失敗的試算又要了一次")
	}
	if f := a.CashCount; f.TrialError() == "" || f.Difference() != screen.Unknown {
		t.Errorf("試算失敗後，說明 %q，差額 %q", f.TrialError(), f.Difference())
	}
}

func TestANegativeTWDCashCountIsTriedAndSaved(t *testing.T) {
	a, s := countApp(t)
	a.OpenCashCount("cash")
	typeAmount(a.CashCount, "100−300=")
	tryCount(t, a, s)
	if f := a.CashCount; f.Difference() != "TWD 1,100" {
		t.Errorf("差額 %q，要 TWD 1,100", f.Difference())
	}
	sub, ok := a.CashCountSave(noon())
	if !ok {
		t.Fatalf("不能儲存盤點：%s", a.CashCount.Change.Error)
	}
	if got := sub.Changes[0].(rules.NewTransaction).Entry.(rules.CashCount).ActualAmount; got != -200_000 {
		t.Errorf("實際金額是 %d，要 -200000", got)
	}
}

func TestANegativeForeignCashCountShowsWhyItIsRejected(t *testing.T) {
	f := triedForeignCount(t, "100−300=")
	if got := f.TrialError(); got != "外幣現金盤點的實際金額不能是負數，因為換匯成本沒有負數的算法" {
		t.Errorf("說明 %q", got)
	}
}
