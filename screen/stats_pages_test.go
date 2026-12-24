package screen_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func spent(t *testing.T, id, date, sub, merchant string, amount int64) view.TransactionView {
	t.Helper()
	e := expense(func(e *rules.Expense) { e.Date, e.SubcategoryID, e.MerchantID, e.Amount = date, sub, merchant, amount })
	return view.TransactionView{Row: stored(t, id, e)}
}

func TestAMainCategoryPageBreaksItDownBySubcategory(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	a.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageCategory, CategoryID: "food"})
	if st := a.StatsPages(); len(st) != 1 {
		t.Fatalf("頁面堆疊 %+v", st)
	}
	p := a.StatsCategoryPage("food")
	if p.Title != "飲食" || p.Label != "2026 年 11 月・支出" || p.Big != "$600" || p.Small != "和 10 月相同" {
		t.Errorf("飲食頁的總計 %+v", p)
	}
	if len(p.Parts) != 2 || p.Parts[0].Share != 0.75 {
		t.Errorf("比例條 %+v，要午餐 75%%", p.Parts)
	}
	var got []string
	for _, r := range p.Rows {
		got = append(got, r.Name+" "+r.Detail+" "+r.Amount+" "+r.Delta)
	}
	want := []string{"午餐 2 筆・75% $450 ↑ $50", "飲料 1 筆・25% $150 ↓ $50"}
	if !slices.Equal(got, want) || p.Rows[0].Icon != "utensils" || p.Rows[0].Swatch != 2 {
		t.Errorf("子類別列 %q %+v，要 %q", got, p.Rows, want)
	}
	if _, ok := a.StatsDrillWanted(); ok {
		t.Error("主類別頁不用讀交易")
	}
}

func TestDrillListsReadTransactionsSortedByAmount(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	a.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageCategory, CategoryID: "food"})
	page := screen.StatsPage{Kind: screen.StatsPageList, CategoryID: "food", SubcategoryID: "lunch"}
	a.OpenStatsPage(page)
	f, ok := a.StatsDrillWanted()
	if !ok || f != (view.StatsDrillFilter{Query: a.StatsQuery(), CategoryID: "food", SubcategoryID: "lunch"}) {
		t.Fatalf("要讀的交易 %+v（%v）", f, ok)
	}
	if l := a.StatsList(page); l.Stage != screen.StatsLoading || l.Title != "午餐" || l.Label != "2026 年 11 月・飲食" || l.Big != "$450" || l.Small != "2 筆・比 10 月多 $50" {
		t.Errorf("午餐頁讀取中 %+v", l)
	}
	a.SetStatsDrillDown(f, []view.TransactionView{spent(t, "big", "2026-11-03", "lunch", "dintaifung", 300_000), spent(t, "small", "2026-11-09", "lunch", "", 150_000)})
	l := a.StatsList(page)
	if l.Stage != screen.StatsReady || len(l.Groups) != 1 || l.Groups[0].Head != "金額由大到小" || l.Groups[0].Total != "2 筆" {
		t.Fatalf("午餐的交易 %+v", l)
	}
	if rows := l.Groups[0].Rows; len(rows) != 2 || rows[0].Title != "鼎泰豐・拉麵" || rows[0].Detail != "11/3 星期二" || rows[1].TxID != "small" {
		t.Errorf("交易列 %+v", rows)
	}
	a.OpenTransaction("big")
	if a.EntryState.Entry.Get() == nil {
		t.Error("點統計裡的交易要打開修改表單")
	}
	a.CloseEntry()
	a.CloseStatsPage()
	if st := a.StatsPages(); len(st) != 1 || st[0].Kind != screen.StatsPageCategory {
		t.Errorf("返回後的堆疊 %+v", st)
	}
	a.OpenStatsPage(page)
	a.StatsDrillFailed(f, errors.New("磁碟壞了"))
	if l := a.StatsList(page); l.Stage != screen.StatsFailed || l.Error != "磁碟壞了" {
		t.Errorf("讀不到交易 %+v", l)
	}
}

func TestMerchantAndBucketListsLabelTheirTotals(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	m := screen.StatsPage{Kind: screen.StatsPageList, MerchantID: "dintaifung"}
	a.OpenStatsPage(m)
	if l := a.StatsList(m); l.Title != "鼎泰豐" || l.Label != "2026 年 11 月・店家" || l.Big != "$450" || l.Small != "2 筆・比 10 月少 $50" {
		t.Errorf("店家頁 %+v", l)
	}
	a.CloseStatsPage()
	a.ChooseStatsTab(view.TabBalance)
	a.ChooseStatsPeriod(view.PeriodYear)
	a.SetStats(a.StatsQuery(), view.StatsData{BalanceLine: []view.BalancePoint{{Bucket: "2026-11", Income: 1_000_000, Expense: 450_000, Net: 550_000}}})
	b := screen.StatsPage{Kind: screen.StatsPageList, Bucket: "2026-11"}
	a.OpenStatsPage(b)
	f, _ := a.StatsDrillWanted()
	if f.BalanceBucket != "2026-11" || f.Query.Tab != view.TabBalance {
		t.Fatalf("結餘桶 %+v", f)
	}
	a.SetStatsDrillDown(f, []view.TransactionView{spent(t, "x", "2026-11-09", "lunch", "", 150_000), spent(t, "y", "2026-11-03", "lunch", "", 300_000)})
	l := a.StatsList(b)
	if l.Title != "2026 年 11 月" || l.Label != "結餘" || l.Big != "$550" || l.Small != "收入 $1,000・支出 $450" {
		t.Errorf("每月結餘頁 %+v", l)
	}
	if len(l.Groups) != 2 || l.Groups[0].Head != "11/9 星期一" || l.Groups[1].Total != "$-300" {
		t.Errorf("依日分組 %+v", l.Groups)
	}
}

func TestTheCustomPeriodSheetPicksARange(t *testing.T) {
	a := statsApp(t)
	a.SetFirstTransactionDate("2025-03-04")
	a.OpenStatsRange()
	d := a.StatsRangeDraft()
	if d == nil || d.Start.Get() != "2026-11-01" || d.End.Get() != today || d.Focus.Get() != screen.RangeStart || d.View.Get() != "2026-11" {
		t.Fatalf("一開始的自訂期間 %+v", d)
	}
	if !a.RangeDayOff("2026-11-13") || a.RangeDayOff(today) {
		t.Error("今天以後的日子不能選")
	}
	a.StepRangeView(-1)
	a.PickRangeDay("2026-10-05")
	if d.Start.Get() != "2026-10-05" || d.Focus.Get() != screen.RangeEnd {
		t.Errorf("選開始日 %q，焦點 %q", d.Start.Get(), d.Focus.Get())
	}
	a.PickRangeDay("2026-10-01")
	a.PickRangeDay("2026-10-20")
	if d.Start.Get() != "2026-10-01" || d.End.Get() != "2026-10-20" {
		t.Errorf("結束日前的日子改開始日：%q – %q", d.Start.Get(), d.End.Get())
	}
	chips := a.RangeChips()
	var labels []string
	for _, c := range chips {
		labels = append(labels, c.Label)
	}
	if !slices.Equal(labels, []string{"今年", "去年", "全部期間"}) {
		t.Fatalf("快捷 %q", labels)
	}
	a.ChooseRangeChip(chips[2])
	if d.Start.Get() != "2025-03-04" || d.End.Get() != today || !a.RangeChips()[2].On {
		t.Errorf("全部期間 %q – %q", d.Start.Get(), d.End.Get())
	}
	if st := a.RangeViewStepper(); st.Label != "2025 年 3 月" || st.CanPrev {
		t.Errorf("全部期間的月曆 %+v", st)
	}
	a.ChooseRangeChip(chips[1])
	a.ApplyStatsRangeDraft()
	if a.StatsRangeDraft() != nil {
		t.Error("套用後關掉")
	}
	if q := a.StatsQuery(); q.Period != view.PeriodCustom || q.StartDate != "2025-01-01" || q.EndDate != "2025-12-31" {
		t.Errorf("去年 %+v", q)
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

func TestClosingTheDrillPagesForgetsTheirTransactions(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	page := screen.StatsPage{Kind: screen.StatsPageList, CategoryID: "food", SubcategoryID: "lunch"}
	a.OpenStatsPage(page)
	f, _ := a.StatsDrillWanted()
	a.SetStatsDrillDown(f, []view.TransactionView{spent(t, "big", "2026-11-03", "lunch", "", 300_000)})
	a.CloseStatsPage()
	a.OpenTransaction("big")
	if a.EntryState.Entry.Get() != nil {
		t.Error("關掉鑽取頁後，不能再用它的舊交易打開表單")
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

func TestALateDrillReadAfterClosingThePageIsIgnored(t *testing.T) {
	a := statsApp(t)
	loaded(a, novExpense(), octExpense())
	a.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageList, CategoryID: "food", SubcategoryID: "lunch"})
	f, _ := a.StatsDrillWanted()
	a.CloseStatsPage()
	a.SetStatsDrillDown(f, []view.TransactionView{spent(t, "big", "2026-11-03", "lunch", "", 300_000)})
	a.OpenTransaction("big")
	if a.EntryState.Entry.Get() != nil {
		t.Error("關頁後才到的交易不能用來打開表單")
	}
}
