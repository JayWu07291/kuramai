package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func TestTheStreakIsUnknownUntilItIsRead(t *testing.T) {
	a := newApp(screen.Preferences{})
	if c := a.StreakChip(); c.Count != "–" || c.Today {
		t.Errorf("還沒讀到連續記帳：%+v", c)
	}
	a.SetStreak(view.StreakInfo{Days: 4, RecordedToday: true})
	if c := a.StreakChip(); c.Count != "4" || c.Days != 4 || !c.Known || !c.Today || c.Label != "連續記帳 4 天，今天已記帳" {
		t.Errorf("今天記過帳：%+v", c)
	}
	a.SetStreak(view.StreakInfo{Days: 3})
	if c := a.StreakChip(); c.Count != "3" || c.Today || c.Label != "連續記帳 3 天，今天還沒記帳" {
		t.Errorf("今天還沒記帳：%+v", c)
	}
}

func TestTheSummaryLineShowsTheMonthExpenseAndIncome(t *testing.T) {
	a := homeApp(t, monthTotals(180_000, 48_000_000))
	if got := a.HomeState.Home.Get().Summary(); got != "月支出 $-180・月收入 $48,000" {
		t.Errorf("摘要行 %q", got)
	}
}

func TestTheRingShowsTheMonthBalanceFirst(t *testing.T) {
	a := homeApp(t, monthTotals(180_000, 540_000))
	r := a.Ring()
	if r.Mode != screen.RingBalance || r.Label != "月結餘" || r.Big != "$360" || r.Small != "" {
		t.Errorf("甜甜圈 %+v", r)
	}
	if r.ExpenseShare != 0.25 || r.IncomeShare != 0.75 {
		t.Errorf("支出 %v、收入 %v，要 0.25、0.75", r.ExpenseShare, r.IncomeShare)
	}
}

func budgetOf(limit, spent int64) view.BudgetStatus {
	u := rules.BudgetUsageOf(limit, spent, "2026-11", today)
	return view.BudgetStatus{Month: "2026-11", TotalLimit: u.Limit, TotalSpent: u.Spent, Remaining: u.Remaining, DailyAvailable: u.DailyAvailable, AlertLevel: u.AlertLevel}
}

func TestTappingTheRingSwitchesToTheBudgetAndBack(t *testing.T) {
	a := homeApp(t, monthTotals(4_000_000, 0))
	a.SetBudget(budgetOf(10_000_000, 4_000_000))
	a.ToggleRing()
	r := a.Ring()
	if r.Mode != screen.RingBudget || r.Label != "剩餘預算" || r.Big != "$6,000" || r.Small != "每日可用 $315" || r.Danger || r.Used != 0.4 {
		t.Errorf("預算的甜甜圈 %+v", r)
	}
	a.ToggleRing()
	if a.Ring().Mode != screen.RingBalance {
		t.Error("再點一次沒有回到月結餘")
	}
}

func TestAnOverspentBudgetShowsTheExcessInTheErrorColour(t *testing.T) {
	a := homeApp(t, monthTotals(12_000_000, 0))
	a.SetBudget(budgetOf(10_000_000, 12_000_000))
	a.ToggleRing()
	if r := a.Ring(); r.Label != "超出預算" || r.Big != "$2,000" || r.Small != "預算 $10,000" || !r.Danger || r.Used != 1 {
		t.Errorf("超出預算 %+v", r)
	}
}

func TestAMonthWithoutABudgetSaysWhereToSetIt(t *testing.T) {
	a := homeApp(t, monthTotals(180_000, 0))
	a.SetBudget(budgetOf(0, 180_000))
	a.ToggleRing()
	if r := a.Ring(); r.Label != "預算" || r.Big != "還沒有預算" || r.Small != "在設定裡設定預算" || !r.Muted {
		t.Errorf("沒有預算 %+v", r)
	}
}

func TestAPastMonthBudgetShowsTheLimitInsteadOfTheDailyAmount(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ShowMonth("2026-10")
	useSettings(a, homeSettings())
	m := monthTotals(4_000_000, 0)
	m.Month = "2026-10"
	a.SetHomeMonth(m)
	b := budgetOf(10_000_000, 4_000_000)
	b.Month = "2026-10"
	a.SetBudget(b)
	a.ToggleRing()
	if r := a.Ring(); r.Small != "預算 $10,000" {
		t.Errorf("10 月的預算小字 %q", r.Small)
	}
}

func TestABudgetOfAnotherMonthIsNotShown(t *testing.T) {
	a := homeApp(t, monthTotals(4_000_000, 0))
	b := budgetOf(10_000_000, 4_000_000)
	b.Month = "2026-10"
	a.SetBudget(b)
	a.ToggleRing()
	if r := a.Ring(); r.Big != screen.Unknown {
		t.Errorf("11 月顯示 10 月的預算 %+v", r)
	}
}

func TestOnlyMonthsUpToThisMonthCanBeShown(t *testing.T) {
	a := newApp(screen.Preferences{})
	for month, want := range map[string]bool{"2026-11": true, "2025-03": true, "2026-12": false} {
		if got := a.CanShowMonth(month); got != want {
			t.Errorf("%s 可以顯示是 %v，要 %v", month, got, want)
		}
	}
}

func TestTheCalendarPicksTodayInThisMonth(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx, salaryTx))
	a.ToggleCalendar()
	c := a.MonthCalendar()
	if !a.HomeState.CalendarOpen.Get() || c.Picked != today {
		t.Fatalf("月曆打開 %v、選了 %q", a.HomeState.CalendarOpen.Get(), c.Picked)
	}
	if c.Day.Label != "11/12 星期四" || len(c.Day.Rows) != 0 {
		t.Errorf("今天 %+v", c.Day)
	}
}

func calendarDay(t *testing.T, c screen.Calendar, date string) screen.CalendarDay {
	t.Helper()
	for _, w := range c.Weeks {
		for _, d := range w {
			if d.Date == date {
				return d
			}
		}
	}
	t.Fatalf("月曆沒有 %s", date)
	return screen.CalendarDay{}
}

func TestTheCalendarShowsEachDayNetAndFutureDays(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx, salaryTx))
	c := a.MonthCalendar()
	if len(c.Weeks) != 6 {
		t.Fatalf("月曆 %d 週，要 6 週", len(c.Weeks))
	}
	if d := c.Weeks[0][0]; d.Date != "2026-11-01" || d.Day != "1" {
		t.Errorf("2026/11/1 是星期日，第 1 格是 %+v", d)
	}
	for date, want := range map[string]screen.Money{
		"2026-11-11": {Text: "-180", Tone: screen.ToneExpense},
		"2026-11-05": {Text: "+48,000", Tone: screen.ToneIncome},
		"2026-11-06": {},
	} {
		if got := calendarDay(t, c, date).Net; got != want {
			t.Errorf("%s 的淨額 %+v，要 %+v", date, got, want)
		}
	}
	if d := calendarDay(t, c, today); !d.Today || d.Future {
		t.Errorf("今天 %+v", d)
	}
	if d := calendarDay(t, c, "2026-11-13"); !d.Future || d.Today {
		t.Errorf("明天 %+v", d)
	}
}

func TestPickingADayShowsItsTransactions(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx, salaryTx))
	a.PickDay("2026-11-11")
	c := a.MonthCalendar()
	if c.Picked != "2026-11-11" || len(c.Day.Rows) != 1 || c.Day.Rows[0].Title != "鼎泰豐・小籠包" || c.Day.Total == nil {
		t.Errorf("11/11 %+v", c.Day)
	}
}

func TestMonthCalendarDaysDoesNotDependOnPickedDay(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx, salaryTx))
	runs := 0
	tt := ui.NewTester(func() {
		ui.Effect(func() {
			runs++
			_ = a.MonthCalendarDays()
		})
	}, 100, 100)
	tt.Frame()
	before := runs
	a.PickDay("2026-11-11")
	tt.Frame()
	a.PickDay("2026-11-05")
	tt.Frame()
	if runs != before {
		t.Errorf("PickDay 觸發了 %d 次 MonthCalendarDays 重算，要為 0", runs-before)
	}
}

func TestAnotherMonthPicksItsFirstDay(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx))
	a.PickDay("2026-11-11")
	a.ShowMonth("2026-09")
	if c := a.MonthCalendar(); c.Picked != "2026-09-01" {
		t.Errorf("換到 9 月後選了 %q", c.Picked)
	}
}

func searching(t *testing.T, query string, rows ...rules.TransactionRow) *screen.App {
	t.Helper()
	a := homeApp(t, monthOf())
	a.OpenSearch()
	if q, ok := a.SearchFor(query); !ok || q == "" {
		t.Fatalf("搜尋 %q 沒有送出", query)
	}
	var views []view.TransactionView
	for _, r := range rows {
		views = append(views, view.TransactionView{Row: r})
	}
	a.SetSearchResults(a.HomeState.SearchQuery.Get(), views)
	return a
}

var octoberLunchTx = func() rules.TransactionRow {
	r := lunchTx
	r.ID, r.Date = "october", "2026-10-03"
	return r
}()

func TestSearchResultsAreGroupedByMonthWithCountsAndTotals(t *testing.T) {
	a := searching(t, " 小籠包 ", lunchTx, refundTx, octoberLunchTx)
	r := a.HomeState.Search.Get()
	if a.HomeState.SearchQuery.Get() != "小籠包" || !r.Ready || r.Count != "3 筆" || r.Total != "合計 $-310" {
		t.Fatalf("搜尋 %q：%+v", a.HomeState.SearchQuery.Get(), r)
	}
	if len(r.Groups) != 2 || r.Groups[0].Head != "2026 年 11 月" || r.Groups[0].Total != "2 筆・$-130" || r.Groups[1].Head != "2026 年 10 月" || r.Groups[1].Total != "1 筆・$-180" {
		t.Fatalf("分組 %+v", r.Groups)
	}
	if got := r.Groups[1].Rows[0]; got.Title != "鼎泰豐・小籠包" || got.Detail != "10/3 星期六" || got.TxID != "october" {
		t.Errorf("10 月的列 %+v", got)
	}
}

func TestAnEmptySearchIsNotSent(t *testing.T) {
	a := homeApp(t, monthOf())
	a.OpenSearch()
	if _, ok := a.SearchFor("   "); ok {
		t.Error("只有空白也送出搜尋")
	}
	if a.HomeState.Search.Get().Ready || len(a.HomeState.Search.Get().Groups) != 0 {
		t.Errorf("空白的搜尋 %+v", a.HomeState.Search.Get())
	}
}

func TestResultsOfAnOlderQueryAreDropped(t *testing.T) {
	a := homeApp(t, monthOf())
	a.OpenSearch()
	a.SearchFor("小")
	a.SearchFor("小籠包")
	a.SetSearchResults("小", []view.TransactionView{{Row: lunchTx}, {Row: refundTx}})
	if a.HomeState.Search.Get().Ready {
		t.Errorf("「小」的結果顯示在「小籠包」底下：%+v", a.HomeState.Search.Get())
	}
}

func TestANewQueryHidesTheResultsOfTheLastOne(t *testing.T) {
	a := searching(t, "小籠包", lunchTx)
	a.SearchFor("拉麵")
	if a.HomeState.Search.Get().Ready || len(a.HomeState.Search.Get().Groups) != 0 {
		t.Errorf("換成「拉麵」後還留著「小籠包」的結果：%+v", a.HomeState.Search.Get())
	}
}

func TestASearchTotalSignsEachRowByItsSubcategoryKind(t *testing.T) {
	a := searching(t, "換回", exchangeBackTx)
	if a.HomeState.Search.Get().Total != "合計 $-100" {
		t.Errorf("匯兌損失的合計 %q，要 $-100", a.HomeState.Search.Get().Total)
	}
	gain := exchangeBackTx
	gain.SubcategoryID = ptr("salary")
	a = searching(t, "換回", gain)
	if a.HomeState.Search.Get().Total != "合計 $100" {
		t.Errorf("收入子類別的轉帳合計 %q，要 $100", a.HomeState.Search.Get().Total)
	}
}

func TestASearchWithAMissingSubcategoryShowsNoPartialTotal(t *testing.T) {
	gone := lunchTx
	gone.ID, gone.SubcategoryID = "gone", ptr("deleted")
	a := searching(t, "小籠包", lunchTx, gone)
	if a.HomeState.Search.Get().Error == "" || len(a.HomeState.Search.Get().Groups) != 0 {
		t.Errorf("子類別不在分類中，搜尋卻顯示 %+v", a.HomeState.Search.Get())
	}
}

func TestAStartedLedgerWithoutPaymentAccountsSaysSo(t *testing.T) {
	a := homeApp(t, monthOf())
	if !a.HasPaymentAccounts() {
		t.Fatal("有付款帳戶卻說沒有")
	}
	s := homeSettings()
	for i := range s.PaymentAccounts {
		s.PaymentAccounts[i].Archived = true
	}
	useSettings(a, s)
	if a.HasPaymentAccounts() {
		t.Error("付款帳戶都封存了，卻說有付款帳戶")
	}
}

func TestSearchResultsBuiltElsewhereAreShownOnlyForTheirQuery(t *testing.T) {
	a := homeApp(t, monthOf())
	a.OpenSearch()
	a.SearchFor("小籠包")
	a.ShowSearch(screen.BuildSearch("小", []view.TransactionView{{Row: lunchTx}}, homeSettings()))
	if a.HomeState.Search.Get().Ready {
		t.Error("顯示了舊關鍵字的結果")
	}
	a.ShowSearch(screen.BuildSearch("小籠包", []view.TransactionView{{Row: lunchTx}}, homeSettings()))
	if !a.HomeState.Search.Get().Ready || a.HomeState.Search.Get().Count != "1 筆" {
		t.Errorf("搜尋 %+v", a.HomeState.Search.Get())
	}
}

func TestAnEditedTransactionKnowsItsID(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx))
	a.OpenTransaction("lunch")
	if a.EntryState.Entry.Get() == nil || a.EntryState.Entry.Get().TxID() != "lunch" {
		t.Errorf("修改中的交易 %v", a.EntryState.Entry.Get())
	}
}

func TestARefundHeavyMonthKeepsTheRingWithinOneTurn(t *testing.T) {
	a := homeApp(t, view.HomeMonthData{Month: "2026-11", Expense: -9_999_000, Income: 10_000_000, Net: 19_999_000})
	if r := a.Ring(); r.IncomeShare != 1 || r.ExpenseShare != 0 {
		t.Errorf("支出是負數時，收入 %v、支出 %v，要 1、0", r.IncomeShare, r.ExpenseShare)
	}
}

func TestACashCountRowCanBeDeletedButNotOpened(t *testing.T) {
	a := homeApp(t, monthOf(shortfallCountTx))
	r := row(t, a, "盤點")
	if r.TxID != "" || r.DeleteID != "count-short" {
		t.Errorf("盤點列 %+v，要不能打開、可以刪除", r)
	}
	if _, err := a.DeleteTransaction("count-short"); err != nil {
		t.Errorf("刪除盤點：%v", err)
	}
}

func TestTheGainOrLossRowOfAnExchangeOpensNothing(t *testing.T) {
	a := homeApp(t, monthOf(exchangeBackTx))
	if r := row(t, a, "匯兌損益"); r.TxID != "" || r.DeleteID != "" || r.Of != "back" {
		t.Errorf("匯兌損益列 %+v，要不能打開、不能刪除、屬於兌換交易", r)
	}
}

func TestARecurringTransactionRowIsMarked(t *testing.T) {
	tx := lunchTx
	tx.RecurringID = ptr("rent")
	a := homeApp(t, monthOf(tx))
	if !row(t, a, "鼎泰豐・小籠包").Recurring {
		t.Error("定期交易的列沒有標記")
	}
}

func TestASearchResultOpensItsEditPage(t *testing.T) {
	a := searching(t, "小籠包", octoberLunchTx)
	a.OpenTransaction("october")
	if a.EntryState.Entry.Get() == nil || !a.EntryState.Entry.Get().Editing() || a.EntryState.Entry.Get().Date.Get() != "2026-10-03" {
		t.Errorf("點 10 月的搜尋結果後，記帳頁是 %+v", a.EntryState.Entry.Get())
	}
}

func TestClosingTheSearchForgetsTheQuery(t *testing.T) {
	a := searching(t, "小籠包", lunchTx)
	a.CloseSearch()
	if a.HomeState.SearchOpen.Get() || a.HomeState.SearchQuery.Get() != "" || a.HomeState.Search.Get().Ready {
		t.Errorf("關掉搜尋後 %v、%q、%+v", a.HomeState.SearchOpen.Get(), a.HomeState.SearchQuery.Get(), a.HomeState.Search.Get())
	}
}

func TestAFailedSearchSaysWhy(t *testing.T) {
	a := homeApp(t, monthOf())
	a.OpenSearch()
	a.SearchFor("小籠包")
	a.SearchFailed("小", errors.New("舊的"))
	a.SearchFailed("小籠包", errors.New("database is locked"))
	if !a.HomeState.Search.Get().Ready || a.HomeState.Search.Get().Error != "database is locked" || len(a.HomeState.Search.Get().Groups) != 0 {
		t.Errorf("搜尋失敗 %+v", a.HomeState.Search.Get())
	}
}

func TestDeletingAHomeRowSendsADelete(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx))
	sub, err := a.DeleteTransaction("lunch")
	if err != nil {
		t.Fatal(err)
	}
	if len(sub.Changes) != 1 || sub.Changes[0] != (rules.DeleteTransaction{TxID: "lunch"}) {
		t.Errorf("送出 %+v", sub.Changes)
	}
}

func TestDeletingASearchResultSendsADelete(t *testing.T) {
	a := searching(t, "小籠包", octoberLunchTx)
	sub, err := a.DeleteTransaction("october")
	if err != nil || len(sub.Changes) != 1 {
		t.Errorf("刪除 10 月的搜尋結果：%+v、%v", sub, err)
	}
}

func TestDeletingAnUnknownTransactionFails(t *testing.T) {
	a := homeApp(t, monthOf(lunchTx))
	if _, err := a.DeleteTransaction("gone"); err == nil {
		t.Error("刪除不在畫面上的交易沒有錯誤")
	}
}
