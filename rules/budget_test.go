package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

var budgetCategories = []rules.Category{
	{ID: "food", Kind: rules.KindExpense, Name: "飲食"},
	{ID: "fun", Kind: rules.KindExpense, Name: "娛樂"},
	{ID: "salary", Kind: rules.KindIncome, Name: "薪水"},
}

func TestBudgetAcceptsCategoryBudgetsUpToTheTotal(t *testing.T) {
	for name, b := range map[string]rules.Budget{
		"沒有主類別預算": {Total: 10000 * yen},
		"合計等於總預算": {Total: 10000 * yen, ByCategory: map[string]int64{"food": 6000 * yen, "fun": 4000 * yen}},
		"全部不設":    {},
	} {
		t.Run(name, func(t *testing.T) {
			if err := rules.ValidateBudget(b, budgetCategories); err != nil {
				t.Errorf("被擋下：%v", err)
			}
		})
	}
}

func TestBudgetRejectsTheseBudgets(t *testing.T) {
	for name, c := range map[string]struct {
		b    rules.Budget
		code rules.ErrorCode
	}{
		"合計超過總預算":  {rules.Budget{Total: 10000 * yen, ByCategory: map[string]int64{"food": 6000 * yen, "fun": 4001 * yen}}, rules.CodeBudgetExceeded},
		"總預算是負數":   {rules.Budget{Total: -yen}, rules.CodeInvalidBudget},
		"主類別預算是負數": {rules.Budget{Total: 10000 * yen, ByCategory: map[string]int64{"food": -yen}}, rules.CodeInvalidBudget},
		"收入主類別":    {rules.Budget{Total: 10000 * yen, ByCategory: map[string]int64{"salary": yen}}, rules.CodeInvalidBudget},
		"找不到主類別":   {rules.Budget{Total: 10000 * yen, ByCategory: map[string]int64{"gone": yen}}, rules.CodeInvalidBudget},
	} {
		t.Run(name, func(t *testing.T) {
			assertInputError(t, rules.ValidateBudget(c.b, budgetCategories), c.code, "")
		})
	}
}

func TestSavingABudgetChecksItAndKeepsIt(t *testing.T) {
	s := testSettings()
	s.Categories = budgetCategories
	b := rules.Budget{Total: 10000 * yen, ByCategory: map[string]int64{"food": 6000 * yen}}
	c, l := send(t, ledgerOf(t, s), rules.SaveBudget{Budget: b})
	if c.Rows.Budget == nil || l.Settings().Budget.Total != 10000*yen || l.Settings().Budget.ByCategory["food"] != 6000*yen {
		t.Errorf("存下的預算是 %+v", l.Settings().Budget)
	}
	b.ByCategory["fun"] = 4001 * yen
	assertInputError(t, assemble(l, rules.SaveBudget{Budget: b}), rules.CodeBudgetExceeded, "")
}

func TestBudgetUsageInTheCurrentMonth(t *testing.T) {
	cases := map[string]struct {
		spent, remaining, daily int64
		level                   rules.BudgetLevel
	}{
		"用了 70%":  {7000 * yen, 3000 * yen, 300 * yen, rules.BudgetNormal},
		"用了 80%":  {8000 * yen, 2000 * yen, 200 * yen, rules.BudgetNear},
		"用了 100%": {10000 * yen, 0, 0, rules.BudgetReached},
		"超出 2000": {12000 * yen, -2000 * yen, 0, rules.BudgetReached},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := rules.UseBudget(10000*yen, c.spent, "2026-11", "2026-11-21")
			want := rules.BudgetUsage{Budget: 10000 * yen, Spent: c.spent, Remaining: c.remaining, DailyAvailable: c.daily, Level: c.level}
			if got != want {
				t.Errorf("得到 %+v，要 %+v", got, want)
			}
		})
	}
}

func TestBudgetDailyAvailableOutsideTheCurrentMonth(t *testing.T) {
	if got := rules.UseBudget(3000*yen, 0, "2026-11", "2026-12-05"); got.DailyAvailable != 0 {
		t.Errorf("過去月份每日可用 %d，要 0", got.DailyAvailable)
	}
	if got := rules.UseBudget(3000*yen, 0, "2026-11", "2026-10-05"); got.DailyAvailable != 100*yen {
		t.Errorf("未來月份每日可用 %d，要 100", got.DailyAvailable)
	}
}

func TestNoBudgetHasNoLevel(t *testing.T) {
	if got := rules.UseBudget(0, 500*yen, "2026-11", "2026-11-21"); got.Level != rules.BudgetUnset {
		t.Errorf("沒有預算時等級是 %v，要 BudgetUnset", got.Level)
	}
}
