package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestDefaultSettingsHave13CategoriesAnd35Subcategories(t *testing.T) {
	t.Parallel()
	s := rules.DefaultSettings()
	if len(s.Categories) != 13 || len(s.Subcategories) != 35 {
		t.Errorf("預設有 %d 個主類別、%d 個子類別，要 13 和 35", len(s.Categories), len(s.Subcategories))
	}
	system := map[string]rules.Kind{}
	for _, sub := range s.Subcategories {
		if sub.Swatch < 1 || sub.Swatch > 10 {
			t.Errorf("%s 的色票是 %d", sub.ID, sub.Swatch)
		}
		if sub.IsSystem {
			system[sub.ID] = sub.Kind
		}
	}
	want := map[string]rules.Kind{rules.FxGainLossID: rules.KindExpense, rules.UnrecordedExpenseID: rules.KindExpense, rules.InvestGainLossID: rules.KindIncome}
	if len(system) != len(want) {
		t.Errorf("系統子類別是 %v，要 %v", system, want)
	}
	for id, kind := range want {
		if system[id] != kind {
			t.Errorf("系統子類別 %s 的種類是 %q，要 %q", id, system[id], kind)
		}
	}
}

func TestDefaultSubcategoriesTakeTheSwatchOfTheirCategory(t *testing.T) {
	t.Parallel()
	want := map[string]int{"lunch": 1, "clothing": 2, "tickets": 3, "taxi": 4, "rent": 5, "books": 6, "medicine": 7, "software": 8, "misc": 10, "salary": 6, "dividend": 8, "family": 10}
	for _, sub := range rules.DefaultSettings().Subcategories {
		if w, ok := want[sub.ID]; ok && sub.Swatch != w {
			t.Errorf("%s 的色票是 %d，要 %d", sub.ID, sub.Swatch, w)
		}
	}
}

func TestDefaultSettingsCanBeSavedAsTheyAre(t *testing.T) {
	t.Parallel()
	s := rules.DefaultSettings()
	var changes []rules.Change
	for _, c := range s.Categories {
		changes = append(changes, rules.SaveCategory{Category: c})
	}
	l := rules.NewLedger(0, rules.Settings{Subcategories: s.Subcategories})
	if err := assemble(l, changes...); err != nil {
		t.Errorf("預設主類別存不進去：%v", err)
	}
}
