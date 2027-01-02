package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
)

type fakeFetcher struct {
	mu     sync.Mutex
	rates  map[rules.RateDay]rules.Rate
	before func(context.Context)
	asked  []rules.RateDay
}

func (f *fakeFetcher) MarketRate(ctx context.Context, currency, date string) (rules.Rate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	day := rules.RateDay{Currency: currency, Date: date}
	f.asked = append(f.asked, day)
	if f.before != nil {
		f.before(ctx)
	}
	if rate, ok := f.rates[day]; ok {
		return rate, nil
	}
	return 0, errors.New("取不到 " + currency + " " + date)
}

var (
	spendDay = rules.RateDay{Currency: "JPY", Date: "2026-11-05"}
	countDay = rules.RateDay{Currency: "JPY", Date: "2026-11-10"}
)

type rateFixture struct {
	store *ledger.Store
	cli   *cli
	now   time.Time
	fetch *fakeFetcher
}

func newRateFixture(t *testing.T, withPendingCount bool) *rateFixture {
	t.Helper()
	h := newHarness(t)
	f := &rateFixture{store: openTestStore(t, filepath.Join(h.dir, "test.db")), now: h.now, fetch: &fakeFetcher{rates: map[rules.RateDay]rules.Rate{}}}
	t.Cleanup(func() { _ = f.store.Close() })
	f.cli = newCLI(deps{now: func() time.Time { return h.now }, rateFetcher: func() ledger.RateFetcher { return f.fetch }})
	changes := []rules.Change{rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "yen", Name: "日圓", Kind: rules.AccountBank, Currency: "JPY", Icon: "landmark"}}}
	if withPendingCount {
		changes = append(changes, rules.NewTransaction{TxID: "count", CreatedAt: h.now, Entry: rules.CashCount{Date: countDay.Date, PaymentAccountID: "yen", ActualAmount: 5000 * rules.AmountScale}})
	}
	if _, err := f.store.Commit(context.Background(), changes, h.now, rules.Rates{Unavailable: []rules.RateDay{countDay}}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *rateFixture) spend(id string) []rules.Change {
	return []rules.Change{rules.NewTransaction{TxID: id, CreatedAt: f.now, Entry: rules.Expense{
		Date: spendDay.Date, Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: "yen", PaymentMethod: rules.MethodCard,
		Amount: 1000 * rules.AmountScale, Currency: "JPY",
	}}}
}

func (f *rateFixture) commit(ctx context.Context, version *int64, opts rateOptions) (view.CommitResult, error) {
	return f.cli.commitWithRates(ctx, f.store, &expectedVersion{version: version}, f.spend("lunch"), opts)
}

func (f *rateFixture) version(t *testing.T) int64 {
	t.Helper()
	v, err := f.store.LedgerVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *rateFixture) wantRow(t *testing.T, id string, rate rules.Rate) {
	t.Helper()
	tv, _, err := f.store.ReadTransaction(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if rate == 0 {
		if !tv.Row.PendingFill || tv.Row.MarketRate != nil {
			t.Errorf("%s = %+v，要待補算", id, tv.Row)
		}
		return
	}
	if tv.Row.PendingFill || tv.Row.MarketRate == nil || *tv.Row.MarketRate != rate {
		t.Errorf("%s 的市場匯率 = %v（待補算=%t），要 %v", id, tv.Row.MarketRate, tv.Row.PendingFill, rate)
	}
}

func (f *rateFixture) wantNothingWritten(t *testing.T, version int64) {
	t.Helper()
	if _, _, err := f.store.ReadTransaction(context.Background(), "lunch"); !errors.Is(err, view.ErrNotFound) || f.version(t) != version {
		t.Errorf("失敗後交易查詢 = %v，版本 = %d，要沒有寫入且版本 %d", err, f.version(t), version)
	}
}

func TestCommitWithRatesResolvesEachMissingRate(t *testing.T) {
	t.Parallel()
	both := map[rules.RateDay]rules.Rate{spendDay: 0.21, countDay: 0.22}
	cases := []struct {
		name    string
		counted bool
		rates   map[rules.RateDay]rules.Rate
		opts    rateOptions
		asked   []rules.RateDay
		spend   rules.Rate
		count   rules.Rate
	}{
		{name: "連網取得可省略的匯率", rates: both, asked: []rules.RateDay{spendDay}, spend: 0.21},
		{name: "連網取不到可省略的匯率", asked: []rules.RateDay{spendDay}},
		{name: "連網取得必要的匯率", counted: true, rates: both, asked: []rules.RateDay{spendDay, countDay}, spend: 0.21, count: 0.22},
		{name: "只有必要的匯率取得到", counted: true, rates: map[rules.RateDay]rules.Rate{countDay: 0.22}, asked: []rules.RateDay{spendDay, countDay}, count: 0.22},
		{name: "離線時記成待補算", rates: both, opts: rateOptions{Offline: true}},
		{name: "指定匯率優先於連網", rates: both, opts: rateOptions{ManualRates: map[rules.RateDay]rules.Rate{spendDay: 0.25}}, spend: 0.25},
		{name: "離線時指定必要的匯率", counted: true, opts: rateOptions{Offline: true, ManualRates: map[rules.RateDay]rules.Rate{countDay: 0.3}}, count: 0.3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newRateFixture(t, tc.counted)
			f.fetch.rates = tc.rates
			version := f.version(t)
			res, err := f.commit(context.Background(), &version, tc.opts)
			if err != nil || res.LedgerVersion != version+1 {
				t.Fatalf("commitWithRates() = %+v（%v）", res, err)
			}
			slices.SortFunc(f.fetch.asked, func(a, b rules.RateDay) int { return strings.Compare(a.Date, b.Date) })
			if !slices.Equal(f.fetch.asked, tc.asked) {
				t.Errorf("查詢 = %v，要 %v", f.fetch.asked, tc.asked)
			}
			f.wantRow(t, "lunch", tc.spend)
			if tc.counted {
				f.wantRow(t, "count", tc.count)
			}
		})
	}
}

func TestCommitWithRatesFailsWhenARequiredRateIsUnavailable(t *testing.T) {
	t.Parallel()
	t.Run("連網取不到", func(t *testing.T) {
		f := newRateFixture(t, true)
		f.fetch.rates = map[rules.RateDay]rules.Rate{spendDay: 0.21}
		version := f.version(t)
		if _, err := f.commit(context.Background(), nil, rateOptions{}); inputCode(err) != rules.CodeMarketRateUnavailable {
			t.Errorf("得到 %v，要 %s", err, rules.CodeMarketRateUnavailable)
		}
		if len(f.fetch.asked) != 2 {
			t.Errorf("查詢 = %v，每個匯率只查 1 次", f.fetch.asked)
		}
		f.wantNothingWritten(t, version)
	})
	t.Run("離線", func(t *testing.T) {
		f := newRateFixture(t, true)
		version := f.version(t)
		_, err := f.commit(context.Background(), nil, rateOptions{Offline: true})
		var missing *rules.MissingError
		if !errors.As(err, &missing) || !slices.ContainsFunc(missing.Items, func(it rules.MissingItem) bool { return it.Required && it.Date == countDay.Date }) {
			t.Errorf("得到 %v，要列出必要匯率的 MissingError", err)
		}
		if len(f.fetch.asked) != 0 {
			t.Errorf("離線時仍查詢 %v", f.fetch.asked)
		}
		f.wantNothingWritten(t, version)
	})
}

func TestCommitWithRatesKeepsTheExpectedVersionAcrossTheRetry(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) *rateFixture {
		f := newRateFixture(t, false)
		f.fetch.rates = map[rules.RateDay]rules.Rate{spendDay: 0.21}
		f.fetch.before = func(ctx context.Context) {
			if _, err := f.store.Commit(ctx, []rules.Change{saveCash()}, f.now, rules.Rates{}); err != nil {
				t.Error(err)
			}
		}
		return f
	}
	t.Run("指定版本", func(t *testing.T) {
		f := setup(t)
		version := f.version(t)
		if _, err := f.commit(context.Background(), &version, rateOptions{}); !errors.Is(err, view.ErrVersionConflict) {
			t.Errorf("查詢匯率時帳本被改過，得到 %v，要 ErrVersionConflict", err)
		}
		f.wantNothingWritten(t, version+1)
	})
	t.Run("沒有指定版本", func(t *testing.T) {
		f := setup(t)
		version := f.version(t)
		if res, err := f.commit(context.Background(), nil, rateOptions{}); err != nil || res.LedgerVersion != version+2 {
			t.Errorf("= %+v（%v）", res, err)
		}
	})
	t.Run("版本已過期時不查詢匯率", func(t *testing.T) {
		f := setup(t)
		stale := f.version(t) - 1
		if _, err := f.commit(context.Background(), &stale, rateOptions{}); !errors.Is(err, view.ErrVersionConflict) || len(f.fetch.asked) != 0 {
			t.Errorf("得到 %v，查詢 %v", err, f.fetch.asked)
		}
	})
}

func TestCommitWithRatesStopsWhenCanceled(t *testing.T) {
	t.Parallel()
	f := newRateFixture(t, false)
	version := f.version(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.fetch.before = func(context.Context) { cancel() }
	if _, err := f.commit(ctx, nil, rateOptions{}); !errors.Is(err, context.Canceled) {
		t.Errorf("得到 %v，要 context.Canceled", err)
	}
	f.wantNothingWritten(t, version)
}

type rateTransport func(*http.Request) (*http.Response, error)

func (f rateTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestFetchRatesTriesTheNextProviderAfterTheFirstTimesOut(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var asked []string
		transport := rateTransport(func(req *http.Request) (*http.Response, error) {
			asked = append(asked, req.URL.Host)
			if req.URL.Host == "first.example" {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			if err := req.Context().Err(); err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"jpy":{"twd":0.2134}}`))}, nil
		})
		client := rates.New(rates.Config{
			HTTP: &http.Client{Transport: transport},
			URLs: []string{"https://first.example/{tag}/{code}", "https://second.example/{tag}/{code}"},
		})
		got, err := fetchRates(t.Context(), client, []rules.RateDay{spendDay})
		if err != nil || got[0].err != nil || got[0].rate != 0.2134 {
			t.Errorf("fetchRates() = %+v（%v），要改用第 2 個來源", got, err)
		}
		if want := []string{"first.example", "second.example"}; !slices.Equal(asked, want) {
			t.Errorf("查詢 = %v，要 %v", asked, want)
		}
	})
}

func TestFetchRatesStopsWaitingWhenCanceled(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		stalled := &fakeFetcher{before: func(ctx context.Context) { <-ctx.Done() }}
		if _, err := fetchRates(ctx, stalled, []rules.RateDay{spendDay}); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Errorf("得到 %v，等了 %v", err, time.Since(start))
		}
	})
}

func TestFetchRatesKeepsTheOrderAsked(t *testing.T) {
	t.Parallel()
	fetch := &fakeFetcher{rates: map[rules.RateDay]rules.Rate{spendDay: 0.21}}
	days := slices.Repeat([]rules.RateDay{spendDay, countDay}, rateWorkers)
	got, err := fetchRates(context.Background(), fetch, days)
	if err != nil || len(got) != len(days) {
		t.Fatalf("fetchRates() 有 %d 筆（%v）", len(got), err)
	}
	for i, item := range got {
		if (item.err == nil) != (days[i] == spendDay) {
			t.Errorf("第 %d 筆 = %+v，順序必須與查詢相同", i+1, item)
		}
	}
}

func TestRateFlags(t *testing.T) {
	t.Parallel()
	parse := func(args ...string) (*rateOptions, error) {
		fs := flag.NewFlagSet("tx add", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		opts := addRateFlags(fs)
		return opts, fs.Parse(args)
	}
	opts, err := parse("--offline", "--rate", "JPY:2026-11-05=0.21", "--rate=USD:2026-11-05=32.5")
	want := map[rules.RateDay]rules.Rate{spendDay: 0.21, {Currency: "USD", Date: "2026-11-05"}: 32.5}
	if err != nil || !opts.Offline || !maps.Equal(opts.ManualRates, want) {
		t.Errorf("= %+v（%v），要 %v", opts, err, want)
	}
	for _, raw := range []string{"", "0.21", "JPY=0.21", "JPY:2026-11-05", "JPY:2026-11-05=", "JPY:2026-11-05=0", "JPY:2026-11-05=-1", "JPY:2026-11-05=NaN",
		"JPY:2026-11-05=Inf", "TWD:2026-11-05=1", "jpy:2026-11-05=1", "BTC:2026-11-05=1", "JPY:2026-11-31=1", "JPY:2026-1-5=1"} {
		if _, err := parse("--rate", raw); err == nil {
			t.Errorf("--rate %q 應拒絕", raw)
		}
	}
	if _, err := parse("--rate", "JPY:2026-11-05=0.21", "--rate", "JPY:2026-11-05=0.22"); err == nil {
		t.Error("同一個匯率重複指定應拒絕")
	}
}
