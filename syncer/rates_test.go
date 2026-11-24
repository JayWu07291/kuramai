package syncer_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

func marketRate(t *testing.T, f *fakeAPI, date string) (rules.Rate, error) {
	t.Helper()
	return newSync(t, f, t.TempDir()).MarketRate(t.Context(), "JPY", date)
}

func TestAPastDateUsesThatDaysSnapshot(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	f.rates.on("first", "latest", "jpy", twd("jpy", "0.3"))
	if got, err := marketRate(t, f, "2026-11-11"); err != nil || got != 0.2134 {
		t.Errorf("匯率 %v，錯誤 %v", got, err)
	}
}

func TestTodayAndFutureDatesUseLatest(t *testing.T) {
	for _, date := range []string{"2026-11-12", "2026-11-20"} {
		t.Run(date, func(t *testing.T) {
			f := newFakeAPI(t)
			f.rates.on("first", date, "jpy", twd("jpy", "0.3"))
			f.rates.on("first", "latest", "jpy", twd("jpy", "0.2134"))
			if got, err := marketRate(t, f, date); err != nil || got != 0.2134 {
				t.Errorf("匯率 %v，錯誤 %v", got, err)
			}
		})
	}
}

func TestASnapshotMissingFromBothURLsUsesLatest(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("second", "latest", "jpy", twd("jpy", "0.2134"))
	if got, err := marketRate(t, f, "2024-01-05"); err != nil || got != 0.2134 {
		t.Errorf("匯率 %v，錯誤 %v", got, err)
	}
}

func TestTheSecondURLIsTriedWhenTheFirstFails(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", status(http.StatusInternalServerError))
	f.rates.on("second", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	if got, err := marketRate(t, f, "2026-11-11"); err != nil || got != 0.2134 {
		t.Errorf("匯率 %v，錯誤 %v", got, err)
	}
}

func TestASnapshotFailingWithAnythingButNotFoundIsAnError(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", status(http.StatusInternalServerError))
	f.rates.on("first", "latest", "jpy", twd("jpy", "0.2134"))
	if got, err := marketRate(t, f, "2026-11-11"); err == nil {
		t.Errorf("用了 latest 的匯率 %v", got)
	}
	if asked := f.rates.takeAsked(); slices.Contains(asked, "/first/latest/jpy.min.json") {
		t.Errorf("問了 latest：%q", asked)
	}
}

func withoutTWD(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(`{"date":"2026-11-11","jpy":{"usd":0.0065}}`))
}

func TestAResponseWithoutTWDIsAnError(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", withoutTWD)
	f.rates.on("second", "2026-11-11", "jpy", withoutTWD)
	f.rates.on("first", "latest", "jpy", twd("jpy", "0.2134"))
	if got, err := marketRate(t, f, "2026-11-11"); err == nil {
		t.Errorf("沒有 twd 時給了匯率 %v", got)
	}
}

func foreignExpense(date string) rules.Expense {
	return rules.Expense{
		Date: date, SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard,
		Amount: 1_800_000, Currency: "JPY",
	}
}

func sentRow(t *testing.T, f *fakeAPI) (row rules.TransactionRow, rate *rules.Rate) {
	t.Helper()
	c := onlyCommit(t, f)
	if len(c.Rows.Transactions) != 1 {
		t.Fatalf("送出 %d 筆交易", len(c.Rows.Transactions))
	}
	row = c.Rows.Transactions[0]
	var input struct {
		MarketRate *rules.Rate `json:"marketRate"`
	}
	if err := json.Unmarshal(row.Input, &input); err != nil {
		t.Fatal(err)
	}
	return row, input.MarketRate
}

func TestANewForeignTransactionCarriesTheFetchedMarketRate(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	send(t, newSync(t, f, t.TempDir()), foreignExpense("2026-11-11"))
	if row, rate := sentRow(t, f); row.PendingFill || rate == nil || *rate != 0.2134 {
		t.Errorf("待補算 %v，市場匯率 %v", row.PendingFill, rate)
	}
}

func TestAnOptionalRateThatCannotBeFetchedLeavesTheTransactionPendingFill(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", status(http.StatusBadGateway))
	send(t, newSync(t, f, t.TempDir()), foreignExpense("2026-11-11"))
	if row, rate := sentRow(t, f); !row.PendingFill || rate != nil {
		t.Errorf("待補算 %v，市場匯率 %v", row.PendingFill, rate)
	}
}

func timingSync(t *testing.T, f *fakeAPI, timeout time.Duration) *syncer.Sync {
	t.Helper()
	return syncer.New(syncer.Config{
		BaseURL: f.srv.URL, HTTP: http.DefaultClient, CacheDir: t.TempDir(), Actor: "iphone",
		Now:      func() time.Time { return time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC) },
		Sleep:    func(context.Context, time.Duration) error { return nil },
		RateURLs: f.rates.urls(), RateTimeout: timeout,
	})
}

func TestASilentFirstURLTimesOutAndTheSecondIsTried(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", hang)
	f.rates.on("second", "2026-11-11", "jpy", twd("jpy", "0.2134"))
	got, err := timingSync(t, f, 50*time.Millisecond).MarketRate(t.Context(), "JPY", "2026-11-11")
	if err != nil || got != 0.2134 {
		t.Errorf("匯率 %v，錯誤 %v", got, err)
	}
}

func TestASendDoesNotWaitForSilentRateURLs(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", hang)
	f.rates.on("second", "2026-11-11", "jpy", hang)
	began := time.Now()
	send(t, timingSync(t, f, 50*time.Millisecond), foreignExpense("2026-11-11"))
	if waited := time.Since(began); waited > 5*time.Second {
		t.Errorf("送出等了 %v", waited)
	}
	if row, _ := sentRow(t, f); !row.PendingFill {
		t.Error("沒有回應的匯率沒有讓交易待補算")
	}
}

func TestTheFetchedRateIsKeptWithoutRounding(t *testing.T) {
	f := newFakeAPI(t)
	f.rates.on("first", "2026-11-11", "jpy", twd("jpy", "0.2156789012345"))
	if got, err := marketRate(t, f, "2026-11-11"); err != nil || got != 0.2156789012345 {
		t.Errorf("匯率 %v，錯誤 %v", got, err)
	}
}
