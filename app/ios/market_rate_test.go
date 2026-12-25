package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func TestAnOfflineEditBeforeAForeignCashCountAsksToGoOnline(t *testing.T) {
	a := newApp(t, t.TempDir())
	a.start()
	a.run.(*testRunner).drain()
	if a.back == nil {
		t.Fatal("帳本沒有打開")
	}
	t.Cleanup(func() { _ = a.back.store.Close() })
	ctx := context.Background()
	commit := func(cs ...rules.Change) error {
		var got error
		a.write(screen.Submission{Changes: cs}, "", func(e error) { got = e })
		a.run.(*testRunner).drain()
		return got
	}
	yen := rules.PaymentAccount{ID: "yen", Name: "日圓現金", Kind: rules.AccountCash, Currency: "JPY", Icon: "wallet", SortOrder: 99}
	if err := commit(rules.SavePaymentAccount{Account: yen},
		rules.NewTransaction{TxID: rules.OpeningTxID("yen"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "yen", Amount: 10_000_000}, CreatedAt: noon()}); err != nil {
		t.Fatal(err)
	}
	set, err := a.back.store.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sub := set.Subcategories[0]
	for _, s := range set.Subcategories {
		if s.Kind == rules.KindExpense && !s.IsSystem {
			sub = s
			break
		}
	}
	lunch := rules.Expense{Date: "2026-11-03", Item: "拉麵", SubcategoryID: sub.ID, PaymentAccountID: "yen", PaymentMethod: rules.MethodCash, Amount: 1_000_000, Currency: "JPY"}
	if err := commit(rules.NewTransaction{TxID: "lunch", Entry: lunch, CreatedAt: noon()}); err != nil {
		t.Fatalf("離線記外幣支出：%v", err)
	}
	if err := commit(rules.NewTransaction{TxID: "count", Entry: rules.CashCount{Date: "2026-11-05", PaymentAccountID: "yen", ActualAmount: 8_000_000}, CreatedAt: noon()}); err != nil {
		t.Logf("盤點：%v", err)
	}
	lunch.Amount = 1_500_000
	err = commit(rules.EditTransaction{TxID: "lunch", Entry: lunch})
	var input *rules.InputError
	if !errors.As(err, &input) || input.Code != rules.CodeMarketRateUnavailable || !strings.Contains(input.Message, "連上網路") {
		t.Errorf("離線改盤點前的外幣交易：%v，要提示連上網路補算", err)
	}
}

func TestAHistoricalForeignExpenseWith404StaysPendingAndNeverUsesLatest(t *testing.T) {
	const pastDate = "2026-11-11"
	var published atomic.Bool
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/latest/jpy":
			_, _ = fmt.Fprintf(w, `{"date":"%s","jpy":{"twd":0.3}}`, today)
		case "/" + pastDate + "/jpy":
			if !published.Load() {
				http.NotFound(w, r)
				return
			}
			_, _ = fmt.Fprintf(w, `{"date":"%s","jpy":{"twd":0.2134}}`, pastDate)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	a := newApp(t, t.TempDir())
	s := entrySettings()
	a.defaults = &s
	a.rates = rates.New(rates.Config{Now: noon, URLs: []string{srv.URL + "/{tag}/{code}"}})
	closeStore(t, a)
	r := a.run.(*testRunner)
	tt := tester(a)
	a.start()
	r.drain()
	if a.back == nil {
		t.Fatal("帳本沒有打開")
	}
	tt.Frame()
	r.drain()
	mu.Lock()
	asked = nil
	mu.Unlock()

	ctx := context.Background()
	sub := screen.Submission{
		ID: screen.NewID(),
		Changes: []rules.Change{rules.NewTransaction{
			TxID: "ramen", CreatedAt: noon(),
			Entry: rules.Expense{
				Date: pastDate, SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", PaymentMethod: rules.MethodCash,
				Item: "東京拉麵", Amount: 1_000_000, Currency: "JPY",
			},
		}},
	}
	var writeErr error
	a.write(sub, "已儲存", func(e error) { writeErr = e })
	r.drain()
	if writeErr != nil {
		t.Fatalf("歷史日遇 404 時不該阻擋存檔：%v", writeErr)
	}
	tt.Frame()
	wantTexts(t, tt, "東京拉麵")
	noTexts(t, tt, "沒有存成", "匯率來源沒有")

	pending, err := a.back.store.PendingRateKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantKey := view.PendingRateKey{Currency: "JPY", Date: pastDate}
	if !slices.Equal(pending[wantKey], []string{"ramen"}) {
		t.Fatalf("待補算鍵 = %v，預期 %v 包含 ramen", pending, wantKey)
	}
	tx := findRecentTx(t, a, "ramen")
	if !tx.Row.PendingFill || tx.Row.MarketRate != nil {
		t.Fatalf("未上架快照前應維持待補算：PendingFill=%v MarketRate=%v", tx.Row.PendingFill, tx.Row.MarketRate)
	}
	mu.Lock()
	firstAsked := slices.Clone(asked)
	mu.Unlock()
	if !slices.Equal(firstAsked, []string{"/" + pastDate + "/jpy"}) {
		t.Fatalf("404 後請求路徑 = %q，預期只問歷史日且不問 latest", firstAsked)
	}

	published.Store(true)
	a.fillPendingRates()
	r.drain()
	tt.Frame()
	noTexts(t, tt, "沒有存成", "匯率來源沒有")

	pending, err = a.back.store.PendingRateKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("快照上架補算後待補算鍵應為空：%v", pending)
	}
	tx = findRecentTx(t, a, "ramen")
	if tx.Row.PendingFill || tx.Row.MarketRate == nil || *tx.Row.MarketRate != 0.2134 {
		t.Fatalf("補算後應使用歷史日市場匯率 0.2134：PendingFill=%v MarketRate=%v", tx.Row.PendingFill, tx.Row.MarketRate)
	}
	mu.Lock()
	allAsked := slices.Clone(asked)
	mu.Unlock()
	if slices.Contains(allAsked, "/latest/jpy") {
		t.Fatalf("歷史日查詢不得請求 latest：%q", allAsked)
	}
}

func findRecentTx(t *testing.T, a *app, txID string) view.TransactionView {
	t.Helper()
	txs, err := a.back.store.RecentTransactions(context.Background(), "2026-11", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, tx := range txs {
		if tx.Row.ID == txID {
			return tx
		}
	}
	t.Fatalf("找不到交易 %s", txID)
	return view.TransactionView{}
}

func TestReplacingTheLedgerWhileRecordingAForeignExpenseKeepsTheMarketRate(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, *appTester, ...rules.Change)) {
		now := noon()
		var rate atomic.Value
		rate.Store("0.215")
		var mu sync.Mutex
		var asked []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			asked = append(asked, r.URL.Path)
			mu.Unlock()
			_, _ = fmt.Fprintf(w, `{"date":"%s","jpy":{"twd":%s}}`, today, rate.Load())
		}))
		t.Cleanup(srv.Close)
		a, tt := startedApp(t, func(a *app) {
			a.now = func() time.Time { return now }
			a.rates = rates.New(rates.Config{Now: a.now, URLs: []string{srv.URL + "/{tag}/{code}"}})
		})
		settle := func() {
			for range 3 {
				jobs(a).drain()
				tt.Frame()
			}
			tt.Advance(settleTime)
		}
		wantAsked := func(when string, want ...string) {
			t.Helper()
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(asked, want) {
				t.Errorf("%s，市場匯率的請求 %q，要 %q", when, asked, want)
			}
			asked = nil
		}
		tap(t, tt, "記一筆", "午餐")
		e := a.state.EntryState.Entry.Peek()
		e.ChooseAccount("esun")
		e.ChooseMethod(rules.MethodEPay)
		e.ChooseCurrency("JPY")
		tt.Frame()
		tap(t, tt, "1", "0", "0", "0")
		settle()
		wantTexts(t, tt, "¥1,000", "$215")
		wantAsked("開啟記帳頁", "/latest/jpy")

		rate.Store("0.3")
		change(t, a, tt, spend("more", today, "lunch", "", 20_000))
		reloaded(a, tt)
		if n := len(jobs(a).jobs); n != 0 {
			t.Errorf("帳本改變後排了 %d 件網路工作，要沿用市場匯率", n)
		}
		settle()
		wantTexts(t, tt, "便當", "¥1,000", "$215")
		wantAsked("帳本改變後")

		e.ShiftDate(-1)
		tt.Frame()
		settle()
		wantTexts(t, tt, "¥1,000", "$300")
		wantAsked("改了交易日", "/2026-11-11/jpy")

		a.networkChanged(false)
		settle()
		now = now.AddDate(0, 0, 1)
		a.activate()
		settle()
		wantAsked("離線跨日")
		a.networkChanged(true)
		settle()
		wantAsked("恢復連線", "/latest/jpy")
	})
}
