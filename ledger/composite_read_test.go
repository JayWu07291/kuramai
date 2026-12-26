package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

func categoryName(set rules.Settings, id string) string {
	for _, c := range set.Categories {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

func isSettingsBudgetQuery(sql string) bool {
	return strings.Contains(sql, "FROM budgets ORDER BY category_id")
}

func isBudgetStatusQuery(sql string) bool {
	return strings.Contains(sql, "SELECT s.category_id, SUM(t.subcat_amount)")
}

func countMatchingQueries(seen []string, match func(string) bool) int {
	n := 0
	for _, sql := range seen {
		if match(sql) {
			n++
		}
	}
	return n
}

func countSettingsQueries(seen []string) int {
	return countMatchingQueries(seen, isSettingsBudgetQuery)
}

func countBudgetQueries(seen []string) int {
	return countMatchingQueries(seen, isBudgetStatusQuery)
}

func TestReadSearchConsistencyAcrossSameStoreAndSecondConnectionWrites(t *testing.T) {
	t.Parallel()
	runForEachWriter(t, func(t *testing.T, s, writer *Store) {
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "舊拉麵"}},
			rules.NewTransaction{TxID: "tx-1", CreatedAt: at(1), Entry: rules.Expense{
				Date: "2026-11-02", SubcategoryID: "lunch", PaymentAccountID: "cash", MerchantID: "m1",
				Item: "拉麵", Amount: 220 * k, Currency: "TWD",
			}},
		)

		seen := recordQueries(s)
		rounds := onReadStepOnce(s, stepSettings, func() {
			mustCommit(t, writer, at(2), rules.Rates{},
				rules.SaveCategory{Category: rules.Category{ID: "food", Kind: rules.KindExpense, Name: "美食", SortOrder: 1}},
				rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "新拉麵"}},
				rules.NewTransaction{TxID: "tx-2", CreatedAt: at(2), Entry: rules.Expense{
					Date: "2026-11-03", SubcategoryID: "lunch", PaymentAccountID: "cash", MerchantID: "m1",
					Item: "拉麵加蛋", Amount: 260 * k, Currency: "TWD",
				}},
			)
		})

		got, err := s.ReadSearch(bg, view.SearchRequest{Query: "拉麵", Limit: NoLimit})
		if err != nil {
			t.Fatal(err)
		}
		if *rounds != 2 {
			t.Fatalf("執行了 %d 輪，要 2 輪", *rounds)
		}
		if got.Stamp.Generation != 1 || got.Stamp.Version != 3 {
			t.Fatalf("標記 = %+v，要 Gen 1、Ver 3", got.Stamp)
		}
		if got.Query != "拉麵" || len(got.Rows) != 2 {
			t.Fatalf("搜尋結果 Query=%q Rows=%d，要「拉麵」與 2 筆", got.Query, len(got.Rows))
		}
		if cat := categoryName(got.Settings, "food"); cat != "美食" {
			t.Fatalf("設定主類別 = %q，要「美食」", cat)
		}
		if got.Rows[0].CategoryName != "美食" || got.Rows[0].MerchantName != "新拉麵" {
			t.Fatalf("交易列主類別=%q 店家=%q，要「美食」「新拉麵」", got.Rows[0].CategoryName, got.Rows[0].MerchantName)
		}
		if merchantName(got.Settings, "m1") != "新拉麵" {
			t.Fatalf("設定店家 = %q，要「新拉麵」", merchantName(got.Settings, "m1"))
		}
		if n := countSettingsQueries(*seen); n != 2 {
			t.Fatalf("2 輪合計應只讀 2 次設定，實際 %d 次", n)
		}
	})
}

func TestReadSearchQueryCountAndStepRetryAndErrors(t *testing.T) {
	t.Parallel()
	t.Run("reads settings once per round", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{}, spend("tx-1", "2026-11-02", "cash", 100*k, at(1)))
		seen := recordQueries(s)

		got, err := s.ReadSearch(bg, view.SearchRequest{Query: "午餐", Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Rows) != 1 || got.Stamp.Version != 2 {
			t.Fatalf("結果 Rows=%d Stamp=%+v，要 1 筆與 Ver 2", len(got.Rows), got.Stamp)
		}
		if n := countSettingsQueries(*seen); n != 1 {
			t.Fatalf("單輪應只讀 1 次設定，實際 %d 次", n)
		}
	})

	t.Run("step discards conflict error and retries", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		injected := errors.New("search transient failure")
		rounds := onReadStepOnce(s, stepSettings, func() {
			mustCommit(t, other, at(1), rules.Rates{}, spend("tx-1", "2026-11-02", "cash", 90*k, at(1)))
		})
		failQueries(s, func(sql string) error {
			if *rounds == 1 && strings.Contains(sql, "FROM transactions") {
				return injected
			}
			return nil
		})

		op := s.StartSearchRead(view.SearchRequest{Query: "午餐", Limit: NoLimit})
		got, retry, err := op.Step(bg)
		if !retry || !errors.Is(err, view.ErrVersionConflict) || errors.Is(err, injected) || !got.Stamp.IsZero() {
			t.Fatalf("第 1 輪衝突應捨棄錯誤並要求重試：retry=%v err=%v stamp=%+v", retry, err, got.Stamp)
		}
		got, retry, err = op.Step(bg)
		if retry || err != nil || len(got.Rows) != 1 || got.Stamp.Version != 2 {
			t.Fatalf("第 2 輪應成功：retry=%v err=%v rows=%d stamp=%+v", retry, err, len(got.Rows), got.Stamp)
		}
	})

	t.Run("step exhausts four attempt limit on persistent conflict", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		rounds := onReadStep(s, stepSettings, 0, func(hit int) {
			mustCommit(t, other, at(hit), rules.Rates{}, spend(fmt.Sprintf("tx-%d", hit), "2026-11-02", "cash", 10*k, at(hit)))
		})

		op := s.StartSearchRead(view.SearchRequest{Query: "午餐", Limit: NoLimit})
		for attempt := 1; attempt <= MaxReadAttempts; attempt++ {
			got, retry, err := op.Step(bg)
			wantRetry := attempt < MaxReadAttempts
			if retry != wantRetry || !errors.Is(err, view.ErrVersionConflict) || !got.Stamp.IsZero() {
				t.Fatalf("第 %d 輪結果 retry=%v err=%v stamp=%+v，要 retry=%v 與 ErrVersionConflict", attempt, retry, err, got.Stamp, wantRetry)
			}
		}
		got, retry, err := op.Step(bg)
		if retry || !errors.Is(err, view.ErrVersionConflict) || !got.Stamp.IsZero() || *rounds != MaxReadAttempts {
			t.Fatalf("耗盡後再次呼叫應直接回傳終止錯誤：retry=%v err=%v stamp=%+v rounds=%d", retry, err, got.Stamp, *rounds)
		}
	})

	t.Run("stable error fails immediately without retry", func(t *testing.T) {
		s, _ := newStore(t)
		injected := errors.New("search stable failure")
		rounds := countReadRounds(s)
		failQueries(s, func(sql string) error {
			if strings.Contains(sql, "FROM transactions") {
				return injected
			}
			return nil
		})

		_, err := s.ReadSearch(bg, view.SearchRequest{Query: "午餐"})
		if !errors.Is(err, injected) || *rounds != 1 {
			t.Fatalf("版本穩定錯誤應直接回傳且不重試：err=%v rounds=%d", err, *rounds)
		}
	})

	t.Run("empty query still returns consistent settings and stamp", func(t *testing.T) {
		s, _ := newStore(t)
		got, err := s.ReadSearch(context.Background(), view.SearchRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if got.Stamp.IsZero() || len(got.Rows) != 0 || len(got.Settings.Categories) == 0 {
			t.Fatalf("空查詢結果 Stamp=%+v Rows=%d Categories=%d", got.Stamp, len(got.Rows), len(got.Settings.Categories))
		}
	})
}

func accountName(set rules.Settings, id string) string {
	for _, a := range set.PaymentAccounts {
		if a.ID == id {
			return a.Name
		}
	}
	return ""
}

type afterQueryQuerier struct {
	inner querier
	after func(sql string, rows sqlite.Rows, err error)
}

func (a *afterQueryQuerier) Query(ctx context.Context, sql string, args ...any) (sqlite.Rows, error) {
	rows, err := a.inner.Query(ctx, sql, args...)
	if a.after != nil {
		a.after(sql, rows, err)
	}
	return rows, err
}

func TestReadAccountConsistencyAcrossSameStoreAndSecondConnectionWrites(t *testing.T) {
	t.Parallel()
	runForEachWriter(t, func(t *testing.T, s, writer *Store) {
		mustCommit(t, s, at(1), rules.Rates{},
			spend("tx-1", "2026-11-02", "cash", 100*k, at(1)),
		)

		seen := recordQueries(s)
		rounds := onReadStepOnce(s, stepSettings, func() {
			mustCommit(t, writer, at(2), rules.Rates{},
				rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "cash", Name: "日常現金", Kind: rules.AccountCash, Currency: "TWD"}},
				spend("tx-2", "2026-11-05", "cash", 250*k, at(2)),
			)
		})

		got, err := s.ReadAccount(bg, view.AccountRequest{AccountID: "cash"})
		if err != nil {
			t.Fatal(err)
		}
		if *rounds != 2 {
			t.Fatalf("執行了 %d 輪，要 2 輪", *rounds)
		}
		if got.Stamp.Generation != 1 || got.Stamp.Version != 3 {
			t.Fatalf("標記 = %+v，要 Gen 1、Ver 3", got.Stamp)
		}
		if got.Detail.Summary.Account.Name != "日常現金" || accountName(got.Settings, "cash") != "日常現金" {
			t.Fatalf("摘要帳戶=%q 設定帳戶=%q，要一致為「日常現金」", got.Detail.Summary.Account.Name, accountName(got.Settings, "cash"))
		}
		wantBalance := int64(1000-100-250) * k
		if got.Detail.Summary.Balance != wantBalance {
			t.Fatalf("帳上餘額 = %d，要 %d", got.Detail.Summary.Balance/k, wantBalance/k)
		}
		if got.Detail.OpeningRow == nil || len(got.Detail.MonthGroups) != 1 || len(got.Detail.MonthGroups[0].Transactions) != 2 {
			t.Fatalf("期初=%v 月份群=%+v，要 1 筆期初與 2 筆交易", got.Detail.OpeningRow != nil, got.Detail.MonthGroups)
		}
		if got.Detail.MonthGroups[0].MonthNet != -350*k {
			t.Fatalf("當月淨變動 = %d，要 -350", got.Detail.MonthGroups[0].MonthNet/k)
		}
		if n := countSettingsQueries(*seen); n != 2 {
			t.Fatalf("2 輪合計應只讀 2 次設定，實際 %d 次", n)
		}
	})

	t.Run("second_connection_between_summary_and_transactions", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		mustCommit(t, s, at(1), rules.Rates{},
			spend("tx-1", "2026-11-02", "cash", 100*k, at(1)),
		)

		rounds := countReadRounds(s)
		interleaved := false
		sawOldSummary := false
		sawNewNetInRound1 := false
		s.wrapQuerier = func(inner querier) querier {
			return &afterQueryQuerier{
				inner: inner,
				after: func(sql string, rows sqlite.Rows, err error) {
					if err != nil {
						return
					}
					if !interleaved && strings.Contains(sql, "FROM payment_accounts p WHERE p.id = ?") {
						if len(rows.Values) == 1 && integer(rows.Values[0][8]) == 900*k {
							sawOldSummary = true
						}
						interleaved = true
						mustCommit(t, other, at(2), rules.Rates{},
							rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "cash", Name: "日常現金", Kind: rules.AccountCash, Currency: "TWD"}},
							spend("tx-2", "2026-11-05", "cash", 250*k, at(2)),
						)
						return
					}
					if interleaved && *rounds == 1 && strings.Contains(sql, "FROM v_account_ledger") && strings.Contains(sql, "GROUP BY 1") {
						if len(rows.Values) == 1 && integer(rows.Values[0][1]) == -350*k {
							sawNewNetInRound1 = true
						}
					}
				},
			}
		}

		got, err := s.ReadAccount(bg, view.AccountRequest{AccountID: "cash"})
		if err != nil {
			t.Fatal(err)
		}
		if !interleaved || !sawOldSummary || !sawNewNetInRound1 {
			t.Fatalf("第 1 輪應於摘要與交易查詢之間交錯寫入並讀到混合結果：interleaved=%v sawOldSummary=%v sawNewNetInRound1=%v", interleaved, sawOldSummary, sawNewNetInRound1)
		}
		if *rounds != 2 {
			t.Fatalf("偵測到跨查詢寫入應重試為 2 輪，實際 %d 輪", *rounds)
		}
		if got.Stamp.Generation != 1 || got.Stamp.Version != 3 {
			t.Fatalf("標記 = %+v，要 Gen 1、Ver 3", got.Stamp)
		}
		if got.Detail.Summary.Account.Name != "日常現金" || accountName(got.Settings, "cash") != "日常現金" {
			t.Fatalf("摘要帳戶=%q 設定帳戶=%q，要一致為「日常現金」", got.Detail.Summary.Account.Name, accountName(got.Settings, "cash"))
		}
		wantBalance := int64(1000-100-250) * k
		if got.Detail.Summary.Balance != wantBalance {
			t.Fatalf("帳上餘額 = %d，要 %d", got.Detail.Summary.Balance/k, wantBalance/k)
		}
		if got.Detail.OpeningRow == nil || len(got.Detail.MonthGroups) != 1 || got.Detail.MonthGroups[0].MonthNet != -350*k || len(got.Detail.MonthGroups[0].Transactions) != 2 {
			t.Fatalf("第 2 輪應回傳一致的帳戶資料：opening=%v groups=%+v", got.Detail.OpeningRow != nil, got.Detail.MonthGroups)
		}
	})
}

func TestReadAccountQueryCountAndErrors(t *testing.T) {
	t.Parallel()
	t.Run("reads settings once per round", func(t *testing.T) {
		s, _ := newStore(t)
		seen := recordQueries(s)

		got, err := s.ReadAccount(bg, view.AccountRequest{AccountID: "cash"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Stamp.Version != 1 || got.Detail.Summary.Account.ID != "cash" {
			t.Fatalf("結果 Stamp=%+v Account=%+v", got.Stamp, got.Detail.Summary.Account)
		}
		if n := countSettingsQueries(*seen); n != 1 {
			t.Fatalf("單輪應只讀 1 次設定，實際 %d 次", n)
		}
	})

	t.Run("missing account fails immediately when version is stable", func(t *testing.T) {
		s, _ := newStore(t)
		rounds := countReadRounds(s)
		_, err := s.ReadAccount(bg, view.AccountRequest{AccountID: "missing-account"})
		if err == nil {
			t.Fatal("不存在的付款帳戶應回傳錯誤")
		}
		if *rounds != 1 {
			t.Fatalf("版本穩定時不應重試，執行了 %d 輪", *rounds)
		}
	})

	t.Run("step retries when account is created mid-round", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		onReadStepOnce(s, stepSettings, func() {
			acc := rules.PaymentAccount{ID: "card", Name: "新帳戶", Kind: rules.AccountBank, Currency: "TWD"}
			mustCommit(t, other, at(1), rules.Rates{},
				rules.SavePaymentAccount{Account: acc},
				rules.NewTransaction{TxID: rules.OpeningTxID(acc.ID), CreatedAt: at(1), Entry: rules.OpeningBalance{
					Date: "2026-11-01", PaymentAccountID: acc.ID, Amount: 1200 * k,
				}},
			)
		})

		op := s.StartAccountRead(view.AccountRequest{AccountID: "card"})
		got, retry, err := op.Step(bg)
		if !retry || !errors.Is(err, view.ErrVersionConflict) || !got.Stamp.IsZero() {
			t.Fatalf("第 1 輪衝突應捨棄錯誤並要求重試：retry=%v err=%v stamp=%+v", retry, err, got.Stamp)
		}
		got, retry, err = op.Step(bg)
		if retry || err != nil || got.Detail.Summary.Balance != 1200*k || got.Stamp.Version != 2 {
			t.Fatalf("第 2 輪應成功取得新帳戶：retry=%v err=%v balance=%d stamp=%+v", retry, err, got.Detail.Summary.Balance/k, got.Stamp)
		}
	})
}

func TestReadStatsConsistencyAcrossSameStoreAndSecondConnectionWrites(t *testing.T) {
	t.Parallel()
	runForEachWriter(t, func(t *testing.T, s, writer *Store) {
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k, ByCategory: map[string]int64{"food": 600 * k}}},
			spend("tx-1", "2026-11-02", "cash", 120*k, at(1)),
		)

		rounds := onReadStepOnce(s, stepStats, func() {
			mustCommit(t, writer, at(2), rules.Rates{},
				rules.SaveCategory{Category: rules.Category{ID: "food", Kind: rules.KindExpense, Name: "美食", SortOrder: 1}},
				rules.SaveBudget{Budget: rules.Budget{Total: 2000 * k, ByCategory: map[string]int64{"food": 1200 * k}}},
				spend("tx-2", "2026-11-06", "cash", 180*k, at(2)),
			)
		})

		q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
		prev := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-10"}
		drill := view.StatsDrillFilter{Query: q, CategoryID: "food"}
		got, err := s.ReadStats(bg, view.StatsRequest{
			Query:       q,
			Prev:        &prev,
			Drill:       &drill,
			BudgetMonth: "2026-11",
			Today:       "2026-11-10",
		})
		if err != nil {
			t.Fatal(err)
		}
		if *rounds != 2 {
			t.Fatalf("執行了 %d 輪，要 2 輪", *rounds)
		}
		if got.Stamp.Generation != 1 || got.Stamp.Version != 3 {
			t.Fatalf("標記 = %+v，要 Gen 1、Ver 3", got.Stamp)
		}
		if got.StatsErr != nil || got.DrillErr != nil || got.ThisMonthBudgetErr != nil || got.BudgetErr != nil {
			t.Fatalf("不應有局部錯誤：stats=%v drill=%v this=%v budget=%v", got.StatsErr, got.DrillErr, got.ThisMonthBudgetErr, got.BudgetErr)
		}
		if got.Data.Total != 300*k || len(got.DrillRows) != 2 {
			t.Fatalf("統計總額=%d 交易筆數=%d，要 300 與 2 筆", got.Data.Total/k, len(got.DrillRows))
		}
		if got.PrevData == nil || got.PrevData.Total != 0 || got.FirstTransactionDate != "2026-11-02" {
			t.Fatalf("前期=%+v 最早交易日=%q", got.PrevData, got.FirstTransactionDate)
		}
		if got.ThisMonthBudget.TotalLimit != 2000*k || got.ThisMonthBudget.TotalSpent != 300*k {
			t.Fatalf("本月預算 = %+v，要上限 2000、已花 300", got.ThisMonthBudget)
		}
		if got.BudgetStatus.TotalLimit != 2000*k || got.BudgetStatus.TotalSpent != 300*k || got.BudgetSpent.Total != 300*k {
			t.Fatalf("預算頁資料不一致：status=%+v spent=%d", got.BudgetStatus, got.BudgetSpent.Total/k)
		}
		if categoryName(got.Settings, "food") != "美食" || got.Data.Categories[0].Name != "美食" || got.BudgetSpent.Categories[0].Name != "美食" {
			t.Fatalf("設定與統計主類別名稱不一致：settings=%q stats=%q budgetSpent=%q",
				categoryName(got.Settings, "food"), got.Data.Categories[0].Name, got.BudgetSpent.Categories[0].Name)
		}
	})
}

func TestReadStatsQueryCountsAndBudgetCaching(t *testing.T) {
	t.Parallel()
	q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}

	t.Run("same month shares settings and budget query", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-02", "cash", 150*k, at(1)),
		)
		seen := recordQueries(s)

		got, err := s.ReadStats(bg, view.StatsRequest{Query: q, BudgetMonth: "2026-11", Today: "2026-11-10"})
		if err != nil {
			t.Fatal(err)
		}
		if got.ThisMonthBudget.TotalSpent != 150*k || got.BudgetStatus.TotalSpent != 150*k {
			t.Fatalf("預算已花不一致：this=%d page=%d", got.ThisMonthBudget.TotalSpent/k, got.BudgetStatus.TotalSpent/k)
		}
		if n := countSettingsQueries(*seen); n != 1 {
			t.Fatalf("單輪應只讀 1 次設定，實際 %d 次", n)
		}
		if n := countBudgetQueries(*seen); n != 1 {
			t.Fatalf("同月同基準日應只查 1 次預算，實際 %d 次", n)
		}
	})

	t.Run("different budget month queries budget twice", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-02", "cash", 150*k, at(1)),
		)
		seen := recordQueries(s)

		got, err := s.ReadStats(bg, view.StatsRequest{Query: q, BudgetMonth: "2026-10", Today: "2026-11-10"})
		if err != nil {
			t.Fatal(err)
		}
		if got.ThisMonthBudget.Month != "2026-11" || got.ThisMonthBudget.TotalSpent != 150*k {
			t.Fatalf("本月預算 = %+v", got.ThisMonthBudget)
		}
		if got.BudgetStatus.Month != "2026-10" || got.BudgetStatus.TotalSpent != 0 {
			t.Fatalf("10 月預算 = %+v", got.BudgetStatus)
		}
		if n := countSettingsQueries(*seen); n != 1 {
			t.Fatalf("單輪應只讀 1 次設定，實際 %d 次", n)
		}
		if n := countBudgetQueries(*seen); n != 2 {
			t.Fatalf("跨月應查 2 次預算，實際 %d 次", n)
		}
	})

	t.Run("failed budget query is not cached within same round", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-02", "cash", 150*k, at(1)),
		)
		injected := errors.New("first budget query failed")
		budgetCalls := 0
		seen := failQueries(s, func(sql string) error {
			if isBudgetStatusQuery(sql) {
				budgetCalls++
				if budgetCalls == 1 {
					return injected
				}
			}
			return nil
		})

		got, err := s.ReadStats(bg, view.StatsRequest{Query: q, BudgetMonth: "2026-11", Today: "2026-11-10"})
		if err != nil {
			t.Fatalf("局部預算錯誤不應讓整批失敗：%v", err)
		}
		if !errors.Is(got.ThisMonthBudgetErr, injected) {
			t.Fatalf("本月預算錯誤 = %v，要 %v", got.ThisMonthBudgetErr, injected)
		}
		if got.BudgetErr != nil || got.BudgetStatus.TotalSpent != 150*k {
			t.Fatalf("失敗的預算結果不得快取，第二次查詢應成功：err=%v status=%+v", got.BudgetErr, got.BudgetStatus)
		}
		if n := countBudgetQueries(*seen); n != 2 {
			t.Fatalf("失敗後同月再查應重新查 SQL 2 次，實際 %d 次", n)
		}
	})

	t.Run("conflict retry re-queries settings and budget", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-02", "cash", 100*k, at(1)),
		)
		seen := recordQueries(s)
		onReadStepOnce(s, stepBudget, func() {
			mustCommit(t, other, at(2), rules.Rates{},
				rules.SaveBudget{Budget: rules.Budget{Total: 3000 * k}},
				spend("tx-2", "2026-11-03", "cash", 200*k, at(2)),
			)
		})

		got, err := s.ReadStats(bg, view.StatsRequest{Query: q, BudgetMonth: "2026-11", Today: "2026-11-10"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Stamp.Version != 3 || got.ThisMonthBudget.TotalLimit != 3000*k || got.BudgetStatus.TotalSpent != 300*k {
			t.Fatalf("重試後應取得新預算與支出：stamp=%+v this=%+v page=%+v", got.Stamp, got.ThisMonthBudget, got.BudgetStatus)
		}
		if n := countSettingsQueries(*seen); n != 2 {
			t.Fatalf("2 輪合計應查 2 次設定，實際 %d 次", n)
		}
		if n := countBudgetQueries(*seen); n != 2 {
			t.Fatalf("每輪 1 次預算、共 2 輪應查 2 次預算，實際 %d 次", n)
		}
	})
}

func TestReadStatsWithoutAQueryReadsOnlyTheBudgetAndDrill(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
		spend("tx-1", "2026-11-02", "cash", 150*k, at(1)),
	)
	drill := view.StatsDrillFilter{Query: view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}, CategoryID: "food"}
	for _, tc := range []struct {
		name  string
		drill *view.StatsDrillFilter
		steps []readStep
		rows  int
	}{
		{"budget only", nil, []readStep{stepSettings, stepBudget, stepStatsBudget}, 0},
		{"budget and drill", &drill, []readStep{stepSettings, stepStatsDrill, stepBudget, stepStatsBudget}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var steps []readStep
			s.afterReadStep = func(step readStep) { steps = append(steps, step) }
			got, err := s.ReadStats(bg, view.StatsRequest{Drill: tc.drill, BudgetMonth: "2026-11", Today: "2026-12-10"})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(steps, tc.steps) {
				t.Errorf("讀取步驟 %v，要 %v", steps, tc.steps)
			}
			if got.StatsErr != nil || got.DrillErr != nil || got.ThisMonthBudgetErr != nil || got.BudgetErr != nil {
				t.Fatalf("不應有局部錯誤：stats=%v drill=%v this=%v budget=%v", got.StatsErr, got.DrillErr, got.ThisMonthBudgetErr, got.BudgetErr)
			}
			if got.BudgetStatus.Month != "2026-11" || got.BudgetStatus.TotalSpent != 150*k || got.BudgetSpent.Total != 150*k || got.Stamp.IsZero() || got.Settings.Budget.Total != 1000*k {
				t.Errorf("11 月預算 = %+v，支出 %d，標記 %+v", got.BudgetStatus, got.BudgetSpent.Total/k, got.Stamp)
			}
			if got.FirstTransactionDate != "" || got.ThisMonthBudget.Month != "" || len(got.DrillRows) != tc.rows {
				t.Errorf("多讀了最早交易日 %q、本月預算 %+v 或 %d 筆交易", got.FirstTransactionDate, got.ThisMonthBudget, len(got.DrillRows))
			}
		})
	}
}

func TestReadStatsErrorIsolationAndConflictDiscard(t *testing.T) {
	t.Parallel()
	validQ := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}

	t.Run("core settings error fails whole batch when version is stable", func(t *testing.T) {
		s, _ := newStore(t)
		injected := errors.New("settings failed")
		failQueries(s, func(sql string) error {
			if isSettingsBudgetQuery(sql) {
				return injected
			}
			return nil
		})

		got, err := s.ReadStats(bg, view.StatsRequest{Query: validQ, BudgetMonth: "2026-11", Today: "2026-11-10"})
		if !errors.Is(err, injected) || !got.Stamp.IsZero() {
			t.Fatalf("核心設定錯誤應使整批失敗：err=%v stamp=%+v", err, got.Stamp)
		}
	})

	t.Run("partial stats drill and budget errors stay localized when version is stable", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-02", "cash", 100*k, at(1)),
		)
		badQuery := view.StatsQuery{Tab: "invalid", Period: view.PeriodMonth, Anchor: "2026-11"}
		badDrill := view.StatsDrillFilter{Query: badQuery}

		got, err := s.ReadStats(bg, view.StatsRequest{
			Query:       badQuery,
			Drill:       &badDrill,
			BudgetMonth: "2026-11",
			Today:       "2026-11-10",
		})
		if err != nil {
			t.Fatalf("局部錯誤不應讓整批失敗：%v", err)
		}
		if got.Stamp.Version != 2 || len(got.Settings.Categories) == 0 {
			t.Fatalf("標記與設定應正常回傳：stamp=%+v", got.Stamp)
		}
		if got.StatsErr == nil || got.DrillErr == nil {
			t.Fatalf("統計與交易列表錯誤應各自保留：stats=%v drill=%v", got.StatsErr, got.DrillErr)
		}
		if got.ThisMonthBudgetErr != nil || got.BudgetErr != nil {
			t.Fatalf("預算區塊應成功：this=%v budget=%v", got.ThisMonthBudgetErr, got.BudgetErr)
		}
		if got.ThisMonthBudget.TotalSpent != 100*k || got.BudgetStatus.TotalSpent != 100*k || got.BudgetSpent.Total != 100*k {
			t.Fatalf("預算成功項目應來自同一版：this=%+v page=%+v spent=%d", got.ThisMonthBudget, got.BudgetStatus, got.BudgetSpent.Total/k)
		}
	})

	t.Run("conflict discards partial errors and retries cleanly via Step", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		injected := errors.New("transient drill failure")
		rounds := onReadStepOnce(s, stepSettings, func() {
			mustCommit(t, other, at(1), rules.Rates{}, spend("tx-1", "2026-11-02", "cash", 110*k, at(1)))
		})
		failQueries(s, func(sql string) error {
			if *rounds == 1 && strings.Contains(sql, "LEFT JOIN subcategories") {
				return injected
			}
			return nil
		})

		drill := view.StatsDrillFilter{Query: validQ, CategoryID: "food"}
		op := s.StartStatsRead(view.StatsRequest{Query: validQ, Drill: &drill, BudgetMonth: "2026-11", Today: "2026-11-10"})
		got, retry, err := op.Step(bg)
		if !retry || !errors.Is(err, view.ErrVersionConflict) || got.DrillErr != nil || !got.Stamp.IsZero() {
			t.Fatalf("衝突輪必須捨棄局部錯誤並重試：retry=%v err=%v drillErr=%v stamp=%+v", retry, err, got.DrillErr, got.Stamp)
		}
		got, retry, err = op.Step(bg)
		if retry || err != nil || got.DrillErr != nil || len(got.DrillRows) != 1 || got.Data.Total != 110*k {
			t.Fatalf("第 2 輪應成功且無殘留錯誤：retry=%v err=%v drillErr=%v rows=%d total=%d",
				retry, err, got.DrillErr, len(got.DrillRows), got.Data.Total/k)
		}
	})
}

func TestReadOverviewConsistencyAcrossSameStoreAndSecondConnectionWrites(t *testing.T) {
	t.Parallel()
	runForEachWriter(t, func(t *testing.T, s, writer *Store) {
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "舊便當"}},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			rules.NewTransaction{TxID: "tx-1", CreatedAt: at(1), Entry: rules.Expense{
				Date: "2026-11-10", SubcategoryID: "lunch", PaymentAccountID: "cash", MerchantID: "m1",
				Item: "雞腿便當", Amount: 120 * k, Currency: "TWD",
			}},
		)

		rounds := onReadStepOnce(s, stepSearch, func() {
			mustCommit(t, writer, at(2), rules.Rates{},
				rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "新便當"}},
				rules.SaveBudget{Budget: rules.Budget{Total: 2500 * k}},
				rules.NewTransaction{TxID: "tx-2", CreatedAt: at(2), Entry: rules.Expense{
					Date: "2026-11-10", SubcategoryID: "lunch", PaymentAccountID: "cash", MerchantID: "m1",
					Item: "排骨便當", Amount: 180 * k, Currency: "TWD",
				}},
			)
		})

		q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
		drill := view.StatsDrillFilter{Query: q, CategoryID: "food"}
		got, err := s.ReadOverview(bg, view.OverviewRequest{
			Month:     "2026-11",
			Today:     "2026-11-10",
			Search:    &view.SearchRequest{Query: "便當", Limit: NoLimit},
			AccountID: "cash",
			Stats: &view.StatsRequest{
				Query:       q,
				Drill:       &drill,
				BudgetMonth: "2026-11",
				Today:       "2026-11-10",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if *rounds != 2 {
			t.Fatalf("執行了 %d 輪，要 2 輪", *rounds)
		}
		if got.Stamp.Generation != 1 || got.Stamp.Version != 3 {
			t.Fatalf("標記 = %+v，要 Gen 1、Ver 3", got.Stamp)
		}
		if got.SearchErr != nil || got.AccountErr != nil || got.Search == nil || got.Account == nil || got.Stats == nil {
			t.Fatalf("完整刷新選配應全部成功：search=%v(%v) account=%v(%v) stats=%v",
				got.Search != nil, got.SearchErr, got.Account != nil, got.AccountErr, got.Stats != nil)
		}
		if got.Search.Stamp != got.Stamp || got.Stats.Stamp != got.Stamp {
			t.Fatalf("內嵌標記不一致：overview=%+v search=%+v stats=%+v", got.Stamp, got.Search.Stamp, got.Stats.Stamp)
		}
		if got.Home.Expense != 300*k || got.Budget.TotalSpent != 300*k || got.Budget.TotalLimit != 2500*k {
			t.Fatalf("首頁與預算不一致：expense=%d spent=%d limit=%d", got.Home.Expense/k, got.Budget.TotalSpent/k, got.Budget.TotalLimit/k)
		}
		if len(got.Search.Rows) != 2 || got.Search.Rows[0].MerchantName != "新便當" || merchantName(got.Settings, "m1") != "新便當" {
			t.Fatalf("搜尋與設定不一致：rows=%d name=%q settings=%q", len(got.Search.Rows), got.Search.Rows[0].MerchantName, merchantName(got.Settings, "m1"))
		}
		if got.Account.Summary.Balance != 700*k || got.Accounts.CashAndBank[0].Balance != 700*k {
			t.Fatalf("帳戶餘額不一致：detail=%d list=%d", got.Account.Summary.Balance/k, got.Accounts.CashAndBank[0].Balance/k)
		}
		if got.SubcategoryUses.Counts["lunch"] != 2 || got.MerchantTagUses.Merchants.Counts["m1"] != 2 || !got.Streak.RecordedToday || got.Streak.Days != 1 {
			t.Fatalf("使用次數或連續天數不一致：sub=%v merch=%v streak=%+v", got.SubcategoryUses.Counts, got.MerchantTagUses.Merchants.Counts, got.Streak)
		}
		if got.Stats.Data.Total != 300*k || len(got.Stats.DrillRows) != 2 || got.Stats.ThisMonthBudget.TotalLimit != 2500*k || got.Stats.BudgetSpent.Total != 300*k {
			t.Fatalf("統計與預算頁不一致：total=%d drill=%d thisLimit=%d spent=%d",
				got.Stats.Data.Total/k, len(got.Stats.DrillRows), got.Stats.ThisMonthBudget.TotalLimit/k, got.Stats.BudgetSpent.Total/k)
		}
	})
}

func TestReadOverviewQueryCountsAndBudgetSharing(t *testing.T) {
	t.Parallel()
	q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}

	t.Run("same month and today queries settings once and budget once across overview and stats", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-05", "cash", 200*k, at(1)),
		)
		seen := recordQueries(s)

		got, err := s.ReadOverview(bg, view.OverviewRequest{
			Month:     "2026-11",
			Today:     "2026-11-10",
			Search:    &view.SearchRequest{Query: "午餐"},
			AccountID: "cash",
			Stats: &view.StatsRequest{
				Query:       q,
				BudgetMonth: "2026-11",
				Today:       "2026-11-10",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Budget.TotalSpent != 200*k || got.Stats.ThisMonthBudget.TotalSpent != 200*k || got.Stats.BudgetStatus.TotalSpent != 200*k {
			t.Fatalf("三處預算結果不一致：home=%d this=%d page=%d",
				got.Budget.TotalSpent/k, got.Stats.ThisMonthBudget.TotalSpent/k, got.Stats.BudgetStatus.TotalSpent/k)
		}
		if n := countSettingsQueries(*seen); n != 1 {
			t.Fatalf("單輪完整刷新應只讀 1 次設定，實際 %d 次", n)
		}
		if n := countBudgetQueries(*seen); n != 1 {
			t.Fatalf("首頁、本月與預算頁同月同基準日應只查 1 次預算，實際 %d 次", n)
		}
	})

	t.Run("nil search skips search while empty search request returns empty result", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{}, spend("tx-1", "2026-11-05", "cash", 200*k, at(1)))

		skipped, err := s.ReadOverview(bg, view.OverviewRequest{Month: "2026-11", Today: "2026-11-10"})
		if err != nil {
			t.Fatal(err)
		}
		if skipped.Search != nil || skipped.SearchErr != nil {
			t.Fatalf("未要求搜尋時 Search 應為 nil：search=%+v err=%v", skipped.Search, skipped.SearchErr)
		}

		empty, err := s.ReadOverview(bg, view.OverviewRequest{
			Month:  "2026-11",
			Today:  "2026-11-10",
			Search: &view.SearchRequest{},
		})
		if err != nil {
			t.Fatal(err)
		}
		if empty.Search == nil || empty.SearchErr != nil || len(empty.Search.Rows) != 0 || empty.Search.Stamp != empty.Stamp {
			t.Fatalf("空查詢搜尋應回傳空結果並帶同標記：search=%+v err=%v", empty.Search, empty.SearchErr)
		}
	})

	t.Run("different home month and budget month queries each distinct month", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-05", "cash", 200*k, at(1)),
		)
		seen := recordQueries(s)

		got, err := s.ReadOverview(bg, view.OverviewRequest{
			Month: "2026-10",
			Today: "2026-11-10",
			Stats: &view.StatsRequest{
				Query:       q,
				BudgetMonth: "2026-09",
				Today:       "2026-11-10",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Budget.Month != "2026-10" || got.Stats.ThisMonthBudget.Month != "2026-11" || got.Stats.BudgetStatus.Month != "2026-09" {
			t.Fatalf("跨月結果錯誤：home=%s this=%s page=%s", got.Budget.Month, got.Stats.ThisMonthBudget.Month, got.Stats.BudgetStatus.Month)
		}
		if n := countSettingsQueries(*seen); n != 1 {
			t.Fatalf("單輪應只讀 1 次設定，實際 %d 次", n)
		}
		if n := countBudgetQueries(*seen); n != 3 {
			t.Fatalf("3 個不同月份應查 3 次預算，實際 %d 次", n)
		}
	})

	t.Run("different today re-queries budget even for same month", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-05", "cash", 100*k, at(1)),
		)
		seen := recordQueries(s)

		got, err := s.ReadOverview(bg, view.OverviewRequest{
			Month: "2026-11",
			Today: "2026-11-01",
			Stats: &view.StatsRequest{
				Query:       q,
				BudgetMonth: "2026-11",
				Today:       "2026-11-21",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Budget.DailyAvailable == got.Stats.ThisMonthBudget.DailyAvailable {
			t.Fatalf("不同基準日的每日可用預算不應共用：home=%d stats=%d", got.Budget.DailyAvailable, got.Stats.ThisMonthBudget.DailyAvailable)
		}
		if got.Stats.ThisMonthBudget.DailyAvailable != got.Stats.BudgetStatus.DailyAvailable {
			t.Fatalf("統計內同基準日預算應一致：this=%d page=%d", got.Stats.ThisMonthBudget.DailyAvailable, got.Stats.BudgetStatus.DailyAvailable)
		}
		if n := countSettingsQueries(*seen); n != 1 {
			t.Fatalf("單輪應只讀 1 次設定，實際 %d 次", n)
		}
		if n := countBudgetQueries(*seen); n != 2 {
			t.Fatalf("兩個不同基準日應查 2 次預算，實際 %d 次", n)
		}
	})

	t.Run("conflict retry re-queries settings and budget once per round", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-05", "cash", 100*k, at(1)),
		)
		seen := recordQueries(s)
		onReadStepOnce(s, stepBudget, func() {
			mustCommit(t, other, at(2), rules.Rates{},
				rules.SaveBudget{Budget: rules.Budget{Total: 2000 * k}},
				spend("tx-2", "2026-11-06", "cash", 250*k, at(2)),
			)
		})

		got, err := s.ReadOverview(bg, view.OverviewRequest{
			Month: "2026-11",
			Today: "2026-11-10",
			Stats: &view.StatsRequest{Query: q, BudgetMonth: "2026-11", Today: "2026-11-10"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Stamp.Version != 3 || got.Budget.TotalLimit != 2000*k || got.Stats.ThisMonthBudget.TotalSpent != 350*k {
			t.Fatalf("重試後應取得新預算與支出：stamp=%+v budget=%+v stats=%+v", got.Stamp, got.Budget, got.Stats.ThisMonthBudget)
		}
		if n := countSettingsQueries(*seen); n != 2 {
			t.Fatalf("2 輪合計應查 2 次設定，實際 %d 次", n)
		}
		if n := countBudgetQueries(*seen); n != 2 {
			t.Fatalf("每輪 1 次、共 2 輪應查 2 次預算，實際 %d 次", n)
		}
	})
}

func TestReadOverviewErrorSemanticsAndConflictDiscard(t *testing.T) {
	t.Parallel()
	q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}

	t.Run("core settings error fails whole overview when version is stable", func(t *testing.T) {
		s, _ := newStore(t)
		injected := errors.New("overview settings failed")
		failQueries(s, func(sql string) error {
			if isSettingsBudgetQuery(sql) {
				return injected
			}
			return nil
		})

		got, err := s.ReadOverview(bg, view.OverviewRequest{Month: "2026-11", Today: "2026-11-10"})
		if !errors.Is(err, injected) || !got.Stamp.IsZero() {
			t.Fatalf("核心設定錯誤應讓完整刷新整批失敗：err=%v stamp=%+v", err, got.Stamp)
		}
	})

	t.Run("core home month error fails whole overview when version is stable", func(t *testing.T) {
		s, _ := newStore(t)
		got, err := s.ReadOverview(bg, view.OverviewRequest{Month: "bad-month", Today: "2026-11-10"})
		if err == nil || !got.Stamp.IsZero() {
			t.Fatalf("核心月份錯誤應讓完整刷新整批失敗：err=%v stamp=%+v", err, got.Stamp)
		}
	})

	t.Run("optional search account and stats failures stay localized when version is stable", func(t *testing.T) {
		s, _ := newStore(t)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			spend("tx-1", "2026-11-05", "cash", 150*k, at(1)),
		)
		searchErr := errors.New("search failed")
		failQueries(s, func(sql string) error {
			if strings.Contains(sql, "t.item LIKE ?1") {
				return searchErr
			}
			return nil
		})

		badStatsQ := view.StatsQuery{Tab: "invalid", Period: view.PeriodMonth, Anchor: "2026-11"}
		got, err := s.ReadOverview(bg, view.OverviewRequest{
			Month:     "2026-11",
			Today:     "2026-11-10",
			Search:    &view.SearchRequest{Query: "午餐"},
			AccountID: "no-such-account",
			Stats: &view.StatsRequest{
				Query:       badStatsQ,
				BudgetMonth: "2026-11",
				Today:       "2026-11-10",
			},
		})
		if err != nil {
			t.Fatalf("選配失敗不應讓完整刷新整批失敗：%v", err)
		}
		if got.Stamp.Version != 2 || got.Home.Expense != 150*k || got.Budget.TotalSpent != 150*k {
			t.Fatalf("核心資料應正常回傳：stamp=%+v home=%d budget=%d", got.Stamp, got.Home.Expense/k, got.Budget.TotalSpent/k)
		}
		if !errors.Is(got.SearchErr, searchErr) || got.Search != nil {
			t.Fatalf("搜尋局部錯誤未正確隔離：err=%v search=%+v", got.SearchErr, got.Search)
		}
		if got.AccountErr == nil || got.Account != nil {
			t.Fatalf("付款帳戶局部錯誤未正確隔離：err=%v account=%+v", got.AccountErr, got.Account)
		}
		if got.Stats == nil || got.Stats.StatsErr == nil || got.Stats.ThisMonthBudgetErr != nil || got.Stats.BudgetErr != nil {
			t.Fatalf("統計局部錯誤未正確隔離：stats=%+v", got.Stats)
		}
		if got.Stats.Stamp != got.Stamp || got.Stats.ThisMonthBudget.TotalSpent != 150*k {
			t.Fatalf("統計內成功項目應來自同版本：stamp=%+v spent=%d", got.Stats.Stamp, got.Stats.ThisMonthBudget.TotalSpent/k)
		}
	})

	t.Run("conflict during optional section discards partial errors and retries via Step", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		injectedAccountErr := errors.New("account detail failed in round 1")
		injected := 0
		failQueries(s, func(sql string) error {
			if strings.Contains(sql, "FROM payment_accounts p WHERE p.id = ?") {
				injected++
				if injected == 1 {
					return injectedAccountErr
				}
			}
			return nil
		})
		onReadStepOnce(s, stepAccount, func() {
			acc := rules.PaymentAccount{ID: "wallet-2", Name: "新帳戶", Kind: rules.AccountCash, Currency: "TWD"}
			mustCommit(t, other, at(1), rules.Rates{},
				rules.SavePaymentAccount{Account: acc},
				rules.NewTransaction{TxID: rules.OpeningTxID(acc.ID), CreatedAt: at(1), Entry: rules.OpeningBalance{
					Date: "2026-11-01", PaymentAccountID: acc.ID, Amount: 600 * k,
				}},
				spend("tx-1", "2026-11-05", "cash", 80*k, at(1)),
			)
		})

		op := s.StartOverviewRead(view.OverviewRequest{
			Month:     "2026-11",
			Today:     "2026-11-10",
			Search:    &view.SearchRequest{Query: "午餐"},
			AccountID: "wallet-2",
			Stats:     &view.StatsRequest{Query: q, BudgetMonth: "2026-11", Today: "2026-11-10"},
		})
		got, retry, err := op.Step(bg)
		if injected != 1 {
			t.Fatalf("第 1 輪應實際觸發 1 次付款帳戶局部錯誤，實際 %d 次", injected)
		}
		if !retry || !errors.Is(err, view.ErrVersionConflict) || errors.Is(err, injectedAccountErr) || got.AccountErr != nil || !got.Stamp.IsZero() {
			t.Fatalf("衝突輪必須捨棄局部錯誤並要求重試：retry=%v err=%v accountErr=%v stamp=%+v", retry, err, got.AccountErr, got.Stamp)
		}
		got, retry, err = op.Step(bg)
		if injected != 2 {
			t.Fatalf("第 2 輪應重新查詢付款帳戶 1 次，總計 2 次，實際 %d 次", injected)
		}
		if retry || err != nil || got.AccountErr != nil || got.Account == nil || got.Account.Summary.Balance != 600*k {
			t.Fatalf("第 2 輪應成功取得新帳戶與交易：retry=%v err=%v accountErr=%v account=%+v", retry, err, got.AccountErr, got.Account)
		}
		if got.Home.Expense != 80*k || got.Stats.Data.Total != 80*k || got.Stamp.Version != 2 {
			t.Fatalf("第 2 輪資料不一致：home=%d stats=%d stamp=%+v", got.Home.Expense/k, got.Stats.Data.Total/k, got.Stamp)
		}
	})
}

func TestReadOverviewRetriesWhenSameVersionSnapshotSwapsMidRound(t *testing.T) {
	t.Parallel()
	remote, _ := newStore(t)
	mustCommit(t, remote, at(1), rules.Rates{},
		rules.SaveBudget{Budget: rules.Budget{Total: 600 * k}},
		spend("remote-1", "2026-11-02", "cash", 100*k, at(1)),
	)
	raw, remoteVer, err := remote.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}

	local, _ := newStore(t)
	mustCommit(t, local, at(1), rules.Rates{},
		rules.SaveBudget{Budget: rules.Budget{Total: 1800 * k}},
		spend("local-1", "2026-11-02", "cash", 120*k, at(1)),
		spend("local-2", "2026-11-03", "cash", 180*k, at(2)),
	)

	onReadStepOnce(local, stepHomeMonth, func() {
		mustSwapSnapshot(t, local, raw)
	})

	q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
	got, err := local.ReadOverview(bg, view.OverviewRequest{
		Month:     "2026-11",
		Today:     "2026-11-10",
		AccountID: "cash",
		Stats:     &view.StatsRequest{Query: q, BudgetMonth: "2026-11", Today: "2026-11-10"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Stamp.Generation != 2 || got.Stamp.Version != remoteVer {
		t.Fatalf("標記 = %+v，要 Gen 2、Ver %d", got.Stamp, remoteVer)
	}
	if got.Home.Expense != 100*k || got.Budget.TotalSpent != 100*k || got.Budget.TotalLimit != 600*k || got.Stats.Data.Total != 100*k || got.Account.Summary.Balance != 900*k {
		t.Fatalf("同版號替換後完整刷新資料不一致：home=%d budget=%+v stats=%d balance=%d",
			got.Home.Expense/k, got.Budget, got.Stats.Data.Total/k, got.Account.Summary.Balance/k)
	}
}

func TestStartStatsAndOverviewReadDeepCopyRequestPointersBetweenSteps(t *testing.T) {
	t.Parallel()
	t.Run("StartStatsRead isolates Prev and Drill across retry steps", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		mustCommit(t, s, at(1), rules.Rates{},
			spend("tx-nov", "2026-11-05", "cash", 80*k, at(1)),
			spend("tx-dec-1", "2026-12-02", "cash", 120*k, at(2)),
		)
		onReadStepOnce(s, stepSettings, func() {
			mustCommit(t, other, at(3), rules.Rates{}, spend("tx-dec-2", "2026-12-06", "cash", 180*k, at(3)))
		})

		q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-12"}
		prev := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
		drill := view.StatsDrillFilter{Query: q, CategoryID: "food"}
		op := s.StartStatsRead(view.StatsRequest{
			Query:       q,
			Prev:        &prev,
			Drill:       &drill,
			BudgetMonth: "2026-12",
			Today:       "2026-12-10",
		})

		_, retry, err := op.Step(bg)
		if !retry || !errors.Is(err, view.ErrVersionConflict) {
			t.Fatalf("第 1 輪應回傳可重試衝突：retry=%v err=%v", retry, err)
		}

		prev.Tab = "invalid"
		prev.Anchor = "2026-01"
		drill.CategoryID = "missing"
		drill.Query.Tab = "invalid"

		got, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 2 輪應成功：retry=%v err=%v", retry, err)
		}
		if got.StatsErr != nil || got.DrillErr != nil || got.Data.Total != 300*k {
			t.Fatalf("統計結果受到呼叫端修改影響：statsErr=%v drillErr=%v total=%d", got.StatsErr, got.DrillErr, got.Data.Total/k)
		}
		if got.PrevData == nil || got.PrevData.Total != 80*k || len(got.DrillRows) != 2 {
			t.Fatalf("前期或下鑽結果不符：prev=%+v drillRows=%d", got.PrevData, len(got.DrillRows))
		}
	})

	t.Run("StartOverviewRead isolates Search Stats Prev and Drill across retry steps", func(t *testing.T) {
		s, other := openStoreAndWriter(t, true)
		mustCommit(t, s, at(1), rules.Rates{},
			rules.SaveBudget{Budget: rules.Budget{Total: 1000 * k}},
			rules.NewTransaction{TxID: "tx-nov", CreatedAt: at(1), Entry: rules.Expense{
				Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: "cash",
				Item: "拉麵", Amount: 80 * k, Currency: "TWD",
			}},
			rules.NewTransaction{TxID: "tx-dec-1", CreatedAt: at(2), Entry: rules.Expense{
				Date: "2026-12-02", SubcategoryID: "lunch", PaymentAccountID: "cash",
				Item: "雞腿便當", Amount: 120 * k, Currency: "TWD",
			}},
		)
		onReadStepOnce(s, stepSettings, func() {
			mustCommit(t, other, at(3), rules.Rates{},
				rules.NewTransaction{TxID: "tx-dec-2", CreatedAt: at(3), Entry: rules.Expense{
					Date: "2026-12-06", SubcategoryID: "lunch", PaymentAccountID: "cash",
					Item: "排骨便當", Amount: 180 * k, Currency: "TWD",
				}},
			)
		})

		q := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-12"}
		prev := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
		drill := view.StatsDrillFilter{Query: q, CategoryID: "food"}
		searchReq := view.SearchRequest{Query: "便當", Limit: NoLimit}
		statsReq := view.StatsRequest{
			Query:       q,
			Prev:        &prev,
			Drill:       &drill,
			BudgetMonth: "2026-12",
			Today:       "2026-12-10",
		}
		op := s.StartOverviewRead(view.OverviewRequest{
			Month:  "2026-12",
			Today:  "2026-12-10",
			Search: &searchReq,
			Stats:  &statsReq,
		})

		_, retry, err := op.Step(bg)
		if !retry || !errors.Is(err, view.ErrVersionConflict) {
			t.Fatalf("第 1 輪應回傳可重試衝突：retry=%v err=%v", retry, err)
		}

		searchReq.Query = "不存在的品項"
		searchReq.Limit = 1
		prev.Tab = "invalid"
		prev.Anchor = "2026-01"
		drill.CategoryID = "missing"
		drill.Query.Tab = "invalid"
		statsReq.Query.Tab = "invalid"
		statsReq.BudgetMonth = "2026-01"
		statsReq.Today = "2026-01-01"
		statsReq.Prev = nil
		statsReq.Drill = nil

		got, retry, err := op.Step(bg)
		if retry || err != nil {
			t.Fatalf("第 2 輪應成功：retry=%v err=%v", retry, err)
		}
		if got.Search == nil || got.SearchErr != nil || got.Search.Query != "便當" || len(got.Search.Rows) != 2 {
			t.Fatalf("搜尋結果受到呼叫端修改影響：search=%+v err=%v", got.Search, got.SearchErr)
		}
		if got.Stats == nil || got.Stats.StatsErr != nil || got.Stats.DrillErr != nil || got.Stats.BudgetErr != nil {
			t.Fatalf("統計結果出現非預期錯誤：stats=%+v", got.Stats)
		}
		if got.Stats.Data.Total != 300*k || got.Stats.PrevData == nil || got.Stats.PrevData.Total != 80*k || len(got.Stats.DrillRows) != 2 {
			t.Fatalf("統計與下鑽結果受到呼叫端修改影響：total=%d prev=%+v drillRows=%d",
				got.Stats.Data.Total/k, got.Stats.PrevData, len(got.Stats.DrillRows))
		}
		if got.Stats.BudgetStatus.Month != "2026-12" || got.Stats.BudgetStatus.TotalSpent != 300*k {
			t.Fatalf("預算頁結果受到呼叫端修改影響：status=%+v", got.Stats.BudgetStatus)
		}
	})
}
