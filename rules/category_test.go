package rules_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func settingsInput(changes ...rules.Change) request {
	return request{s: testSettings(), changes: changes}
}

func TestCategoryCannotBeDeleted(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, settingsInput(rules.DeleteCategory{ID: "food"}))
	assertInputError(t, err, rules.CodeArchiveInstead, "主類別不能刪除，不再使用時請改用封存")
}

var (
	catFood       = rules.Category{ID: "food", Kind: rules.KindExpense, Name: "飲食"}
	catOther      = rules.Category{ID: "other", Kind: rules.KindExpense, Name: "其他"}
	catPay        = rules.Category{ID: "pay", Kind: rules.KindIncome, Name: "薪水"}
	subLunch      = rules.Subcategory{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐", Swatch: 1}
	subDinner     = rules.Subcategory{ID: "dinner", CategoryID: "food", Kind: rules.KindExpense, Name: "晚餐", Swatch: 1}
	subMisc       = rules.Subcategory{ID: "misc", CategoryID: "other", Kind: rules.KindExpense, Name: "雜項", Swatch: 1}
	subFxGain     = rules.Subcategory{ID: "fx-gain-loss", CategoryID: "other", Kind: rules.KindExpense, Name: "匯兌損益", Swatch: 1, IsSystem: true}
	subSalary     = rules.Subcategory{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資", Swatch: 1}
	allCategories = []rules.Category{catFood, catOther, catPay}
	allSubs       = []rules.Subcategory{subLunch, subDinner, subMisc, subFxGain, subSalary}
)

func ids(subs []rules.Subcategory) []string {
	out := []string{}
	for _, s := range subs {
		out = append(out, s.ID)
	}
	return out
}

func TestSubcategoriesOfArchivedCategoryAreNotSelectable(t *testing.T) {
	t.Parallel()
	archivedFood := catFood
	archivedFood.Archived = true
	got := ids(rules.SelectableSubcategories(rules.KindExpense, []rules.Category{archivedFood, catOther, catPay}, allSubs))
	if !slices.Equal(got, []string{"misc"}) {
		t.Errorf("可選的支出子類別是 %v，要 [misc]", got)
	}
}

func categoryInput(changes ...rules.Change) request {
	in := settingsInput(changes...)
	in.s.Categories = allCategories
	in.s.Subcategories = allSubs
	return in
}

func TestCategoryWithSystemSubcategoryCannotBeArchived(t *testing.T) {
	t.Parallel()
	archived := catOther
	archived.Archived = true
	_, err := assembleRequest(t, categoryInput(rules.SaveCategory{Category: archived}))
	assertInputError(t, err, rules.CodeSystemSubcategory, "其他底下有系統子類別，不能封存")
}

func TestCategoryKindCannotChange(t *testing.T) {
	t.Parallel()
	changed := catFood
	changed.Kind = rules.KindIncome
	_, err := assembleRequest(t, categoryInput(rules.SaveCategory{Category: changed}))
	assertInputError(t, err, rules.CodeKindChanged, "主類別的種類建立後不能修改")
}

func TestCategoryNameMustBeUniqueWithinKind(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, categoryInput(rules.SaveCategory{Category: rules.Category{ID: "food2", Kind: rules.KindExpense, Name: "飲食"}}))
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「飲食」的支出主類別")
}

func TestExpenseAndIncomeCategoriesMayShareAName(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, categoryInput(rules.SaveCategory{Category: rules.Category{ID: "other-income", Kind: rules.KindIncome, Name: "其他"}}))
	if err != nil {
		t.Fatal(err)
	}
}

func TestSubcategoryMustBeInACategoryOfItsKind(t *testing.T) {
	t.Parallel()
	moved := subSalary
	moved.CategoryID = "food"
	_, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: moved}))
	assertInputError(t, err, rules.CodeInvalidCategory, "收入子類別必須放在一個收入主類別底下")
}

func TestNewSubcategoryMustBeInAnExistingCategory(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "x", CategoryID: "no-such", Name: "新的", Swatch: 1}}))
	assertInputError(t, err, rules.CodeInvalidCategory, "子類別必須放在一個主類別底下")
}

func TestSubcategoryNameMustBeUniqueWithinKind(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "lunch2", CategoryID: "other", Name: "午餐", Swatch: 1}}))
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「午餐」的支出子類別")
}

func TestSystemSubcategoryCannotBeArchived(t *testing.T) {
	t.Parallel()
	archived := subFxGain
	archived.Archived = true
	_, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: archived}))
	assertInputError(t, err, rules.CodeSystemSubcategory, "匯兌損益是系統子類別，不能封存")
}

func TestSystemSubcategoryStaysSystemWhenRenamed(t *testing.T) {
	t.Parallel()
	renamed := subFxGain
	renamed.Name = "兌換差額"
	renamed.IsSystem = false
	commit, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: renamed}))
	if err != nil {
		t.Fatal(err)
	}
	if !commit.Rows.Subcategories[0].IsSystem {
		t.Error("改名後的匯兌損益不是系統子類別了")
	}
}

func TestNewSubcategoryIsNotSystem(t *testing.T) {
	t.Parallel()
	commit, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "snack", CategoryID: "food", Name: "點心", Swatch: 1, IsSystem: true}}))
	if err != nil {
		t.Fatal(err)
	}
	if commit.Rows.Subcategories[0].IsSystem {
		t.Error("新增的子類別是系統子類別")
	}
}

func TestSystemSubcategoryIsNotSelectable(t *testing.T) {
	t.Parallel()
	got := ids(rules.SelectableSubcategories(rules.KindExpense, allCategories, allSubs))
	if !slices.Equal(got, []string{"lunch", "dinner", "misc"}) {
		t.Errorf("可選的支出子類別是 %v，要 [lunch dinner misc]", got)
	}
}

func TestCategoryKindIsExpenseOrIncome(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, categoryInput(rules.SaveCategory{Category: rules.Category{ID: "move", Kind: rules.KindTransfer, Name: "轉帳"}}))
	assertInputError(t, err, rules.CodeInvalidCategory, "主類別的種類只有支出（expense）和收入（income）")
}

func TestSystemSubcategoryCannotMoveIntoArchivedCategory(t *testing.T) {
	t.Parallel()
	archivedFood := catFood
	archivedFood.Archived = true
	moved := subFxGain
	moved.CategoryID = "food"
	_, err := assembleRequest(t, categoryInput(rules.SaveCategory{Category: archivedFood}, rules.SaveSubcategory{Subcategory: moved}))
	assertInputError(t, err, rules.CodeSystemSubcategory, "匯兌損益是系統子類別，不能放在封存的主類別底下")
}
