package main

import (
	"fmt"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func categorySettings() rules.Settings {
	s := entrySettings()
	s.Subcategories = append(s.Subcategories,
		rules.Subcategory{ID: "gone", CategoryID: "food", Kind: rules.KindExpense, Name: "封存的點心", Archived: true},
		rules.Subcategory{ID: rules.FxGainLossID, CategoryID: "food", Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true},
	)
	s.Subcategories[0].Icon, s.Subcategories[0].Color = "utensils", "#c2703d"
	return s
}

func categoriesShown(t *testing.T, s rules.Settings) (*app, *appTester) {
	t.Helper()
	a, tt := entryApp(t)
	tap(t, tt, "管理分類")
	if !a.state.CategoriesOpen {
		t.Fatal("「管理」沒有打開分類頁")
	}
	a.state.CategoriesRead(s, nil)
	tt.Frame()
	return a, tt
}

func TestManageOpensTheCategoriesOfTheEntrysKind(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	wantTexts(t, tt, "分類", "飲食", "午餐", "晚餐", "已封存", "封存的點心")
	click(t, tt, "收入")
	wantTexts(t, tt, "薪水", "薪資")
	noTexts(t, tt, "午餐")
	click(t, tt, "標籤")
	wantTexts(t, tt, "旅行")
	click(t, tt, "店家")
	wantTexts(t, tt, "麵包店")
	click(t, tt, "返回")
	if a.state.CategoriesOpen || a.state.Entry == nil {
		t.Errorf("返回後：分類頁 %v，記帳頁 %v", a.state.CategoriesOpen, a.state.Entry != nil)
	}
}

func TestASystemSubcategoryHasANoteAndNoArchive(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	wantPrefix(t, tt, "系統子類別")
	tap(t, tt, "匯兌損益")
	if f := a.state.SubcategoryForm; f == nil || !f.System {
		t.Fatalf("表單 %+v", f)
	}
	wantTexts(t, tt, "子類別設定")
	noButtons(t, tt, "封存這個子類別")
}

func TestASubcategoryChoosesItsIconAndColor(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	tap(t, tt, "午餐")
	wantTexts(t, tt, "子類別設定", "圖示", "顏色")
	tap(t, tt, "圖示 coffee", "顏色 4")
	f := a.state.SubcategoryForm
	if f.Icon != "coffee" || f.Color != rules.Colors[3] {
		t.Errorf("圖示 %q，顏色 %q", f.Icon, f.Color)
	}
	tap(t, tt, "儲存")
	if f.Change.State != screen.ChangeSending {
		t.Errorf("儲存後 %+v", f.Change)
	}
}

func TestAnArchivedSubcategoryCanBeUnarchived(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	tap(t, tt, "封存的點心", "取消封存")
	if f := a.state.SubcategoryForm; f == nil || f.Change.State != screen.ChangeSending {
		t.Errorf("取消封存沒有送出：%+v", f)
	}
}

func TestNewCategoriesTagsAndMerchantsOpenTheirForms(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	tap(t, tt, "在「飲食」新增子類別")
	if f := a.state.SubcategoryForm; f == nil || f.Editing() || f.CategoryID != "food" {
		t.Fatalf("新增子類別表單 %+v", f)
	}
	click(t, tt, "關閉")
	tap(t, tt, "新增主類別")
	if f := a.state.CategoryForm; f == nil || f.Editing() || f.Kind != rules.KindExpense {
		t.Fatalf("新增主類別表單 %+v", f)
	}
	click(t, tt, "關閉")
	click(t, tt, "標籤")
	tap(t, tt, "標籤 旅行")
	if f := a.state.TagForm; f == nil || f.Name != "旅行" {
		t.Fatalf("標籤表單 %+v", f)
	}
	wantTexts(t, tt, "標籤改名")
	click(t, tt, "關閉")
	click(t, tt, "店家")
	tap(t, tt, "新增店家")
	click(t, tt, "名稱")
	tt.Type("早餐店")
	tap(t, tt, "新增")
	if f := a.state.MerchantForm; f == nil || f.Change.State != screen.ChangeSending {
		t.Fatalf("新增店家 %+v", f)
	}
}

func TestOfflineDisablesTheCategoryChanges(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	a.state.CameOnline(false)
	tt.Frame()
	wantTexts(t, tt, "離線中：修改分類、標籤和店家需要連線")
	disabled(t, tt, "在「飲食」新增子類別")
	tap(t, tt, "午餐")
	disabled(t, tt, "儲存", "封存這個子類別")
	_ = tt.Click("儲存")
	if c := a.state.SubcategoryForm.Change; c.State != screen.ChangeEditing {
		t.Errorf("離線時按了停用的按鈕：%+v", c)
	}
	click(t, tt, "關閉")
	click(t, tt, "標籤")
	disabled(t, tt, "新增標籤")
}

func TestALongCategoryListLeavesTheTabsInReach(t *testing.T) {
	s := categorySettings()
	for i := range 40 {
		s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: fmt.Sprint("sub-", i), CategoryID: "food", Kind: rules.KindExpense, Name: fmt.Sprint("子類別 ", i)})
	}
	a, tt := categoriesShown(t, s)
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 3000)
	tt.Frame()
	click(t, tt, "收入")
	if a.state.CategoriesKind != rules.KindIncome {
		t.Errorf("分頁 %s，要收入", a.state.CategoriesKind)
	}
	click(t, tt, "返回")
}
