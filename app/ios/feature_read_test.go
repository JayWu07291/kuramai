package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type scriptedReadOp[T any] struct {
	real      readStepper[T]
	failSteps int
	err       error
	attempts  int
	total     *int
	onStep    func(step int)
}

func (s *scriptedReadOp[T]) Step(ctx context.Context) (T, bool, error) {
	var zero T
	s.attempts++
	if s.total != nil {
		*s.total++
	}
	if s.onStep != nil {
		s.onStep(s.attempts)
	}
	if s.err != nil {
		return zero, false, s.err
	}
	if s.attempts <= s.failSteps {
		return zero, s.attempts < ledger.MaxReadAttempts, view.ErrVersionConflict
	}
	return s.real.Step(ctx)
}

func enqueueFeatureWrite(t *testing.T, a *app, events *[]string, label string, changes ...rules.Change) {
	t.Helper()
	a.ioDB(func(ctx context.Context, b *backend) {
		if _, err := b.store.Commit(ctx, changes, noon(), rules.Rates{}); err != nil {
			t.Errorf("寫入失敗：%v", err)
			return
		}
		if events != nil {
			*events = append(*events, label)
		}
	}, func() {})
}

func TestFeatureStatsStandaloneMatchesOverviewAmountsAndSettings(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-nov-1", "2026-11-05", "便當", 250_000)
	commitExpense(t, a, "st-oct-1", "2026-10-12", "拉麵", 180_000)
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000, ByCategory: map[string]int64{"food": 500_000}}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	settings, err := a.back.store.Settings(bg)
	if err != nil {
		t.Fatal(err)
	}
	var food rules.Category
	for _, c := range settings.Categories {
		if c.ID == "food" {
			food = c
			break
		}
	}
	food.Name = "餐飲"
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveCategory{Category: food},
		rules.NewTransaction{TxID: "st-nov-2", CreatedAt: noon(), Entry: rules.Expense{
			Date: "2026-11-06", Item: "晚餐", SubcategoryID: "lunch", PaymentAccountID: "cash",
			PaymentMethod: rules.MethodCash, Amount: 150_000, Currency: "TWD",
		}},
		rules.SaveBudget{Budget: rules.Budget{Total: 1_200_000, ByCategory: map[string]int64{"food": 600_000}}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	a.reloadStats()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "$400", "餐飲", "剩 $800")
	standaloneTexts := slices.Clone(tt.Texts())

	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "$400", "餐飲", "剩 $800")
	if got := tt.Texts(); !slices.Equal(standaloneTexts, got) {
		t.Errorf("獨立刷新與完整刷新的統計畫面不同：\n獨立 %q\n完整 %q", standaloneTexts, got)
	}

	tap(t, tt, "預算")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "剩餘預算", "$800", "$400 / $600", "餐飲")
	standaloneBudgetTexts := slices.Clone(tt.Texts())

	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	if got := tt.Texts(); !slices.Equal(standaloneBudgetTexts, got) {
		t.Errorf("獨立刷新與完整刷新的預算頁畫面不同：\n獨立 %q\n完整 %q", standaloneBudgetTexts, got)
	}
}

func TestFeatureStatsConflictRetriesUntilSuccessAndRunsQueuedWriteFirst(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-seed", "2026-10-10", "十月便當", 100_000)

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	var events []string
	var steps int
	a.back.featureHooks.stats = func(_ view.StatsRequest, real readStepper[view.StatsResult]) readStepper[view.StatsResult] {
		return &scriptedReadOp[view.StatsResult]{
			real:      real,
			failSteps: 1,
			total:     &steps,
			onStep: func(step int) {
				if step == 1 {
					events = append(events, "step-1")
				} else {
					events = append(events, "step-2")
				}
			},
		}
	}

	click(t, tt, "年")
	tt.Frame()
	enqueueFeatureWrite(t, a, &events, "write", rules.NewTransaction{
		TxID:      "st-queued-write",
		CreatedAt: noon(),
		Entry: rules.Expense{
			Date: "2026-11-05", Item: "排隊寫入便當", SubcategoryID: "lunch",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 250_000, Currency: "TWD",
		},
	})

	if !jobs(a).stepDB() {
		t.Fatal("沒有執行第 1 輪統計讀取")
	}
	tt.Frame()
	wantTexts(t, tt, "載入中")

	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	if want := []string{"step-1", "write", "step-2"}; !slices.Equal(events, want) {
		t.Errorf("執行順序 %v，要 %v", events, want)
	}
	if steps != 2 {
		t.Errorf("統計讀取執行 %d 輪，要 2 輪", steps)
	}
	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "2026 年", "$350", "飲食")
}

func TestFeatureStatsConflictExhaustsAtMaxAttemptsAndRecoversOnManualRetry(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-exhaust", "2026-11-05", "統計重試便當", 100_000)

	var steps int
	failSteps := ledger.MaxReadAttempts + 5
	a.back.featureHooks.stats = func(_ view.StatsRequest, real readStepper[view.StatsResult]) readStepper[view.StatsResult] {
		return &scriptedReadOp[view.StatsResult]{real: real, failSteps: failSteps, total: &steps}
	}

	click(t, tt, "統計")
	tt.Frame()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	if steps != ledger.MaxReadAttempts {
		t.Errorf("衝突上限應為 %d 輪，實際 %d 輪", ledger.MaxReadAttempts, steps)
	}
	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試", "重試")

	failSteps = 1
	click(t, tt, "重試")
	tt.Frame()
	if !access(t, tt, "重試").Disabled {
		t.Fatal("按重試後按鈕應維持忙碌中")
	}
	if !jobs(a).stepDB() {
		t.Fatal("沒有執行重試第 1 輪")
	}
	tt.Frame()
	if !access(t, tt, "重試").Disabled {
		t.Fatal("衝突重試期間按鈕應維持忙碌中")
	}

	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	if a.stats.busy.Peek() {
		t.Error("統計重試完成後 busy 未重置")
	}
	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "總支出", "$100", "飲食")
}

func TestFeatureStatsStaleTabSwitchStopsRetryingAndDoesNotFailNewTab(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-stale-exp", "2026-11-05", "便當", 100_000)
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.NewTransaction{TxID: "st-stale-inc", CreatedAt: noon(), Entry: rules.Income{
			Date: "2026-11-05", Item: "薪資", SubcategoryID: "salary", PaymentAccountID: "esun",
			Amount: 48_000_000, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	var incomeSteps int
	a.back.featureHooks.stats = func(req view.StatsRequest, real readStepper[view.StatsResult]) readStepper[view.StatsResult] {
		if req.Query.Tab == view.TabIncome {
			return &scriptedReadOp[view.StatsResult]{real: real, failSteps: ledger.MaxReadAttempts, total: &incomeSteps}
		}
		return real
	}

	click(t, tt, "收入")
	tt.Frame()
	a.state.ChooseStatsTab(view.TabBalance)
	tt.Frame()

	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	if incomeSteps != 1 {
		t.Errorf("過期的收入統計應在 1 輪後停止重試，實際 %d 輪", incomeSteps)
	}
	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "結餘", "$47,900")
}

func TestFeatureStatsIsolatedFailureKeepsHomeBrowsable(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-iso-1", "2026-11-05", "首頁便當", 120_000)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "首頁便當")

	a.back.featureHooks.stats = func(_ view.StatsRequest, real readStepper[view.StatsResult]) readStepper[view.StatsResult] {
		return &scriptedReadOp[view.StatsResult]{real: real, err: errors.New("stats disk error")}
	}

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "讀不到統計", "stats disk error", "重試")

	click(t, tt, "首頁")
	tt.Frame()
	tt.Advance(settleTime)
	noTexts(t, tt, "讀不到這個月的帳")
	wantTexts(t, tt, "首頁便當")
}

type partialStatsOp struct {
	real      readStepper[view.StatsResult]
	budgetErr error
}

func (p *partialStatsOp) Step(ctx context.Context) (view.StatsResult, bool, error) {
	res, retry, err := p.real.Step(ctx)
	if retry || err != nil {
		return res, retry, err
	}
	res.BudgetStatus = view.BudgetStatus{}
	res.BudgetSpent = view.StatsData{}
	res.BudgetErr = p.budgetErr
	return res, false, nil
}

func TestFeatureStatsPartialBudgetErrorPreservesStatsAndHome(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-partial-1", today, "部分錯誤便當", 160_000)
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000, ByCategory: map[string]int64{"food": 500_000}}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	a.back.featureHooks.stats = func(_ view.StatsRequest, real readStepper[view.StatsResult]) readStepper[view.StatsResult] {
		return &partialStatsOp{real: real, budgetErr: errors.New("budget page error")}
	}

	tap(t, tt, "預算")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "讀不到預算", "budget page error", "重試")

	click(t, tt, "返回")
	tt.Advance(settleTime)
	tt.Frame()
	noTexts(t, tt, "讀不到統計")
	wantTexts(t, tt, "總支出", "$160", "飲食")
}

func TestFeatureSearchUsesSingleSnapshotForRowsAndCategoryChanges(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})

	newSub := rules.Subcategory{ID: "brunch", CategoryID: "food", Kind: rules.KindExpense, Name: "早午餐", Icon: "coffee", Swatch: 4, SortOrder: 9}
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveSubcategory{Subcategory: newSub},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "bakery", Name: "烘焙坊"}},
		rules.NewTransaction{TxID: "srch-brunch", CreatedAt: noon(), Entry: rules.Expense{
			Date: today, Item: "鬆餅", SubcategoryID: "brunch", MerchantID: "bakery",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 220_000, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	click(t, tt, "搜尋")
	typeSearch(t, tt, "鬆餅")

	noTexts(t, tt, "搜尋不了", "不在分類中", "麵包店")
	wantTexts(t, tt, "烘焙坊・鬆餅", "$-220", "1 筆")
}

func TestFeatureSearchConflictRetriesUntilSuccessAndRunsQueuedWriteFirst(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})

	var events []string
	var steps int
	a.back.featureHooks.search = func(_ view.SearchRequest, real readStepper[view.SearchResult]) readStepper[view.SearchResult] {
		return &scriptedReadOp[view.SearchResult]{
			real:      real,
			failSteps: 1,
			total:     &steps,
			onStep: func(step int) {
				if step == 1 {
					events = append(events, "step-1")
				} else {
					events = append(events, "step-2")
				}
			},
		}
	}

	click(t, tt, "搜尋")
	tt.Advance(settleTime)
	tt.Type("拉麵")
	tt.Frame()

	enqueueFeatureWrite(t, a, &events, "write", rules.NewTransaction{
		TxID:      "srch-queued-write",
		CreatedAt: noon(),
		Entry: rules.Expense{
			Date: today, Item: "豚骨拉麵", SubcategoryID: "lunch",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 280_000, Currency: "TWD",
		},
	})

	if !jobs(a).stepDB() {
		t.Fatal("沒有執行第 1 輪搜尋讀取")
	}
	tt.Frame()
	noTexts(t, tt, "搜尋不了", "豚骨拉麵")

	jobs(a).drain()
	tt.Frame()

	if want := []string{"step-1", "write", "step-2"}; !slices.Equal(events, want) {
		t.Errorf("執行順序 %v，要 %v", events, want)
	}
	if steps != 2 {
		t.Errorf("搜尋讀取執行 %d 輪，要 2 輪", steps)
	}
	noTexts(t, tt, "搜尋不了")
	wantTexts(t, tt, "豚骨拉麵", "$-280", "1 筆")
}

func TestFeatureSearchConflictExhaustsAtMaxAttemptsAndRecoversOnManualRetry(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "srch-exhaust", today, "牛肉麵", 210_000)

	var steps int
	failSteps := ledger.MaxReadAttempts + 5
	a.back.featureHooks.search = func(_ view.SearchRequest, real readStepper[view.SearchResult]) readStepper[view.SearchResult] {
		return &scriptedReadOp[view.SearchResult]{real: real, failSteps: failSteps, total: &steps}
	}

	click(t, tt, "搜尋")
	typeSearch(t, tt, "牛肉麵")

	if steps != ledger.MaxReadAttempts {
		t.Errorf("搜尋衝突上限應為 %d 輪，實際 %d 輪", ledger.MaxReadAttempts, steps)
	}
	wantTexts(t, tt, "搜尋不了", "帳本正在更新，請稍後重試", "重試")

	failSteps = 0
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()

	noTexts(t, tt, "搜尋不了")
	wantTexts(t, tt, "牛肉麵", "$-210", "1 筆")
}

func TestFeatureSearchStaleQueryAndCloseStopRetrying(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "srch-stale-new", today, "奶茶", 65_000)

	var oldSteps int
	a.back.featureHooks.search = func(req view.SearchRequest, real readStepper[view.SearchResult]) readStepper[view.SearchResult] {
		if req.Query == "咖" {
			return &scriptedReadOp[view.SearchResult]{real: real, failSteps: ledger.MaxReadAttempts, total: &oldSteps}
		}
		return real
	}

	click(t, tt, "搜尋")
	tt.Advance(settleTime)
	tt.Type("咖")
	tt.Frame()
	click(t, tt, "清除")
	click(t, tt, "搜尋交易")
	tt.Type("奶茶")
	tt.Frame()

	jobs(a).drain()
	tt.Frame()

	if oldSteps != 1 {
		t.Errorf("過期搜尋應在 1 輪後停止重試，實際 %d 輪", oldSteps)
	}
	noTexts(t, tt, "搜尋不了")
	wantTexts(t, tt, "奶茶", "$-65", "1 筆")

	var closedSteps int
	a.back.featureHooks.search = func(_ view.SearchRequest, real readStepper[view.SearchResult]) readStepper[view.SearchResult] {
		return &scriptedReadOp[view.SearchResult]{real: real, failSteps: ledger.MaxReadAttempts, total: &closedSteps}
	}
	click(t, tt, "清除")
	click(t, tt, "搜尋交易")
	tt.Type("紅茶")
	tt.Frame()
	click(t, tt, "返回")
	jobs(a).drain()
	tt.Frame()

	if closedSteps != 1 {
		t.Errorf("關閉搜尋後應停止重試，實際 %d 輪", closedSteps)
	}
}

func TestFeatureSearchIsolatedFailureKeepsHomeBrowsable(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "srch-iso-1", today, "首頁炒飯", 130_000)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "首頁炒飯")

	a.back.featureHooks.search = func(_ view.SearchRequest, real readStepper[view.SearchResult]) readStepper[view.SearchResult] {
		return &scriptedReadOp[view.SearchResult]{real: real, err: errors.New("search disk error")}
	}

	click(t, tt, "搜尋")
	typeSearch(t, tt, "炒飯")
	wantTexts(t, tt, "搜尋不了", "search disk error", "重試")

	click(t, tt, "返回")
	tt.Advance(settleTime)
	tt.Frame()
	noTexts(t, tt, "讀不到這個月的帳")
	wantTexts(t, tt, "首頁炒飯")
}

func TestFeatureAccountDetailHeaderBalanceMatchesTransactionsAfterExternalCommit(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "bakery", Name: "烘焙坊"}},
		rules.NewTransaction{TxID: "acc-ext-1", CreatedAt: noon(), Entry: rules.Expense{
			Date: today, Item: "現金咖啡", SubcategoryID: "lunch", MerchantID: "bakery",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 150_000, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	tap(t, tt, "帳戶", "現金")
	jobs(a).drain()
	tt.Frame()

	wantTexts(t, tt, "餘額", "$-150", "烘焙坊・現金咖啡")
	noTexts(t, tt, "麵包店")

	click(t, tt, "返回")
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "$0")
}

func TestFeatureAccountDetailSwitchDropsOldResultAndError(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	hr := &holdDBRunner{testRunner: jobs(a)}
	a.run = hr
	commitExpense(t, a, "acc-sw-cash", today, "現金豆漿", 60_000)
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.NewTransaction{TxID: "acc-sw-esun", CreatedAt: noon(), Entry: rules.Expense{
			Date: today, Item: "玉山電費", SubcategoryID: "lunch",
			PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 500_000, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	tap(t, tt, "帳戶")
	tt.Frame()

	hr.hold = true
	a.openAccount("cash")
	if len(hr.held) != 1 {
		t.Fatalf("應暫停 1 筆現金帳戶讀取，實際 %d", len(hr.held))
	}
	hr.runWork(0)

	hr.hold = false
	a.openAccount("esun")
	hr.drain()
	tt.Frame()
	wantTexts(t, tt, "玉山電費", "$-500")

	hr.release(0)
	tt.Frame()
	wantTexts(t, tt, "玉山", "$-500", "玉山電費")
	noTexts(t, tt, "現金豆漿", "讀不到這個帳戶的交易")

	a.back.featureHooks.account = func(req view.AccountRequest, real readStepper[view.AccountResult]) readStepper[view.AccountResult] {
		if req.AccountID == "cash" {
			return &scriptedReadOp[view.AccountResult]{real: real, err: errors.New("stale cash error")}
		}
		return real
	}
	hr.hold = true
	a.openAccount("cash")
	if len(hr.held) != 1 {
		t.Fatalf("應暫停 1 筆失敗的現金讀取，實際 %d", len(hr.held))
	}
	hr.runWork(0)

	hr.hold = false
	a.openAccount("esun")
	hr.drain()
	tt.Frame()

	hr.release(0)
	tt.Frame()
	wantTexts(t, tt, "玉山", "$-500", "玉山電費")
	noTexts(t, tt, "stale cash error", "讀不到這個帳戶的交易")
}

func TestFeatureAccountDetailConflictRetriesUntilSuccessAndRunsQueuedWriteFirst(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	tap(t, tt, "帳戶")
	tt.Frame()

	var events []string
	var steps int
	a.back.featureHooks.account = func(_ view.AccountRequest, real readStepper[view.AccountResult]) readStepper[view.AccountResult] {
		return &scriptedReadOp[view.AccountResult]{
			real:      real,
			failSteps: 1,
			total:     &steps,
			onStep: func(step int) {
				if step == 1 {
					events = append(events, "step-1")
				} else {
					events = append(events, "step-2")
				}
			},
		}
	}

	tap(t, tt, "現金")
	tt.Frame()
	enqueueFeatureWrite(t, a, &events, "write", rules.NewTransaction{
		TxID:      "acc-queued-write",
		CreatedAt: noon(),
		Entry: rules.Expense{
			Date: today, Item: "排隊現金午餐", SubcategoryID: "lunch",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 250_000, Currency: "TWD",
		},
	})

	if !jobs(a).stepDB() {
		t.Fatal("沒有執行第 1 輪帳戶讀取")
	}
	tt.Frame()
	noTexts(t, tt, "讀不到這個帳戶的交易")

	jobs(a).drain()
	tt.Frame()

	if want := []string{"step-1", "write", "step-2"}; !slices.Equal(events, want) {
		t.Errorf("執行順序 %v，要 %v", events, want)
	}
	if steps != 2 {
		t.Errorf("帳戶讀取執行 %d 輪，要 2 輪", steps)
	}
	noTexts(t, tt, "讀不到這個帳戶的交易")
	wantTexts(t, tt, "餘額", "$-250", "排隊現金午餐")
}

func TestFeatureAccountDetailConflictExhaustsAtMaxAttemptsAndRecoversOnManualRetry(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "acc-exhaust", today, "重試現金早餐", 95_000)

	var steps int
	failSteps := ledger.MaxReadAttempts + 5
	a.back.featureHooks.account = func(_ view.AccountRequest, real readStepper[view.AccountResult]) readStepper[view.AccountResult] {
		return &scriptedReadOp[view.AccountResult]{real: real, failSteps: failSteps, total: &steps}
	}

	tap(t, tt, "帳戶", "現金")
	jobs(a).drain()
	tt.Frame()

	if steps != ledger.MaxReadAttempts {
		t.Errorf("帳戶衝突上限應為 %d 輪，實際 %d 輪", ledger.MaxReadAttempts, steps)
	}
	wantTexts(t, tt, "讀不到這個帳戶的交易", "帳本正在更新，請稍後重試", "重試")

	failSteps = 1
	click(t, tt, "重試")
	tt.Frame()
	if !access(t, tt, "重試").Disabled {
		t.Fatal("帳戶重試按鈕按下去後應維持忙碌中")
	}
	if !jobs(a).stepDB() {
		t.Fatal("沒有執行帳戶重試第 1 輪")
	}
	tt.Frame()
	if !access(t, tt, "重試").Disabled {
		t.Fatal("帳戶衝突重試期間按鈕應維持忙碌中")
	}

	jobs(a).drain()
	tt.Frame()

	if a.accounts.busy.Peek() {
		t.Error("帳戶重試完成後 busy 未重置")
	}
	noTexts(t, tt, "讀不到這個帳戶的交易")
	wantTexts(t, tt, "$-95", "重試現金早餐")
}

func TestFeatureAccountDetailStaleSwitchStopsRetrying(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.NewTransaction{TxID: "acc-stale-esun", CreatedAt: noon(), Entry: rules.Expense{
			Date: today, Item: "玉山網路費", SubcategoryID: "lunch",
			PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 600_000, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	var cashSteps int
	a.back.featureHooks.account = func(req view.AccountRequest, real readStepper[view.AccountResult]) readStepper[view.AccountResult] {
		if req.AccountID == "cash" {
			return &scriptedReadOp[view.AccountResult]{real: real, failSteps: ledger.MaxReadAttempts, total: &cashSteps}
		}
		return real
	}

	tap(t, tt, "帳戶")
	tt.Frame()
	a.openAccount("cash")
	a.openAccount("esun")

	jobs(a).drain()
	tt.Frame()

	if cashSteps != 1 {
		t.Errorf("過期帳戶讀取應在 1 輪後停止重試，實際 %d 輪", cashSteps)
	}
	noTexts(t, tt, "讀不到這個帳戶的交易")
	wantTexts(t, tt, "$-600", "玉山網路費")
}

func TestFeatureAccountDetailIsolatedFailureKeepsHomeBrowsable(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "acc-iso-1", today, "首頁滷肉飯", 85_000)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "首頁滷肉飯")

	a.back.featureHooks.account = func(_ view.AccountRequest, real readStepper[view.AccountResult]) readStepper[view.AccountResult] {
		return &scriptedReadOp[view.AccountResult]{real: real, err: errors.New("account disk error")}
	}

	tap(t, tt, "帳戶", "現金")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "讀不到這個帳戶的交易", "account disk error", "重試")

	a.back.featureHooks.account = nil
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	noTexts(t, tt, "讀不到這個帳戶的交易")
	wantTexts(t, tt, "$-85", "首頁滷肉飯")

	a.state.AccountDetailFailed("cash", errors.New("overview read failed"))
	tt.Frame()
	wantTexts(t, tt, "讀不到這個帳戶的交易", "overview read failed", "重試")

	click(t, tt, "返回")
	tt.Advance(settleTime)
	tt.Frame()
	noTexts(t, tt, "讀不到帳戶")

	tap(t, tt, "首頁")
	tt.Frame()
	tt.Advance(settleTime)
	noTexts(t, tt, "讀不到這個月的帳")
	wantTexts(t, tt, "首頁滷肉飯")
	assertCleanReactivity(t, tt.Tester)
}
