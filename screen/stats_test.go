package screen_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/screen"
)

func statsApp(t *testing.T) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	useSettings(a, entrySettings())
	return a
}

func novExpense() view.StatsData {
	prev := int64(500_000)
	return view.StatsData{
		Total: 820_000, PrevTotal: &prev,
		Categories: []view.CategoryStat{
			{CategoryID: "food", Name: "飲食", Swatch: 1, Amount: 600_000, Count: 3, Subcategories: []view.SubcategoryStat{
				{SubcategoryID: "lunch", Name: "午餐", Icon: "utensils", Swatch: 2, Amount: 450_000, Count: 2},
				{SubcategoryID: "drinks", Name: "飲料", Icon: "cup-soda", Swatch: 5, Amount: 150_000, Count: 1},
			}},
			{CategoryID: "transport", Name: "交通", Swatch: 4, Amount: 250_000, Count: 1, Subcategories: []view.SubcategoryStat{
				{SubcategoryID: "taxi", Name: "計程車", Icon: "car-taxi-front", Swatch: 3, Amount: 250_000, Count: 1},
			}},
			{CategoryID: "other", Name: "其他", Swatch: 2, Amount: -30_000, Count: 1, Subcategories: []view.SubcategoryStat{
				{SubcategoryID: "misc", Name: "雜項", Icon: "ellipsis", Swatch: 1, Amount: -30_000, Count: 1},
			}},
		},
		Merchants: []view.MerchantStat{
			{MerchantID: "dintaifung", Name: "鼎泰豐", Count: 2, Amount: 450_000},
			{MerchantID: "bakery", Name: "麵包店", Count: 1, Amount: 150_000},
		},
	}
}

func octExpense() view.StatsData {
	return view.StatsData{Total: 500_000, Categories: []view.CategoryStat{
		{CategoryID: "food", Name: "飲食", Swatch: 1, Amount: 600_000, Count: 4, Subcategories: []view.SubcategoryStat{
			{SubcategoryID: "lunch", Name: "午餐", Swatch: 2, Amount: 400_000, Count: 3},
			{SubcategoryID: "drinks", Name: "飲料", Swatch: 5, Amount: 200_000, Count: 1},
		}},
	}, Merchants: []view.MerchantStat{{MerchantID: "dintaifung", Name: "鼎泰豐", Count: 3, Amount: 500_000}}}
}

func loaded(a *screen.App, cur, prev view.StatsData) {
	q := a.StatsQuery()
	a.SetStats(q, cur)
	if p, ok := a.StatsPrevQuery(); ok {
		a.SetStats(p, prev)
	}
}

func TestStatsStartOnThisMonthsExpenseAndStepByPeriod(t *testing.T) {
	a := statsApp(t)
	if q := a.StatsQuery(); q != (view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}) {
		t.Fatalf("一開始的統計查詢 %+v", q)
	}
	if st := a.StatsStepper(); st.Label != "2026 年 11 月" || !st.CanPrev || st.CanNext {
		t.Errorf("這個月的切換列 %+v，要能往前不能往後", st)
	}
	a.StepStats(-1)
	if q, st := a.StatsQuery(), a.StatsStepper(); q.Anchor != "2026-10" || !st.CanNext {
		t.Errorf("往前 1 個月 %+v、%+v", q, st)
	}
	a.ChooseStatsPeriod(view.PeriodSixMonth)
	if q, st := a.StatsQuery(), a.StatsStepper(); q != (view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodSixMonth, Anchor: "2026-10"}) || st.Label != "2026 年 5 月 – 10 月" {
		t.Errorf("近 6 個月 %+v、%q", q, st.Label)
	}
	a.StepStats(-5)
	if st := a.StatsStepper(); st.Label != "2025 年 12 月 – 2026 年 5 月" {
		t.Errorf("跨年的近 6 個月 %q", st.Label)
	}
	a.ChooseStatsPeriod(view.PeriodYear)
	if q, st := a.StatsQuery(), a.StatsStepper(); q.Anchor != "2026" || st.Label != "2026 年" || st.CanNext {
		t.Errorf("今年 %+v、%+v", q, st)
	}
	a.ChooseStatsTab(view.TabBalance)
	if q := a.StatsQuery(); q.Tab != view.TabBalance || q.Period != view.PeriodYear {
		t.Errorf("換到結餘要保留期間 %+v", q)
	}
}

func TestEachPeriodComparesWithTheOneBeforeExceptCustom(t *testing.T) {
	cases := []struct {
		period view.StatsPeriod
		step   int
		prev   view.StatsQuery
		text   string
	}{
		{view.PeriodMonth, 0, view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-10"}, "比 10 月多 $320"},
		{view.PeriodMonth, -10, view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2025-12"}, "比去年 12 月多 $320"},
		{view.PeriodSixMonth, 0, view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodSixMonth, Anchor: "2026-05"}, "比前 6 個月多 $320"},
		{view.PeriodYear, 0, view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodCustom, StartDate: "2025-01-01", EndDate: "2025-11-12"}, "比 2025 年同期多 $320"},
		{view.PeriodYear, -1, view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodYear, Anchor: "2024"}, "比 2024 年多 $320"},
	}
	for _, c := range cases {
		a := statsApp(t)
		a.ChooseStatsPeriod(c.period)
		a.StepStats(c.step)
		prev, ok := a.StatsPrevQuery()
		if !ok || prev != c.prev {
			t.Errorf("%s 的前一段 %+v（%v），要 %+v", c.period, prev, ok, c.prev)
		}
		loaded(a, novExpense(), octExpense())
		if s := a.StatsNow().Summary(); s.Compare != c.text || s.Total != "$820" || s.Label != "總支出" {
			t.Errorf("%s 的總計 %+v，要 %q", c.period, s, c.text)
		}
	}
	a := statsApp(t)
	a.ApplyStatsRange("2026-11-01", "2026-11-12")
	if q := a.StatsQuery(); q != (view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodCustom, StartDate: "2026-11-01", EndDate: "2026-11-12"}) {
		t.Fatalf("自訂期間查詢 %+v", q)
	}
	if _, ok := a.StatsPrevQuery(); ok {
		t.Error("自訂期間不比較前一段")
	}
	cur := novExpense()
	cur.PrevTotal = nil
	loaded(a, cur, view.StatsData{})
	if s := a.StatsNow().Summary(); s.Compare != "" || a.StatsStepper().Label != "2026/11/01 – 2026/11/12" {
		t.Errorf("自訂期間 %+v、%q", s, a.StatsStepper().Label)
	}
}

func TestTheSummaryWaitsForItsOwnQueryAndShowsFailures(t *testing.T) {
	a := statsApp(t)
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsLoading {
		t.Errorf("還沒讀到 %+v", s)
	}
	a.SetStats(view.StatsQuery{Tab: view.TabIncome, Period: view.PeriodMonth, Anchor: "2026-11"}, novExpense())
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsLoading {
		t.Errorf("別的查詢的結果不算 %+v", s)
	}
	a.StatsFailed(a.StatsQuery(), errors.New("磁碟壞了"))
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsFailed || s.Error != "磁碟壞了" {
		t.Errorf("讀取失敗 %+v", s)
	}
	a.SetStats(a.StatsQuery(), view.StatsData{})
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsEmpty || s.EmptyTitle != "這個月沒有支出" {
		t.Errorf("沒有支出 %+v", s)
	}
	a.ChooseStatsTab(view.TabIncome)
	a.ChooseStatsPeriod(view.PeriodYear)
	a.SetStats(a.StatsQuery(), view.StatsData{})
	if s := a.StatsNow().Summary(); s.EmptyTitle != "這段期間沒有收入" || s.EmptyText != "收入記下後會出現在這裡。" {
		t.Errorf("今年沒有收入 %+v", s)
	}
}

func TestCategoryRowsSortByAmountAndCompareWithThePreviousPeriod(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	rows := a.StatsNow().Rows()
	var got []string
	for _, r := range rows {
		got = append(got, r.Name+" "+r.Detail+" "+r.Amount+" "+r.Delta)
	}
	want := []string{"飲食 3 筆・71% $600 持平", "交通 1 筆・29% $250 ↑ $250", "其他 1 筆・-4% $-30 ↓ $30"}
	if !slices.Equal(got, want) {
		t.Errorf("主類別列 %q，要 %q", got, want)
	}
	if rows[0].Icon != "utensils" || rows[0].Swatch != 1 || rows[1].DeltaLabel != "交通比 10 月多 $250" {
		t.Errorf("飲食的圖示 %q、色票 %d；交通的說明 %q", rows[0].Icon, rows[0].Swatch, rows[1].DeltaLabel)
	}
	a.ToggleStatsSort()
	if r := a.StatsNow().Rows(); r[0].Name != "其他" || r[2].Name != "飲食" {
		t.Errorf("由小到大 %+v", r)
	}
}

func TestTheRingAndBarsDrawOnlyCategoriesThatSpent(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	if a.StatsNow().Chart() != screen.ChartRing {
		t.Fatal("月統計一開始是圓環圖")
	}
	slicesOf := a.StatsNow().Slices()
	if len(slicesOf) != 2 || slicesOf[0].ID != "food" || slicesOf[0].Share != float32(600)/850 || slicesOf[1].Percent != "29%" {
		t.Fatalf("圓環 %+v，要飲食與交通兩段", slicesOf)
	}
	if p := slicesOf[0].Parts; len(p) != 2 || p[0].ID != "lunch" || p[0].Swatch != 2 {
		t.Errorf("飲食的長條分段 %+v", p)
	}
	if c := a.StatsNow().Center(); c.Name != "總支出" || c.Amount != "$820" || c.Note != "比 10 月多 $320" {
		t.Errorf("圓環中間 %+v", c)
	}
	a.PickStatsCategory("transport")
	if c := a.StatsNow().Center(); c.Name != "交通" || c.Amount != "$250" || c.Note != "29%" {
		t.Errorf("選了交通 %+v", c)
	}
	if l := a.StatsNow().Legend(); len(l) != 2 || !l[1].Picked || !l[0].Dim {
		t.Errorf("圖例 %+v", l)
	}
	a.ToggleStatsChart()
	if a.StatsNow().Chart() != screen.ChartBars || a.StatsPicked() != "" {
		t.Fatal("切換後要是長條圖，並取消選取")
	}
	a.PickStatsCategory("transport")
	if c := a.StatsNow().Callout(); c.Name != "交通" || c.Value != "29%・$250" {
		t.Errorf("長條圖選了交通 %+v", c)
	}
	a.PickStatsCategory("transport")
	if c := a.StatsNow().Callout(); c.Name != "飲食" {
		t.Errorf("沒選時標出最大的飲食 %+v", c)
	}
	if l := a.StatsNow().Legend(); len(l) != 2 || l[0].Name != "午餐" || l[0].Percent != "53%" || l[0].SubcategoryID != "lunch" {
		t.Errorf("長條圖的圖例列出飲食的子類別 %+v", l)
	}
	a.ChooseStatsPeriod(view.PeriodSixMonth)
	if a.StatsNow().Chart() != screen.ChartBars {
		t.Error("近 6 個月一開始是長條圖")
	}
	a.ChooseStatsPeriod(view.PeriodMonth)
	if a.StatsNow().Chart() != screen.ChartBars {
		t.Error("每個期間記住自己的圖")
	}
}

func TestMerchantsShowTheTopFiveAndTheCount(t *testing.T) {
	a := statsApp(t)
	d := novExpense()
	for i := range 5 {
		d.Merchants = append(d.Merchants, view.MerchantStat{MerchantID: string(rune('a' + i)), Name: "店" + string(rune('A'+i)), Count: 1, Amount: int64(10_000 - i*1000)})
	}
	loaded(a, d, octExpense())
	top, count := a.StatsNow().Merchants()
	if len(top) != 5 || count != "7 家" || top[0].Name != "鼎泰豐" || top[0].Detail != "2 筆" || top[0].Delta != "↓ $50" {
		t.Errorf("前 5 家 %+v、%q", top, count)
	}
	if all := a.StatsNow().AllMerchants(); len(all.Rows) != 7 || all.Label != "2026 年 11 月・支出・7 家" || all.Big != "$640" || all.Small != "有填店家的支出" {
		t.Errorf("全部店家 %+v", all)
	}
	a.ChooseStatsTab(view.TabIncome)
	loaded(a, d, octExpense())
	if top, _ := a.StatsNow().Merchants(); len(top) != 0 {
		t.Errorf("收入不列店家 %+v", top)
	}
}

func TestBalanceListsNonEmptyBucketsNewestFirst(t *testing.T) {
	a := statsApp(t)
	a.ChooseStatsTab(view.TabBalance)
	if a.StatsNow().Chart() != screen.ChartLine {
		t.Fatal("結餘是折線圖")
	}
	a.SetStats(a.StatsQuery(), view.StatsData{Total: 700_000, BalanceLine: []view.BalancePoint{
		{Bucket: "2026-11-01"}, {Bucket: "2026-11-02", Income: 1_000_000, Expense: 200_000, Net: 800_000}, {Bucket: "2026-11-03", Expense: 100_000, Net: -100_000},
	}})
	if s := a.StatsNow().Summary(); s.Label != "結餘" || s.Total != "$700" {
		t.Errorf("結餘總計 %+v", s)
	}
	rows := a.StatsNow().BalanceRows()
	if len(rows) != 2 || rows[0].ID != "2026-11-03" || rows[0].Name != "11/3 星期二" || rows[0].Detail != "收入 $0・支出 $100" || rows[0].Amount != "$-100" || rows[0].Tone != screen.ToneExpense {
		t.Errorf("每天的結餘 %+v", rows)
	}
	if l := a.StatsNow().Line(); len(l.Points) != 3 || !l.Daily || l.Points[1].Income != 1_000_000 {
		t.Errorf("折線 %+v", l)
	}
	a.ChooseStatsPeriod(view.PeriodYear)
	a.SetStats(a.StatsQuery(), view.StatsData{BalanceLine: []view.BalancePoint{{Bucket: "2026-10", Income: 5_000, Net: 5_000}}})
	if rows := a.StatsNow().BalanceRows(); len(rows) != 1 || rows[0].Name != "2026 年 10 月" || rows[0].Tone != screen.ToneIncome {
		t.Errorf("每月的結餘 %+v", rows)
	}
}

func TestTheBudgetRowFollowsThisMonthsBudget(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	if _, ok := a.StatsNow().BudgetRow(); !ok {
		t.Fatal("這個月的支出要有預算列")
	}
	if r, _ := a.StatsNow().BudgetRow(); r.Detail != "還沒有預算" || r.Percent != "" {
		t.Errorf("沒讀到預算 %+v", r)
	}
	a.SetThisMonthBudget(budgetOf(10_000_000, 8_500_000))
	if r, _ := a.StatsNow().BudgetRow(); r.Detail != "剩 $1,500・每日可用 $78" || r.Percent != "85%" || r.Danger {
		t.Errorf("用了 85%% %+v", r)
	}
	a.SetThisMonthBudget(budgetOf(10_000_000, 12_000_000))
	if r, _ := a.StatsNow().BudgetRow(); r.Detail != "超出 $2,000" || !r.Danger || r.Percent != "120%" {
		t.Errorf("超出預算 %+v", r)
	}
	a.StepStats(-1)
	loaded(a, novExpense(), octExpense())
	if _, ok := a.StatsNow().BudgetRow(); ok {
		t.Error("上個月不顯示預算列")
	}
	a.StepStats(1)
	a.ChooseStatsTab(view.TabIncome)
	loaded(a, novExpense(), octExpense())
	if _, ok := a.StatsNow().BudgetRow(); ok {
		t.Error("收入不顯示預算列")
	}
}

func TestStatsStepNoFurtherBackThanTheFirstTransaction(t *testing.T) {
	a := statsApp(t)
	if !a.StatsStepper().CanPrev {
		t.Error("還沒讀到第 1 筆交易日時可以往前")
	}
	a.SetFirstTransactionDate("2026-09-15")
	a.StepStats(-2)
	if st := a.StatsStepper(); st.Label != "2026 年 9 月" || st.CanPrev {
		t.Errorf("第 1 筆交易的月份 %+v", st)
	}
	a.StepStats(-1)
	if q := a.StatsQuery(); q.Anchor != "2026-09" {
		t.Errorf("不能早於第 1 筆交易的月份 %+v", q)
	}
	a.ChooseStatsPeriod(view.PeriodYear)
	if a.StatsStepper().CanPrev {
		t.Error("第 1 筆交易在今年，不能看去年")
	}
	a.SetFirstTransactionDate("")
	a.ChooseStatsPeriod(view.PeriodMonth)
	if a.StatsStepper().CanPrev {
		t.Error("空帳本不能往前")
	}
}

func TestAnEmptyLedgerAsksForTheFirstEntry(t *testing.T) {
	a := statsApp(t)
	a.SetFirstTransactionDate("")
	a.SetStats(a.StatsQuery(), view.StatsData{})
	s := a.StatsNow().Summary()
	if s.Stage != screen.StatsEmpty || !s.NoLedger || s.EmptyTitle != "還沒有可以統計的交易" || s.EmptyText != "記下第 1 筆支出或收入後，這裡會依類別統計。" {
		t.Errorf("空帳本 %+v", s)
	}
}

func TestBarsStayWithinTheAxisWhenARefundSitsInsideACategory(t *testing.T) {
	a := statsApp(t)
	d := novExpense()
	d.Categories[0].Subcategories[1].Amount = -350_000
	d.Categories[0].Amount = 100_000
	loaded(a, d, octExpense())
	for _, sl := range a.StatsNow().Slices() {
		var sum float32
		for _, p := range sl.Parts {
			sum += p.Share
		}
		if sum > sl.Share+0.001 {
			t.Errorf("%s 的分段合計 %v 超過它的占比 %v", sl.Name, sum, sl.Share)
		}
	}
}

func TestComparisonsNeedLedgerHistory(t *testing.T) {
	a := statsApp(t)
	a.SetFirstTransactionDate("2026-11-02")
	loaded(a, novExpense(), octExpense())
	if s := a.StatsNow().Summary(); s.Compare != "" {
		t.Errorf("10 月還沒有交易，不比較：%q", s.Compare)
	}
	if r := a.StatsNow().Rows(); r[0].Delta != "" {
		t.Errorf("列也不比較：%+v", r[0])
	}
}

func TestSixMonthsStartNoEarlierThanTheFirstTransaction(t *testing.T) {
	a := statsApp(t)
	a.SetFirstTransactionDate("2026-03-10")
	a.StepStats(-8)
	a.ChooseStatsPeriod(view.PeriodSixMonth)
	if q := a.StatsQuery(); q.Anchor != "2026-08" {
		t.Errorf("近 6 個月要從 3 月開始，結束月 %q", q.Anchor)
	}
}

func TestZeroNetCategoriesStayInTheList(t *testing.T) {
	a := statsApp(t)
	d := novExpense()
	d.Categories[2].Amount = 0
	loaded(a, d, octExpense())
	if r := a.StatsNow().Rows(); len(r) != 3 || r[2].Name != "其他" || r[2].Amount != "$0" {
		t.Errorf("淨額 0 的主類別 %+v", r)
	}
}

func TestBarsShareOnlyTheSpendingThatIsDrawn(t *testing.T) {
	a := statsApp(t)
	d := novExpense()
	d.Total = 100_000
	d.Categories[2].Amount, d.Categories[2].Subcategories[0].Amount = -750_000, -750_000
	loaded(a, d, octExpense())
	var sum float32
	for _, sl := range a.StatsNow().Slices() {
		for _, p := range sl.Parts {
			sum += p.Share
		}
	}
	if sum < 0.999 || sum > 1.001 {
		t.Errorf("長條分段合計 %v，要是 1", sum)
	}
}

func TestBarLegendPercentsMatchTheSegments(t *testing.T) {
	a := statsApp(t)
	d := novExpense()
	d.Categories[0].Subcategories[1].Amount = -350_000
	d.Categories[0].Amount = 100_000
	loaded(a, d, octExpense())
	a.ToggleStatsChart()
	a.PickStatsCategory("food")
	sl := a.StatsNow().Slices()[0]
	if l := a.StatsNow().Legend(); sl.ID != "food" || len(l) != 1 || l[0].Percent != "29%" || sl.Percent != "29%" {
		t.Errorf("飲食只有午餐一段，佔 100/350：長條 %+v、圖例 %+v", sl, l)
	}
	p := a.StatsCategoryPage("food")
	if p.Parts[0].Share != 1 || p.Rows[0].Detail != "2 筆・100%" {
		t.Errorf("比例條 %+v 和列 %+v 要用同一個分母", p.Parts, p.Rows[0])
	}
}

func TestTheBalanceLineStopsAtToday(t *testing.T) {
	a := statsApp(t)
	a.ChooseStatsTab(view.TabBalance)
	var line []view.BalancePoint
	for _, d := range []string{"2026-11-11", "2026-11-12", "2026-11-13", "2026-11-14"} {
		line = append(line, view.BalancePoint{Bucket: d})
	}
	a.SetStats(a.StatsQuery(), view.StatsData{BalanceLine: line})
	if l := a.StatsNow().Line(); len(l.Points) != 2 || l.Points[1].Bucket != today {
		t.Errorf("這個月的折線畫到今天 %+v", l.Points)
	}
	a.ChooseStatsPeriod(view.PeriodYear)
	a.SetStats(a.StatsQuery(), view.StatsData{BalanceLine: []view.BalancePoint{{Bucket: "2026-10"}, {Bucket: "2026-11"}, {Bucket: "2026-12"}}})
	if l := a.StatsNow().Line(); len(l.Points) != 2 {
		t.Errorf("今年的折線畫到這個月 %+v", l.Points)
	}
}

func TestAFailedBudgetReadShowsOnTheBudgetRow(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	a.ThisMonthBudgetFailed(errors.New("磁碟壞了"))
	if r, ok := a.StatsNow().BudgetRow(); !ok || r.Detail != "讀不到預算" || r.Percent != "" {
		t.Errorf("讀不到本月預算 %+v", r)
	}
	a.SetThisMonthBudget(budgetOf(10_000_000, 4_000_000))
	if r, _ := a.StatsNow().BudgetRow(); r.Detail == "讀不到預算" {
		t.Errorf("讀到後恢復 %+v", r)
	}
}

func TestEachKindAndPeriodKeepsItsOwnResults(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	a.ChooseStatsTab(view.TabIncome)
	a.SetStats(a.StatsQuery(), view.StatsData{Total: 48_000_000, Categories: []view.CategoryStat{{CategoryID: "pay", Name: "薪水", Amount: 48_000_000, Count: 1}}})
	if s := a.StatsNow().Summary(); s.Label != "總收入" || s.Total != "$48,000" {
		t.Errorf("收入 %+v", s)
	}
	expense := a.StatsAt(view.TabExpense, view.PeriodMonth)
	if s := expense.Summary(); s.Label != "總支出" || s.Total != "$820" || s.Compare != "比 10 月多 $320" {
		t.Errorf("切到收入後，支出那一頁仍顯示自己的總計 %+v", s)
	}
	if r := expense.Rows(); len(r) != 3 || r[0].Name != "飲食" {
		t.Errorf("支出那一頁的列 %+v", r)
	}
	if expense.Label() != "2026 年 11 月" || expense.Chart() != screen.ChartRing {
		t.Errorf("支出那一頁 %q、%v", expense.Label(), expense.Chart())
	}
}

func TestTheShownStatsSurviveAFullCache(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	other := func(i int) {
		a.SetStats(view.StatsQuery{Tab: view.TabIncome, Period: view.PeriodMonth, Anchor: fmt.Sprintf("20%02d-01", i)}, view.StatsData{})
	}
	for i := range 22 {
		other(i)
	}
	loaded(a, novExpense(), octExpense())
	for i := 22; i < 70; i++ {
		other(i)
	}
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsReady || s.Total != "$820" {
		t.Errorf("暫存滿了以後，這個月的支出 %+v", s)
	}
}

func TestALedgerChangeDropsResultsOfOtherPages(t *testing.T) {
	a := statsApp(t)
	a.SetLedgerStamp(view.NewReadStamp(1, 1, 1))
	loaded(a, novExpense(), octExpense())
	a.ChooseStatsTab(view.TabIncome)
	a.SetLedgerStamp(view.NewReadStamp(1, 1, 2))
	a.SetStats(a.StatsQuery(), view.StatsData{})
	if s := a.StatsAt(view.TabExpense, view.PeriodMonth).Summary(); s.Stage != screen.StatsLoading {
		t.Errorf("帳本改了以後，支出那一頁不能再顯示舊的總計 %+v", s)
	}
	a.SetLedgerStamp(view.NewReadStamp(1, 1, 2))
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsEmpty {
		t.Errorf("同一版的結果要留著 %+v", s)
	}
}
