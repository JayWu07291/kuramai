package screen_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func archivedIDs(a *screen.App) []string {
	var out []string
	for _, s := range a.CategoriesState.Categories.Get().Expense.ArchivedSubcategories {
		out = append(out, s.ID)
	}
	return out
}

func TestASwipedSubcategoryIsArchivedWithoutItsForm(t *testing.T) {
	a := categoriesApp(t)
	acceptChange(t, a)(a.SubcategorySetArchived("lunch", true))
	if !slices.Contains(archivedIDs(a), "lunch") {
		t.Errorf("已封存 %q，沒有 lunch", archivedIDs(a))
	}
	acceptChange(t, a)(a.SubcategorySetArchived("lunch", false))
	if slices.Contains(archivedIDs(a), "lunch") {
		t.Errorf("取消封存後已封存還有 lunch：%q", archivedIDs(a))
	}
}

func TestASubcategoryOfARecurringTransactionCannotBeSwipedAway(t *testing.T) {
	a := newApp(screen.Preferences{})
	s := entrySettings()
	s.RecurringRules = []rules.RecurringRule{{
		ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "便當", Amount: 100_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{1},
		StartDate: "2026-11-01", EndKind: rules.EndNever,
	}}
	useSettings(a, s)
	if _, ok := a.SubcategorySetArchived("lunch", true); ok {
		t.Fatal("送出了定期交易還在用的子類別的封存")
	}
	if got := a.CategoriesState.CategoriesChange.Get().Error; !strings.Contains(got, "還在產生中") {
		t.Errorf("原因 %q，要說定期交易還在產生中", got)
	}
}

func TestASystemSubcategoryCannotBeSwipedAway(t *testing.T) {
	a := categoriesApp(t)
	if _, ok := a.SubcategorySetArchived(rules.FxGainLossID, true); ok || a.CategoriesState.CategoriesChange.Get().Error == "" {
		t.Errorf("送出 %v，原因 %q", ok, a.CategoriesState.CategoriesChange.Get().Error)
	}
}
