package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestSettingsOfCategoryRowsGiveEachSubcategoryItsCategoryKind(t *testing.T) {
	rows := rules.Rows{
		Categories: []rules.CategoryRow{
			{ID: "food", Kind: rules.KindExpense, Name: "飲食"},
			{ID: "pay", Kind: rules.KindIncome, Name: "薪水"},
			{ID: "other", Kind: rules.KindExpense, Name: "其他"},
		},
		Subcategories: []rules.SubcategoryRow{
			{ID: "lunch", CategoryID: "food", Name: "午餐"},
			{ID: "salary", CategoryID: "pay", Name: "薪資"},
			{ID: rules.FxGainLossID, CategoryID: "other", Name: "匯兌損益", IsSystem: true},
		},
	}
	kinds := map[string]rules.Kind{}
	for _, s := range rules.SettingsOf(rows).Subcategories {
		kinds[s.ID] = s.Kind
	}
	for id, want := range map[string]rules.Kind{"lunch": rules.KindExpense, "salary": rules.KindIncome, rules.FxGainLossID: rules.KindExpense} {
		if kinds[id] != want {
			t.Errorf("子類別 %s 的種類是 %q，要 %q", id, kinds[id], want)
		}
	}
}
