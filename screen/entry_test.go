package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func TestSwitchingTheKindClearsTheItem(t *testing.T) {
	for _, kind := range []rules.Kind{rules.KindIncome, rules.KindTransfer} {
		t.Run(string(kind), func(t *testing.T) {
			a := newEntry(t, screen.Preferences{})
			a.EntryState.Entry.Get().Item.Set("拉麵")
			a.EntryState.Entry.Get().ChooseKind(kind)
			if got := a.EntryState.Entry.Get().Item.Get(); got != "" {
				t.Errorf("切到 %s 後，品項 %q", kind, got)
			}
		})
	}
}

func TestArchivedChoicesAreNotShown(t *testing.T) {
	e := newEntry(t, screen.Preferences{}).EntryState.Entry.Get()
	subcategories, accounts := names(e.Subcategories()), names(e.Accounts())
	for _, want := range []string{"午餐", "晚餐"} {
		if !slices.Contains(subcategories, want) {
			t.Errorf("子類別沒有 %q：%q", want, subcategories)
		}
	}
	for _, want := range []string{"玉山", "現金（JPY）"} {
		if !slices.Contains(accounts, want) {
			t.Errorf("帳戶沒有 %q：%q", want, accounts)
		}
	}
	for _, name := range []string{"封存的點心", "舊帳戶"} {
		if slices.Contains(subcategories, name) || slices.Contains(accounts, name) {
			t.Errorf("有 %q", name)
		}
	}
}

func TestAnExpenseHasEverythingTheUserChose(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	press(e, "9", "0")
	e.ChooseSubcategory("bus")
	e.ChooseAccount("esun")
	e.ChooseMethod(rules.MethodEPay)
	e.ShiftDate(-1)
	e.ToggleTag("non-essential")
	e.ToggleTag("trip")
	e.ToggleTag("non-essential")
	e.Item.Set("悠遊卡加值")
	e.Note.Set("車站")
	want := rules.Expense{
		Date: "2026-11-11", Item: "悠遊卡加值", Note: "車站", SubcategoryID: "bus", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodEPay, Amount: 90_000, Currency: "TWD", TagIDs: []string{"trip"},
	}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAnIncomeHasNoPaymentMethod(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	press(a.EntryState.Entry.Get(), "5", "00")
	a.EntryState.Entry.Get().ChooseKind(rules.KindIncome)
	a.EntryState.Entry.Get().ChooseSubcategory("salary")
	a.EntryState.Entry.Get().ChooseAccount("esun")
	if m := a.EntryState.Entry.Get().Methods(); len(m) != 0 {
		t.Errorf("收入有付款方式 %q", m)
	}
	want := rules.Income{Date: today, SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 500_000, Currency: "TWD"}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestATransferHasTwoAccountsAndNoMerchantOrSubcategory(t *testing.T) {
	a := newEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun"}})
	a.EntryState.Entry.Get().ChooseKind(rules.KindTransfer)
	if m := a.EntryState.Entry.Get().Methods(); len(m) != 0 {
		t.Errorf("轉帳有付款方式 %q", m)
	}
	a.EntryState.Entry.Get().Press("7")
	a.EntryState.Entry.Get().MerchantID.Set("bakery")
	a.EntryState.Entry.Get().ToAccountID.Set("cash")
	want := rules.Transfer{Date: today, FromAccountID: "esun", ToAccountID: "cash", Amount: 7_000}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAMerchantFillsTheSubcategoryAccountAndItem(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().Press("9")
	a.EntryState.Entry.Get().ChooseMerchant("bakery")
	want := rules.Expense{
		Date: today, Item: "可頌", MerchantID: "bakery", SubcategoryID: "bus", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodCard, Amount: 9_000, Currency: "TWD",
	}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAMerchantKeepsTheItemTheUserTyped(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().Press("9")
	a.EntryState.Entry.Get().Item.Set("吐司")
	a.EntryState.Entry.Get().ChooseMerchant("bakery")
	if got := saved(t, a).(rules.Expense).Item; got != "吐司" {
		t.Errorf("品項 %q", got)
	}
}

type shownFields struct {
	subcategory, merchant, item, account, currency, amount string
	method                                                 rules.PaymentMethod
}

func shownOf(e *screen.Entry) shownFields {
	return shownFields{
		e.SubcategoryID.Get(), e.MerchantID.Get(), e.Item.Get(), e.AccountID.Get(),
		e.Amount.Currency.Get(), e.Amount.Display(), e.Method.Get(),
	}
}

func assertShown(t *testing.T, e *screen.Entry, want shownFields) {
	t.Helper()
	if got := shownOf(e); got != want {
		t.Errorf("畫面 %+v，要 %+v", got, want)
	}
}

func TestAMerchantKeepsTheSubcategoryAndPaymentTheUserChose(t *testing.T) {
	e := lunchEntry(t, screen.Preferences{}).EntryState.Entry.Get()
	e.ChooseMethod(rules.MethodEPay)
	e.ChooseMerchant("bakery")
	assertShown(t, e, shownFields{"lunch", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay})
}

func TestLeavingAMerchantOrAnItemTakesBackOnlyWhatItFilled(t *testing.T) {
	for name, act := range map[string]func(e *screen.Entry){
		"不填店家": func(e *screen.Entry) {
			e.ChooseMerchant("bakery")
			e.ChooseMerchant("")
		},
		"改選沒有紀錄的店家再不填": func(e *screen.Entry) {
			e.ChooseMerchant("bakery")
			e.ChooseMerchant("dintaifung")
			e.ChooseMerchant("")
		},
		"取消常用品項": func(e *screen.Entry) {
			e.ChooseItem("牛肉麵")
			e.ChooseItem("")
		},
		"常用品項後選店家，再都取消": func(e *screen.Entry) {
			e.ChooseItem("牛肉麵")
			e.ChooseMerchant("bakery")
			e.ChooseItem("")
			e.ChooseMerchant("")
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
			a.OpenEntry(today)
			a.ApplySettings(entrySettings(), usesOf("lunch", 9), recordedUses(entrySettings()))
			e := a.EntryState.Entry.Get()
			key, _ := e.ItemsWanted()
			a.SetItemUsage(key, sampleLunchUsage())
			before := shownOf(e)
			act(e)
			assertShown(t, e, before)
		})
	}
}

func TestAFrequentItemKeepsItsSubcategoryPaymentAndAmountOverAMerchant(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	a.ApplySettings(entrySettings(), usesOf("lunch", 9), recordedUses(entrySettings()))
	e := a.EntryState.Entry.Get()
	key, _ := e.ItemsWanted()
	a.SetItemUsage(key, sampleLunchUsage())
	e.ChooseItem("午餐")
	e.ChooseMerchant("bakery")
	assertShown(t, e, shownFields{"lunch", "bakery", "午餐", "cash", "TWD", "120", rules.MethodCash})
	e.ChooseItem("")
	assertShown(t, e, shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodCard})
}

func TestTypingOverAFrequentItemLeavesOnlyTheTypedText(t *testing.T) {
	e := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}}).EntryState.Entry.Get()
	e.ChooseItem("牛肉麵")
	e.Item.Set("牛肉麵加蛋")
	e.SyncTypedItem()
	assertShown(t, e, shownFields{"lunch", "", "牛肉麵加蛋", "cash", "TWD", "0", rules.MethodCash})
}

func TestAClearedFillStaysBlankUntilTheNextChoice(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	e.ChooseMerchant("bakery")
	e.Item.Set("")
	e.SyncTypedItem()
	useSettings(a, entrySettings())
	if got := e.Item.Get(); got != "" {
		t.Errorf("清空的品項又變成 %q", got)
	}
	e.ChooseItem("牛肉麵")
	e.Press(screen.KeyClear)
	useSettings(a, entrySettings())
	if got := e.Amount.Display(); got != "0" {
		t.Errorf("按 AC 後金額又變成 %q", got)
	}
	e.ChooseItem("午餐")
	if got := e.Amount.Display(); got != "120" {
		t.Errorf("再選常用品項後金額 %q，要 120", got)
	}
}

func TestAMerchantLastUsedForAnotherKindFillsNothing(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	s := entrySettings()
	for i := range s.Subcategories {
		if s.Subcategories[i].ID == "salary" {
			s.Subcategories[i].Archived = true
		}
	}
	a.ApplySettings(s, rules.Uses{}, rules.MerchantTagUses{MerchantLast: map[string]rules.Prefill{
		"bakery": {SubcategoryID: "salary", PaymentAccountID: "esun", Item: "薪水"},
	}})
	e := a.EntryState.Entry.Get()
	if got := e.MerchantNote("bakery"); got != "" {
		t.Errorf("上次是收入的店家說明 %q，要空的", got)
	}
	e.ChooseMerchant("bakery")
	assertShown(t, e, shownFields{"breakfast", "bakery", "", "cash", "TWD", "0", rules.MethodCash})
}

func TestAMerchantChosenBeforeItsUsesAreReadFollowsTheLiveTransactionsOnce(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	a.SetSettingsBase(entrySettings())
	a.RefreshEntryDefaults()
	e := a.EntryState.Entry.Get()
	e.ChooseMerchant("bakery")
	last := func(item string) rules.MerchantTagUses {
		return rules.MerchantTagUses{MerchantLast: map[string]rules.Prefill{
			"bakery": {SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay, Item: item},
		}}
	}
	for _, item := range []string{"吐司", "蛋糕"} {
		a.ApplySettings(entrySettings(), rules.Uses{}, last(item))
		assertShown(t, e, shownFields{"lunch", "bakery", "吐司", "esun", "TWD", "0", rules.MethodEPay})
	}
}

func TestTheDefaultSubcategoryFollowsTheUsesOnceTheyAreRead(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	a.SetSettingsBase(entrySettings())
	a.RefreshEntryDefaults()
	e := a.EntryState.Entry.Get()
	assertChosen(t, e, "food", "breakfast")
	readNewUses(t, a, usesOf("taxi", 4))
	assertChosen(t, e, "transport", "taxi")
	readNewUses(t, a, usesOf("lunch", 9))
	assertChosen(t, e, "transport", "taxi")
}

func TestACurrencyChosenOnAMerchantsAccountKeepsThatAccount(t *testing.T) {
	e := newEntry(t, screen.Preferences{}).EntryState.Entry.Get()
	e.ChooseMerchant("bakery")
	e.ChooseCurrency("JPY")
	e.ChooseMerchant("")
	if e.AccountID.Get() != "esun" || e.Amount.Currency.Get() != "JPY" {
		t.Errorf("帳戶 %s 幣別 %s，要 esun JPY", e.AccountID.Get(), e.Amount.Currency.Get())
	}
}

func TestAMerchantsAccountThatCannotTakeTheChosenCurrencyIsSkipped(t *testing.T) {
	a := newApp(screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}})
	a.OpenEntry(today)
	a.ApplySettings(entrySettings(), rules.Uses{}, rules.MerchantTagUses{MerchantLast: map[string]rules.Prefill{
		"bakery": {SubcategoryID: "bus", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Item: "可頌"},
	}})
	e := a.EntryState.Entry.Get()
	e.ChooseCurrency("JPY")
	if got := e.MerchantNote("bakery"); got != "帶入：公車・可頌" {
		t.Errorf("說明 %q，要不寫現金", got)
	}
	e.ChooseMerchant("bakery")
	assertShown(t, e, shownFields{"bus", "bakery", "可頌", "esun", "JPY", "0", rules.MethodEPay})
}

func TestACashAccountAllowsOnlyCash(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().Press("9")
	a.EntryState.Entry.Get().ChooseAccount("esun")
	a.EntryState.Entry.Get().ChooseMethod(rules.MethodEPay)
	a.EntryState.Entry.Get().ChooseAccount("cash")
	if m := a.EntryState.Entry.Get().Methods(); !slices.Equal(m, []rules.PaymentMethod{rules.MethodCash}) {
		t.Errorf("現金帳戶的付款方式 %q", m)
	}
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "cash" || got.PaymentMethod != rules.MethodCash {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestANewEntryStartsWithTheAccountAndMethodUsedLast(t *testing.T) {
	a := newEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}})
	a.EntryState.Entry.Get().Press("9")
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestAnAccountUsedLastThatIsArchivedIsNotTheDefault(t *testing.T) {
	a := newEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "old", PaymentMethod: rules.MethodCard}})
	a.EntryState.Entry.Get().Press("9")
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "cash" || got.PaymentMethod != rules.MethodCash {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestANewerReadOfTheSettingsKeepsWhatTheUserChose(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().Press("9")
	a.EntryState.Entry.Get().ChooseSubcategory("bus")
	a.EntryState.Entry.Get().ChooseAccount("esun")
	a.EntryState.Entry.Get().ChooseMethod(rules.MethodEPay)
	useSettings(a, entrySettings())
	if got := saved(t, a).(rules.Expense); got.SubcategoryID != "bus" || got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("記下 %+v", got)
	}
}

func TestANewerReadOfTheSettingsKeepsThePaymentMethodOfTheDefaultAccount(t *testing.T) {
	a := newEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard}})
	a.EntryState.Entry.Get().Press("9")
	a.EntryState.Entry.Get().ChooseMethod(rules.MethodEPay)
	useSettings(a, entrySettings())
	if got := saved(t, a).(rules.Expense); got.PaymentMethod != rules.MethodEPay {
		t.Errorf("付款方式 %s，要電子支付", got.PaymentMethod)
	}
}

func TestAChosenAccountArchivedElsewhereIsNotReplacedByAnother(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().Press("9")
	a.EntryState.Entry.Get().ChooseAccount("esun")
	s := entrySettings()
	s.PaymentAccounts[1].Archived = true
	useSettings(a, s)
	a.EntryState.Entry.Get().ChooseSubcategory("lunch")
	if _, ok := a.EntrySave(noon(), noSave); ok || a.EntryState.Entry.Get().Change.Get().Error != "必須選擇一個付款帳戶" {
		t.Errorf("儲存 %v：%q", ok, a.EntryState.Entry.Get().Change.Get().Error)
	}
}

func TestTheItemOfAMerchantLeavesWithTheMerchant(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().Press("9")
	a.EntryState.Entry.Get().ChooseMerchant("bakery")
	a.EntryState.Entry.Get().ChooseMerchant("")
	if got := saved(t, a).(rules.Expense); got.MerchantID != "" || got.Item != "" {
		t.Errorf("店家 %q、品項 %q", got.MerchantID, got.Item)
	}
}

func TestTheItemOfAMerchantIsNotInATransfer(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().Press("9")
	a.EntryState.Entry.Get().ChooseMerchant("bakery")
	a.EntryState.Entry.Get().ChooseKind(rules.KindTransfer)
	a.EntryState.Entry.Get().ToAccountID.Set("cash")
	a.EntryState.Entry.Get().ChooseAccount("esun")
	if got := saved(t, a).(rules.Transfer); got.Item != "" {
		t.Errorf("品項 %q", got.Item)
	}
}

func TestSwitchingTheKindStartsWithTheAccountUsedLastForThatKind(t *testing.T) {
	last := screen.Preferences{
		LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay},
		LastIncome:  screen.LastUse{PaymentAccountID: "cash"},
	}
	for name, choose := range map[string]func(e *screen.Entry){
		"沒有選":    func(e *screen.Entry) { e.ChooseSubcategory("lunch") },
		"選過付款方式": func(e *screen.Entry) { e.ChooseMethod(rules.MethodCard) },
		"選過付款帳戶": func(e *screen.Entry) { e.ChooseAccount("esun") },
	} {
		t.Run(name, func(t *testing.T) {
			a := newEntry(t, last)
			a.EntryState.Entry.Get().Press("9")
			choose(a.EntryState.Entry.Get())
			a.EntryState.Entry.Get().ChooseKind(rules.KindIncome)
			if got := a.EntryState.Entry.Get().AccountID.Get(); got != "cash" {
				t.Errorf("存入帳戶 %s，要 cash", got)
			}
			a.EntryState.Entry.Get().ChooseKind(rules.KindExpense)
			if e := a.EntryState.Entry.Get(); e.AccountID.Get() != "esun" || e.Method.Get() != rules.MethodEPay {
				t.Errorf("付款帳戶 %s、付款方式 %s，要 esun、epay", e.AccountID.Get(), e.Method.Get())
			}
		})
	}
}

func TestTheAccountUsedIsRememberedOnThisIPhone(t *testing.T) {
	dir := t.TempDir()
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().Press("8")
	a.EntryState.Entry.Get().ChooseSubcategory("dinner")
	a.EntryState.Entry.Get().ChooseAccount("esun")
	a.EntryState.Entry.Get().ChooseMethod(rules.MethodEPay)
	sub, ok := a.EntrySave(noon(), saveTo(dir))
	if !ok {
		t.Fatalf("不能儲存：%s", a.EntryState.Entry.Get().Change.Get().Error)
	}
	if a.EntryState.Entry.Get() == nil || !a.ChangeSending() {
		t.Fatalf("寫入完成前記帳頁應保持開啟並鎖定送出：entry=%v sending=%v", a.EntryState.Entry.Get(), a.ChangeSending())
	}
	if got := screen.LoadPreferences(dir).LastExpense; got != (screen.LastUse{}) {
		t.Fatalf("寫入完成前不應記住偏好：%+v", got)
	}
	if _, ok := a.EntrySave(noon(), saveTo(dir)); ok {
		t.Fatal("送出中不應允許重複送出")
	}
	a.ChangeSent(sub.ID, nil)
	if a.EntryState.Entry.Get() != nil || a.ChangeSending() {
		t.Fatalf("寫入成功後應關閉記帳頁並解除送出中：entry=%v sending=%v", a.EntryState.Entry.Get(), a.ChangeSending())
	}
	if got := screen.LoadPreferences(dir).LastExpense; got != (screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}) {
		t.Errorf("記住 %+v", got)
	}
}

func TestAFailedEntrySaveKeepsAllFieldsAndDoesNotRememberPreferences(t *testing.T) {
	dir := t.TempDir()
	a := newEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	e.Press("8")
	e.ChooseSubcategory("dinner")
	e.ChooseMerchant("dintaifung")
	e.TypeItem("炒飯")
	e.Note.Set("少油")
	e.ToggleTag("trip")
	e.ChooseDate("2026-11-01")
	e.ChooseAccount("esun")
	e.ChooseMethod(rules.MethodEPay)
	sub, ok := a.EntrySave(noon(), saveTo(dir))
	if !ok {
		t.Fatalf("不能儲存：%s", e.Change.Get().Error)
	}
	a.ChangeSent(sub.ID, &rules.InputError{Message: "交易日不能早於開帳日"})
	if a.EntryState.Entry.Get() != e || a.ChangeSending() {
		t.Fatalf("寫入失敗後應留在記帳頁並解除送出中：entry=%v sending=%v", a.EntryState.Entry.Get(), a.ChangeSending())
	}
	if e.Change.Get().Error != "交易日不能早於開帳日" {
		t.Errorf("錯誤訊息 = %q", e.Change.Get().Error)
	}
	if e.Amount.Display() != "8" || e.SubcategoryID.Get() != "dinner" || e.MerchantID.Get() != "dintaifung" || e.Item.Get() != "炒飯" || e.Note.Get() != "少油" || len(e.TagIDs.Get()) != 1 || e.TagIDs.Get()[0] != "trip" || e.Date.Get() != "2026-11-01" || e.AccountID.Get() != "esun" || e.Method.Get() != rules.MethodEPay {
		t.Errorf("寫入失敗後欄位遺失：amount=%s sub=%s merchant=%s item=%q note=%q tags=%v date=%s acct=%s method=%s",
			e.Amount.Display(), e.SubcategoryID.Get(), e.MerchantID.Get(), e.Item.Get(), e.Note.Get(), e.TagIDs.Get(), e.Date.Get(), e.AccountID.Get(), e.Method.Get())
	}
	if got := screen.LoadPreferences(dir).LastExpense; got != (screen.LastUse{}) {
		t.Errorf("寫入失敗不應記住偏好：%+v", got)
	}
	retry, ok := a.EntrySave(noon(), saveTo(dir))
	if !ok {
		t.Fatalf("失敗後應可重新送出：%s", e.Change.Get().Error)
	}
	a.ChangeSent(retry.ID, nil)
	if a.EntryState.Entry.Get() != nil {
		t.Error("重送成功後應關閉記帳頁")
	}
	if got := screen.LoadPreferences(dir).LastExpense; got != (screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}) {
		t.Errorf("重送成功後應記住偏好：%+v", got)
	}
}

func TestClosingOrReplacingEntryWhileSavingIsBlockedAndKeepsInputsOnFailure(t *testing.T) {
	dir := t.TempDir()
	a := newEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	e.Press("8")
	e.ChooseSubcategory("dinner")
	e.TypeItem("水餃")
	e.ChooseAccount("esun")
	e.ChooseMethod(rules.MethodEPay)
	sub, ok := a.EntrySave(noon(), saveTo(dir))
	if !ok {
		t.Fatalf("不能儲存：%s", e.Change.Get().Error)
	}
	a.CloseEntry()
	if a.EntryState.Entry.Get() != e {
		t.Fatal("送出期間關閉記帳頁應維持開啟")
	}
	a.OpenEntry(today)
	if a.EntryState.Entry.Get() != e {
		t.Fatal("送出期間開啟新記帳頁不應取代目前表單")
	}
	a.ChangeSent(sub.ID, &rules.InputError{Message: "交易日不能早於開帳日"})
	if a.EntryState.Entry.Get() != e || a.ChangeSending() {
		t.Fatalf("寫入失敗後應留在原記帳頁並解除送出中：entry=%v sending=%v", a.EntryState.Entry.Get(), a.ChangeSending())
	}
	if e.Change.Get().Error != "交易日不能早於開帳日" {
		t.Errorf("錯誤訊息 = %q", e.Change.Get().Error)
	}
	if e.Amount.Display() != "8" || e.Item.Get() != "水餃" || e.AccountID.Get() != "esun" || e.Method.Get() != rules.MethodEPay {
		t.Errorf("寫入失敗後欄位遺失：amount=%s item=%q acct=%s method=%s", e.Amount.Display(), e.Item.Get(), e.AccountID.Get(), e.Method.Get())
	}
	if got := screen.LoadPreferences(dir).LastExpense; got != (screen.LastUse{}) {
		t.Errorf("寫入失敗不應記住偏好：%+v", got)
	}
	a.CloseEntry()
	if a.EntryState.Entry.Get() != nil {
		t.Fatal("寫入失敗解除送出中後應允許關閉記帳頁")
	}
}

func TestMutatingEntryWhileSendingIsBlocked(t *testing.T) {
	t.Run("expense", func(t *testing.T) {
		dir := t.TempDir()
		a := newEntry(t, screen.Preferences{})
		e := a.EntryState.Entry.Get()
		e.Press("1")
		e.Press("2")
		e.Press("0")
		e.ChooseMerchant("bakery")
		e.ChooseSubcategory("dinner")
		e.ChooseAccount("esun")
		e.ChooseMethod(rules.MethodCard)
		e.ToggleTag("trip")
		e.TypeItem("拉麵")
		sub, ok := a.EntrySave(noon(), saveTo(dir))
		if !ok {
			t.Fatalf("不能儲存：%s", e.Change.Get().Error)
		}
		want := sub.Changes[0].(rules.NewTransaction).Entry.(rules.Expense)
		e.ChooseKind(rules.KindIncome)
		e.ChooseKind(rules.KindTransfer)
		e.Press("9")
		e.ChooseSubcategory("lunch")
		e.ChooseAccount("cash")
		e.ChooseMethod(rules.MethodEPay)
		e.ChooseMerchant("")
		e.ToggleTag("trip")
		e.ShiftDate(-1)
		e.ChooseDate("2026-11-01")
		e.ChooseCurrency("JPY")
		e.ChooseToAccount("cash")
		e.ChooseSecond(true)
		e.ChooseItem("炒飯")
		e.TypeItem("炒飯")
		e.SyncTypedItem()
		a.EntryAddSubcategory()
		if e.Kind.Get() != rules.KindExpense || e.Amount.Display() != "120" || e.Amount.Currency.Get() != "TWD" ||
			e.SubcategoryID.Get() != "dinner" || e.AccountID.Get() != "esun" || e.Method.Get() != rules.MethodCard ||
			e.MerchantID.Get() != "bakery" || !slices.Equal(e.TagIDs.Get(), []string{"trip"}) ||
			e.Date.Get() != today || e.ToAccountID.Get() != "" || e.SecondActive.Get() || e.Item.Get() != "拉麵" {
			t.Fatalf("送出期間欄位被修改：kind=%s amount=%s curr=%s sub=%s acct=%s method=%s merchant=%s tags=%v date=%s to=%s second=%v item=%q",
				e.Kind.Get(), e.Amount.Display(), e.Amount.Currency.Get(), e.SubcategoryID.Get(), e.AccountID.Get(),
				e.Method.Get(), e.MerchantID.Get(), e.TagIDs.Get(), e.Date.Get(), e.ToAccountID.Get(), e.SecondActive.Get(), e.Item.Get())
		}
		if a.CategoriesState.SubcategoryForm.Get() != nil {
			t.Fatal("送出期間不應打開新增子類別表單")
		}
		if got := sub.Changes[0].(rules.NewTransaction).Entry; !sameEntry(got, want) {
			t.Fatalf("送出內容被改動：got=%+v want=%+v", got, want)
		}
	})
	t.Run("transfer", func(t *testing.T) {
		dir := t.TempDir()
		a := newEntry(t, screen.Preferences{})
		e := a.EntryState.Entry.Get()
		e.ChooseKind(rules.KindTransfer)
		e.ChooseAccount("esun")
		e.ChooseToAccount("cash-jpy")
		e.Press("1")
		e.Press("0")
		e.Press("0")
		e.ChooseSecond(true)
		e.Press("5")
		e.Press("0")
		e.Press("0")
		sub, ok := a.EntrySave(noon(), saveTo(dir))
		if !ok {
			t.Fatalf("不能儲存：%s", e.Change.Get().Error)
		}
		want := sub.Changes[0].(rules.NewTransaction).Entry.(rules.Transfer)
		e.ChooseAccount("cash-jpy")
		e.ChooseToAccount("esun")
		e.ChooseSecond(false)
		e.Press("9")
		if e.AccountID.Get() != "esun" || e.ToAccountID.Get() != "cash-jpy" || !e.SecondActive.Get() ||
			e.Amount.Display() != "100" || e.Second.Display() != "500" {
			t.Fatalf("送出期間轉帳欄位被修改：from=%s to=%s secondActive=%v amount=%s second=%s",
				e.AccountID.Get(), e.ToAccountID.Get(), e.SecondActive.Get(), e.Amount.Display(), e.Second.Display())
		}
		if got := sub.Changes[0].(rules.NewTransaction).Entry; !sameEntry(got, want) {
			t.Fatalf("送出內容被改動：got=%+v want=%+v", got, want)
		}
	})
}

func TestAnInputErrorIsShownInTheEntryWithoutClosing(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().ChooseSubcategory("")
	a.EntryState.Entry.Get().Press("9")
	if _, ok := a.EntrySave(noon(), noSave); ok || a.EntryState.Entry.Get().Change.Get().Error != "支出必須記在一個支出子類別上" {
		t.Errorf("儲存 %v：%q", ok, a.EntryState.Entry.Get().Change.Get().Error)
	}
	a.CloseEntry()
	if a.EntryState.Entry.Get() != nil || a.Tab.Get() != screen.TabHome {
		t.Errorf("取消後沒有回到首頁：分頁 %v", a.Tab.Get())
	}
}

func TestTheEntryDateMovesByOneDay(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().ShiftDate(1)
	if a.EntryState.Entry.Get().Date.Get() != "2026-11-13" || a.EntryState.Entry.Get().DateLabel() != "11/13 星期五" {
		t.Errorf("交易日 %s（%s）", a.EntryState.Entry.Get().Date.Get(), a.EntryState.Entry.Get().DateLabel())
	}
}

func TestTheEntryDateMovesAcrossMonthsAndYears(t *testing.T) {
	for _, c := range []struct {
		from string
		days int
		want string
	}{
		{"2026-03-01", -1, "2026-02-28"},
		{"2028-02-28", 1, "2028-02-29"},
		{"2026-12-31", 1, "2027-01-01"},
		{"2027-01-01", -1, "2026-12-31"},
	} {
		a := newApp(screen.Preferences{})
		a.OpenEntry(c.from)
		a.EntryState.Entry.Get().ShiftDate(c.days)
		if a.EntryState.Entry.Get().Date.Get() != c.want {
			t.Errorf("%s 移動 %d 天是 %s，要 %s", c.from, c.days, a.EntryState.Entry.Get().Date.Get(), c.want)
		}
	}
}

func TestASubcategoryGivesItsIconCode(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	s := entrySettings()
	for i := range s.Subcategories {
		if s.Subcategories[i].ID == "lunch" {
			s.Subcategories[i].Icon = "utensils"
		}
	}
	useSettings(a, s)
	if got := a.EntryState.Entry.Get().SubcategoryIcon("lunch"); got != "utensils" {
		t.Errorf("午餐的圖示 %q", got)
	}
	if got := a.EntryState.Entry.Get().SubcategoryIcon("dinner"); got != "" {
		t.Errorf("沒有圖示的晚餐 %q", got)
	}
}

func TestOKOnANewEntryWithoutAnAmountSavesZero(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	if got := saved(t, a).(rules.Expense).Amount; got != 0 {
		t.Errorf("金額是 %d，要 0", got)
	}
}

func TestAZeroOrNegativeAmountIsSavedAsTyped(t *testing.T) {
	for name, c := range map[string]struct {
		keys []screen.CalcKey
		want int64
	}{
		"0":    {[]screen.CalcKey{"0"}, 0},
		"算出負數": {[]screen.CalcKey{"5", "0", screen.KeyMinus, "8", "0", screen.KeyEquals}, -30_000},
	} {
		t.Run(name, func(t *testing.T) {
			a := newEntry(t, screen.Preferences{})
			press(a.EntryState.Entry.Get(), c.keys...)
			if got := saved(t, a).(rules.Expense).Amount; got != c.want {
				t.Errorf("金額是 %d，要 %d", got, c.want)
			}
		})
	}
}
