package rules_test

import (
	"encoding/json"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestSettingsOfCategoryRowsGiveEachSubcategoryItsCategoryKind(t *testing.T) {
	data, err := json.Marshal(readExample(t, "categories-200.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows rules.Rows
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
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
