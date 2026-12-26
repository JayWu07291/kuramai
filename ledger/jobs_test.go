package ledger

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func monthly(id, account, sub string, amount int64, currency string, days ...int) rules.SaveRecurringRule {
	return rules.SaveRecurringRule{Rule: rules.RecurringRule{
		ID: id, Kind: rules.KindExpense, SubcategoryID: sub, AccountID: account, Item: id, Amount: amount, Currency: currency,
		Freq: rules.FreqMonthly, Interval: 1, MonthDays: days, StartDate: "2026-11-01", EndKind: rules.EndNever,
	}}
}

func generated(t *testing.T, s *Store, month string) map[string]rules.TransactionRow {
	t.Helper()
	home, err := s.HomeMonth(bg, month)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]rules.TransactionRow{}
	for _, d := range home.Days {
		for _, tx := range d.Transactions {
			if r := tx.Row; r.RecurringID != nil {
				out[*r.RecurringID+"@"+*r.ScheduledDate] = r
			}
		}
	}
	return out
}

func generate(t *testing.T, s *Store, today string, minute int) int {
	t.Helper()
	n, err := s.GenerateDueRecurring(bg, today, at(minute))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestGenerateDueRecurringAddsEveryDueDateOnceAndMarksForeignOnesPending(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		monthly("netflix", "cash", "subscriptions", 300*k, "TWD", 1, 15),
		monthly("ramen", "cash-jpy", "dinner", 1000*k, "JPY", 10),
	)
	if n := generate(t, s, "2026-12-10", 2); n != 5 {
		t.Fatalf("第一次產生 %d 筆，要 5 筆（netflix 11/1、11/15、12/1，ramen 11/10、12/10）", n)
	}
	nov := generated(t, s, "2026-11")
	if r := nov["ramen@2026-11-10"]; !r.PendingFill || r.SubcatAmount != 0 || r.AccountDelta != -1000*k {
		t.Errorf("外幣定期交易 %+v，要待補算（pending_fill）且帳戶扣 1000 日圓", r)
	}
	if r := nov["netflix@2026-11-15"]; r.Date != "2026-11-15" || r.SubcatAmount != 300*k || r.PendingFill {
		t.Errorf("台幣定期交易 %+v，要 11/15 支出 300", r)
	}
	if n := generate(t, s, "2026-12-10", 3); n != 0 {
		t.Errorf("重複呼叫又產生 %d 筆，要 0 筆", n)
	}
	edited := nov["netflix@2026-11-01"]
	mustCommit(t, s, at(4), rules.Rates{},
		rules.DeleteTransaction{TxID: nov["netflix@2026-11-15"].ID},
		rules.EditTransaction{TxID: edited.ID, Entry: rules.Expense{Date: "2026-11-02", SubcategoryID: "subscriptions", PaymentAccountID: "cash", Amount: 330 * k, Currency: "TWD"}},
	)
	if n := generate(t, s, "2026-12-10", 5); n != 0 {
		t.Errorf("刪除與修改後又產生 %d 筆，要 0 筆", n)
	}
	if n := generate(t, s, "2026-12-15", 6); n != 1 {
		t.Errorf("12/15 產生 %d 筆，要 1 筆（netflix 12/15）", n)
	}
	list, err := s.RecurringList(bg)
	if err != nil {
		t.Fatal(err)
	}
	if list[0].LastGenerated != "2026-12-15" || list[0].GeneratedCount != 4 || list[1].LastGenerated != "2026-12-10" {
		t.Errorf("定期交易游標 %+v、%+v，要 netflix 到 12/15 共 4 筆、ramen 到 12/10", list[0], list[1])
	}
}

type fakeRates struct {
	rates map[string]rules.Rate
	calls []string
}

func (f *fakeRates) MarketRate(_ context.Context, currency, date string) (rules.Rate, error) {
	f.calls = append(f.calls, currency+"@"+date)
	if r, ok := f.rates[currency+"@"+date]; ok {
		return r, nil
	}
	return 0, errors.New("匯率伺服器沒有這天")
}

func TestFillPendingRatesFillsTheDatesItGotInOneCommitAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	offline := rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-02"}, {Currency: "JPY", Date: "2026-11-03"}, {Currency: "JPY", Date: "2026-11-04"}}}
	mustCommit(t, s, at(1), offline,
		rules.NewTransaction{TxID: "jp-cash", CreatedAt: at(1), Entry: rules.Expense{Date: "2026-11-02", SubcategoryID: "dinner", PaymentAccountID: "cash-jpy", Amount: 1000 * k, Currency: "JPY"}},
		rules.NewTransaction{TxID: "jp-card", CreatedAt: at(2), Entry: rules.Expense{Date: "2026-11-03", SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 2000 * k, Currency: "JPY"}},
		rules.NewTransaction{TxID: "exchange", CreatedAt: at(3), Entry: rules.Transfer{Date: "2026-11-04", FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 100 * k, ToAmount: 500 * k}},
	)
	keys, err := s.PendingRateKeys(bg)
	if err != nil {
		t.Fatal(err)
	}
	wantKeys := map[view.PendingRateKey][]string{
		{Date: "2026-11-02", Currency: "JPY"}: {"jp-cash"},
		{Date: "2026-11-03", Currency: "JPY"}: {"jp-card"},
		{Date: "2026-11-04", Currency: "JPY"}: {"exchange"},
	}
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("待補算 %v，要 %v", keys, wantKeys)
	}
	before, _ := s.LedgerVersion(bg)
	fetcher := &fakeRates{rates: map[string]rules.Rate{"JPY@2026-11-03": 0.2, "JPY@2026-11-04": 0.21}}
	n, err := FillPendingRates(bg, s, fetcher, at(10))
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(fetcher.calls) != 3 {
		t.Errorf("補算 %d 筆、查了 %d 次匯率，要 2 筆、3 次", n, len(fetcher.calls))
	}
	if after, _ := s.LedgerVersion(bg); after != before+1 {
		t.Errorf("ledger_version 從 %d 變成 %d，要只用 1 次 Commit", before, after)
	}
	card, exchange, cash := txOf(t, s, "jp-card"), txOf(t, s, "exchange"), txOf(t, s, "jp-cash")
	if card.PendingFill || !card.IsEstimate || card.SubcatAmount != 400*k || card.AccountDelta != -400*k {
		t.Errorf("台幣刷卡付日圓 %+v，要補成估算 400", card)
	}
	if exchange.PendingFill || exchange.SubcatAmount != 100*k-105*k {
		t.Errorf("兌換 %+v，要補上匯兌損益 -5", exchange)
	}
	if !cash.PendingFill {
		t.Error("取不到匯率的 11/2 交易要維持待補算")
	}
	if n, err := FillPendingRates(bg, s, &fakeRates{}, at(11)); err != nil || n != 0 {
		t.Errorf("全部取不到匯率時補算 %d 筆（%v），要 0 筆且不寫入", n, err)
	}
}

type hookRateFetcher struct {
	onFetch func()
	rate    rules.Rate
}

func (h *hookRateFetcher) MarketRate(context.Context, string, string) (rules.Rate, error) {
	if h.onFetch != nil {
		h.onFetch()
	}
	return h.rate, nil
}

func TestOverlappingFillPendingRatesReturnsZeroWhenAlreadyFilled(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	offline := rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-03"}}}
	mustCommit(t, s, at(1), offline, rules.NewTransaction{
		TxID: "jp-overlap", CreatedAt: at(1),
		Entry: rules.Expense{Date: "2026-11-03", SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", Amount: 1000 * k, Currency: "JPY"},
	})
	firstDone := false
	n, err := FillPendingRates(bg, s, &hookRateFetcher{
		rate: 0.21,
		onFetch: func() {
			if firstDone {
				return
			}
			firstDone = true
			if got, ferr := FillPendingRates(bg, s, &fakeRates{rates: map[string]rules.Rate{"JPY@2026-11-03": 0.21}}, at(2)); ferr != nil || got != 1 {
				t.Errorf("先完成的補算得到 %d（%v），要 1", got, ferr)
			}
		},
	}, at(3))
	if err != nil || n != 0 {
		t.Errorf("重複補算應回傳 0（無實際變更），得到 %d（%v）", n, err)
	}
}
