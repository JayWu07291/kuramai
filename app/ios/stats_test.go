package main

import (
	"context"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo/ui"
)

func spend(id, date, sub, merchant string, amount int64) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, CreatedAt: noon(), Entry: rules.Expense{
		Date: date, Item: "便當", SubcategoryID: sub, MerchantID: merchant, PaymentAccountID: "cash",
		PaymentMethod: rules.MethodCash, Amount: amount, Currency: "TWD",
	}}
}

func statsShown(t *testing.T) (*app, *appTester) {
	t.Helper()
	a, tt := startedApp(t, func(*app) {})
	if _, err := a.back.store.Commit(bg, []rules.Change{
		spend("oct", "2026-10-20", "lunch", "", 100_000),
		spend("l1", "2026-11-03", "lunch", "bakery", 120_000),
		spend("d1", "2026-11-05", "dinner", "", 300_000),
		rules.NewTransaction{TxID: "pay", CreatedAt: noon(), Entry: rules.Income{Date: "2026-11-05", Item: "十一月薪資", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 48_000_000, Currency: "TWD"}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	jobs(a).drain()
	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	return a, tt
}

func TestTheStatsTabShowsTheMonthsExpenseByCategory(t *testing.T) {
	a, tt := statsShown(t)
	wantTexts(t, tt, "2026 年 11 月", "總支出", "$420", "比 10 月多 $320", "支出明細", "飲食", "2 筆・100%", "店家", "麵包店", "全部店家", "1 家")
	click(t, tt, "改看長條圖")
	tt.Frame()
	wantTexts(t, tt, "100%・$420", "午餐", "晚餐")
	click(t, tt, "改看圓環圖")
	tt.Frame()
	wantTexts(t, tt, "總支出")
	click(t, tt, "收入")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "總支出", "總收入")
	tt.Advance(settleTime)
	wantTexts(t, tt, "總收入", "$48,000", "薪水")
	noTexts(t, tt, "麵包店", "總支出")
	assertCleanReactivity(t, tt.Tester)
}

func TestStatsDrillFromCategoryToItsTransactions(t *testing.T) {
	a, tt := statsShown(t)
	tap(t, tt, "飲食 $420")
	tt.Advance(settleTime)
	wantTexts(t, tt, "2026 年 11 月・支出", "午餐", "晚餐", "1 筆・71%")
	tap(t, tt, "晚餐 $300")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "2026 年 11 月・飲食", "金額由大到小", "11/5 星期四")
	tap(t, tt, "便當")
	tt.Advance(settleTime)
	if _, ok := tt.Find("刪除這筆交易"); !ok {
		t.Fatalf("點交易沒有打開修改表單：texts %q", tt.Texts())
	}
	click(t, tt, "關閉")
	tt.Advance(settleTime)
	click(t, tt, "返回")
	click(t, tt, "返回")
	tt.Advance(settleTime)
	noTexts(t, tt, "2026 年 11 月・支出", "2026 年 11 月・飲食")
	tap(t, tt, "全部店家")
	tt.Advance(settleTime)
	tap(t, tt, "麵包店 $120")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月・店家", "11/3 星期二")
	assertCleanReactivity(t, tt.Tester)
}

func TestBalanceShowsTheLineAndEachDaysTransactions(t *testing.T) {
	a, tt := statsShown(t)
	click(t, tt, "結餘")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "收入", "支出", "結餘", "$47,580", "每天的結餘", "11/5 星期四", "收入 $48,000・支出 $300")
	before := slices.Clone(tt.Texts())
	r, ok := tt.Find("2026 年 11 月每天的收入、支出和結餘")
	if !ok {
		t.Fatal("找不到折線圖")
	}
	tt.Pinch(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 4)
	tt.Frame()
	if slices.Equal(before, tt.Texts()) {
		t.Error("捏合放大後 Y 軸刻度沒有變")
	}
	tap(t, tt, "11/3 星期二")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "收入 $0・支出 $120")
	assertCleanReactivity(t, tt.Tester)
}

func TestStatsPeriodsAndACustomRange(t *testing.T) {
	a, tt := statsShown(t)
	click(t, tt, "近 6 個月")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "2026 年 6 月 – 11 月", "$520")
	noTexts(t, tt, "比前 6 個月")
	click(t, tt, "年")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "2026 年")
	click(t, tt, "前一年")
	jobs(a).drain()
	tt.Frame()
	if tt.HasExactText("2025 年") {
		t.Error("第 1 筆交易在 2026 年，不能看 2025 年")
	}
	click(t, tt, "自訂")
	tt.Advance(settleTime)
	wantTexts(t, tt, "自訂期間", "開始", "結束")
	click(t, tt, "今年")
	click(t, tt, "套用")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "2026/01/01 – 2026/11/12", "$520")
	noTexts(t, tt, "比 10 月多 $320")
	assertCleanReactivity(t, tt.Tester)
}

func TestSettingABudgetFromStatsRefusesCategoriesOverTheTotal(t *testing.T) {
	a, tt := statsShown(t)
	tap(t, tt, "預算")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "還沒有預算")
	click(t, tt, "設定預算")
	tt.Advance(settleTime)
	tap(t, tt, "每月總預算", "1", "0", "0", "0", "OK", "2", "0", "0", "0", "0", "OK")
	tt.Frame()
	click(t, tt, "儲存")
	tt.Frame()
	wantTexts(t, tt, "主類別的預算合計 $20,000，比總預算多")
	if n := len(a.platform.(*fakePlatform).haptics); n == 0 || a.platform.(*fakePlatform).haptics[n-1] != HapticError {
		t.Errorf("拒絕存檔要震動 error：%v", a.platform.(*fakePlatform).haptics)
	}
	tap(t, tt, "飲食的預算", "AC", "8", "0", "0", "OK")
	click(t, tt, "儲存")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "剩餘預算", "$580", "已用 $420・預算 $1,000・還有 19 天", "主類別的預算", "$420 / $800")
	if s, _ := a.back.store.Settings(bg); s.Budget.Total != 1_000_000 || s.Budget.ByCategory["food"] != 800_000 {
		t.Errorf("存進帳本的預算 %+v", s.Budget)
	}
	click(t, tt, "返回")
	tt.Advance(settleTime)
	wantTexts(t, tt, "剩 $580・每日可用 $30", "42%")
	assertCleanReactivity(t, tt.Tester)
}

func TestTheBudgetPageOpensFromSettingsAndWarnsAtEightyPercent(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveBudget{Budget: rules.Budget{Total: 500_000, ByCategory: map[string]int64{"food": 400_000}}},
		spend("l1", "2026-11-03", "lunch", "", 420_000),
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	jobs(a).drain()
	click(t, tt, "設定")
	tap(t, tt, "預算")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "剩餘預算・已用 84%", "$80", "飲食", "超出 $20")
	click(t, tt, "返回")
	click(t, tt, "首頁")
	tt.Advance(settleTime)
	click(t, tt, "月結餘 $-420，點一下切換到預算")
	tt.Frame()
	wantTexts(t, tt, "剩餘預算・已用 84%")
	assertCleanReactivity(t, tt.Tester)
}

func TestReloadRefreshesBudgetAcrossHomeStatsAndBudgetPage(t *testing.T) {
	a, tt := statsShown(t)
	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000, ByCategory: map[string]int64{"food": 500_000}}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	tap(t, tt, "預算")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "剩餘預算", "$580", "$420 / $500")

	if _, err := a.back.store.Commit(bg, []rules.Change{
		rules.SaveBudget{Budget: rules.Budget{Total: 2_000_000, ByCategory: map[string]int64{"food": 800_000}}},
	}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "剩餘預算", "$1,580", "$420 / $800")

	click(t, tt, "返回")
	tt.Advance(settleTime)
	wantTexts(t, tt, "剩 $1,580・每日可用 $83", "21%")

	click(t, tt, "首頁")
	tt.Advance(settleTime)
	click(t, tt, "月結餘 $47,580，點一下切換到預算")
	tt.Frame()
	wantTexts(t, tt, "剩餘預算", "$1,580", "每日可用 $83")

	pickMonth(t, tt, "10 月")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "剩餘預算", "$1,900")
	assertCleanReactivity(t, tt.Tester)
}

type settingsCountReader struct {
	ledgerReader
	settingsCalls int
}

func (r *settingsCountReader) Settings(ctx context.Context) (rules.Settings, error) {
	r.settingsCalls++
	return r.ledgerReader.Settings(ctx)
}

func TestRefreshReadsSettingsOncePerView(t *testing.T) {
	a, _ := statsShown(t)
	today := a.today()
	query := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
	noSync := func() (ksync.SyncState, string, bool, error) { return ksync.SyncState{}, "", false, nil }

	cases := []struct {
		name string
		run  func(r *settingsCountReader)
	}{
		{
			name: "首頁重新讀取",
			run: func(r *settingsCountReader) {
				if got := readLedger(bg, r, readFor{month: "2026-11", today: today}, noSync); got.err != nil {
					t.Fatalf("readLedger 失敗：%v", got.err)
				}
			},
		},
		{
			name: "切換月份",
			run: func(r *settingsCountReader) {
				if got := readMonthFrom(bg, r, "2026-10", today); got.err != nil {
					t.Fatalf("readMonthFrom 失敗：%v", got.err)
				}
			},
		},
		{
			name: "統計頁重新整理",
			run: func(r *settingsCountReader) {
				f := statsFor{active: true, query: query, today: today}
				if got := readStatsConsistent(bg, r, f); got.err != nil {
					t.Fatalf("readStatsConsistent 失敗：%v", got.err)
				}
			},
		},
		{
			name: "統計頁完整重新讀取",
			run: func(r *settingsCountReader) {
				f := readFor{month: "2026-11", today: today, stats: statsFor{active: true, query: query, today: today}}
				if got := readLedger(bg, r, f, noSync); got.err != nil {
					t.Fatalf("readLedger(stats) 失敗：%v", got.err)
				}
			},
		},
		{
			name: "預算頁重新整理",
			run: func(r *settingsCountReader) {
				f := statsFor{active: true, query: query, budget: "2026-11", today: today}
				if got := readStatsConsistent(bg, r, f); got.err != nil || got.budgetErr != nil {
					t.Fatalf("readStatsConsistent(budget) 失敗：err=%v budgetErr=%v", got.err, got.budgetErr)
				}
			},
		},
		{
			name: "預算頁完整重新讀取",
			run: func(r *settingsCountReader) {
				f := readFor{month: "2026-11", today: today, stats: statsFor{active: true, query: query, budget: "2026-11", today: today}}
				if got := readLedger(bg, r, f, noSync); got.err != nil || got.stats.budgetErr != nil {
					t.Fatalf("readLedger(budget) 失敗：err=%v budgetErr=%v", got.err, got.stats.budgetErr)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &settingsCountReader{ledgerReader: a.back.store}
			tc.run(spy)
			if spy.settingsCalls != 1 {
				t.Errorf("%s 呼叫 Settings %d 次，要 1 次", tc.name, spy.settingsCalls)
			}
		})
	}
}
