package ledger_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func openExternalStore(t *testing.T, path string, opts ledger.OpenOptions) *ledger.Store {
	t.Helper()
	store, err := ledger.Open(context.Background(), path, opts)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func readOnce[T any](t *testing.T, path string, fn func(*ledger.Store) (T, error)) (res T, err error) {
	t.Helper()
	store := openExternalStore(t, path, ledger.OpenOptions{})
	defer func() {
		err = errors.Join(err, store.Close())
	}()
	return fn(store)
}

func seedExternalLedger(t *testing.T, filename string) (string, *ledger.Store) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), filename)
	defaults := rules.DefaultSettings()
	store := openExternalStore(t, path, ledger.OpenOptions{Defaults: &defaults})

	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	const k = rules.AmountScale
	cash := rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD"}
	shop := rules.Merchant{ID: "m1", Name: "鼎泰豐"}
	_, err := store.Commit(ctx, []rules.Change{
		rules.SavePaymentAccount{Account: cash},
		rules.NewTransaction{TxID: rules.OpeningTxID(cash.ID), CreatedAt: t0, Entry: rules.OpeningBalance{
			Date: "2026-11-01", PaymentAccountID: cash.ID, Amount: 5000 * k,
		}},
		rules.SaveMerchant{Merchant: shop},
		rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k, ByCategory: map[string]int64{"food": 600 * k}}},
		rules.NewTransaction{TxID: "tx-1", CreatedAt: t0.Add(time.Minute), Entry: rules.Expense{
			Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: cash.ID, MerchantID: shop.ID,
			Item: "小籠包", Amount: 250 * k, Currency: "TWD",
		}},
	}, t0, rules.Rates{})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	return path, store
}

func TestPureGoReadMonthReturnsConsistentTransactionsBudgetSettingsAndStamp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const k = rules.AmountScale
	_, store := seedExternalLedger(t, "pure.db")
	t.Cleanup(func() { _ = store.Close() })

	got, err := store.ReadMonth(ctx, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Stamp.IsZero() || got.Stamp.StoreID == 0 || got.Stamp.Generation != 1 || got.Stamp.Version != 1 {
		t.Fatalf("ReadStamp = %+v，要 StoreID > 0、Generation 1、Version 1", got.Stamp)
	}
	if got.Home.Month != "2026-11" || got.Home.Expense != 250*k || len(got.Home.Days) != 1 {
		t.Fatalf("Home = %+v，要 2026-11、支出 250、1 天", got.Home)
	}
	if tx := got.Home.Days[0].Transactions[0]; tx.Row.ID != "tx-1" || tx.MerchantName != "鼎泰豐" {
		t.Fatalf("交易列 = %+v，要 tx-1 與店家鼎泰豐", tx)
	}
	if got.Budget.Month != "2026-11" || got.Budget.TotalLimit != 1000*k || got.Budget.TotalSpent != 250*k || got.Budget.Remaining != 750*k {
		t.Fatalf("Budget = %+v，要上限 1000、已花 250、剩餘 750", got.Budget)
	}
	foundMerchant := false
	for _, m := range got.Settings.Merchants {
		if m.ID == "m1" && m.Name == "鼎泰豐" {
			foundMerchant = true
			break
		}
	}
	if !foundMerchant {
		t.Fatalf("Settings.Merchants = %+v，缺少店家鼎泰豐", got.Settings.Merchants)
	}
}

func TestReopeningLedgerInvalidatesPreviousReadStamp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reopen.db")
	defaults := rules.DefaultSettings()
	first := openExternalStore(t, path, ledger.OpenOptions{Defaults: &defaults})
	raw, _, err := first.SnapshotBytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := first.VerifyAndSwap(ctx, raw, ledger.CurrentUserVersion, nil); err != nil {
		t.Fatal(err)
	}
	before, err := first.ReadMonth(ctx, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
	if err != nil {
		t.Fatal(err)
	}
	if before.Stamp.Generation != 2 {
		t.Fatalf("替換後第一個實例世代 = %d，要 2", before.Stamp.Generation)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second := openExternalStore(t, path, ledger.OpenOptions{})
	t.Cleanup(func() { _ = second.Close() })
	after, err := second.ReadMonth(ctx, view.MonthRequest{Month: "2026-11", Today: "2026-11-10"})
	if err != nil {
		t.Fatal(err)
	}
	if after.Stamp.Generation != 1 {
		t.Fatalf("重開後新實例世代 = %d，要 1", after.Stamp.Generation)
	}
	if before.Stamp.SameStore(after.Stamp) {
		t.Fatalf("重開前後標記 %+v 與 %+v 不得視為同一實例", before.Stamp, after.Stamp)
	}
	if c, ok := before.Stamp.Compare(after.Stamp); ok || c != 0 {
		t.Fatalf("舊實例高世代標記不得支配新實例：Compare = (%d, %v)，要 (0, false)", c, ok)
	}
	if c, ok := after.Stamp.Compare(before.Stamp); ok || c != 0 {
		t.Fatalf("新實例與舊實例標記不得比較：Compare = (%d, %v)，要 (0, false)", c, ok)
	}
}

func TestPureGoCompositeOneShotReadsWithoutHoldingStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const k = rules.AmountScale
	path, setup := seedExternalLedger(t, "oneshot.db")
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}

	q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
	drill := view.StatsDrillFilter{Query: q, CategoryID: "food"}

	overview, err := readOnce(t, path, func(s *ledger.Store) (view.OverviewResult, error) {
		return s.ReadOverview(ctx, view.OverviewRequest{
			Month:     "2026-11",
			Today:     "2026-11-10",
			Search:    &view.SearchRequest{Query: "小籠包", Limit: ledger.NoLimit},
			AccountID: "cash",
			Stats:     &view.StatsRequest{Query: q, Drill: &drill, BudgetMonth: "2026-11", Today: "2026-11-10"},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if overview.Stamp.IsZero() || overview.Home.Expense != 250*k || overview.Budget.TotalSpent != 250*k {
		t.Fatalf("Overview 核心資料不符：stamp=%+v home=%d budget=%d", overview.Stamp, overview.Home.Expense/k, overview.Budget.TotalSpent/k)
	}
	if overview.Search == nil || len(overview.Search.Rows) != 1 || overview.Search.Stamp != overview.Stamp {
		t.Fatalf("Overview Search 不符：%+v", overview.Search)
	}
	if overview.Account == nil || overview.Account.Summary.Balance != 4750*k {
		t.Fatalf("Overview Account 不符：%+v", overview.Account)
	}
	if overview.Stats == nil || overview.Stats.Data.Total != 250*k || len(overview.Stats.DrillRows) != 1 || overview.Stats.Stamp != overview.Stamp {
		t.Fatalf("Overview Stats 不符：%+v", overview.Stats)
	}

	statsRes, err := readOnce(t, path, func(s *ledger.Store) (view.StatsResult, error) {
		return s.ReadStats(ctx, view.StatsRequest{Query: q, Drill: &drill, BudgetMonth: "2026-11", Today: "2026-11-10"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if statsRes.Stamp.IsZero() || statsRes.Data.Total != 250*k || len(statsRes.DrillRows) != 1 || statsRes.BudgetStatus.TotalSpent != 250*k || len(statsRes.Settings.Categories) == 0 {
		t.Fatalf("ReadStats 結果不符：%+v", statsRes)
	}

	searchRes, err := readOnce(t, path, func(s *ledger.Store) (view.SearchResult, error) {
		return s.ReadSearch(ctx, view.SearchRequest{Query: "鼎泰豐", Limit: ledger.NoLimit})
	})
	if err != nil {
		t.Fatal(err)
	}
	if searchRes.Stamp.IsZero() || len(searchRes.Rows) != 1 || searchRes.Rows[0].MerchantName != "鼎泰豐" || len(searchRes.Settings.Merchants) == 0 {
		t.Fatalf("ReadSearch 結果不符：%+v", searchRes)
	}

	accountRes, err := readOnce(t, path, func(s *ledger.Store) (view.AccountResult, error) {
		return s.ReadAccount(ctx, view.AccountRequest{AccountID: "cash"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if accountRes.Stamp.IsZero() || accountRes.Detail.Summary.Balance != 4750*k || len(accountRes.Detail.MonthGroups) != 1 || len(accountRes.Settings.PaymentAccounts) == 0 {
		t.Fatalf("ReadAccount 結果不符：%+v", accountRes)
	}

	stamps := []view.ReadStamp{overview.Stamp, statsRes.Stamp, searchRes.Stamp, accountRes.Stamp}
	for i := range stamps {
		for j := i + 1; j < len(stamps); j++ {
			if stamps[i].SameStore(stamps[j]) {
				t.Fatalf("每次重新開啟帳本的標記必須屬於不同實例：%d=%+v %d=%+v", i, stamps[i], j, stamps[j])
			}
			if c, ok := stamps[i].Compare(stamps[j]); ok || c != 0 {
				t.Fatalf("不同實例的標記不得互相比較：(%d, %v)", c, ok)
			}
		}
	}
}
