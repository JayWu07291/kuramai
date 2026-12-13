package main

import (
	"fmt"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func categorySettings() rules.Settings {
	s := entrySettings()
	s.Subcategories = append(s.Subcategories,
		rules.Subcategory{ID: "gone", CategoryID: "food", Kind: rules.KindExpense, Name: "封存的點心", Swatch: 1, Archived: true},
		rules.Subcategory{ID: rules.FxGainLossID, CategoryID: "food", Kind: rules.KindExpense, Name: "匯兌損益", Swatch: 10, IsSystem: true},
	)
	s.Subcategories[0].Icon, s.Subcategories[0].Swatch = "utensils", 1
	return s
}

func categoriesShown(t *testing.T, s rules.Settings) (*app, *appTester) {
	t.Helper()
	a, tt := entryApp(t)
	tap(t, tt, "類別和標籤")
	if !tt.HasText("種類") {
		t.Fatalf("「類別和標籤」沒有打開類別頁：texts %q", tt.Texts())
	}
	useSettings(a, s)
	tt.Frame()
	return a, tt
}

func TestManageOpensTheCategoriesOfTheEntrysKind(t *testing.T) {
	_, tt := categoriesShown(t, categorySettings())
	wantTexts(t, tt, "類別和標籤", "飲食", "午餐", "晚餐", "已封存")
	noTexts(t, tt, "封存的點心")
	tap(t, tt, "顯示已封存")
	wantTexts(t, tt, "封存的點心")
	click(t, tt, "收入")
	tt.Advance(settleTime)
	wantTexts(t, tt, "薪水", "薪資")
	noButtons(t, tt, "封存 午餐")
	click(t, tt, "標籤")
	wantTexts(t, tt, "旅行")
	click(t, tt, "店家")
	wantTexts(t, tt, "麵包店")
	click(t, tt, "返回")
	tt.Advance(settleTime)
	noTexts(t, tt, "顯示已封存", "麵包店")
	if _, ok := tt.AccessByRole(ui.RoleDialog, "類別和標籤"); ok {
		t.Error("返回後類別和標籤頁還開著")
	}
	if _, ok := tt.Find("記帳"); !ok {
		t.Error("返回後沒有回到記帳頁")
	}
}

func TestASystemSubcategoryHasANoteAndNoArchive(t *testing.T) {
	_, tt := categoriesShown(t, categorySettings())
	wantPrefix(t, tt, "系統子類別")
	tap(t, tt, "匯兌損益")
	wantTexts(t, tt, "修改子類別", "系統子類別不能封存")
	if !access(t, tt, "封存").Disabled {
		t.Error("系統子類別的「封存」按得下去")
	}
}

func TestASubcategoryChoosesItsIconAndColor(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	tap(t, tt, "午餐")
	wantTexts(t, tt, "修改子類別", "圖示", "顏色")
	tap(t, tt, "圖示 coffee", "顏色 4")
	before := len(jobs(a).jobs)
	tap(t, tt, "儲存")
	tt.Frame()
	if n := len(jobs(a).jobs) - before; n != 1 {
		t.Errorf("儲存送出 %d 個工作，要 1 個", n)
	}
	if !access(t, tt, "儲存").Disabled {
		t.Error("送出中儲存按鈕按得下去")
	}
}

func TestAnArchivedSubcategoryCanBeUnarchived(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	before := len(jobs(a).jobs)
	tap(t, tt, "顯示已封存", "封存的點心", "取消封存")
	tt.Frame()
	if n := len(jobs(a).jobs) - before; n != 1 {
		t.Errorf("取消封存送出 %d 個工作，要 1 個", n)
	}
}

func TestNewCategoriesTagsAndMerchantsOpenTheirForms(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	tap(t, tt, "新增", "新增子類別")
	wantTexts(t, tt, "新增子類別", "主類別 飲食")
	if !access(t, tt, "主類別 飲食").Checked {
		t.Error("新增子類別沒有先選飲食")
	}
	click(t, tt, "返回")
	tap(t, tt, "新增", "新增主類別")
	wantTexts(t, tt, "新增主類別")
	click(t, tt, "取消")
	tt.Frame()
	noTexts(t, tt, "新增主類別")
	click(t, tt, "標籤")
	tap(t, tt, "標籤 旅行")
	wantTexts(t, tt, "修改標籤")
	if got, _ := tt.AccessByRole(ui.RoleTextField, "修改標籤"); got.Value != "旅行" {
		t.Errorf("標籤的名稱欄 %+v", got)
	}
	click(t, tt, "取消")
	click(t, tt, "店家")
	tap(t, tt, "新增店家")
	tt.Type("早餐店")
	before := len(jobs(a).jobs)
	tap(t, tt, "新增")
	tt.Frame()
	if n := len(jobs(a).jobs) - before; n != 1 {
		t.Fatalf("新增店家送出 %d 個工作，要 1 個", n)
	}
}

func TestALongCategoryListLeavesTheTabsInReach(t *testing.T) {
	s := categorySettings()
	for i := range 40 {
		s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: fmt.Sprint("sub-", i), CategoryID: "food", Kind: rules.KindExpense, Name: fmt.Sprint("子類別 ", i)})
	}
	_, tt := categoriesShown(t, s)
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 3000)
	tt.Frame()
	click(t, tt, "收入")
	tt.Advance(settleTime)
	wantTexts(t, tt, "薪水", "薪資")
	noTexts(t, tt, "飲食")
	click(t, tt, "返回")
}

func TestArchivingAMainCategoryFromItsMenuAsksNoName(t *testing.T) {
	a, tt := categoriesShown(t, categorySettings())
	click(t, tt, "收入")
	before := len(jobs(a).jobs)
	tap(t, tt, "薪水的動作", "封存")
	tt.Frame()
	noTexts(t, tt, "修改主類別")
	if n := len(jobs(a).jobs) - before; n != 1 {
		t.Errorf("封存薪水送出 %d 個工作，要 1 個", n)
	}
}

func TestATakenSubcategoryNameIsShownAndCannotBeAdded(t *testing.T) {
	_, tt := entryApp(t)
	tap(t, tt, "新增子類別", "名稱")
	tt.Type("午餐")
	tt.Frame()
	wantTexts(t, tt, "「飲食」裡已有「午餐」")
	if !access(t, tt, "新增").Disabled {
		t.Error("名稱重複時「新增」按得下去")
	}
}

func TestASubcategoryCanBeAddedWhenThereIsNone(t *testing.T) {
	a, tt := entryApp(t)
	s := entrySettings()
	s.Subcategories = nil
	useSettings(a, s)
	tt.Frame()
	wantTexts(t, tt, "還沒有子類別")
	tap(t, tt, "新增子類別")
	tt.Frame()
	wantTexts(t, tt, "主類別 飲食")
}
