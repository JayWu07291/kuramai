package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func ptr[T any](v T) *T { return &v }

func sampleLunchUsage() rules.ItemUsage {
	return rules.ItemUsage{
		Items: []rules.ItemUse{
			{Item: "牛肉麵", Count: 3, LastAmount: ptr(int64(160_000)), LastCurrency: ptr("TWD"), LastPaymentAccountID: ptr("esun"), LastPaymentMethod: ptr(rules.MethodCard), LastCreatedAt: ptr("2026-11-11T04:00:00Z")},
			{Item: "午餐", Count: 1, LastAmount: ptr(int64(120_000)), LastCurrency: ptr("TWD"), LastPaymentAccountID: ptr("cash"), LastPaymentMethod: ptr(rules.MethodCash), LastCreatedAt: ptr("2026-11-10T04:00:00Z")},
		},
		LastPayment: rules.LastPayments{Expense: &rules.LastPayment{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard}},
	}
}

func lunchEntry(t *testing.T, p screen.Preferences) *screen.App {
	t.Helper()
	a := newEntry(t, p)
	a.EntryState.Entry.Get().ChooseSubcategory("lunch")
	sub, ok := a.EntryState.Entry.Get().ItemsWanted()
	if !ok {
		t.Fatal("選了子類別後，沒有要讀品項使用紀錄")
	}
	a.SetItemUsage(sub, sampleLunchUsage())
	return a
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
	a := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
	a.EntryState.Entry.Get().ChooseItem("牛肉麵")
	e := a.EntryState.Entry.Get()
	if e.Item.Get() != "牛肉麵" || e.Amount.Display() != "160" || e.AccountID.Get() != "esun" || e.Method.Get() != rules.MethodCard {
		t.Errorf("品項 %q 金額 %q 帳戶 %s 方式 %s，要 牛肉麵 160 esun card", e.Item.Get(), e.Amount.Display(), e.AccountID.Get(), e.Method.Get())
	}
}

func TestFrequentItemsAreTheUsedItemsInOrderOfUse(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	assertItemRows(t, a.EntryState.Entry.Get().FrequentItems(), "牛肉麵", "午餐")
}

func TestTheItemNamedAfterTheSubcategoryIsAFrequentItemLikeAnyOther(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	rows := a.EntryState.Entry.Get().FrequentItems()
	if i := slices.IndexFunc(rows, func(r screen.ItemRow) bool { return r.Label == "午餐" }); i < 0 || rows[i].Item != "午餐" {
		t.Errorf("常用品項 %+v，「午餐」要是品項午餐", rows)
	}
}

func TestANewEntryChoosesNoItem(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	if a.EntryState.Entry.Get().Item.Get() != "" {
		t.Errorf("品項 = %q，新交易的品項要是空的", a.EntryState.Entry.Get().Item.Get())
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
			a := lunchEntry(t, screen.Preferences{})
			a.EntryState.Entry.Get().ChooseItem("牛肉麵")
			change(a.EntryState.Entry.Get())
			if a.EntryState.Entry.Get().Amount.Display() != "0" {
				t.Errorf("金額 = %q，要丟掉上次的金額", a.EntryState.Entry.Get().Amount.Display())
			}
		})
	}
}

func TestAnAmountTheUserTypedIsNotReplacedByTheLastAmount(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	press(a.EntryState.Entry.Get(), "9", "0")
	a.EntryState.Entry.Get().ChooseItem("牛肉麵")
	if a.EntryState.Entry.Get().Amount.Display() != "90" {
		t.Errorf("金額 = %q，要留下使用者輸入的 90", a.EntryState.Entry.Get().Amount.Display())
	}
}

func TestAFrequentItemOfAnotherCurrencyFillsNoAmount(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().ChooseCurrency("JPY")
	a.EntryState.Entry.Get().ChooseItem("牛肉麵")
	if a.EntryState.Entry.Get().Amount.Display() != "0" || a.EntryState.Entry.Get().AccountID.Get() != "esun" {
		t.Errorf("金額 %q 帳戶 %s，要不帶入金額、帳戶 esun", a.EntryState.Entry.Get().Amount.Display(), a.EntryState.Entry.Get().AccountID.Get())
	}
}

func TestWithoutARecordOnThisIPhoneThePaymentIsTheGlobalLastUse(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	if a.EntryState.Entry.Get().AccountID.Get() != "esun" || a.EntryState.Entry.Get().Method.Get() != rules.MethodCard {
		t.Errorf("付款 = %s %s，要全域上次使用的 esun card", a.EntryState.Entry.Get().AccountID.Get(), a.EntryState.Entry.Get().Method.Get())
	}
}

func TestTheRecordOnThisIPhoneWinsOverTheGlobalLastUse(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
	if a.EntryState.Entry.Get().AccountID.Get() != "cash" {
		t.Errorf("帳戶 = %s，要這台上次使用的 cash", a.EntryState.Entry.Get().AccountID.Get())
	}
}

func TestTheGlobalLastUseKeepsTheAccountTheUserChose(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().ChooseAccount("cash")
	a.EntryState.Entry.Get().ChooseSubcategory("lunch")
	a.SetItemUsage(screen.ItemsKey{SubcategoryID: "lunch"}, sampleLunchUsage())
	if a.EntryState.Entry.Get().AccountID.Get() != "cash" {
		t.Errorf("帳戶 = %s，要使用者選的 cash", a.EntryState.Entry.Get().AccountID.Get())
	}
}

func TestAnArchivedAccountUsedLastOnThisIPhoneGivesWayToTheGlobalLastUse(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "old", PaymentMethod: rules.MethodCash}})
	if a.EntryState.Entry.Get().AccountID.Get() != "esun" || a.EntryState.Entry.Get().Method.Get() != rules.MethodCard {
		t.Errorf("付款 = %s %s，要全域上次使用的 esun card", a.EntryState.Entry.Get().AccountID.Get(), a.EntryState.Entry.Get().Method.Get())
	}
}
