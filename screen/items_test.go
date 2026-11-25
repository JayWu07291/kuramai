package screen_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func readItems(t *testing.T, a *screen.App, s *syncer.Sync) {
	t.Helper()
	sub, ok := a.Entry.ItemsWanted()
	if !ok {
		t.Fatal("選了子類別後，沒有要讀品項使用紀錄")
	}
	cachedUsage, cached := s.CachedItemUsage(sub)
	a.EntryItemsCached(sub, cachedUsage, cached)
	a.EntryItemsLoading()
	u, err := s.ReadItemUsage(t.Context(), sub)
	a.EntryItemsRead(sub, u, err)
}

func lunchEntry(t *testing.T, p screen.Preferences) (*screen.App, *syncer.Sync) {
	t.Helper()
	s, _ := workerSync(t)
	a := newApp(p)
	openEntry(t, a, s)
	a.Entry.ChooseCategory("food")
	a.Entry.ChooseSubcategory("lunch")
	readItems(t, a, s)
	return a, s
}

func itemLabels(rows []screen.ItemRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Label)
	}
	return out
}

func assertItemRows(t *testing.T, got []screen.ItemRow, want ...string) {
	t.Helper()
	if !slices.Equal(itemLabels(got), want) {
		t.Errorf("品項列 = %v，要 %v", itemLabels(got), want)
	}
}

func TestChoosingAFrequentItemFillsItsLastAmountAccountAndMethod(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
	a.Entry.ChooseItem("牛肉麵")
	e := a.Entry
	if e.Item != "牛肉麵" || e.Amount.Display() != "160" || e.AccountID != "esun" || e.Method != rules.MethodCard {
		t.Errorf("品項 %q 金額 %q 帳戶 %s 方式 %s，要 牛肉麵 160 esun card", e.Item, e.Amount.Display(), e.AccountID, e.Method)
	}
}

func TestTheFrequentRowStartsWithTheSubcategoryNameWhichClearsTheItem(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	assertItemRows(t, a.Entry.FrequentItems(), "午餐", "牛肉麵")
	a.Entry.ChooseItem("牛肉麵")
	first := a.Entry.FrequentItems()[0]
	a.Entry.ChooseItem(first.Item)
	if a.Entry.Item != "" {
		t.Errorf("品項 = %q，選子類別名後要清除", a.Entry.Item)
	}
}

func TestMoreListsEveryItemOfTheSubcategory(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	assertItemRows(t, a.Entry.MoreItems(), "牛肉麵", "午餐", "便當")
	if more := a.Entry.MoreItems(); !more[2].Hidden {
		t.Errorf("便當要標成隱藏：%+v", more)
	}
}

func TestTheLastAmountIsDropped(t *testing.T) {
	for name, change := range map[string]func(e *screen.Entry){
		"改品項":     func(e *screen.Entry) { e.TypeItem("牛肉麵加蛋") },
		"改子類別":    func(e *screen.Entry) { e.ChooseSubcategory("dinner") },
		"改成不同的幣別": func(e *screen.Entry) { e.ChooseCurrency("JPY") },
		"切換種類":    func(e *screen.Entry) { e.ChooseKind(rules.KindIncome) },
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := lunchEntry(t, screen.Preferences{})
			a.Entry.ChooseItem("牛肉麵")
			change(a.Entry)
			if a.Entry.Amount.Display() != "0" {
				t.Errorf("金額 = %q，要丟掉上次的金額", a.Entry.Amount.Display())
			}
		})
	}
}

func TestAnAmountTheUserTypedIsNotReplacedByTheLastAmount(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	press(a.Entry, "9", "0")
	a.Entry.ChooseItem("牛肉麵")
	if a.Entry.Amount.Display() != "90" {
		t.Errorf("金額 = %q，要留下使用者輸入的 90", a.Entry.Amount.Display())
	}
}

func TestAFrequentItemOfAnotherCurrencyFillsNoAmount(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	a.Entry.ChooseCurrency("JPY")
	a.Entry.ChooseItem("牛肉麵")
	if a.Entry.Amount.Display() != "0" || a.Entry.AccountID != "esun" {
		t.Errorf("金額 %q 帳戶 %s，要不帶入金額、帳戶 esun", a.Entry.Amount.Display(), a.Entry.AccountID)
	}
}

func TestWithoutARecordOnThisIPhoneThePaymentIsTheGlobalLastUse(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	if a.Entry.AccountID != "esun" || a.Entry.Method != rules.MethodCard {
		t.Errorf("付款 = %s %s，要全域上次使用的 esun card", a.Entry.AccountID, a.Entry.Method)
	}
}

func TestTheRecordOnThisIPhoneWinsOverTheGlobalLastUse(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
	if a.Entry.AccountID != "cash" {
		t.Errorf("帳戶 = %s，要這台上次使用的 cash", a.Entry.AccountID)
	}
}

func TestTheGlobalLastUseKeepsTheAccountTheUserChose(t *testing.T) {
	s, _ := workerSync(t)
	a := newApp(screen.Preferences{})
	openEntry(t, a, s)
	a.Entry.ChooseAccount("taishin")
	a.Entry.ChooseCategory("food")
	a.Entry.ChooseSubcategory("lunch")
	readItems(t, a, s)
	if a.Entry.AccountID != "taishin" {
		t.Errorf("帳戶 = %s，要使用者選的 taishin", a.Entry.AccountID)
	}
}

func TestAHiddenItemLeavesTheFrequentItems(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	sub, ok := a.SetItemHidden("牛肉麵", true)
	if !ok {
		t.Fatalf("不能隱藏：%s", a.Entry.Items.Error)
	}
	change := sub.Changes[0].(rules.SaveItemPreference)
	if change != (rules.SaveItemPreference{SubcategoryID: "lunch", Item: "牛肉麵", Hidden: true}) {
		t.Errorf("送出 %+v", change)
	}
	a.ItemHiddenSent(sub.ID, nil)
	assertItemRows(t, a.Entry.FrequentItems(), "午餐")
}

func TestAnUnhiddenItemComesBackToTheFrequentItems(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	sub, _ := a.SetItemHidden("牛肉麵", true)
	a.ItemHiddenSent(sub.ID, nil)
	sub, _ = a.SetItemHidden("牛肉麵", false)
	a.ItemHiddenSent(sub.ID, nil)
	assertItemRows(t, a.Entry.FrequentItems(), "午餐", "牛肉麵")
}

func TestAFailedHideKeepsTheItemAndSaysWhy(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	sub, _ := a.SetItemHidden("牛肉麵", true)
	a.ItemHiddenSent(sub.ID, errors.New("伺服器發生錯誤"))
	assertItemRows(t, a.Entry.FrequentItems(), "午餐", "牛肉麵")
	if a.Entry.Items.Error != "伺服器發生錯誤" {
		t.Errorf("錯誤 = %q", a.Entry.Items.Error)
	}
}

func TestHidingAnItemNeedsTheNetwork(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{})
	a.CameOnline(false)
	if _, ok := a.SetItemHidden("牛肉麵", true); ok {
		t.Fatal("離線時不能隱藏品項")
	}
	if a.Entry.Items.Error == "" {
		t.Error("沒有說明需要連線")
	}
}

func TestTheItemsOfASubcategoryReadEarlierAreShownOffline(t *testing.T) {
	a, s := lunchEntry(t, screen.Preferences{})
	a.CloseEntry()
	openEntry(t, a, s)
	a.Entry.ChooseCategory("food")
	a.Entry.ChooseSubcategory("lunch")
	sub, _ := a.Entry.ItemsWanted()
	cachedUsage, cached := s.CachedItemUsage(sub)
	a.EntryItemsCached(sub, cachedUsage, cached)
	assertItemRows(t, a.Entry.FrequentItems(), "午餐", "牛肉麵")
}

func TestAnArchivedAccountUsedLastOnThisIPhoneGivesWayToTheGlobalLastUse(t *testing.T) {
	a, _ := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "closed", PaymentMethod: rules.MethodCash}})
	if a.Entry.AccountID != "esun" || a.Entry.Method != rules.MethodCard {
		t.Errorf("付款 = %s %s，要全域上次使用的 esun card", a.Entry.AccountID, a.Entry.Method)
	}
}
