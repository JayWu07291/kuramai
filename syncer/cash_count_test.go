package syncer_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

const exampleCountID = "6e2a9c47-1f3b-4d8e-a5c2-9b7d0e4f1a36"

func tryCount(t *testing.T, s *syncer.Sync, trial syncer.CashCountTrial) syncer.CashCountResult {
	t.Helper()
	r, err := s.TryCashCount(t.Context(), trial)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTryingACashCountSendsNothing(t *testing.T) {
	f := openingAPI(t)
	tryCount(t, newSync(t, f, t.TempDir()), syncer.CashCountTrial{Count: rules.CashCount{Date: "2026-11-12", PaymentAccountID: "cash", ActualAmount: 800_000}})
	if commits := f.takeCommits(); len(commits) != 0 {
		t.Errorf("試算送出了 %d 次", len(commits))
	}
}

func TestTriedCashCountGivesTheBookBalanceAndTheDifference(t *testing.T) {
	r := tryCount(t, newSync(t, openingAPI(t), t.TempDir()), syncer.CashCountTrial{Count: rules.CashCount{Date: "2026-11-12", PaymentAccountID: "cash", ActualAmount: 800_000}})
	if r.BookBalance != 900_000 || r.Difference != 100_000 || r.HomeDifference == nil || *r.HomeDifference != 100_000 {
		t.Errorf("試算 %+v，要帳上 900000、差額 100000、台幣 100000", r)
	}
}

func TestTriedRecountLeavesItselfOutOfTheBookBalance(t *testing.T) {
	r := tryCount(t, newSync(t, openingAPI(t), t.TempDir()), syncer.CashCountTrial{
		TxID: exampleCountID, SeenVersion: 1,
		Count: rules.CashCount{Date: "2026-11-11", PaymentAccountID: "cash", ActualAmount: 950_000},
	})
	if r.BookBalance != 1_000_000 || r.Difference != 50_000 {
		t.Errorf("試算 %+v，要帳上 1000000、差額 50000", r)
	}
}
