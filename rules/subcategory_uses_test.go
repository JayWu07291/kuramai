package rules_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

var useCategories = []rules.Category{
	{ID: "food", Kind: rules.KindExpense, Name: "飲食", SortOrder: 1},
	{ID: "transport", Kind: rules.KindExpense, Name: "交通", SortOrder: 2},
	{ID: "other", Kind: rules.KindExpense, Name: "其他", SortOrder: 3},
	{ID: "pay", Kind: rules.KindIncome, Name: "薪水", SortOrder: 1},
}

var useSubcategories = []rules.Subcategory{
	{ID: "breakfast", CategoryID: "food", Kind: rules.KindExpense, Name: "早餐", SortOrder: 1},
	{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐", SortOrder: 2},
	{ID: "dinner", CategoryID: "food", Kind: rules.KindExpense, Name: "晚餐", SortOrder: 3},
	{ID: "bus", CategoryID: "transport", Kind: rules.KindExpense, Name: "公車", SortOrder: 1},
	{ID: "taxi", CategoryID: "transport", Kind: rules.KindExpense, Name: "計程車", SortOrder: 2},
	{ID: "misc", CategoryID: "other", Kind: rules.KindExpense, Name: "雜項", SortOrder: 1},
	{ID: "unrecorded-cash", CategoryID: "other", Kind: rules.KindExpense, Name: "未記錄的現金支出", SortOrder: 99, IsSystem: true},
	{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資", SortOrder: 1},
}

func countsOf(pairs ...any) rules.SubcategoryUses {
	u := rules.SubcategoryUses{Counts: map[string]int{}, LastCreatedAt: map[string]string{}}
	for i := 0; i < len(pairs); i += 2 {
		u.Counts[pairs[i].(string)] = pairs[i+1].(int)
		u.LastCreatedAt[pairs[i].(string)] = "2026-11-01T04:00:00Z"
	}
	return u
}

func usedAt(u rules.SubcategoryUses, id, createdAt string) rules.SubcategoryUses {
	u.LastCreatedAt[id] = createdAt
	return u
}

func subcategoryIDs(subs []rules.Subcategory) []string {
	var out []string
	for _, s := range subs {
		out = append(out, s.ID)
	}
	return out
}

func assertOrder(t *testing.T, got []rules.Subcategory, want ...string) {
	t.Helper()
	if ids := subcategoryIDs(got); !slices.Equal(ids, want) {
		t.Errorf("子類別 = %v，要 %v", ids, want)
	}
}

func TestSubcategoriesWithMoreUsesComeFirstAcrossCategories(t *testing.T) {
	got := rules.SubcategoriesByUse(rules.KindExpense, useCategories, useSubcategories, countsOf("dinner", 5, "lunch", 2, "breakfast", 1, "taxi", 3, "bus", 1))
	assertOrder(t, got, "dinner", "taxi", "lunch", "breakfast", "bus", "misc")
}

func TestSubcategoriesWithEqualUsesPutTheLaterUsedFirst(t *testing.T) {
	u := countsOf("dinner", 2, "breakfast", 2, "taxi", 2)
	u = usedAt(u, "taxi", "2026-11-10T04:00:00Z")
	u = usedAt(u, "breakfast", "2026-11-09T04:00:00Z")
	got := rules.SubcategoriesByUse(rules.KindExpense, useCategories, useSubcategories, u)
	assertOrder(t, got, "taxi", "breakfast", "dinner", "lunch", "bus", "misc")
}

func TestSubcategoriesWithEqualUsesAndLastUseKeepTheSettingsOrder(t *testing.T) {
	got := rules.SubcategoriesByUse(rules.KindExpense, useCategories, useSubcategories, countsOf("taxi", 2, "breakfast", 2, "lunch", 2))
	assertOrder(t, got, "breakfast", "lunch", "taxi", "dinner", "bus", "misc")
}

func TestUnusedSubcategoriesComeLast(t *testing.T) {
	got := rules.SubcategoriesByUse(rules.KindExpense, useCategories, useSubcategories, countsOf("dinner", 1))
	assertOrder(t, got, "dinner", "breakfast", "lunch", "bus", "taxi", "misc")
}

func TestArchivedAndSystemSubcategoriesAreNotListed(t *testing.T) {
	subs := slices.Clone(useSubcategories)
	subs[1].Archived = true
	categories := slices.Clone(useCategories)
	categories[1].Archived = true
	got := rules.SubcategoriesByUse(rules.KindExpense, categories, subs, countsOf("lunch", 9, "taxi", 9, "unrecorded-cash", 9))
	assertOrder(t, got, "breakfast", "dinner", "misc")
}

func TestSubcategoriesAreOfTheGivenKind(t *testing.T) {
	assertOrder(t, rules.SubcategoriesByUse(rules.KindIncome, useCategories, useSubcategories, countsOf("lunch", 3)), "salary")
}

func TestTheMostUsedSubcategoryIsTheDefault(t *testing.T) {
	got, ok := rules.MostUsedSubcategory(rules.KindExpense, useCategories, useSubcategories, countsOf("lunch", 2, "taxi", 4))
	if !ok || got.ID != "taxi" {
		t.Errorf("預設 = %s %v，要 taxi", got.ID, ok)
	}
}

func TestTheDefaultAmongEqualUsesIsTheLaterUsed(t *testing.T) {
	u := usedAt(countsOf("dinner", 3, "taxi", 3), "taxi", "2026-11-10T04:00:00Z")
	got, _ := rules.MostUsedSubcategory(rules.KindExpense, useCategories, useSubcategories, u)
	if got.ID != "taxi" {
		t.Errorf("預設 = %s，要 taxi", got.ID)
	}
}

func TestWithoutUsesTheDefaultIsTheFirstSubcategoryOfTheFirstCategory(t *testing.T) {
	got, ok := rules.MostUsedSubcategory(rules.KindExpense, useCategories, useSubcategories, rules.SubcategoryUses{})
	if !ok || got.ID != "breakfast" {
		t.Errorf("預設 = %s %v，要 breakfast", got.ID, ok)
	}
}

func TestTheDefaultIsNeverArchivedOrSystem(t *testing.T) {
	subs := slices.Clone(useSubcategories)
	subs[1].Archived = true
	got, _ := rules.MostUsedSubcategory(rules.KindExpense, useCategories, subs, countsOf("lunch", 9, "unrecorded-cash", 9, "bus", 1))
	if got.ID != "bus" {
		t.Errorf("預設 = %s，要 bus", got.ID)
	}
}

func TestSubcategoryUsesMatchesTheReadExample(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "api-examples", "subcategory-uses-200.json"))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var body struct {
		LedgerVersion int `json:"ledgerVersion"`
		rules.SubcategoryUses
	}
	if err := dec.Decode(&body); err != nil {
		t.Fatalf("範例無法解析：%v", err)
	}
	want := readExample(t, "subcategory-uses-200.json")
	delete(want, "ledgerVersion")
	assertShape(t, asJSON(t, body.SubcategoryUses), want)
}
