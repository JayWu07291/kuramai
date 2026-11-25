package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func usesOf(pairs ...any) rules.SubcategoryUses {
	u := rules.SubcategoryUses{Counts: map[string]int{}, LastCreatedAt: map[string]string{}}
	for i := 0; i < len(pairs); i += 2 {
		u.Counts[pairs[i].(string)] = pairs[i+1].(int)
		u.LastCreatedAt[pairs[i].(string)] = "2026-11-01T04:00:00Z"
	}
	return u
}

func entryWithUses(t *testing.T, cached *rules.SubcategoryUses) (*screen.App, *syncer.Sync) {
	t.Helper()
	s, _ := workerSync(t)
	a := newApp(screen.Preferences{})
	a.OpenEntry(s.Today())
	if cached != nil {
		a.EntrySubcategoryUsesCached(*cached, true)
	} else {
		a.EntrySubcategoryUsesCached(rules.SubcategoryUses{}, false)
	}
	st, err := s.ReadSettings(t.Context())
	a.EntrySettingsRead(st, err)
	return a, s
}

func readNewUses(t *testing.T, a *screen.App, u rules.SubcategoryUses) {
	t.Helper()
	a.EntrySubcategoryUsesRead(u, nil)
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
	if e.CategoryID != category || e.SubcategoryID != subcategory {
		t.Errorf("選了 %s/%s，要 %s/%s", e.CategoryID, e.SubcategoryID, category, subcategory)
	}
}

func TestSubcategoriesOfEveryCategoryAreInTheOrderOfTheirCachedUses(t *testing.T) {
	cached := usesOf("dinner", 3, "taxi", 2, "lunch", 1)
	a, _ := entryWithUses(t, &cached)
	assertSubcategories(t, a.Entry, "晚餐", "計程車", "午餐", "早餐", "宵夜")
}

func TestSubcategoriesWithEqualUsesPutTheLaterUsedFirst(t *testing.T) {
	cached := usesOf("dinner", 2, "taxi", 2)
	cached.LastCreatedAt["taxi"] = "2026-11-10T04:00:00Z"
	a, _ := entryWithUses(t, &cached)
	assertSubcategories(t, a.Entry, "計程車", "晚餐", "早餐")
}

func TestWithoutCachedUsesSubcategoriesAreInTheSettingsOrder(t *testing.T) {
	a, _ := entryWithUses(t, nil)
	assertSubcategories(t, a.Entry, "早餐", "午餐", "晚餐", "宵夜", "飲料", "零食", "日用品")
}

func TestUsesReadAfterOpeningDoNotReorderTheSubcategories(t *testing.T) {
	cached := usesOf("dinner", 3)
	a, _ := entryWithUses(t, &cached)
	readNewUses(t, a, usesOf("snacks", 9))
	assertSubcategories(t, a.Entry, "晚餐", "早餐", "午餐", "宵夜", "飲料", "零食")
}

func TestOpeningTheEntryChoosesTheMostUsedSubcategoryAndItsCategory(t *testing.T) {
	cached := usesOf("lunch", 2, "taxi", 4)
	a, _ := entryWithUses(t, &cached)
	assertChosen(t, a.Entry, "transport", "taxi")
}

func TestWithoutCachedUsesTheEntryChoosesTheFirstSubcategoryOfTheFirstCategory(t *testing.T) {
	a, _ := entryWithUses(t, nil)
	assertChosen(t, a.Entry, "food", "breakfast")
}

func TestSwitchingTheKindChoosesTheMostUsedSubcategoryOfThatKind(t *testing.T) {
	cached := usesOf("taxi", 4, "family", 2, "salary", 1)
	a, _ := entryWithUses(t, &cached)
	a.Entry.ChooseKind(rules.KindIncome)
	assertChosen(t, a.Entry, "other-income", "family")
	a.Entry.ChooseKind(rules.KindExpense)
	assertChosen(t, a.Entry, "transport", "taxi")
}

func TestUsesReadAfterOpeningDoNotChooseAnotherSubcategory(t *testing.T) {
	cached := usesOf("taxi", 4)
	a, _ := entryWithUses(t, &cached)
	readNewUses(t, a, usesOf("lunch", 9))
	assertChosen(t, a.Entry, "transport", "taxi")
	a.Entry.ChooseKind(rules.KindIncome)
	a.Entry.ChooseKind(rules.KindExpense)
	assertChosen(t, a.Entry, "transport", "taxi")
}

func TestASettingsReadKeepsTheSubcategoryTheUserChose(t *testing.T) {
	cached := usesOf("taxi", 4)
	a, s := entryWithUses(t, &cached)
	a.Entry.ChooseSubcategory("lunch")
	st, err := s.ReadSettings(t.Context())
	a.EntrySettingsRead(st, err)
	assertChosen(t, a.Entry, "food", "lunch")
}

func TestUsesReadIntoTheCacheOrderTheNextEntry(t *testing.T) {
	s, _ := workerSync(t)
	if _, err := s.ReadSubcategoryUses(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := newApp(screen.Preferences{})
	a.OpenEntry(s.Today())
	a.EntrySubcategoryUsesCached(s.CachedSubcategoryUses())
	st, err := s.ReadSettings(t.Context())
	a.EntrySettingsRead(st, err)
	assertChosen(t, a.Entry, "food", "lunch")
}

func TestAFailedTransactionKeepsItsSubcategoryWhenOpenedAgain(t *testing.T) {
	a, s := entryWithUses(t, nil)
	press(a.Entry, "8", "0")
	entrySent(a, s, save(t, a), 0, &rules.InputError{Message: "子類別已封存"})
	a.EditFailed(a.Failed()[0])
	st, err := s.ReadSettings(t.Context())
	for i := range st.Subcategories {
		if st.Subcategories[i].ID == "breakfast" {
			st.Subcategories[i].Archived = true
		}
	}
	a.EntrySettingsRead(st, err)
	assertChosen(t, a.Entry, "food", "breakfast")
}
