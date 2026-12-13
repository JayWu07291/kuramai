package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func TestBarLegendPercentsMatchTheSegments(t *testing.T) {
	a := statsApp(t)
	d := novExpense()
	d.Categories[0].Subcategories[1].Amount = -350_000
	d.Categories[0].Amount = 100_000
	loaded(a, d, octExpense())
	a.ToggleStatsChart()
	a.PickStatsCategory("food")
	sl := a.StatsSlices()[0]
	if l := a.StatsLegend(); sl.ID != "food" || len(l) != 1 || l[0].Percent != "29%" || sl.Percent != "29%" {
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
	if l := a.StatsLine(); len(l.Points) != 2 || l.Points[1].Bucket != today {
		t.Errorf("這個月的折線畫到今天 %+v", l.Points)
	}
	a.ChooseStatsPeriod(view.PeriodYear)
	a.SetStats(a.StatsQuery(), view.StatsData{BalanceLine: []view.BalancePoint{{Bucket: "2026-10"}, {Bucket: "2026-11"}, {Bucket: "2026-12"}}})
	if l := a.StatsLine(); len(l.Points) != 2 {
		t.Errorf("今年的折線畫到這個月 %+v", l.Points)
	}
}

func TestClosingTheDrillPagesForgetsTheirTransactions(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	page := screen.StatsPage{Kind: screen.StatsPageList, CategoryID: "food", SubcategoryID: "lunch"}
	a.OpenStatsPage(page)
	f, _ := a.StatsDrillWanted()
	a.SetStatsDrillDown(f, []view.TransactionView{spent(t, "big", "2026-11-03", "lunch", "", 300_000)})
	a.CloseStatsPage()
	a.OpenTransaction("big")
	if a.Entry.Get() != nil {
		t.Error("關掉鑽取頁後，不能再用它的舊交易打開表單")
	}
}

func TestAFailedBudgetReadShowsOnTheBudgetRow(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	a.ThisMonthBudgetFailed(errors.New("磁碟壞了"))
	if r, ok := a.StatsBudgetRow(); !ok || r.Detail != "讀不到預算" || r.Percent != "" {
		t.Errorf("讀不到本月預算 %+v", r)
	}
	a.SetThisMonthBudget(budgetOf(10_000_000, 4_000_000))
	if r, _ := a.StatsBudgetRow(); r.Detail == "讀不到預算" {
		t.Errorf("讀到後恢復 %+v", r)
	}
}

func TestDrillRowsSignInvestmentGainsAsIncome(t *testing.T) {
	a := statsApp(t)
	s := entrySettings()
	s.Categories = append(s.Categories, rules.Category{ID: "invest", Kind: rules.KindIncome, Name: "投資"})
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.InvestGainLossID, CategoryID: "invest", Kind: rules.KindIncome, Name: "投資損益", IsSystem: true})
	useSettings(a, s)
	a.ChooseStatsTab(view.TabIncome)
	loaded(a, view.StatsData{Total: 500_000}, view.StatsData{})
	sub := rules.InvestGainLossID
	to := "broker"
	tx := rules.TransactionRow{ID: "sell", Kind: rules.KindTransfer, Date: "2026-11-05", AccountID: "esun", ToAccountID: &to, SubcategoryID: &sub,
		OrigCurrency: "TWD", OrigAmount: 2_000_000, SubcatAmount: 500_000}
	page := screen.StatsPage{Kind: screen.StatsPageList, CategoryID: "invest", SubcategoryID: sub}
	a.OpenStatsPage(page)
	f, _ := a.StatsDrillWanted()
	a.SetStatsDrillDown(f, []view.TransactionView{{Row: tx}})
	l := a.StatsList(page)
	if l.Error != "" || len(l.Groups) != 1 || l.Groups[0].Rows[0].Amount.Text != "$500" || l.Groups[0].Rows[0].Title != "投資損益" {
		t.Errorf("投資損益的鑽取列 %+v", l)
	}
}
