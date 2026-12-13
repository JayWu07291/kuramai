package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func TestABudgetUsedUpExactlyIsFlaggedLikeOverspending(t *testing.T) {
	a := homeApp(t, monthTotals(10_000_000, 0))
	a.SetBudget(budgetOf(10_000_000, 10_000_000))
	a.ToggleRing()
	if r := a.Ring(); r.Label != "剩餘預算・已用 100%" || !r.Danger || r.Big != "$0" {
		t.Errorf("首頁甜甜圈用完預算 %+v", r)
	}
	b := budgetApp(t)
	st := budgetStatus(4_000_000, 1_000_000, 5_000_000)
	b.SetBudgetPage("2026-11", st, otherSpent(5_000_000))
	v := b.BudgetView()
	if v.Ring.Label != "剩餘預算・已用 100%" || !v.Ring.Over {
		t.Errorf("預算頁用完預算 %+v", v.Ring)
	}
	if r := v.Rows[0]; !r.Over || r.Note != "已用 100%" {
		t.Errorf("飲食剛好用完 %+v", r)
	}
	s := statsApp(t)
	loaded(s, novExpense(), octExpense())
	s.SetThisMonthBudget(budgetOf(10_000_000, 10_000_000))
	if r, _ := s.StatsBudgetRow(); r.Detail != "預算用完了" || !r.Danger || r.Percent != "100%" {
		t.Errorf("統計的預算列 %+v", r)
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
	s := a.StatsSummary()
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
	for _, sl := range a.StatsSlices() {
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
	if s := a.StatsSummary(); s.Compare != "" {
		t.Errorf("10 月還沒有交易，不比較：%q", s.Compare)
	}
	if r := a.StatsRows(); r[0].Delta != "" {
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

func TestApplyingANewCustomRangeClearsThePick(t *testing.T) {
	a := statsApp(t)
	a.ApplyStatsRange("2026-11-01", "2026-11-10")
	a.PickStatsCategory("food")
	a.ApplyStatsRange("2026-10-01", "2026-11-10")
	if a.StatsPicked() != "" {
		t.Error("套用新的自訂期間後要取消選取")
	}
}

func TestZeroNetCategoriesStayInTheList(t *testing.T) {
	a := statsApp(t)
	d := novExpense()
	d.Categories[2].Amount = 0
	loaded(a, d, octExpense())
	if r := a.StatsRows(); len(r) != 3 || r[2].Name != "其他" || r[2].Amount != "$0" {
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
	for _, sl := range a.StatsSlices() {
		for _, p := range sl.Parts {
			sum += p.Share
		}
	}
	if sum < 0.999 || sum > 1.001 {
		t.Errorf("長條分段合計 %v，要是 1", sum)
	}
}

func TestDrillListsShowTheExchangeGainOrLossNotThePrincipal(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	tx := stored(t, "fx", transfer(func(e *rules.Transfer) { e.ToAccountID, e.Amount, e.ToAmount = "cash-jpy", 14_700_000, 50_000_000 }))
	page := screen.StatsPage{Kind: screen.StatsPageList, CategoryID: "other", SubcategoryID: rules.FxGainLossID}
	a.OpenStatsPage(page)
	f, _ := a.StatsDrillWanted()
	a.SetStatsDrillDown(f, []view.TransactionView{{Row: tx}})
	rows := a.StatsList(page).Groups[0].Rows
	if len(rows) != 1 || rows[0].Title != "匯兌損益" || rows[0].Amount.Text == "$-14,700" || rows[0].Detail != "11/11 星期三" {
		t.Errorf("兌換的鑽取列 %+v", rows)
	}
}
