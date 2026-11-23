package syncer_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

const pendingID = "9b2d5e71-3c4a-4f8e-a6b1-7d0c2e9f4a58"

func pendingAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := newFakeAPI(t)
	f.serveByIDFrom("estimate-transactions-200.json")
	return f
}

func TestAPendingTransactionIsFilledOnceItsRateArrives(t *testing.T) {
	f := pendingAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	filled, err := newSync(t, f, t.TempDir()).FillEstimates(t.Context())
	if err != nil || filled != 1 {
		t.Fatalf("補算 %d 筆，錯誤 %v", filled, err)
	}
	row, rate := sentRow(t, f)
	if row.ID != pendingID || row.PendingFill || rate == nil || *rate != 21340000 {
		t.Errorf("送出 %s，待補算 %v，市場匯率 %v", row.ID, row.PendingFill, rate)
	}
}

func TestAFillKeepsTheTransactionsVersion(t *testing.T) {
	f := pendingAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	if _, err := newSync(t, f, t.TempDir()).FillEstimates(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c := f.takeCommits(); len(c) != 1 || len(c[0].Targets) != 0 {
		t.Errorf("補算送出 %+v", c)
	}
}

func TestAPendingTransactionWithoutItsRateIsNotSent(t *testing.T) {
	f := pendingAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", status(http.StatusBadGateway))
	filled, err := newSync(t, f, t.TempDir()).FillEstimates(t.Context())
	if err != nil || filled != 0 {
		t.Errorf("補算 %d 筆，錯誤 %v", filled, err)
	}
	if c := f.takeCommits(); len(c) != 0 {
		t.Errorf("送出 %d 次", len(c))
	}
}

func TestARequiredRateThatCannotBeFetchedFailsWithItsCurrencyAndDate(t *testing.T) {
	f := pendingAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", status(http.StatusBadGateway))
	_, err := newSync(t, f, t.TempDir()).Send(t.Context(), syncer.Submission{ID: commitID, Changes: []rules.Change{rules.FillEstimate{TxID: pendingID}}})
	var input *rules.InputError
	if !errors.As(err, &input) || input.Code != rules.CodeMarketRateUnavailable || !strings.Contains(input.Message, "JPY 2026-11-11") {
		t.Errorf("錯誤 %v", err)
	}
	if c := f.takeCommits(); len(c) != 0 {
		t.Errorf("送出 %d 次", len(c))
	}
}
