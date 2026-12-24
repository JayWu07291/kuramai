package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func usesOf(pairs ...any) rules.Uses {
	u := rules.Uses{Counts: map[string]int{}, LastCreatedAt: map[string]string{}}
	for i := 0; i < len(pairs); i += 2 {
		u.Counts[pairs[i].(string)] = pairs[i+1].(int)
		u.LastCreatedAt[pairs[i].(string)] = "2026-11-01T04:00:00Z"
	}
	return u
}

func entryWithUses(t *testing.T, cached *rules.Uses) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	var u rules.Uses
	if cached != nil {
		u = *cached
	}
	a.ApplySettings(entrySettings(), u, rules.MerchantTagUses{})
	return a
}

func readNewUses(t *testing.T, a *screen.App, u rules.Uses) {
	t.Helper()
	a.ApplySettings(entrySettings(), u, rules.MerchantTagUses{})
}

func assertSubcategories(t *testing.T, e *screen.Entry, want ...string) {
	t.Helper()
	got := names(e.Subcategories())
	if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Errorf("子類別 = %v，開頭要 %v", got, want)
	}
}

func assertChosen(t *testing.T, e *screen.Entry, category, subcategory string) {
	t.Helper()
	if e.CategoryID.Get() != category || e.SubcategoryID.Get() != subcategory {
		t.Errorf("選了 %s/%s，要 %s/%s", e.CategoryID.Get(), e.SubcategoryID.Get(), category, subcategory)
	}
}

func TestSubcategoriesOfEveryCategoryAreInTheOrderOfTheirCachedUses(t *testing.T) {
	cached := usesOf("dinner", 3, "taxi", 2, "lunch", 1)
	a := entryWithUses(t, &cached)
	assertSubcategories(t, a.EntryState.Entry.Get(), "晚餐", "計程車", "午餐", "早餐", "宵夜")
}

func TestSubcategoriesWithEqualUsesPutTheLaterUsedFirst(t *testing.T) {
	cached := usesOf("dinner", 2, "taxi", 2)
	cached.LastCreatedAt["taxi"] = "2026-11-10T04:00:00Z"
	a := entryWithUses(t, &cached)
	assertSubcategories(t, a.EntryState.Entry.Get(), "計程車", "晚餐", "早餐")
}

func TestWithoutCachedUsesSubcategoriesAreInTheSettingsOrder(t *testing.T) {
	a := entryWithUses(t, nil)
	assertSubcategories(t, a.EntryState.Entry.Get(), "早餐", "午餐", "晚餐", "宵夜", "飲料", "零食", "公車")
}

func TestUsesReadAfterOpeningDoNotReorderTheSubcategories(t *testing.T) {
	cached := usesOf("dinner", 3)
	a := entryWithUses(t, &cached)
	readNewUses(t, a, usesOf("snacks", 9))
	assertSubcategories(t, a.EntryState.Entry.Get(), "晚餐", "早餐", "午餐", "宵夜", "飲料", "零食")
}

func TestOpeningTheEntryChoosesTheMostUsedSubcategoryAndItsCategory(t *testing.T) {
	cached := usesOf("lunch", 2, "taxi", 4)
	a := entryWithUses(t, &cached)
	assertChosen(t, a.EntryState.Entry.Get(), "transport", "taxi")
}

func TestWithoutCachedUsesTheEntryChoosesTheFirstSubcategoryOfTheFirstCategory(t *testing.T) {
	a := entryWithUses(t, nil)
	assertChosen(t, a.EntryState.Entry.Get(), "food", "breakfast")
}

func TestSwitchingTheKindChoosesTheMostUsedSubcategoryOfThatKind(t *testing.T) {
	cached := usesOf("taxi", 4, "family", 2, "salary", 1)
	a := entryWithUses(t, &cached)
	a.EntryState.Entry.Get().ChooseKind(rules.KindIncome)
	assertChosen(t, a.EntryState.Entry.Get(), "other-income", "family")
	a.EntryState.Entry.Get().ChooseKind(rules.KindExpense)
	assertChosen(t, a.EntryState.Entry.Get(), "transport", "taxi")
}

func TestUsesReadAfterOpeningDoNotChooseAnotherSubcategory(t *testing.T) {
	cached := usesOf("taxi", 4)
	a := entryWithUses(t, &cached)
	readNewUses(t, a, usesOf("lunch", 9))
	assertChosen(t, a.EntryState.Entry.Get(), "transport", "taxi")
	a.EntryState.Entry.Get().ChooseKind(rules.KindIncome)
	a.EntryState.Entry.Get().ChooseKind(rules.KindExpense)
	assertChosen(t, a.EntryState.Entry.Get(), "transport", "taxi")
}

func TestASettingsReadKeepsTheSubcategoryTheUserChose(t *testing.T) {
	cached := usesOf("taxi", 4)
	a := entryWithUses(t, &cached)
	a.EntryState.Entry.Get().ChooseSubcategory("lunch")
	useSettings(a, entrySettings())
	assertChosen(t, a.EntryState.Entry.Get(), "food", "lunch")
}
