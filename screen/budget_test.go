package screen_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func budgetSettings() rules.Settings {
	s := entrySettings()
	s.Budget = rules.Budget{Total: 10_000_000, ByCategory: map[string]int64{"food": 4_000_000, "transport": 1_000_000}}
	return s
}

func budgetStatus(spentFood, spentTransport, spentOther int64) view.BudgetStatus {
	total := spentFood + spentTransport + spentOther
	u := rules.BudgetUsageOf(10_000_000, total, "2026-11", today)
	return view.BudgetStatus{Month: "2026-11", TotalLimit: u.Limit, TotalSpent: u.Spent, Remaining: u.Remaining, DailyAvailable: u.DailyAvailable, AlertLevel: u.AlertLevel,
		ByCategory: []view.CategoryBudgetStatus{
			{CategoryID: "food", Name: "飲食", Limit: 4_000_000, Spent: spentFood},
			{CategoryID: "transport", Name: "交通", Limit: 1_000_000, Spent: spentTransport},
		}}
}

func budgetApp(t *testing.T) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	useSettings(a, budgetSettings())
	a.OpenBudget()
	return a
}

func otherSpent(amount int64) view.StatsData {
	return view.StatsData{Categories: []view.CategoryStat{{CategoryID: "other", Name: "其他", Swatch: 2, Amount: amount}}}
}

func TestTheBudgetPageShowsWhatIsLeftThisMonth(t *testing.T) {
	a := budgetApp(t)
	month, ok := a.BudgetWanted()
	if !ok || month != "2026-11" {
		t.Fatalf("要讀的預算月份 %q（%v）", month, ok)
	}
	if v := a.BudgetView(); v.Stage != screen.StatsLoading {
		t.Errorf("還沒讀到 %+v", v)
	}
	a.SetBudgetPage("2026-11", budgetStatus(3_400_000, 1_200_000, 400_000), otherSpent(400_000))
	v := a.BudgetView()
	if v.Stage != screen.StatsReady || v.Ring.Label != "剩餘預算" || v.Ring.Big != "$5,000" || v.Ring.Small != "每日可用 $263" || v.Ring.Used != 0.5 || v.Ring.Over {
		t.Errorf("剩餘預算 %+v", v.Ring)
	}
	if v.Line != "已用 $5,000・預算 $10,000・還有 19 天" {
		t.Errorf("說明 %q", v.Line)
	}
	var notes []string
	for _, r := range v.Rows {
		notes = append(notes, r.Name+" "+r.Right+" "+r.Note)
	}
	want := []string{"飲食 $3,400 / $4,000 已用 85%，剩 $600", "交通 $1,200 / $1,000 超出 $200"}
	if !slices.Equal(notes, want) {
		t.Errorf("主類別的預算 %q，要 %q", notes, want)
	}
	if r := v.Rows[0]; !r.Near || r.Over || r.Used != 0.85 || r.Icon != "utensils" || r.Swatch != 1 {
		t.Errorf("飲食的進度 %+v", r)
	}
	if r := v.Rows[1]; !r.Over || r.Used != 1 || r.Swatch != 4 {
		t.Errorf("交通的進度 %+v", r)
	}
	if len(v.Others) != 1 || v.Others[0].Name != "其他" || v.Others[0].Amount != "$400" || v.Others[0].Icon != "ellipsis" {
		t.Errorf("沒有預算的主類別 %+v", v.Others)
	}
}

func TestTheBudgetPageWarnsAtEightyAndOneHundredPercent(t *testing.T) {
	a := budgetApp(t)
	a.SetBudgetPage("2026-11", budgetStatus(3_000_000, 1_000_000, 4_500_000), otherSpent(4_500_000))
	if r := a.BudgetView().Ring; r.Label != "剩餘預算・已用 85%" || !r.Near || r.Over {
		t.Errorf("用了 85%% %+v", r)
	}
	a.SetBudgetPage("2026-11", budgetStatus(3_000_000, 1_000_000, 7_000_000), otherSpent(7_000_000))
	if r := a.BudgetView().Ring; r.Label != "超出預算" || r.Big != "$1,000" || r.Small != "預算 $10,000" || !r.Over || r.Used != 1 {
		t.Errorf("超出預算 %+v", r)
	}
}

func TestTheBudgetPageStepsThroughTheLastTwelveMonths(t *testing.T) {
	a := budgetApp(t)
	if st := a.BudgetStepper(); st.Label != "2026 年 11 月" || st.CanNext || !st.CanPrev {
		t.Errorf("這個月 %+v", st)
	}
	a.StepBudget(-11)
	if st := a.BudgetStepper(); st.Label != "2025 年 12 月" || st.CanPrev {
		t.Errorf("11 個月前 %+v", st)
	}
	a.StepBudget(-1)
	if m, _ := a.BudgetWanted(); m != "2025-12" {
		t.Errorf("不能早於 12 個月前，月份 %q", m)
	}
	u := rules.BudgetUsageOf(10_000_000, 2_000_000, "2025-12", today)
	a.SetBudgetPage("2025-12", view.BudgetStatus{Month: "2025-12", TotalLimit: u.Limit, TotalSpent: u.Spent, Remaining: u.Remaining}, view.StatsData{})
	if v := a.BudgetView(); v.Ring.Small != "這個月已結束" || v.Line != "已用 $2,000・預算 $10,000" {
		t.Errorf("過去的月份 %+v", v)
	}
	a.BudgetPageFailed("2025-12", errors.New("磁碟壞了"))
	if v := a.BudgetView(); v.Stage != screen.StatsFailed || v.Error != "磁碟壞了" {
		t.Errorf("讀不到 %+v", v)
	}
	a.CloseBudget()
	if _, ok := a.BudgetWanted(); ok {
		t.Error("關掉後不讀")
	}
}

func TestWithoutABudgetThePageOffersToSetOne(t *testing.T) {
	a := budgetApp(t)
	a.SetBudgetPage("2026-11", view.BudgetStatus{Month: "2026-11"}, view.StatsData{})
	if v := a.BudgetView(); v.Stage != screen.StatsEmpty {
		t.Errorf("沒有預算 %+v", v)
	}
}

func TestTheBudgetFormRefusesCategoriesOverTheTotal(t *testing.T) {
	a := budgetApp(t)
	a.OpenBudgetForm()
	f := a.BudgetState.BudgetForm.Get()
	if f == nil || !f.Recorded || f.Total.Display() != "10,000" {
		t.Fatalf("表單帶入目前的預算 %+v", f)
	}
	var names []string
	for _, r := range f.Rows {
		names = append(names, r.Name+" "+r.Amount.Display())
	}
	if !slices.Equal(names, []string{"飲食 4,000", "交通 1,000", "其他 0"}) {
		t.Errorf("支出主類別 %q", names)
	}
	if f.SumText() != "合計 $5,000" {
		t.Errorf("合計 %q", f.SumText())
	}
	f.FocusOn("other")
	for _, k := range []screen.CalcKey{"6", "0", "0", "0"} {
		f.Press(k)
	}
	if _, ok := a.BudgetSave(); ok {
		t.Fatal("合計 11,000 比總預算多，要拒絕")
	}
	if f.Problem.Get() != "主類別的預算合計 $11,000，比總預算多" {
		t.Errorf("錯誤 %q", f.Problem.Get())
	}
	f.FocusOn("total")
	if f.Problem.Get() != "" {
		t.Error("改總預算時清掉錯誤")
	}
	f.Press(screen.KeyClear)
	for _, k := range []screen.CalcKey{"1", "2", "0", "0", "0"} {
		f.Press(k)
	}
	sub, ok := a.BudgetSave()
	if !ok {
		t.Fatalf("不能儲存：%q", f.Problem.Get())
	}
	got := sub.Changes[0].(rules.SaveBudget).Budget
	if got.Total != 12_000_000 || got.ByCategory["other"] != 6_000_000 || got.ByCategory["food"] != 4_000_000 || len(got.ByCategory) != 3 {
		t.Errorf("存的預算 %+v", got)
	}
	a.ChangeSent(sub.ID, nil)
	if a.BudgetState.BudgetForm.Get() != nil {
		t.Error("存好後關掉表單")
	}
}

func TestTheBudgetFormNeedsATotalAndMovesFocusOnOK(t *testing.T) {
	a := newApp(screen.Preferences{})
	useSettings(a, entrySettings())
	a.OpenBudgetForm()
	f := a.BudgetState.BudgetForm.Get()
	if f.Recorded {
		t.Error("還沒有預算時不能刪除")
	}
	if _, ok := a.BudgetSave(); ok || f.Problem.Get() != "輸入每月總預算" {
		t.Errorf("沒填總預算 %q", f.Problem.Get())
	}
	f.FocusOn("total")
	f.Next()
	if f.Focus.Get() != "food" {
		t.Errorf("OK 移到下一格 %q", f.Focus.Get())
	}
	f.FocusOn("other")
	f.Next()
	if f.Focus.Get() != "" {
		t.Errorf("最後一格的 OK 收起計算機 %q", f.Focus.Get())
	}
}

func TestDeletingTheBudgetClearsIt(t *testing.T) {
	a := budgetApp(t)
	a.OpenBudgetForm()
	sub, ok := a.BudgetDelete()
	if !ok {
		t.Fatal("不能刪除預算")
	}
	if b := sub.Changes[0].(rules.SaveBudget).Budget; b.Total != 0 || len(b.ByCategory) != 0 {
		t.Errorf("刪除後的預算 %+v", b)
	}
}

func TestTheHomeRingWarnsAtEightyPercent(t *testing.T) {
	a := homeApp(t, monthTotals(8_500_000, 0))
	a.SetBudget(budgetOf(10_000_000, 8_500_000))
	a.ToggleRing()
	if r := a.Ring(); r.Label != "剩餘預算・已用 85%" || !r.Near || r.Big != "$1,500" || r.Small != "每日可用 $78" {
		t.Errorf("用了 85%% 的甜甜圈 %+v", r)
	}
	a.SetBudget(budgetOf(10_000_000, 4_000_000))
	if r := a.Ring(); r.Near || r.Label != "剩餘預算" {
		t.Errorf("用了 40%% %+v", r)
	}
}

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
	if r, _ := s.StatsNow().BudgetRow(); r.Detail != "預算用完了" || !r.Danger || r.Percent != "100%" {
		t.Errorf("統計的預算列 %+v", r)
	}
}
