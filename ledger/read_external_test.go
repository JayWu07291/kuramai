package ledger_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func TestPureGoReadMonthReturnsConsistentTransactionsBudgetSettingsAndStamp(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pure.db")
	defaults := rules.DefaultSettings()
	store, err := ledger.Open(ctx, path, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	const k = rules.AmountScale
	cash := rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD"}
	shop := rules.Merchant{ID: "m1", Name: "鼎泰豐"}
	_, err = store.Commit(ctx, []rules.Change{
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
		t.Fatal(err)
	}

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
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reopen.db")
	defaults := rules.DefaultSettings()
	first, err := ledger.Open(ctx, path, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		t.Fatal(err)
	}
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

	second, err := ledger.Open(ctx, path, ledger.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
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
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "oneshot.db")
	defaults := rules.DefaultSettings()
	setup, err := ledger.Open(ctx, path, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	const k = rules.AmountScale
	cash := rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD"}
	shop := rules.Merchant{ID: "m1", Name: "鼎泰豐"}
	_, err = setup.Commit(ctx, []rules.Change{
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
		t.Fatal(err)
	}
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}

	q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
	drill := view.StatsDrillFilter{Query: q, CategoryID: "food"}

	openOneShot := func(t *testing.T) *ledger.Store {
		t.Helper()
		s, err := ledger.Open(ctx, path, ledger.OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	s1 := openOneShot(t)
	overview, err := s1.ReadOverview(ctx, view.OverviewRequest{
		Month:       "2026-11",
		Today:       "2026-11-10",
		SearchQuery: "小籠包",
		SearchLimit: ledger.NoLimit,
		AccountID:   cash.ID,
		Stats:       &view.StatsRequest{Query: q, Drill: &drill, BudgetMonth: "2026-11", Today: "2026-11-10"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s1.Close(); err != nil {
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

	s2 := openOneShot(t)
	statsRes, err := s2.ReadStats(ctx, view.StatsRequest{Query: q, Drill: &drill, BudgetMonth: "2026-11", Today: "2026-11-10"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.Close(); err != nil {
		t.Fatal(err)
	}
	if statsRes.Stamp.IsZero() || statsRes.Data.Total != 250*k || len(statsRes.DrillRows) != 1 || statsRes.BudgetStatus.TotalSpent != 250*k || len(statsRes.Settings.Categories) == 0 {
		t.Fatalf("ReadStats 結果不符：%+v", statsRes)
	}

	s3 := openOneShot(t)
	searchRes, err := s3.ReadSearch(ctx, view.SearchRequest{Query: "鼎泰豐", Limit: ledger.NoLimit})
	if err != nil {
		t.Fatal(err)
	}
	if err := s3.Close(); err != nil {
		t.Fatal(err)
	}
	if searchRes.Stamp.IsZero() || len(searchRes.Rows) != 1 || searchRes.Rows[0].MerchantName != "鼎泰豐" || len(searchRes.Settings.Merchants) == 0 {
		t.Fatalf("ReadSearch 結果不符：%+v", searchRes)
	}

	s4 := openOneShot(t)
	accountRes, err := s4.ReadAccount(ctx, view.AccountRequest{AccountID: cash.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := s4.Close(); err != nil {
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
