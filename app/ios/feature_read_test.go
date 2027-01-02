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
	a.hooks.stats = func(_ view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
		return scriptedConflict(real, 1, nil, &steps, recordConflictStep(&events))
	}

	click(t, tt, "年")
	tt.Frame()
	enqueueDBCommit(t, a, &events, "write", rules.NewTransaction{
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

	assertQueuedWriteRunsBeforeRetry(t, events, steps)
	noTexts(t, tt, "載入中", "讀不到統計")
	wantTexts(t, tt, "2026 年", "$350", "飲食")
}

func TestFeatureStatsConflictExhaustsAtMaxAttemptsAndRecoversOnManualRetry(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "st-exhaust", "2026-11-05", "統計重試便當", 100_000)

	var steps int
	retryCount := 3
	terminalErr := view.ErrVersionConflict
	a.hooks.stats = func(_ view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
		return scriptedConflict(real, retryCount, terminalErr, &steps, nil)
	}

	click(t, tt, "統計")
	tt.Frame()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)

	if steps != 4 {
		t.Errorf("衝突重試應執行 4 輪，實際 %d 輪", steps)
	}
	noTexts(t, tt, "載入中")
	wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試", "重試")

	retryCount = 1
	terminalErr = nil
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

	if a.stats.retries.busy.Peek() {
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
	a.hooks.stats = func(req view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
		if req.Query.Tab == view.TabIncome {
			return scriptedConflict(real, 3, view.ErrVersionConflict, &incomeSteps, nil)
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

	if incomeSteps != 0 {
		t.Errorf("尚未執行就被取代的收入統計不應呼叫 Step，實際 %d 輪", incomeSteps)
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

	a.hooks.stats = func(_ view.StatsRequest, _ readStep[view.StatsResult]) readStep[view.StatsResult] {
		return errorStep[view.StatsResult](errors.New("統計磁碟錯誤"), nil)
	}

	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "讀不到統計", "統計磁碟錯誤", "重試")

	click(t, tt, "首頁")
	tt.Frame()
	tt.Advance(settleTime)
	noTexts(t, tt, "讀不到這個月的帳")
	wantTexts(t, tt, "首頁便當")
}

type partialStatsOp struct {
	real      readStep[view.StatsResult]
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

	a.hooks.stats = func(_ view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
		return &partialStatsOp{real: real, budgetErr: errors.New("預算讀取失敗")}
	}

	tap(t, tt, "預算")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "讀不到預算", "預算讀取失敗", "重試")

	click(t, tt, "返回")
	tt.Advance(settleTime)
	tt.Frame()
	noTexts(t, tt, "讀不到統計")
	wantTexts(t, tt, "總支出", "$160", "飲食")
}

func TestFeatureSearchUsesSingleSnapshotForRowsAndCategoryChanges(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})

	var events []string
	var steps int
	var step2Res view.SearchResult
	a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
		return &scriptedStep[view.SearchResult]{
			real: real,
			on: func(ctx context.Context, n int, real readStep[view.SearchResult]) (view.SearchResult, bool, error) {
				steps++
				recordConflictStep(&events)(n)
				if n == 1 {
					return view.SearchResult{}, true, view.ErrVersionConflict
				}
				res, retry, err := real.Step(ctx)
				step2Res = res
				return res, retry, err
			},
		}
	}

	click(t, tt, "搜尋")
	tt.Advance(settleTime)
	tt.Type("新午餐")
	tt.Frame()

	renamedLunch := rules.Subcategory{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "新午餐", Icon: "coffee", Swatch: 4}
	newSub := rules.Subcategory{ID: "brunch", CategoryID: "food", Kind: rules.KindExpense, Name: "新午餐輕食", Icon: "utensils", Swatch: 5, SortOrder: 9}
	enqueueDBCommit(t, a, &events, "write",
		rules.SaveSubcategory{Subcategory: renamedLunch},
		rules.SaveSubcategory{Subcategory: newSub},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "bakery", Name: "新烘焙坊"}},
		rules.NewTransaction{TxID: "srch-renamed-lunch", CreatedAt: noon(), Entry: rules.Expense{
			Date: today, Item: "招牌便當", SubcategoryID: "lunch", MerchantID: "bakery",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 180_000, Currency: "TWD",
		}},
		rules.NewTransaction{TxID: "srch-new-brunch", CreatedAt: noon(), Entry: rules.Expense{
			Date: today, Item: "鬆餅", SubcategoryID: "brunch", MerchantID: "bakery",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 220_000, Currency: "TWD",
		}},
	)

	if !jobs(a).stepDB() {
		t.Fatal("沒有執行第 1 輪搜尋讀取")
	}
	tt.Frame()
	noTexts(t, tt, "搜尋不了", "招牌便當", "鬆餅")

	jobs(a).drain()
	tt.Frame()

	assertQueuedWriteRunsBeforeRetry(t, events, steps)
	noTexts(t, tt, "搜尋不了", "不在分類中", "麵包店", "沒有符合")
	if tt.HasExactText("午餐") {
		t.Errorf("有舊子類別名稱「午餐」：texts %q", tt.Texts())
	}
	wantTexts(t, tt, "新烘焙坊・招牌便當", "$-180", "新烘焙坊・鬆餅", "$-220", "2 筆", "合計 $-400")

	var lunchSub, brunchSub rules.Subcategory
	for _, sub := range step2Res.Settings.Subcategories {
		switch sub.ID {
		case "lunch":
			lunchSub = sub
		case "brunch":
			brunchSub = sub
		}
	}
	if lunchSub.Name != "新午餐" || lunchSub.Icon != "coffee" || lunchSub.Swatch != 4 {
		t.Fatalf("重試快照的子類別 lunch 應為改名後設定，實際 %+v", lunchSub)
	}
	if brunchSub.Name != "新午餐輕食" || brunchSub.Icon != "utensils" || brunchSub.Swatch != 5 {
		t.Fatalf("重試快照應含新子類別 brunch，實際 %+v", brunchSub)
	}

	click(t, tt, "新烘焙坊・招牌便當")
	tt.Frame()
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "新午餐", "新烘焙坊", "招牌便當")
	noTexts(t, tt, "麵包店")
	if tt.HasExactText("午餐") {
		t.Fatalf("從搜尋結果開啟新交易不應顯示舊子類別名稱「午餐」：texts %q", tt.Texts())
	}

	click(t, tt, "關閉")
	tt.Frame()
	tt.Advance(settleTime)
	tt.Frame()

	click(t, tt, "新烘焙坊・鬆餅")
	tt.Frame()
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "新午餐輕食", "新烘焙坊", "鬆餅")
	noTexts(t, tt, "麵包店")
	if tt.HasExactText("午餐") {
		t.Fatalf("從搜尋結果開啟新子類別交易不應顯示舊子類別名稱「午餐」：texts %q", tt.Texts())
	}
}

func TestFeatureSearchConflictRetriesUntilSuccessAndRunsQueuedWriteFirst(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})

	var events []string
	var steps int
	a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
		return scriptedConflict(real, 1, nil, &steps, recordConflictStep(&events))
	}

	click(t, tt, "搜尋")
	tt.Advance(settleTime)
	tt.Type("拉麵")
	tt.Frame()

	enqueueDBCommit(t, a, &events, "write", rules.NewTransaction{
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

	assertQueuedWriteRunsBeforeRetry(t, events, steps)
	noTexts(t, tt, "搜尋不了")
	wantTexts(t, tt, "豚骨拉麵", "$-280", "1 筆")
}

func TestFeatureSearchConflictExhaustsAtMaxAttemptsAndRecoversOnManualRetry(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "srch-exhaust", today, "牛肉麵", 210_000)

	var steps int
	retryCount := 3
	terminalErr := view.ErrVersionConflict
	a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
		return scriptedConflict(real, retryCount, terminalErr, &steps, nil)
	}

	click(t, tt, "搜尋")
	typeSearch(t, tt, "牛肉麵")

	if steps != 4 {
		t.Errorf("搜尋衝突應執行 4 輪，實際 %d 輪", steps)
	}
	wantTexts(t, tt, "搜尋不了", "帳本正在更新，請稍後重試", "重試")

	retryCount = 0
	terminalErr = nil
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
	a.hooks.search = func(req view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
		if req.Query == "咖" {
			return scriptedConflict(real, 3, view.ErrVersionConflict, &oldSteps, nil)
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

	if oldSteps != 0 {
		t.Errorf("尚未執行就被取代的搜尋不應呼叫 Step，實際 %d 輪", oldSteps)
	}
	noTexts(t, tt, "搜尋不了")
	wantTexts(t, tt, "奶茶", "$-65", "1 筆")

	var closedSteps int
	a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
		return scriptedConflict(real, 3, view.ErrVersionConflict, &closedSteps, nil)
	}
	click(t, tt, "清除")
	click(t, tt, "搜尋交易")
	tt.Type("紅茶")
	tt.Frame()
	click(t, tt, "返回")
	jobs(a).drain()
	tt.Frame()

	if closedSteps != 0 {
		t.Errorf("尚未執行就關閉搜尋時不應呼叫 Step，實際 %d 輪", closedSteps)
	}
}

func TestFeatureSearchIsolatedFailureKeepsHomeBrowsable(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "srch-iso-1", today, "首頁炒飯", 130_000)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "首頁炒飯")

	a.hooks.search = func(_ view.SearchRequest, _ readStep[view.SearchResult]) readStep[view.SearchResult] {
		return errorStep[view.SearchResult](errors.New("搜尋磁碟錯誤"), nil)
	}

	click(t, tt, "搜尋")
	typeSearch(t, tt, "炒飯")
	wantTexts(t, tt, "搜尋不了", "搜尋磁碟錯誤", "重試")

	click(t, tt, "返回")
	tt.Advance(settleTime)
	tt.Frame()
	noTexts(t, tt, "讀不到這個月的帳")
	wantTexts(t, tt, "首頁炒飯")
}

func TestSearchReadStepBuildsResultsInStep(t *testing.T) {
	a, _ := startedApp(t, func(*app) {})
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "bakery", Name: "新烘焙坊"}},
		rules.NewTransaction{TxID: "srch-step-1", CreatedAt: noon(), Entry: rules.Expense{
			Date: today, Item: "招牌便當", SubcategoryID: "lunch", MerchantID: "bakery",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 180_000, Currency: "TWD",
		}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	req := view.SearchRequest{Query: "便當", Limit: ledger.NoLimit}
	var steps int
	step := &searchReadStep{
		query: req.Query,
		op:    scriptedConflict(a.back.store.StartSearchRead(req), 1, nil, &steps, nil),
	}

	got, retry, err := step.Step(bg)
	if !retry || !errors.Is(err, view.ErrVersionConflict) {
		t.Fatalf("衝突輪應回傳 retry=true 與 ErrVersionConflict，實際 retry=%v err=%v", retry, err)
	}
	if got.found.Ready || !got.stamp.IsZero() {
		t.Fatalf("衝突輪不應預先組裝搜尋結果，實際 %+v", got)
	}

	got, retry, err = step.Step(bg)
	if retry || err != nil {
		t.Fatalf("成功輪應回傳 retry=false 與 nil，實際 retry=%v err=%v", retry, err)
	}
	if got.stamp.IsZero() {
		t.Fatal("成功輪應保留快照 stamp")
	}
	if !got.found.Ready || got.found.Query != "便當" || got.found.Count != "1 筆" || got.found.Total != "合計 $-180" {
		t.Fatalf("Step 應在背景組裝完整 SearchResults，實際 %+v", got.found)
	}
	if len(got.found.Groups) != 1 || len(got.found.Groups[0].Rows) != 1 || got.found.Groups[0].Rows[0].Title != "新烘焙坊・招牌便當" {
		t.Fatalf("Step 組裝的分組與列不符，實際 %+v", got.found.Groups)
	}
	hasBakery := false
	for _, m := range got.settings.Merchants {
		if m.ID == "bakery" && m.Name == "新烘焙坊" {
			hasBakery = true
		}
	}
	if !hasBakery {
		t.Fatalf("Step 應帶回同快照設定的店家，實際 %+v", got.settings.Merchants)
	}

	boom := errors.New("搜尋讀取失敗")
	errStep := &searchReadStep{
		query: req.Query,
		op:    errorStep[view.SearchResult](boom, nil),
	}
	got, retry, err = errStep.Step(bg)
	if retry || !errors.Is(err, boom) {
		t.Fatalf("失敗輪應原樣回傳錯誤，實際 retry=%v err=%v", retry, err)
	}
	if got.found.Ready || !got.stamp.IsZero() {
		t.Fatalf("失敗輪不應組裝搜尋結果，實際 %+v", got)
	}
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
	commitExpense(t, a, "acc-sw-cash", "2026-10-12", "現金豆漿", 60_000)
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.NewTransaction{TxID: "acc-sw-esun", CreatedAt: noon(), Entry: rules.Expense{
			Date: "2026-10-12", Item: "玉山電費", SubcategoryID: "lunch",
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

	a.hooks.account = func(req view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
		if req.AccountID == "cash" {
			return errorStep[view.AccountResult](errors.New("舊現金讀取錯誤"), nil)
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
	noTexts(t, tt, "舊現金讀取錯誤", "讀不到這個帳戶的交易")
}

func TestFeatureAccountDetailConflictRetriesUntilSuccessAndRunsQueuedWriteFirst(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	tap(t, tt, "帳戶")
	tt.Frame()

	var events []string
	var steps int
	a.hooks.account = func(_ view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
		return scriptedConflict(real, 1, nil, &steps, recordConflictStep(&events))
	}

	tap(t, tt, "現金")
	tt.Frame()
	enqueueDBCommit(t, a, &events, "write", rules.NewTransaction{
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

	assertQueuedWriteRunsBeforeRetry(t, events, steps)
	noTexts(t, tt, "讀不到這個帳戶的交易")
	wantTexts(t, tt, "餘額", "$-250", "排隊現金午餐")
}

func TestFeatureAccountDetailConflictExhaustsAtMaxAttemptsAndRecoversOnManualRetry(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	commitExpense(t, a, "acc-exhaust", today, "重試現金早餐", 95_000)

	var steps int
	retryCount := 3
	terminalErr := view.ErrVersionConflict
	a.hooks.account = func(_ view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
		return scriptedConflict(real, retryCount, terminalErr, &steps, nil)
	}

	tap(t, tt, "帳戶", "現金")
	jobs(a).drain()
	tt.Frame()

	if steps != 4 {
		t.Errorf("帳戶衝突應執行 4 輪，實際 %d 輪", steps)
	}
	wantTexts(t, tt, "讀不到這個帳戶的交易", "帳本正在更新，請稍後重試", "重試")

	retryCount = 1
	terminalErr = nil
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

	if a.accounts.retries.busy.Peek() {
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
	a.hooks.account = func(req view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
		if req.AccountID == "cash" {
			return scriptedConflict(real, 3, view.ErrVersionConflict, &cashSteps, nil)
		}
		return real
	}

	tap(t, tt, "帳戶")
	tt.Frame()
	a.openAccount("cash")
	a.openAccount("esun")

	jobs(a).drain()
	tt.Frame()

	if cashSteps != 0 {
		t.Errorf("尚未執行就被取代的帳戶讀取不應呼叫 Step，實際 %d 輪", cashSteps)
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

	a.hooks.account = func(_ view.AccountRequest, _ readStep[view.AccountResult]) readStep[view.AccountResult] {
		return errorStep[view.AccountResult](errors.New("帳戶磁碟錯誤"), nil)
	}

	tap(t, tt, "帳戶", "現金")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "讀不到這個帳戶的交易", "帳戶磁碟錯誤", "重試")

	a.hooks.account = nil
	click(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
	noTexts(t, tt, "讀不到這個帳戶的交易")
	wantTexts(t, tt, "$-85", "首頁滷肉飯")

	a.state.AccountDetailFailed("cash", errors.New("總覽讀取失敗"))
	tt.Frame()
	wantTexts(t, tt, "讀不到這個帳戶的交易", "總覽讀取失敗", "重試")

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

func TestFeatureQueuedRetrySkipsStepWhenSuperseded(t *testing.T) {
	t.Run("統計已排入佇列的重試被取代時不執行 Step", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "st-q-exp", today, "便當", 100_000)
		if _, err := a.back.store.Commit(bg, []rules.Change{
			rules.NewTransaction{TxID: "st-q-inc", CreatedAt: noon(), Entry: rules.Income{
				Date: today, Item: "薪資", SubcategoryID: "salary", PaymentAccountID: "esun",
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
		a.hooks.stats = func(req view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
			if req.Query.Tab == view.TabIncome {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &incomeSteps, nil)
			}
			return real
		}

		click(t, tt, "收入")
		tt.Frame()
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行收入統計第 1 輪")
		}
		if incomeSteps != 1 {
			t.Fatalf("收入統計應已執行 1 輪，實際 %d", incomeSteps)
		}
		if jobs(a).dbQueued() != 1 {
			t.Fatalf("衝突後應已排入 1 筆重試，實際 %d", jobs(a).dbQueued())
		}

		a.state.ChooseStatsTab(view.TabBalance)
		tt.Frame()
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		if incomeSteps != 1 {
			t.Fatalf("被取代的佇列中統計重試不應再呼叫 Step，實際執行 %d 輪", incomeSteps)
		}
		noTexts(t, tt, "載入中", "讀不到統計")
		wantTexts(t, tt, "結餘", "$47,900")
	})

	t.Run("搜尋已排入佇列的重試被取代或關閉時不執行 Step", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "srch-q-milk", today, "奶茶", 65_000)

		var oldSteps int
		a.hooks.search = func(req view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
			if req.Query == "咖" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &oldSteps, nil)
			}
			return real
		}

		click(t, tt, "搜尋")
		tt.Advance(settleTime)
		tt.Type("咖")
		tt.Frame()
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行舊搜尋第 1 輪")
		}
		if oldSteps != 1 || jobs(a).dbQueued() != 1 {
			t.Fatalf("舊搜尋應執行 1 輪並排入 1 筆重試：steps=%d queued=%d", oldSteps, jobs(a).dbQueued())
		}

		click(t, tt, "清除")
		click(t, tt, "搜尋交易")
		tt.Type("奶茶")
		tt.Frame()
		jobs(a).drain()
		tt.Frame()

		if oldSteps != 1 {
			t.Fatalf("被取代的佇列中搜尋重試不應再呼叫 Step，實際執行 %d 輪", oldSteps)
		}
		noTexts(t, tt, "搜尋不了")
		wantTexts(t, tt, "奶茶", "$-65", "1 筆")

		var closedSteps int
		a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
			return scriptedConflict(real, 3, view.ErrVersionConflict, &closedSteps, nil)
		}
		click(t, tt, "清除")
		click(t, tt, "搜尋交易")
		tt.Type("紅茶")
		tt.Frame()
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行紅茶搜尋第 1 輪")
		}
		if closedSteps != 1 || jobs(a).dbQueued() != 1 {
			t.Fatalf("紅茶搜尋應執行 1 輪並排入 1 筆重試：steps=%d queued=%d", closedSteps, jobs(a).dbQueued())
		}

		click(t, tt, "返回")
		jobs(a).drain()
		tt.Frame()

		if closedSteps != 1 {
			t.Fatalf("關閉搜尋後佇列中重試不應再呼叫 Step，實際執行 %d 輪", closedSteps)
		}
	})

	t.Run("帳戶已排入佇列的重試被切換或關閉時不執行 Step", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		if _, err := a.back.store.Commit(bg, []rules.Change{
			rules.NewTransaction{TxID: "acc-q-esun", CreatedAt: noon(), Entry: rules.Expense{
				Date: today, Item: "玉山網路費", SubcategoryID: "lunch",
				PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 600_000, Currency: "TWD",
			}},
		}, noon(), rules.Rates{}); err != nil {
			t.Fatal(err)
		}

		var cashSteps int
		a.hooks.account = func(req view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
			if req.AccountID == "cash" {
				return scriptedConflict(real, 3, view.ErrVersionConflict, &cashSteps, nil)
			}
			return real
		}

		tap(t, tt, "帳戶")
		tt.Frame()
		a.openAccount("cash")
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行現金帳戶第 1 輪")
		}
		if cashSteps != 1 || jobs(a).dbQueued() != 1 {
			t.Fatalf("現金帳戶應執行 1 輪並排入 1 筆重試：steps=%d queued=%d", cashSteps, jobs(a).dbQueued())
		}

		a.openAccount("esun")
		jobs(a).drain()
		tt.Frame()

		if cashSteps != 1 {
			t.Fatalf("被取代的佇列中帳戶重試不應再呼叫 Step，實際執行 %d 輪", cashSteps)
		}
		noTexts(t, tt, "讀不到這個帳戶的交易")
		wantTexts(t, tt, "$-600", "玉山網路費")

		var closedSteps int
		a.hooks.account = func(_ view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
			return scriptedConflict(real, 3, view.ErrVersionConflict, &closedSteps, nil)
		}
		a.openAccount("cash")
		if !jobs(a).stepDB() {
			t.Fatal("沒有執行關閉前帳戶第 1 輪")
		}
		if closedSteps != 1 || jobs(a).dbQueued() != 1 {
			t.Fatalf("關閉前帳戶應執行 1 輪並排入 1 筆重試：steps=%d queued=%d", closedSteps, jobs(a).dbQueued())
		}

		a.closeAccount()
		jobs(a).drain()
		tt.Frame()

		if closedSteps != 1 {
			t.Fatalf("關閉帳戶頁後佇列中重試不應再呼叫 Step，實際執行 %d 輪", closedSteps)
		}
	})
}

func TestFeatureReadsStopOnContextCanceledWithoutError(t *testing.T) {
	t.Run("統計取消時不顯示錯誤並釋放忙碌狀態", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		tr := jobs(a)
		cancelledCtx, cancel := context.WithCancel(bg)
		cancel()
		a.run = &ctxDBRunner{testRunner: tr, ctx: func() context.Context { return cancelledCtx }}

		click(t, tt, "統計")
		tt.Frame()
		a.retryStats()
		tr.drain()
		tt.Frame()

		if a.stats.retries.busy.Peek() {
			t.Fatal("統計取消後應釋放 busy 狀態")
		}
		noTexts(t, tt, "讀不到統計")
	})

	t.Run("搜尋取消時不顯示錯誤", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		tr := jobs(a)
		cancelledCtx, cancel := context.WithCancel(bg)
		cancel()
		a.run = &ctxDBRunner{testRunner: tr, ctx: func() context.Context { return cancelledCtx }}

		click(t, tt, "搜尋")
		tt.Advance(settleTime)
		tt.Type("拉麵")
		tt.Frame()
		tr.drain()
		tt.Frame()

		noTexts(t, tt, "搜尋不了")
	})

	t.Run("帳戶取消時不顯示錯誤並釋放忙碌狀態", func(t *testing.T) {
		a, tt := startedApp(t, func(*app) {})
		tr := jobs(a)
		cancelledCtx, cancel := context.WithCancel(bg)
		cancel()
		a.run = &ctxDBRunner{testRunner: tr, ctx: func() context.Context { return cancelledCtx }}

		tap(t, tt, "帳戶", "現金")
		tt.Frame()
		a.retryAccount()
		tr.drain()
		tt.Frame()

		if a.accounts.retries.busy.Peek() {
			t.Fatal("帳戶取消後應釋放 busy 狀態")
		}
		noTexts(t, tt, "讀不到這個帳戶的交易")
	})
}
