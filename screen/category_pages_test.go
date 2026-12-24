package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func TestAMainCategoryIsArchivedWithoutOpeningItsForm(t *testing.T) {
	a := newApp(screen.Preferences{})
	useSettings(a, entrySettings())
	sub, ok := a.CategorySetArchived("transport", true)
	if !ok || a.CategoriesState.CategoryForm.Get() != nil {
		t.Fatalf("封存主類別：送出 %v，表單 %+v", ok, a.CategoriesState.CategoryForm.Get())
	}
	got := sub.Changes[0].(rules.SaveCategory).Category
	if got.ID != "transport" || !got.Archived {
		t.Errorf("送出 %+v，要封存交通", got)
	}
	if _, ok := a.CategorySetArchived("沒有這個", true); ok {
		t.Error("沒有這個主類別也送出了")
	}
}

func TestAddingASubcategoryWithNoneToPickStartsInTheFirstMainCategory(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	s := entrySettings()
	s.Subcategories = nil
	useSettings(a, s)
	a.EntryAddSubcategory()
	if f := a.CategoriesState.SubcategoryForm.Get(); f == nil || f.CategoryID.Get() != "food" {
		t.Fatalf("沒有子類別時新增的表單 %+v，要在飲食", f)
	}
}

func TestASubcategoryNameAlreadyInItsMainCategoryIsTaken(t *testing.T) {
	a := newApp(screen.Preferences{})
	useSettings(a, entrySettings())
	a.OpenSubcategoryForm("", "food")
	f := a.CategoriesState.SubcategoryForm.Get()
	f.Name.Set(" 午餐 ")
	if got := f.Taken(); got != "「飲食」裡已有「午餐」" {
		t.Errorf("重複的名稱說 %q", got)
	}
	f.ChooseCategory("transport")
	if got := f.Taken(); got != "" {
		t.Errorf("換到交通後說 %q，交通裡沒有午餐", got)
	}
	a.OpenSubcategoryForm("lunch", "")
	if got := a.CategoriesState.SubcategoryForm.Get().Taken(); got != "" {
		t.Errorf("修改午餐本身說 %q", got)
	}
}

func TestTheCurrencyNameLeavesOutTheCodeAndSymbol(t *testing.T) {
	if got := screen.CurrencyName("JPY"); got != "日圓" {
		t.Errorf("JPY 的名稱 %q", got)
	}
	if got := screen.CurrencyName("XYZ"); got != "" {
		t.Errorf("不認得的幣別名稱 %q", got)
	}
}
