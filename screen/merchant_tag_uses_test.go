package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func merchantTagUses(merchants, tags rules.Uses) rules.MerchantTagUses {
	return rules.MerchantTagUses{Merchants: merchants, Tags: tags}
}

func addMerchant(t *testing.T, a *screen.App, name string) {
	t.Helper()
	a.OpenMerchantForm("")
	a.CategoriesState.MerchantForm.Get().Name.Set(name)
	acceptChange(t, a)(a.MerchantSave())
}

func entryWithMerchantTagUses(t *testing.T, u rules.MerchantTagUses) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	a.ApplySettings(entrySettings(), rules.Uses{}, u)
	a.OpenEntry(today)
	addMerchant(t, a, "全聯")
	addMerchant(t, a, "全家")
	return a
}

func idOf(choices []screen.Choice, name string) string {
	for _, c := range choices {
		if c.Name == name {
			return c.ID
		}
	}
	return ""
}

func assertNamesEqual(t *testing.T, what string, got []screen.Choice, want ...string) {
	t.Helper()
	if !slices.Equal(names(got), want) {
		t.Errorf("%s = %v，要 %v", what, names(got), want)
	}
}

func TestEntryMerchantsAndTagsAreInTheOrderOfTheirCachedUses(t *testing.T) {
	a := entryWithMerchantTagUses(t, merchantTagUses(usesOf("dintaifung", 2), usesOf("non-essential", 1, "trip", 3)))
	assertNamesEqual(t, "店家", a.EntryState.Entry.Get().Merchants(), "鼎泰豐", "全家", "全聯", "麵包店")
	assertNamesEqual(t, "標籤", a.EntryState.Entry.Get().Tags(), "旅行", "非必要")
}

func TestEntryFrequentMerchantsAndTagsAreTheUsedOnes(t *testing.T) {
	a := entryWithMerchantTagUses(t, merchantTagUses(usesOf("dintaifung", 2), usesOf("trip", 3)))
	assertNamesEqual(t, "常用店家", a.EntryState.Entry.Get().FrequentMerchants(), "鼎泰豐")
	assertNamesEqual(t, "常用標籤", a.EntryState.Entry.Get().FrequentTags(), "旅行")
}

func TestAReadAfterOpeningDoesNotReorderTheEntryMerchantsAndTags(t *testing.T) {
	a := entryWithMerchantTagUses(t, merchantTagUses(usesOf("dintaifung", 2), usesOf("trip", 3)))
	a.ApplySettings(entrySettings(), rules.Uses{}, merchantTagUses(usesOf(), usesOf("non-essential", 9)))
	assertNamesEqual(t, "標籤", a.EntryState.Entry.Get().Tags(), "旅行", "非必要")
}

func TestANewMerchantTypedOnTheEntryIsChosenAndSaved(t *testing.T) {
	a := entryWithCategories(t)
	acceptChange(t, a)(a.EntryNewMerchant("全聯"))
	got := saved(t, a).(rules.Expense).MerchantID
	if got == "" || got != idOf(a.CategoriesState.Categories.Get().Merchants, "全聯") {
		t.Errorf("存的店家 %q，要新增的全聯", got)
	}
}

func TestTheTypedNameOfAMerchantChoosesItWithoutSending(t *testing.T) {
	a := entryWithCategories(t)
	a.CameOnline(false)
	if _, ok := a.EntryNewMerchant(" 鼎泰豐 "); ok {
		t.Error("送出了已經有的店家")
	}
	if a.EntryState.Entry.Get().MerchantID.Get() != "dintaifung" {
		t.Errorf("選的店家 %q，要鼎泰豐", a.EntryState.Entry.Get().MerchantID.Get())
	}
}

func TestANewTagTypedOnTheEntryIsOnItAndSaved(t *testing.T) {
	a := entryWithCategories(t)
	acceptChange(t, a)(a.EntryNewTag("露營"))
	got := saved(t, a).(rules.Expense).TagIDs
	if id := idOf(a.CategoriesState.Categories.Get().Tags, "露營"); id == "" || !slices.Equal(got, []string{id}) {
		t.Errorf("存的標籤 %v，要只有新增的露營", got)
	}
}

func TestTheTypedNameOfATagPutsItOnWithoutSending(t *testing.T) {
	a := entryWithCategories(t)
	a.CameOnline(false)
	for range 2 {
		if _, ok := a.EntryNewTag("旅行"); ok {
			t.Error("送出了已經有的標籤")
		}
	}
	if !slices.Equal(a.EntryState.Entry.Get().TagIDs.Get(), []string{"trip"}) {
		t.Errorf("貼的標籤 %v，要只有旅行", a.EntryState.Entry.Get().TagIDs.Get())
	}
}

func TestCategoriesListTagsAndMerchantsInTheOrderOfUses(t *testing.T) {
	a := newApp(screen.Preferences{})
	s := entrySettings()
	s.Merchants = append(s.Merchants, rules.Merchant{ID: "pxmart", Name: "全聯"})
	a.ApplySettings(s, rules.Uses{}, merchantTagUses(usesOf("dintaifung", 1), usesOf("non-essential", 2, "trip", 1)))
	assertNamesEqual(t, "分類頁的標籤", a.CategoriesState.Categories.Get().Tags, "非必要", "旅行")
	assertNamesEqual(t, "分類頁的店家", a.CategoriesState.Categories.Get().Merchants, "鼎泰豐", "全聯", "麵包店")
	a.ApplySettings(s, rules.Uses{}, merchantTagUses(usesOf(), usesOf("trip", 1)))
	assertNamesEqual(t, "再讀以後分類頁的標籤", a.CategoriesState.Categories.Get().Tags, "旅行", "非必要")
}

func TestATransferTakesNoTypedMerchant(t *testing.T) {
	a := entryWithCategories(t)
	a.EntryState.Entry.Get().ChooseKind(rules.KindTransfer)
	if _, ok := a.EntryNewMerchant("鼎泰豐"); ok || a.EntryState.Entry.Get().MerchantID.Get() != "" {
		t.Errorf("轉帳選了店家 %q", a.EntryState.Entry.Get().MerchantID.Get())
	}
}
