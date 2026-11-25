package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func categoriesApp(t *testing.T) (*screen.App, *syncer.Sync) {
	t.Helper()
	s, _ := workerSync(t)
	a := newApp(screen.Preferences{})
	st, err := s.ReadSettings(t.Context())
	a.CategoriesRead(st, err)
	if err != nil {
		t.Fatal(err)
	}
	return a, s
}

func subcategoryRow(t *testing.T, a *screen.App, id string) screen.SubcategoryRow {
	t.Helper()
	c := a.Categories.Content
	for _, list := range []screen.CategoryList{c.Expense, c.Income} {
		for _, g := range append(list.Categories, list.ArchivedCategories...) {
			for _, s := range g.Subcategories {
				if s.ID == id {
					return s
				}
			}
		}
		for _, s := range list.ArchivedSubcategories {
			if s.ID == id {
				return s
			}
		}
	}
	t.Fatalf("分類頁沒有子類別 %s：%+v", id, c)
	return screen.SubcategoryRow{}
}

func TestASystemSubcategoryCannotBeArchived(t *testing.T) {
	a, _ := categoriesApp(t)
	if subcategoryRow(t, a, "fx-gain-loss").CanArchive {
		t.Error("匯兌損益可以封存，要不能封存")
	}
	a.OpenSubcategoryForm("fx-gain-loss", "")
	if _, ok := a.SubcategoryArchive(true); ok {
		t.Fatal("送出了系統子類別的封存")
	}
	if a.SubcategoryForm.Change.Error == "" {
		t.Error("沒有說明不能封存的原因")
	}
}

func sender(t *testing.T, a *screen.App, s *syncer.Sync) func(syncer.Submission, bool) {
	return func(sub syncer.Submission, ok bool) {
		t.Helper()
		if !ok {
			t.Fatalf("沒有可以送出的修改：%s", formErrors(a))
		}
		_, err := s.Send(t.Context(), sub)
		a.ChangeSent(sub.ID, err)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func formErrors(a *screen.App) string {
	var out string
	if f := a.CategoryForm; f != nil {
		out += f.Change.Error
	}
	if f := a.SubcategoryForm; f != nil {
		out += f.Change.Error
	}
	if f := a.TagForm; f != nil {
		out += f.Change.Error
	}
	if f := a.MerchantForm; f != nil {
		out += f.Change.Error
	}
	return out
}

func entryWithCategories(t *testing.T) (*screen.App, *syncer.Sync) {
	t.Helper()
	a, s := categoriesApp(t)
	openEntry(t, a, s)
	return a, s
}

func TestAnArchivedCategoryLeavesItsSubcategoriesOutOfTheEntry(t *testing.T) {
	a, s := entryWithCategories(t)
	a.OpenCategoryForm("food", "")
	sender(t, a, s)(a.CategoryArchive(true))
	a.OpenEntry(today)
	a.EntrySettingsCached(s.CachedSettings())
	got := names(a.Entry.Subcategories())
	if len(got) == 0 || slices.Contains(got, "早餐") || slices.Contains(got, "午餐") {
		t.Errorf("記帳頁的子類別 %v，要有別的主類別的子類別，沒有飲食的", got)
	}
}

func categoryRow(t *testing.T, list screen.CategoryList, id string) screen.CategoryRow {
	t.Helper()
	for _, g := range list.Categories {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("分類頁沒有主類別 %s：%+v", id, list)
	return screen.CategoryRow{}
}

func subcategoryNames(g screen.CategoryRow) []string {
	var out []string
	for _, s := range g.Subcategories {
		out = append(out, s.Name)
	}
	return out
}

func TestACategoryWithASystemSubcategoryCannotBeArchived(t *testing.T) {
	a, _ := categoriesApp(t)
	if categoryRow(t, a.Categories.Content.Expense, "other").CanArchive {
		t.Error("其他可以封存，要不能封存")
	}
	a.OpenCategoryForm("other", "")
	if _, ok := a.CategoryArchive(true); ok {
		t.Error("送出了含有系統子類別的主類別的封存")
	}
}

func TestANewTagAndANewMerchantAreChoicesOnTheEntry(t *testing.T) {
	a, s := entryWithCategories(t)
	a.OpenTagForm("")
	a.TagForm.Name = "露營"
	sender(t, a, s)(a.TagSave())
	a.OpenMerchantForm("")
	a.MerchantForm.Name = "全聯"
	sender(t, a, s)(a.MerchantSave())
	if !slices.Contains(names(a.Entry.Tags()), "露營") {
		t.Errorf("記帳頁的標籤 %v，沒有露營", names(a.Entry.Tags()))
	}
	if !slices.Contains(names(a.Entry.Merchants()), "全聯") {
		t.Errorf("記帳頁的店家 %v，沒有全聯", names(a.Entry.Merchants()))
	}
}

func TestASubcategoryAddedOnTheEntryIsChosen(t *testing.T) {
	a, s := entryWithCategories(t)
	a.EntryAddSubcategory()
	a.SubcategoryForm.Name = "下午茶"
	sender(t, a, s)(a.SubcategorySave())
	if a.SubcategoryForm != nil {
		t.Error("子類別的表單沒有關上")
	}
	if got := a.Entry.SubcategoryName(); got != "下午茶" {
		t.Errorf("記帳頁選的子類別 %q，要下午茶", got)
	}
}

func TestATagAddedOnTheEntryIsOnIt(t *testing.T) {
	a, s := entryWithCategories(t)
	a.EntryAddTag()
	a.TagForm.Name = "露營"
	sender(t, a, s)(a.TagSave())
	if id := idOf(a.Entry.Tags(), "露營"); id == "" || !slices.Equal(a.Entry.TagIDs, []string{id}) {
		t.Errorf("記帳頁貼的標籤 %v，要只有露營", a.Entry.TagIDs)
	}
}

func TestOfflineTheEntryCannotAddASubcategoryOrATag(t *testing.T) {
	a, _ := entryWithCategories(t)
	a.CameOnline(false)
	if a.CanChangeCategories() {
		t.Error("離線時可以修改分類")
	}
	a.EntryAddSubcategory()
	a.SubcategoryForm.Name = "下午茶"
	if _, ok := a.SubcategorySave(); ok {
		t.Error("離線時送出了子類別")
	}
	a.EntryAddTag()
	a.TagForm.Name = "露營"
	if _, ok := a.TagSave(); ok {
		t.Error("離線時送出了標籤")
	}
	if a.SubcategoryForm.Change.Error == "" || a.TagForm.Change.Error == "" {
		t.Error("沒有說明需要連線")
	}
}

func TestNewAndMovedSubcategoriesComeAfterTheOthersAndBeforeTheSystemOnes(t *testing.T) {
	a, s := categoriesApp(t)
	a.OpenSubcategoryForm("", "other")
	a.SubcategoryForm.Name = "捐款"
	sender(t, a, s)(a.SubcategorySave())
	a.OpenSubcategoryForm("lunch", "")
	a.SubcategoryForm.ChooseCategory("other")
	sender(t, a, s)(a.SubcategorySave())
	got := subcategoryNames(categoryRow(t, a.Categories.Content.Expense, "other"))
	if want := []string{"雜項", "捐款", "午餐", "匯兌損益", "未記錄的現金支出"}; !slices.Equal(got, want) {
		t.Errorf("其他的子類別 %v，要 %v", got, want)
	}
}

func TestANewTagComesAfterTheUsedTagsAndInNameOrderAmongTheUnused(t *testing.T) {
	a, s := categoriesApp(t)
	a.OpenEntry(s.Today())
	a.MerchantTagUsesCached(merchantTagUses(usesOf(), usesOf("non-essential", 1)), true)
	st, err := s.ReadSettings(t.Context())
	a.EntrySettingsRead(st, err)
	a.OpenTagForm("")
	a.TagForm.Name = "露營"
	sender(t, a, s)(a.TagSave())
	want := []string{"非必要", "旅行", "露營"}
	if got := names(a.Categories.Content.Tags); !slices.Equal(got, want) {
		t.Errorf("分類頁的標籤 %v，要 %v", got, want)
	}
	if got := names(a.Entry.Tags()); !slices.Equal(got, want) {
		t.Errorf("記帳頁的標籤 %v，要 %v", got, want)
	}
}

func TestAnUnarchivedSubcategoryReturnsToTheEntry(t *testing.T) {
	a, s := entryWithCategories(t)
	a.OpenSubcategoryForm("lunch", "")
	sender(t, a, s)(a.SubcategoryArchive(true))
	if got := a.Categories.Content.Expense.ArchivedSubcategories; len(got) != 1 || got[0].ID != "lunch" {
		t.Errorf("已封存的子類別 %+v，要只有午餐", got)
	}
	a.OpenSubcategoryForm("lunch", "")
	sender(t, a, s)(a.SubcategoryArchive(false))
	if !slices.Contains(names(a.Entry.Subcategories()), "午餐") {
		t.Errorf("記帳頁的子類別 %v，沒有午餐", names(a.Entry.Subcategories()))
	}
}

func TestANewSubcategoryTakesItsCategorysIconAndColor(t *testing.T) {
	a, _ := categoriesApp(t)
	a.OpenSubcategoryForm("", "food")
	if f := a.SubcategoryForm; f.Icon != "utensils" || f.Color != "#c2703d" {
		t.Errorf("新子類別的圖示 %q、顏色 %q，要飲食的 utensils、#c2703d", f.Icon, f.Color)
	}
	a.SubcategoryForm.ChooseCategory("transport")
	if f := a.SubcategoryForm; f.Icon != "train-front" || f.Color != "#3f6fa3" {
		t.Errorf("換到交通後的圖示 %q、顏色 %q，要交通的 train-front、#3f6fa3", f.Icon, f.Color)
	}
}

func TestASystemSubcategoryHasANote(t *testing.T) {
	a, _ := categoriesApp(t)
	for _, id := range []string{"fx-gain-loss", "unrecorded-cash"} {
		if subcategoryRow(t, a, id).Note == "" {
			t.Errorf("%s 沒有說明文字", id)
		}
	}
	if subcategoryRow(t, a, "misc").Note != "" {
		t.Error("雜項不是系統子類別，卻有說明文字")
	}
}

func TestASystemSubcategoryComesLastWhateverItsSortOrder(t *testing.T) {
	a := newApp(screen.Preferences{})
	s := entrySettings()
	for i := range s.Subcategories {
		s.Subcategories[i].SortOrder = 10 + i
	}
	s.Subcategories[len(s.Subcategories)-1].SortOrder = 1
	a.CategoriesRead(s, nil)
	got := subcategoryNames(categoryRow(t, a.Categories.Content.Expense, "food"))
	if want := []string{"午餐", "晚餐", "匯兌損益"}; !slices.Equal(got, want) {
		t.Errorf("飲食的子類別 %v，要 %v", got, want)
	}
}

func withPets(s rules.Settings) rules.Settings {
	s.Categories = append(slices.Clone(s.Categories), rules.Category{ID: "pet", Kind: rules.KindExpense, Name: "寵物", Icon: "ellipsis", SortOrder: 9})
	s.Subcategories = append(slices.Clone(s.Subcategories), rules.Subcategory{ID: "feed", CategoryID: "pet", Kind: rules.KindExpense, Name: "飼料", SortOrder: 1})
	return s
}

func TestTheEntryAddsASubcategoryToACategoryOnlyItsNewerReadHas(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.CategoriesRead(entrySettings(), nil)
	a.OpenEntry(today)
	a.EntrySettingsRead(withPets(entrySettings()), nil)
	a.Entry.ChooseSubcategory("feed")
	a.EntryAddSubcategory()
	if a.SubcategoryForm == nil || a.SubcategoryForm.CategoryID != "pet" {
		t.Fatalf("在寵物底下新增子類別的表單 %+v，要開在寵物", a.SubcategoryForm)
	}
}

func TestTheCategoriesPageReadsAgainWhenTheAppReopens(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.CategoriesCached(entrySettings(), true)
	a.Reopen(today)
	if !a.Categories.NeedsRead() {
		t.Error("回到前景後，分類頁沒有重讀")
	}
}

func TestAnArchivedSubcategoryInAnArchivedCategoryIsMarkedArchived(t *testing.T) {
	a := newApp(screen.Preferences{})
	s := entrySettings()
	s.Categories[0].Archived = true
	a.CategoriesRead(s, nil)
	if !subcategoryRow(t, a, "gone").Archived || subcategoryRow(t, a, "lunch").Archived {
		t.Error("封存的主類別底下，分不出哪些子類別封存了")
	}
}

func TestManagingFromTheEntryOpensTheCategoriesOfItsKind(t *testing.T) {
	for kind, want := range map[rules.Kind]rules.Kind{rules.KindExpense: rules.KindExpense, rules.KindIncome: rules.KindIncome, rules.KindTransfer: rules.KindExpense} {
		a := newEntry(t, screen.Preferences{})
		a.Entry.ChooseKind(kind)
		a.OpenCategories()
		if !a.CategoriesOpen || a.CategoriesKind != want || !a.Categories.NeedsRead() {
			t.Errorf("%s 打開分類頁：打開 %v，分頁 %s，要讀取 %v", kind, a.CategoriesOpen, a.CategoriesKind, a.Categories.NeedsRead())
		}
	}
}

func TestClosingTheCategoriesGoesBackToTheEntry(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.OpenCategories()
	a.OpenTagForm("")
	a.CloseCategories()
	if a.CategoriesOpen || a.Entry == nil || a.TagForm != nil {
		t.Errorf("關閉後：分類頁 %v，記帳頁 %v，標籤表單 %v", a.CategoriesOpen, a.Entry != nil, a.TagForm != nil)
	}
}
