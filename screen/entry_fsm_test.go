package screen_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

const (
	walkTrials = 3000
	walkSteps  = 6
	walkRounds = 3
)

func quickFillSettings() rules.Settings {
	s := fxSettings()
	s.PaymentAccounts = append(s.PaymentAccounts,
		rules.PaymentAccount{ID: "taishin", Name: "台新", Kind: rules.AccountBank, Currency: "TWD", SortOrder: 6},
		rules.PaymentAccount{ID: "easycard", Name: "悠遊卡", Kind: rules.AccountICCard, Currency: "TWD", SortOrder: 7},
		rules.PaymentAccount{ID: "broker", Name: "元大證券", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "esun", SortOrder: 8},
	)
	s.Merchants = nil
	live := quickFillLast()
	for _, m := range []rules.Merchant{
		{ID: "bakery", Name: "麵包店"}, {ID: "ramen", Name: "拉麵店"}, {ID: "izakaya", Name: "居酒屋"},
		{ID: "drugstore", Name: "藥妝店"}, {ID: "station", Name: "車站"}, {ID: "employer", Name: "公司"},
		{ID: "closed", Name: "老攤子"}, {ID: "broken", Name: "證券行"}, {ID: "dintaifung", Name: "鼎泰豐"},
	} {
		m.Last = live[m.ID]
		s.Merchants = append(s.Merchants, m)
	}
	return s
}

func quickFillLast() map[string]rules.Prefill {
	return map[string]rules.Prefill{
		"bakery":    {SubcategoryID: "bus", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay, Item: "可頌"},
		"ramen":     {SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Item: "叉燒麵"},
		"izakaya":   {SubcategoryID: "dinner", PaymentAccountID: "cash-jpy", PaymentMethod: rules.MethodCash, Item: "烤雞串"},
		"drugstore": {SubcategoryID: "misc", PaymentAccountID: "jpy-bank", PaymentMethod: rules.MethodCard, Item: "面膜"},
		"station":   {SubcategoryID: "taxi", PaymentAccountID: "easycard", PaymentMethod: rules.MethodTap, Item: "計程車"},
		"employer":  {SubcategoryID: "salary", PaymentAccountID: "taishin", Item: "獎金"},
		"closed":    {SubcategoryID: "gone", PaymentAccountID: "old", PaymentMethod: rules.MethodCard},
		"broken":    {SubcategoryID: "gone", PaymentAccountID: "broker", PaymentMethod: rules.MethodCard},
	}
}

func quickFillUses() (rules.Uses, rules.MerchantTagUses) {
	return usesOf("lunch", 9, "family", 3), rules.MerchantTagUses{MerchantLast: quickFillLast()}
}

func quickFillItems(subcategoryID string) rules.ItemUsage {
	use := func(name string, count int, amount int64, currency, account string, method rules.PaymentMethod) rules.ItemUse {
		return rules.ItemUse{
			Item: name + subcategoryID, Count: count, LastAmount: ptr(amount), LastCurrency: ptr(currency),
			LastPaymentAccountID: ptr(account), LastPaymentMethod: ptr(method), LastCreatedAt: ptr("2026-11-10T04:00:00Z"),
		}
	}
	return rules.ItemUsage{
		Items: []rules.ItemUse{
			use("招牌", 9, 160_000, "TWD", "esun", rules.MethodRemit),
			use("海外", 8, 1_000_000, "JPY", "esun", rules.MethodEPay),
			use("日圓", 7, 700_000, "JPY", "jpy-bank", rules.MethodCard),
			use("票證", 6, 30_000, "TWD", "easycard", rules.MethodTap),
			use("從前", 5, 50_000, "TWD", "old", rules.MethodCard),
		},
		LastPayment: rules.LastPayments{
			Expense: &rules.LastPayment{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard},
			Income:  &rules.LastPayment{PaymentAccountID: "taishin"},
		},
	}
}

func readQuickFill(a *screen.App, s rules.Settings) {
	uses, merchants := quickFillUses()
	a.SetSettings(s, uses, merchants)
	a.RefreshEntryDefaults()
}

func readItemsShown(a *screen.App) {
	if key, ok := a.EntryState.Entry.Peek().ItemsWanted(); ok {
		a.SetItemUsage(key, quickFillItems(key.SubcategoryID))
	}
}

func cashLast() screen.Preferences {
	return screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}}
}

func quickFillEntry(t *testing.T, p screen.Preferences, shortcut string) (*screen.App, *screen.Entry) {
	t.Helper()
	a := newApp(p)
	if shortcut == "" {
		a.OpenEntry(today)
	} else if !a.OpenShortcut("kuramai://new?"+shortcut, today) {
		t.Fatalf("捷徑 %s 沒有打開記一筆", shortcut)
	}
	readQuickFill(a, quickFillSettings())
	readItemsShown(a)
	return a, a.EntryState.Entry.Get()
}

func TestAMerchantFillsOnlyTheFieldsTheUserLeftOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		act  func(e *screen.Entry)
		want shownFields
	}{
		"都沒選": {func(*screen.Entry) {}, shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay}},
		"先選子類別": {func(e *screen.Entry) { e.ChooseSubcategory("dinner") },
			shownFields{"dinner", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay}},
		"先選付款帳戶": {func(e *screen.Entry) { e.ChooseAccount("taishin") },
			shownFields{"bus", "bakery", "可頌", "taishin", "TWD", "0", rules.MethodCard}},
		"先選同一個付款帳戶的別種付款方式": {func(e *screen.Entry) { e.ChooseAccount("esun"); e.ChooseMethod(rules.MethodRemit) },
			shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodRemit}},
		"先輸入金額和品項": {func(e *screen.Entry) { press(e, "9", "0"); e.TypeItem("吐司") },
			shownFields{"bus", "bakery", "吐司", "esun", "TWD", "90", rules.MethodEPay}},
	} {
		t.Run(name, func(t *testing.T) {
			_, e := quickFillEntry(t, cashLast(), "")
			tc.act(e)
			e.ChooseMerchant("bakery")
			assertShown(t, e, tc.want)
		})
	}
}

func TestSwitchingOrClearingAMerchantTakesBackWhatTheFormerOneFilled(t *testing.T) {
	_, e := quickFillEntry(t, cashLast(), "")
	untouched := shownFields{"lunch", "", "", "cash", "TWD", "0", rules.MethodCash}
	assertShown(t, e, untouched)
	for _, step := range []struct {
		merchant string
		want     shownFields
	}{
		{"bakery", shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay}},
		{"izakaya", shownFields{"dinner", "izakaya", "烤雞串", "cash-jpy", "JPY", "0", rules.MethodCash}},
		{"dintaifung", shownFields{"lunch", "dintaifung", "", "cash", "TWD", "0", rules.MethodCash}},
		{"station", shownFields{"taxi", "station", "計程車", "easycard", "TWD", "0", rules.MethodTap}},
		{"", untouched},
	} {
		e.ChooseMerchant(step.merchant)
		assertShown(t, e, step.want)
	}
}

func TestLeavingAFrequentItemRestoresThePaymentAndAmount(t *testing.T) {
	for name, tc := range map[string]struct {
		leave func(e *screen.Entry)
		item  string
	}{
		"再點一次":      {func(e *screen.Entry) { e.ChooseItem("") }, ""},
		"直接輸入再同步":   {func(e *screen.Entry) { e.Item.Set("招牌加蛋"); e.SyncTypedItem() }, "招牌加蛋"},
		"改打別的品項":    {func(e *screen.Entry) { e.TypeItem("招牌加蛋") }, "招牌加蛋"},
		"文字不變但確認輸入": {func(e *screen.Entry) { e.SyncTypedItem() }, "海外lunch"},
		"換過別的常用品項後再點一次那個品項": {func(e *screen.Entry) { e.ChooseItem("票證lunch"); e.ChooseItem("") }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, e := quickFillEntry(t, cashLast(), "")
			e.ChooseItem("招牌lunch")
			assertShown(t, e, shownFields{"lunch", "", "招牌lunch", "esun", "TWD", "160", rules.MethodRemit})
			if !e.Amount.Dim() {
				t.Error("帶入的金額要是灰字")
			}
			e.ChooseItem("海外lunch")
			assertShown(t, e, shownFields{"lunch", "", "海外lunch", "esun", "TWD", "0", rules.MethodEPay})
			tc.leave(e)
			assertShown(t, e, shownFields{"lunch", "", tc.item, "cash", "TWD", "0", rules.MethodCash})
		})
	}
}

func TestWhatAShortcutFilledSurvivesMerchantsItemsAndArchiving(t *testing.T) {
	a, e := quickFillEntry(t, cashLast(), "amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&method=epay")
	for _, step := range []struct {
		act  func()
		want shownFields
	}{
		{func() {}, shownFields{"lunch", "", "拉麵", "esun", "TWD", "120", rules.MethodEPay}},
		{func() { e.ChooseMerchant("station") }, shownFields{"taxi", "station", "拉麵", "esun", "TWD", "120", rules.MethodEPay}},
		{func() { readItemsShown(a); e.ChooseItem("招牌taxi") }, shownFields{"taxi", "station", "招牌taxi", "esun", "TWD", "120", rules.MethodEPay}},
		{func() { e.ChooseItem("") }, shownFields{"taxi", "station", "拉麵", "esun", "TWD", "120", rules.MethodEPay}},
		{func() { readQuickFill(a, archivedIn(quickFillSettings(), "esun")) }, shownFields{"taxi", "station", "拉麵", "", "TWD", "120", ""}},
		{func() { e.ChooseMerchant("ramen") }, shownFields{"lunch", "ramen", "拉麵", "", "TWD", "120", ""}},
		{func() { e.ChooseAccount("taishin") }, shownFields{"lunch", "ramen", "拉麵", "taishin", "TWD", "120", rules.MethodEPay}},
	} {
		step.act()
		assertShown(t, e, step.want)
	}
}

func archivedIn(s rules.Settings, ids ...string) rules.Settings {
	s.PaymentAccounts, s.Subcategories = slices.Clone(s.PaymentAccounts), slices.Clone(s.Subcategories)
	for i := range s.PaymentAccounts {
		if slices.Contains(ids, s.PaymentAccounts[i].ID) {
			s.PaymentAccounts[i].Archived = true
		}
	}
	for i := range s.Subcategories {
		if slices.Contains(ids, s.Subcategories[i].ID) {
			s.Subcategories[i].Archived = true
		}
	}
	return s
}

func TestAFrequentItemWinsOverAMerchantInEitherOrder(t *testing.T) {
	both := shownFields{"lunch", "bakery", "票證lunch", "easycard", "TWD", "30", rules.MethodTap}
	merchantOnly := shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay}
	_, e := quickFillEntry(t, cashLast(), "")
	e.ChooseItem("票證lunch")
	e.ChooseMerchant("bakery")
	assertShown(t, e, both)
	e.ChooseItem("")
	assertShown(t, e, merchantOnly)

	a, e := quickFillEntry(t, cashLast(), "")
	e.ChooseMerchant("bakery")
	readItemsShown(a)
	e.ChooseItem("票證bus")
	assertShown(t, e, shownFields{"bus", "bakery", "票證bus", "easycard", "TWD", "30", rules.MethodTap})
	e.ChooseMerchant("")
	assertShown(t, e, shownFields{"bus", "", "票證bus", "easycard", "TWD", "30", rules.MethodTap})
	e.ChooseItem("")
	assertShown(t, e, shownFields{"lunch", "", "", "cash", "TWD", "0", rules.MethodCash})
}

func TestAColdStartUpgradesTheDefaultSubcategoryOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		act            func(e *screen.Entry)
		first, settled string
	}{
		"沒有選":  {func(*screen.Entry) {}, "breakfast", "lunch"},
		"選過":   {func(e *screen.Entry) { e.ChooseSubcategory("dinner") }, "dinner", "dinner"},
		"選了店家": {func(e *screen.Entry) { e.ChooseMerchant("bakery") }, "breakfast", "bus"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			a.OpenEntry(today)
			a.SetSettingsBase(quickFillSettings())
			a.RefreshEntryDefaults()
			e := a.EntryState.Entry.Get()
			tc.act(e)
			for _, step := range []struct {
				read func()
				want string
			}{
				{func() {}, tc.first},
				{func() { readQuickFill(a, quickFillSettings()) }, tc.settled},
				{func() {
					a.SetSettings(quickFillSettings(), usesOf("taxi", 99), rules.MerchantTagUses{MerchantLast: quickFillLast()})
					a.RefreshEntryDefaults()
				}, tc.settled},
			} {
				step.read()
				if got := e.SubcategoryID.Get(); got != step.want {
					t.Errorf("子類別 %q，要 %q", got, step.want)
				}
			}
		})
	}
}

func TestAMerchantOfTheOtherKindFillsOnlyAfterSwitchingToItsKind(t *testing.T) {
	_, e := quickFillEntry(t, cashLast(), "")
	if got := e.MerchantNote("employer"); got != "" {
		t.Errorf("支出頁上，上次是收入的店家說明 %q，要空的", got)
	}
	e.ChooseMerchant("employer")
	assertShown(t, e, shownFields{"lunch", "employer", "", "cash", "TWD", "0", rules.MethodCash})
	e.ChooseKind(rules.KindIncome)
	if got := e.MerchantNote("employer"); got != "帶入：薪資・台新・獎金" {
		t.Errorf("收入頁上的說明 %q", got)
	}
	assertShown(t, e, shownFields{"salary", "employer", "獎金", "taishin", "TWD", "0", rules.MethodCard})
	e.ChooseKind(rules.KindExpense)
	assertShown(t, e, shownFields{"lunch", "employer", "", "cash", "TWD", "0", rules.MethodCash})
	e.ChooseKind(rules.KindTransfer)
	if e.MerchantID.Get() != "" || e.MerchantNote("bakery") != "" {
		t.Errorf("轉帳的店家 %q、說明 %q，都要空的", e.MerchantID.Get(), e.MerchantNote("bakery"))
	}
}

func TestAMerchantWhoseTransactionsAreAllDeletedFillsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		live map[string]rules.Prefill
		note string
		want shownFields
	}{
		"讀到的交易裡沒有這家": {map[string]rules.Prefill{}, "", shownFields{"lunch", "bakery", "", "cash", "TWD", "0", rules.MethodCash}},
		"刪除後還有前一筆": {map[string]rules.Prefill{"bakery": {SubcategoryID: "snacks", PaymentAccountID: "taishin", PaymentMethod: rules.MethodRemit, Item: "蛋塔"}},
			"帶入：零食・台新・匯款・蛋塔", shownFields{"snacks", "bakery", "蛋塔", "taishin", "TWD", "0", rules.MethodRemit}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(cashLast())
			a.OpenEntry(today)
			a.SetSettings(quickFillSettings(), usesOf("lunch", 9), rules.MerchantTagUses{MerchantLast: tc.live})
			a.RefreshEntryDefaults()
			e := a.EntryState.Entry.Get()
			if got := e.MerchantNote("bakery"); got != tc.note {
				t.Errorf("說明 %q，要 %q", got, tc.note)
			}
			e.ChooseMerchant("bakery")
			assertShown(t, e, tc.want)
		})
	}
}

func TestAQuickFillAccountThatCannotTakeTheChosenCurrencyOrMethodIsSkipped(t *testing.T) {
	taishin := screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "taishin", PaymentMethod: rules.MethodCard}}
	yen := func(e *screen.Entry) { e.ChooseCurrency("JPY") }
	for name, tc := range map[string]struct {
		shortcut string
		before   func(e *screen.Entry)
		act      func(e *screen.Entry)
		want     shownFields
	}{
		"選了日圓，店家用台幣現金": {"", yen, func(e *screen.Entry) { e.ChooseMerchant("ramen") },
			shownFields{"lunch", "ramen", "叉燒麵", "taishin", "JPY", "0", rules.MethodCard}},
		"選了日圓，常用品項用悠遊卡": {"", yen, func(e *screen.Entry) { e.ChooseItem("票證lunch") },
			shownFields{"lunch", "", "票證lunch", "taishin", "JPY", "0", rules.MethodCard}},
		"選了日圓，店家用日圓活存": {"", yen, func(e *screen.Entry) { e.ChooseMerchant("drugstore") },
			shownFields{"misc", "drugstore", "面膜", "jpy-bank", "JPY", "0", rules.MethodCard}},
		"選了美元，店家用日圓活存": {"", func(e *screen.Entry) { e.ChooseCurrency("USD") }, func(e *screen.Entry) { e.ChooseMerchant("drugstore") },
			shownFields{"misc", "drugstore", "面膜", "taishin", "USD", "0", rules.MethodCard}},
		"捷徑帶入電子支付，店家用現金": {"method=epay", func(*screen.Entry) {}, func(e *screen.Entry) { e.ChooseMerchant("ramen") },
			shownFields{"lunch", "ramen", "叉燒麵", "taishin", "TWD", "0", rules.MethodEPay}},
		"捷徑帶入電子支付，店家用別的銀行帳戶": {"method=epay", func(*screen.Entry) {}, func(e *screen.Entry) { e.ChooseItem("招牌lunch") },
			shownFields{"lunch", "", "招牌lunch", "esun", "TWD", "160", rules.MethodEPay}},
		"選了付款方式，店家和常用品項都用別的付款帳戶": {"", func(e *screen.Entry) { e.ChooseMethod(rules.MethodRemit) },
			func(e *screen.Entry) { e.ChooseItem("票證lunch"); e.ChooseMerchant("ramen") },
			shownFields{"lunch", "ramen", "票證lunch", "taishin", "TWD", "30", rules.MethodRemit}},
	} {
		t.Run(name, func(t *testing.T) {
			_, e := quickFillEntry(t, taishin, tc.shortcut)
			tc.before(e)
			tc.act(e)
			assertShown(t, e, tc.want)
		})
	}
}

func TestChoosingACurrencyOrTypingThePaidAmountKeepsTheFilledAccount(t *testing.T) {
	for name, act := range map[string]func(e *screen.Entry){
		"選幣別": func(e *screen.Entry) { e.ChooseCurrency("JPY") },
		"選付款方式": func(e *screen.Entry) {
			e.ChooseMethod(rules.MethodEPay)
			e.ChooseCurrency("JPY")
		},
		"輸入實際扣款": func(e *screen.Entry) {
			e.ChooseCurrency("JPY")
			press(e, "9", "0", "0")
			e.ChooseSecond(true)
			press(e, "2", "0", "0")
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, e := quickFillEntry(t, cashLast(), "")
			e.ChooseMerchant("bakery")
			act(e)
			paid := e.SecondAmount()
			for _, merchant := range []string{"ramen", "drugstore", ""} {
				e.ChooseMerchant(merchant)
				if e.AccountID.Get() != "esun" || e.Method.Get() != rules.MethodEPay || e.Amount.Currency.Get() != "JPY" || e.SecondAmount() != paid {
					t.Errorf("改選店家 %q 後 %s %s %s %q，要 esun epay JPY %q", merchant, e.AccountID.Get(), e.Method.Get(), e.Amount.Currency.Get(), e.SecondAmount(), paid)
				}
			}
		})
	}
}

func TestTheNoteOfAMerchantNamesExactlyWhatItWillFill(t *testing.T) {
	for name, tc := range map[string]struct {
		merchant string
		act      func(e *screen.Entry)
		want     string
	}{
		"付款帳戶有多種付款方式":      {"bakery", func(*screen.Entry) {}, "帶入：公車・玉山・電子支付・可頌"},
		"付款帳戶只有一種付款方式":     {"ramen", func(*screen.Entry) {}, "帶入：午餐・現金・叉燒麵"},
		"品項和子類別同名":         {"station", func(*screen.Entry) {}, "帶入：計程車・悠遊卡"},
		"品項和已經選過的子類別同名":    {"station", func(e *screen.Entry) { e.ChooseSubcategory("taxi") }, "帶入：悠遊卡・計程車"},
		"選過別的子類別":          {"station", func(e *screen.Entry) { e.ChooseSubcategory("lunch") }, "帶入：悠遊卡・計程車"},
		"選過常用品項":           {"bakery", func(e *screen.Entry) { e.ChooseItem("招牌lunch") }, "保留已選欄位"},
		"付款帳戶封存的常用品項不帶入付款": {"bakery", func(e *screen.Entry) { e.ChooseAccount("taishin"); e.ChooseItem("從前lunch") }, "保留已選欄位"},
		"選過全部欄位": {"ramen", func(e *screen.Entry) {
			e.ChooseSubcategory("bus")
			e.ChooseAccount("esun")
			e.TypeItem("車票")
		}, "保留已選欄位"},
		"沒有用過":       {"dintaifung", func(*screen.Entry) {}, ""},
		"用過的都封存了":    {"closed", func(*screen.Entry) {}, ""},
		"用過的是投資帳戶":   {"broken", func(*screen.Entry) {}, ""},
		"不存在的店家":     {"nowhere", func(*screen.Entry) {}, ""},
		"上次是另一種交易":   {"employer", func(*screen.Entry) {}, ""},
		"收入頁":        {"employer", func(e *screen.Entry) { e.ChooseKind(rules.KindIncome) }, "帶入：薪資・台新・獎金"},
		"收入頁選支出的店家":  {"bakery", func(e *screen.Entry) { e.ChooseKind(rules.KindIncome) }, ""},
		"轉帳頁":        {"bakery", func(e *screen.Entry) { e.ChooseKind(rules.KindTransfer) }, ""},
		"全部選過但沒有用過":  {"dintaifung", func(e *screen.Entry) { e.ChooseSubcategory("bus"); e.ChooseAccount("esun"); e.TypeItem("車票") }, ""},
		"選過的幣別用不了現金": {"ramen", func(e *screen.Entry) { e.ChooseAccount("esun"); e.ChooseCurrency("JPY") }, "帶入：午餐・叉燒麵"},
	} {
		t.Run(name, func(t *testing.T) {
			_, e := quickFillEntry(t, cashLast(), "")
			tc.act(e)
			if got := e.MerchantNote(tc.merchant); got != tc.want {
				t.Errorf("說明 %q，要 %q", got, tc.want)
			}
		})
	}
	t.Run("修改交易", func(t *testing.T) {
		e := editing(t, stored(t, "tx", expense(nil))).EntryState.Entry.Get()
		if got := e.MerchantNote("bakery"); got != "" {
			t.Errorf("說明 %q，要空的", got)
		}
	})
}

func TestAFieldWrittenDirectlyCountsAsChosenByTheUser(t *testing.T) {
	t.Run("品項", func(t *testing.T) {
		_, e := quickFillEntry(t, cashLast(), "")
		e.ChooseItem("招牌lunch")
		e.Item.Set("便當")
		e.ChooseMerchant("bakery")
		assertShown(t, e, shownFields{"bus", "bakery", "便當", "esun", "TWD", "0", rules.MethodEPay})
		e.ChooseMerchant("")
		assertShown(t, e, shownFields{"lunch", "", "便當", "cash", "TWD", "0", rules.MethodCash})
	})
	t.Run("店家", func(t *testing.T) {
		a, e := quickFillEntry(t, cashLast(), "")
		e.ChooseMerchant("bakery")
		e.MerchantID.Set("ramen")
		readQuickFill(a, quickFillSettings())
		assertShown(t, e, shownFields{"lunch", "ramen", "", "cash", "TWD", "0", rules.MethodCash})
		e.ChooseMerchant("ramen")
		assertShown(t, e, shownFields{"lunch", "ramen", "叉燒麵", "cash", "TWD", "0", rules.MethodCash})
	})
	t.Run("轉入的付款帳戶", func(t *testing.T) {
		a, e := quickFillEntry(t, cashLast(), "")
		e.ChooseKind(rules.KindTransfer)
		e.ToAccountID.Set("esun")
		readQuickFill(a, quickFillSettings())
		e.ChooseAccount("taishin")
		if e.AccountID.Get() != "taishin" || e.ToAccountID.Get() != "esun" {
			t.Errorf("轉出 %q 轉入 %q，要 taishin 和 esun", e.AccountID.Get(), e.ToAccountID.Get())
		}
	})
}

type entryFields struct {
	kind                               rules.Kind
	category, subcategory              string
	merchant, item, account, toAccount string
	method                             rules.PaymentMethod
	currency, amount                   string
	dim, blank, hasSecond              bool
	secondCurrency, second, date       string
}

func fieldsOf(e *screen.Entry) entryFields {
	return entryFields{
		kind: e.Kind.Peek(), category: e.CategoryID.Peek(), subcategory: e.SubcategoryID.Peek(),
		merchant: e.MerchantID.Peek(), item: e.Item.Peek(), account: e.AccountID.Peek(), toAccount: e.ToAccountID.Peek(),
		method: e.Method.Peek(), currency: e.Amount.Currency.Peek(), amount: e.Amount.Display(),
		dim: e.Amount.Dim(), blank: e.Amount.Blank(), hasSecond: e.HasSecond(),
		secondCurrency: e.Second.Currency.Peek(), second: e.Second.Display(), date: e.Date.Peek(),
	}
}

type heldFields struct {
	subcategory, item, account, method, currency, amount, second bool

	text        string
	wanted      rules.PaymentMethod
	picked      string
	pickedUnder string
	waiting     bool
}

type walkStep struct {
	act   string
	value any
}

type entryWalk struct {
	t        *testing.T
	trial    int
	rnd      *rand.Rand
	a        *screen.App
	e        *screen.Entry
	settings rules.Settings
	rates    map[rules.RateDay]bool
	held     heldFields
	complete bool
	steps    []walkStep
}

func newWalk(t *testing.T, seed uint64, trial int) *entryWalk {
	return &entryWalk{
		t: t, trial: trial, rnd: rand.New(rand.NewPCG(seed, uint64(trial))),
		settings: walkSettings, rates: map[rules.RateDay]bool{},
	}
}

var (
	walkSettings                  = smallSettings()
	walkSubUses, walkMerchantUses = quickFillUses()
	walkMerchants                 = append([]string{""}, merchantIDs(walkSettings)...)
	walkPreferences               = []screen.Preferences{
		{},
		cashLast(),
		{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}, LastIncome: screen.LastUse{PaymentAccountID: "cash"}},
		{LastExpense: screen.LastUse{PaymentAccountID: "old", PaymentMethod: rules.MethodCard}},
		{LastExpense: screen.LastUse{PaymentAccountID: "jpy-bank", PaymentMethod: rules.MethodRemit}, LastIncome: screen.LastUse{PaymentAccountID: "jpy-bank"}},
	}
	walkShortcuts = []string{
		"amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&method=epay",
		"amount=120&method=epay",
		"item=%E6%8B%89%E9%BA%B5&account=taishin",
		"amount=50&method=tap",
		"kind=income&amount=900&account=jpy-bank",
	}
)

func smallSettings() rules.Settings {
	s := quickFillSettings()
	s.Tags = nil
	s.Subcategories = slices.DeleteFunc(slices.Clone(s.Subcategories), func(x rules.Subcategory) bool {
		return slices.Contains([]string{"late-night", "drinks", "snacks", rules.UnrecordedExpenseID}, x.ID)
	})
	return s
}

func merchantIDs(s rules.Settings) []string {
	var out []string
	for _, m := range s.Merchants {
		out = append(out, m.ID)
	}
	return out
}

func pick[T any](w *entryWalk, from []T) T { return from[w.rnd.IntN(len(from))] }

func (w *entryWalk) log(act string, value any) { w.steps = append(w.steps, walkStep{act, value}) }

func (w *entryWalk) failf(format string, args ...any) {
	w.t.Helper()
	var b strings.Builder
	for i, s := range w.steps {
		fmt.Fprintf(&b, "\n  %d. %s %+v", i+1, s.act, s.value)
	}
	w.t.Fatalf("第 %d 次：%s\n畫面 %+v\n步驟：%s", w.trial, fmt.Sprintf(format, args...), fieldsOf(w.e), b.String())
}

func (w *entryWalk) openNew(prefs screen.Preferences, shortcut string) {
	w.log("打開記一筆", prefs)
	w.log("捷徑", shortcut)
	w.a = newApp(prefs)
	if shortcut == "" {
		w.a.OpenEntry(today)
	} else if !w.a.OpenShortcut("kuramai://new?"+shortcut, today) {
		w.failf("捷徑沒有打開記一筆")
	}
	w.e = w.a.EntryState.Entry.Peek()
}

func (w *entryWalk) openRecorded(tx rules.TransactionRow) {
	w.log("打開交易", tx.ID)
	w.a = newApp(cashLast())
	w.readAll()
	w.a.SetHomeMonth(monthOf(tx))
	w.a.OpenTransaction(tx.ID)
	if w.e = w.a.EntryState.Entry.Peek(); w.e == nil {
		w.t.Fatalf("沒有打開交易 %s", tx.ID)
	}
	w.held = heldFields{
		subcategory: true, item: true, account: true, method: true, currency: true, amount: true,
		second: w.e.SecondAmount() != "", text: w.e.Item.Peek(),
	}
}

func (w *entryWalk) openAny(recorded []rules.TransactionRow) {
	switch n := w.rnd.IntN(6); {
	case n == 0 && len(recorded) > 0:
		w.openRecorded(pick(w, recorded))
	case n < 3:
		raw := pick(w, walkShortcuts)
		w.openNew(pick(w, walkPreferences), raw)
		w.readAny()
		for param := range strings.SplitSeq(raw, "&") {
			key, value, _ := strings.Cut(param, "=")
			switch key {
			case "amount":
				w.held.amount = true
			case "item":
				w.held.item, w.held.text = true, "拉麵"
			case "account":
				w.held.account = true
				if got := w.e.AccountID.Peek(); got != value {
					w.failf("捷徑的帳戶 %q，要 %q", got, value)
				}
			case "method":
				w.held.method, w.held.wanted = true, rules.PaymentMethod(value)
			}
		}
	default:
		w.openNew(pick(w, walkPreferences), "")
		w.readAny()
	}
}

func (w *entryWalk) readAny() {
	if w.rnd.IntN(2) == 0 {
		w.readBase()
	} else {
		w.readAll()
	}
}

func (w *entryWalk) readBase() {
	w.log("讀到設定", "")
	w.a.SetSettingsBase(w.settings)
	w.a.RefreshEntryDefaults()
}

func (w *entryWalk) readAll() {
	w.log("讀到設定和使用次數", "")
	w.complete = true
	w.a.SetSettings(w.settings, walkSubUses, walkMerchantUses)
	w.a.RefreshEntryDefaults()
}

func (w *entryWalk) readItems() bool {
	key, ok := w.e.ItemsWanted()
	if ok {
		w.log("讀到常用品項", key.SubcategoryID)
		w.a.SetItemUsage(key, quickFillItems(key.SubcategoryID))
	}
	return ok
}

func walkRate(day rules.RateDay) (rules.Rate, error) {
	if day.Currency == "USD" {
		return 0, fmt.Errorf("取不到 %s 的匯率", day.Currency)
	}
	return rules.Rate(0.2) + rules.Rate(day.Date[len(day.Date)-1]-'0')/100, nil
}

func (w *entryWalk) readRate() bool {
	currency, date, ok := w.e.RateWanted()
	if ok {
		day := rules.RateDay{Currency: currency, Date: date}
		rate, err := walkRate(day)
		w.log("讀到市場匯率", day)
		w.a.EntryRateRead(currency, date, rate, err)
		w.rates[day] = true
	}
	return ok
}

func (w *entryWalk) readEverything() {
	if !w.complete {
		w.readAll()
	}
	for w.readItems() || w.readRate() {
	}
}

func (w *entryWalk) archiveSomething() {
	id := pick(w, []string{"cash", "esun", "taishin", "easycard", "cash-jpy", "lunch", "bus", "taxi"})
	s := w.settings
	s.PaymentAccounts, s.Subcategories = slices.Clone(s.PaymentAccounts), slices.Clone(s.Subcategories)
	for i := range s.PaymentAccounts {
		if s.PaymentAccounts[i].ID == id {
			s.PaymentAccounts[i].Archived = !s.PaymentAccounts[i].Archived
		}
	}
	for i := range s.Subcategories {
		if s.Subcategories[i].ID == id {
			s.Subcategories[i].Archived = !s.Subcategories[i].Archived
		}
	}
	w.settings = s
	w.log("封存或取消封存", id)
	w.readAny()
}

func (w *entryWalk) accountOf(id string) (rules.PaymentAccount, bool) {
	i := slices.IndexFunc(w.settings.PaymentAccounts, func(a rules.PaymentAccount) bool { return a.ID == id })
	if i < 0 {
		return rules.PaymentAccount{}, false
	}
	return w.settings.PaymentAccounts[i], true
}

func (w *entryWalk) offers(accountID string) bool {
	return slices.ContainsFunc(w.e.Accounts(), func(c screen.Choice) bool { return c.ID == accountID })
}

func (w *entryWalk) offersSubcategory(id string) bool {
	return slices.ContainsFunc(w.e.Subcategories(), func(c screen.Choice) bool { return c.ID == id })
}

func (w *entryWalk) payAccounts() []string {
	var out []string
	for _, a := range w.e.PayAccounts() {
		if a.Kind != rules.AccountInvestment {
			out = append(out, a.ID)
		} else if w.e.Kind.Peek() != rules.KindTransfer {
			w.failf("不是轉帳，付款帳戶卻列出投資帳戶 %q", a.ID)
		}
	}
	return out
}

func (w *entryWalk) chooseKind(k rules.Kind) {
	w.log("切換種類", k)
	if k == w.e.Kind.Peek() {
		w.e.ChooseKind(k)
		return
	}
	reselecting := w.held.account && w.e.AccountID.Peek() == ""
	w.e.ChooseKind(k)
	if w.e.Editing() {
		w.held.item, w.held.text, w.held.second = true, "", false
		return
	}
	w.held = heldFields{amount: w.held.amount, account: reselecting}
}

func (w *entryWalk) chooseSubcategory(id string) {
	w.log("選子類別", id)
	w.e.ChooseSubcategory(id)
	w.held.subcategory = true
	if w.held.picked != "" && id != w.held.pickedUnder {
		w.held.picked = ""
	}
	if got := w.e.SubcategoryID.Peek(); got != id {
		w.failf("選了子類別 %q，顯示 %q", id, got)
	}
}

func (w *entryWalk) chooseAccount(id string) {
	w.log("選付款帳戶", id)
	w.e.ChooseAccount(id)
	w.held.account, w.held.method = true, true
	if got := w.e.AccountID.Peek(); got != id {
		w.failf("選了付款帳戶 %q，顯示 %q", id, got)
	}
	a, _ := w.accountOf(id)
	if want := w.held.wanted; want != "" && w.e.Method.Peek() != rules.FitMethod(a.Kind, want) {
		w.failf("捷徑帶入的付款方式是 %s，選付款帳戶後變成 %s", want, w.e.Method.Peek())
	}
}

func (w *entryWalk) chooseMethod(method rules.PaymentMethod) {
	w.log("選付款方式", method)
	account := w.e.AccountID.Peek()
	w.e.ChooseMethod(method)
	w.held.account, w.held.method, w.held.wanted = true, true, ""
	if got := fieldsOf(w.e); got.method != method || got.account != account {
		w.failf("在 %q 選了付款方式 %s，顯示 %q 的 %s", account, method, got.account, got.method)
	}
}

func (w *entryWalk) chooseCurrency(code string) {
	w.log("選幣別", code)
	w.e.ChooseCurrency(code)
	w.held.currency = true
	if got := w.e.Amount.Currency.Peek(); got != code {
		w.failf("選了幣別 %s，顯示 %s", code, got)
	}
}

func (w *entryWalk) typeItem(text string, direct bool) {
	w.log("輸入品項", text)
	if direct {
		w.e.Item.Set(text)
		w.e.SyncTypedItem()
	} else if text == w.e.Item.Peek() {
		w.e.TypeItem(text)
		return
	} else {
		w.e.TypeItem(text)
	}
	w.held.item, w.held.text, w.held.picked = true, text, ""
	if got := w.e.Item.Peek(); got != text {
		w.failf("輸入品項 %q，顯示 %q", text, got)
	}
}

func (w *entryWalk) press(key screen.CalcKey) {
	w.log("按", key)
	if w.e.ActiveBox() == w.e.Second {
		w.held.second, w.held.account, w.held.method, w.held.waiting = true, true, true, false
	} else {
		w.held.amount = true
	}
	w.e.Press(key)
}

func (w *entryWalk) chooseToAccount(id string) {
	w.log("選轉入", id)
	w.e.ChooseToAccount(id)
}

func (w *entryWalk) chooseSecond(active bool) {
	w.log("選第 2 個金額", active)
	w.e.ChooseSecond(active)
}

func (w *entryWalk) shiftDate(days int) {
	w.log("移動交易日", days)
	w.e.ShiftDate(days)
}

func (w *entryWalk) userStep() {
	before := fieldsOf(w.e)
	switch n := w.rnd.IntN(20); {
	case n < 2:
		w.chooseKind(pick(w, w.e.Kinds()))
	case n < 5:
		if subs := w.e.Subcategories(); len(subs) > 0 && before.kind != rules.KindTransfer {
			w.chooseSubcategory(pick(w, subs).ID)
		}
	case n < 7:
		if accounts := w.payAccounts(); len(accounts) > 0 {
			w.chooseAccount(pick(w, accounts))
		}
	case n < 10:
		if methods := w.e.Methods(); len(methods) > 0 {
			w.chooseMethod(pick(w, methods))
		}
	case n < 12:
		if len(w.e.Currencies()) > 0 {
			w.chooseCurrency(pick(w, []string{"TWD", "JPY", "USD"}))
		}
	case n < 14:
		w.typeItem(pick(w, []string{"", "便當", "可頌", "招牌lunch"}), w.rnd.IntN(2) == 0)
	case n < 18:
		if w.rnd.IntN(3) == 0 && w.e.HasSecond() {
			w.chooseSecond(!w.e.SecondActive.Peek())
		}
		w.press(pick(w, []screen.CalcKey{"1", "5", "0", "00", screen.KeyClear, screen.KeyBack, screen.KeyPlus, screen.KeyEquals, screen.KeyDot}))
	case n < 19:
		w.shiftDate(w.rnd.IntN(5) - 2)
	default:
		if accounts := w.payAccounts(); len(accounts) > 0 && before.kind == rules.KindTransfer {
			w.chooseToAccount(pick(w, accounts))
		}
	}
	w.followSecond(before)
}

func (w *entryWalk) followSecond(before entryFields) {
	after := fieldsOf(w.e)
	switch {
	case !w.held.second:
	case after.hasSecond && after.secondCurrency == before.secondCurrency:
		w.held.waiting = false
	case !after.hasSecond && w.held.waiting:
	default:
		w.held.second, w.held.waiting = false, false
	}
}

func (w *entryWalk) chooseMerchant(id string) {
	w.log("選店家", id)
	w.e.ChooseMerchant(id)
	if id != "" && !w.e.Editing() && w.held.text == "" {
		w.held.item = false
	}
}

func (w *entryWalk) chooseItem(item string) {
	w.log("選常用品項", item)
	under, blank := w.e.SubcategoryID.Peek(), w.e.Amount.Blank()
	shown := w.e.Item.Peek()
	w.e.ChooseItem(item)
	switch {
	case item == "" && w.held.picked != "":
		w.held.picked = ""
	case item == "" && shown == "":
	case item == "" || w.e.Editing():
		w.held.item, w.held.text = true, item
	default:
		w.held.picked, w.held.pickedUnder = item, under
		w.held.amount = w.held.amount && !blank
	}
	if item != "" && w.e.Item.Peek() != item {
		w.failf("選了常用品項 %q，顯示 %q", item, w.e.Item.Peek())
	}
}

func (w *entryWalk) tapFrequentItem() {
	rows := w.e.FrequentItems()
	if len(rows) == 0 || w.e.Kind.Peek() == rules.KindTransfer {
		return
	}
	item := pick(w, rows).Item
	if item == w.e.Item.Peek() {
		item = ""
	}
	w.chooseItem(item)
}

func (w *entryWalk) canChooseMerchant() bool { return w.e.Kind.Peek() != rules.KindTransfer }

func (w *entryWalk) quickStep() {
	before := fieldsOf(w.e)
	switch n := w.rnd.IntN(12); {
	case n < 4:
		if w.canChooseMerchant() {
			w.chooseMerchant(pick(w, walkMerchants))
		}
	case n < 7:
		if w.held.picked != "" && w.rnd.IntN(3) == 0 {
			w.chooseItem("")
		} else {
			w.tapFrequentItem()
		}
	case n < 9:
		w.readItems()
	case n < 10:
		w.readRate()
	case n < 11:
		w.readAny()
	default:
		w.archiveSomething()
	}
	w.assertHeld(before)
}

func (w *entryWalk) assertHeld(before entryFields) {
	after := fieldsOf(w.e)
	if before.account != "" && !w.offers(before.account) {
		if after.account != "" || after.method != "" {
			w.failf("付款帳戶 %q 封存後，顯示 %q 的 %q", before.account, after.account, after.method)
		}
		w.held.account = true
		w.held.method = w.held.wanted != ""
		w.held.waiting = w.held.second
		before.account, before.method = "", ""
		before.hasSecond = after.hasSecond
	}
	if before.toAccount != "" && !w.offers(before.toAccount) {
		w.held.waiting = w.held.second
		before.toAccount, before.hasSecond = "", after.hasSecond
	}
	if w.held.picked != "" && !w.offersSubcategory(w.held.pickedUnder) {
		if after.subcategory != "" {
			w.failf("常用品項的子類別 %q 封存後，自動改用 %q", w.held.pickedUnder, after.subcategory)
		}
		w.held.picked, w.held.subcategory, before.subcategory = "", true, ""
	}
	h, want := w.held, after
	want.kind, want.date, want.toAccount = before.kind, before.date, before.toAccount
	if h.subcategory {
		want.subcategory = before.subcategory
	}
	if h.picked != "" {
		want.item = h.picked
	} else if h.item {
		want.item = h.text
	}
	if h.account {
		want.account = before.account
	}
	if h.account && h.method {
		want.method = before.method
	}
	if h.account || h.currency || h.amount && !before.blank {
		want.currency = before.currency
	}
	if h.amount {
		want.amount = before.amount
	}
	if h.second {
		want.second, want.secondCurrency = before.second, before.secondCurrency
	}
	if after != want {
		w.failf("改了已經決定的欄位，要 %+v", want)
	}
	if h.wanted != "" && after.kind == rules.KindExpense && after.account != "" {
		a, _ := w.accountOf(after.account)
		if after.method != rules.FitMethod(a.Kind, h.wanted) {
			w.failf("捷徑帶入的付款方式 %s 變成 %s", h.wanted, after.method)
		}
	}
}

func (w *entryWalk) assertLegal() {
	f := fieldsOf(w.e)
	if f.kind == rules.KindTransfer {
		if f.subcategory != "" || f.merchant != "" {
			w.failf("轉帳有子類別 %q 或店家 %q", f.subcategory, f.merchant)
		}
	} else {
		w.assertSubcategory(f)
	}
	if f.account == "" {
		if f.method != "" || f.hasSecond || w.e.SecondAmount() != "" {
			w.failf("沒有付款帳戶，卻有付款方式 %q 或第 2 個金額 %q", f.method, w.e.SecondAmount())
		}
		return
	}
	a, known := w.accountOf(f.account)
	if !known || !w.offers(a.ID) || a.Kind == rules.AccountInvestment {
		w.failf("付款帳戶 %q 不能選", f.account)
	}
	if !slices.Contains(rules.AllowedMethods(a.Kind), f.method) {
		w.failf("付款帳戶 %q 不能用付款方式 %q", f.account, f.method)
	}
	if !slices.Contains(rules.Currencies, f.currency) {
		w.failf("幣別 %q 不存在", f.currency)
	}
	var allowed rules.EntryAllowed
	var err error
	switch f.kind {
	case rules.KindTransfer:
		if f.currency != a.Currency {
			w.failf("從 %s 轉出的幣別是 %s", a.ID, f.currency)
		}
		to, ok := w.accountOf(f.toAccount)
		if !ok {
			break
		}
		if allowed, err = rules.TransferRule(a, to); err != nil {
			allowed = rules.EntryAllowed{}
		}
	case rules.KindIncome:
		allowed, err = rules.CategorizedRule(f.kind, a, "", f.currency)
	default:
		allowed, err = rules.CategorizedRule(f.kind, a, f.method, f.currency)
	}
	if err != nil && f.kind != rules.KindTransfer {
		w.failf("這樣的付款不能記：%v", err)
	}
	w.assertSecond(f, allowed)
}

func (w *entryWalk) assertSubcategory(f entryFields) {
	i := slices.IndexFunc(w.settings.Subcategories, func(x rules.Subcategory) bool { return x.ID == f.subcategory })
	if i < 0 {
		if f.subcategory != "" || !w.e.Editing() && !w.held.subcategory {
			w.failf("子類別 %q 不存在", f.subcategory)
		}
		return
	}
	sub := w.settings.Subcategories[i]
	if sub.Kind != f.kind || sub.CategoryID != f.category {
		w.failf("%s頁的子類別 %q 屬於 %s 的 %q，主類別卻是 %q", f.kind, sub.ID, sub.Kind, sub.CategoryID, f.category)
	}
	if (sub.Archived || sub.IsSystem) && !w.held.subcategory {
		w.failf("自動帶入了不能選的子類別 %q", sub.ID)
	}
}

func (w *entryWalk) assertSecond(f entryFields, allowed rules.EntryAllowed) {
	if f.hasSecond != (allowed.Second != nil) {
		w.failf("有第 2 個金額是 %v，規則是 %+v", f.hasSecond, allowed)
	}
	if allowed.Second == nil {
		if w.e.SecondActive.Peek() || w.e.SecondAmount() != "" {
			w.failf("不該有第 2 個金額，卻是 %q", w.e.SecondAmount())
		}
		return
	}
	if f.secondCurrency != allowed.Second.Currency {
		w.failf("第 2 個金額的幣別 %q，要 %q", f.secondCurrency, allowed.Second.Currency)
	}
	if w.held.second {
		return
	}
	want := ""
	day := rules.RateDay{Currency: f.currency, Date: f.date}
	if rate, err := walkRate(day); allowed.Mode == rules.ModePaid && w.rates[day] && err == nil {
		shown, err := strconv.ParseFloat(strings.ReplaceAll(f.amount, ",", ""), 64)
		if err != nil {
			w.failf("金額 %q 不是數字", f.amount)
		}
		if paid := rules.MulRate(int64(math.Round(shown*rules.AmountScale)), rate); paid != 0 {
			want = "實際扣款 NT$" + strings.TrimPrefix(screen.FormatAmount(paid, rules.HomeCurrency), screen.CurrencySymbol(rules.HomeCurrency))
		}
	}
	if got := w.e.SecondAmount(); got != want {
		w.failf("沒有輸入的實際扣款 %q，要 %q", got, want)
	}
}

func recordedTransactions(t *testing.T) []rules.TransactionRow {
	t.Helper()
	return []rules.TransactionRow{
		stored(t, "支出", expense(func(e *rules.Expense) { e.MerchantID = "bakery" })),
		stored(t, "日圓電子支付", expense(func(e *rules.Expense) {
			e.Currency, e.Amount, e.HomeAmount, e.Item = "JPY", 1_000_000, 210_000, "午餐"
		})),
		stored(t, "已封存", expense(func(e *rules.Expense) {
			e.SubcategoryID, e.PaymentAccountID, e.PaymentMethod = "gone", "old", rules.MethodCard
		})),
		stored(t, "收入", rules.Income{Date: "2026-11-05", Item: "薪水", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 48_000_000, Currency: "TWD"}),
		stored(t, "兌換", transfer(func(e *rules.Transfer) { e.ToAccountID, e.ToAmount = "cash-jpy", 23_000_000 })),
	}
}

func (w *entryWalk) wander(steps int) {
	for range steps {
		if w.rnd.IntN(5) < 2 {
			w.userStep()
		} else {
			w.quickStep()
		}
		w.assertLegal()
	}
}

func (w *entryWalk) notes() [2]string {
	used := walkMerchants[1:7]
	id := w.trial % len(used)
	return [2]string{w.e.MerchantNote(used[id]), w.e.MerchantNote(used[(id+1)%len(used)])}
}

func (w *entryWalk) touch(touched *heldFields) {
	switch w.rnd.IntN(6) {
	case 0:
		w.chooseSecond(false)
		w.press(pick(w, []screen.CalcKey{"1", "5", screen.KeyClear}))
		touched.amount, touched.second = true, true
	case 1:
		w.typeItem(pick(w, []string{"便當", "飯糰"}), w.rnd.IntN(2) == 0)
		touched.item = true
	case 2:
		if methods := w.e.Methods(); len(methods) > 0 {
			w.chooseMethod(pick(w, methods))
			touched.account, touched.second = true, true
		}
	case 3:
		if accounts := w.payAccounts(); len(accounts) > 0 {
			w.chooseAccount(pick(w, accounts))
			touched.account, touched.second = true, true
		}
	case 4:
		if len(w.e.Currencies()) > 0 {
			w.chooseCurrency(pick(w, []string{"TWD", "JPY"}))
			touched.account, touched.second = true, true
		}
	case 5:
		if subs := w.e.Subcategories(); len(subs) > 0 {
			touched.subcategory = true
			w.chooseSubcategory(pick(w, subs).ID)
		}
	}
}

func (w *entryWalk) leaveQuickFills() {
	leave := []func(){
		func() { w.chooseMerchant("") },
		func() {
			if w.held.picked != "" {
				w.chooseItem("")
			}
		},
	}
	w.rnd.Shuffle(len(leave), func(i, j int) { leave[i], leave[j] = leave[j], leave[i] })
	for _, act := range leave {
		act()
	}
	w.readEverything()
}

func TestLeavingEveryQuickFillRestoresEachUntouchedFieldOnAnyWalk(t *testing.T) {
	for trial := range walkTrials / walkRounds {
		w := newWalk(t, 0xB, trial)
		w.openAny(nil)
		w.wander(w.rnd.IntN(4))
		if !w.canChooseMerchant() {
			w.chooseKind(pick(w, []rules.Kind{rules.KindExpense, rules.KindIncome}))
		}
		w.leaveQuickFills()
		for range walkRounds {
			w.assertRestores()
		}
	}
}

func (w *entryWalk) assertRestores() {
	before, notes := fieldsOf(w.e), w.notes()
	w.log("——", "從這裡開始帶入")
	var touched heldFields
	touches := w.rnd.IntN(3) - 1
	for range 1 + w.rnd.IntN(4) {
		switch w.rnd.IntN(7) {
		case 0, 1, 2:
			w.chooseMerchant(pick(w, walkMerchants))
		case 3, 4:
			w.readItems()
			w.tapPickedOnly()
		case 5:
			w.readAny()
		default:
			if touches > 0 {
				w.touch(&touched)
				touches--
			}
		}
		w.assertLegal()
	}
	w.leaveQuickFills()
	w.assertLegal()
	after := fieldsOf(w.e)
	want := before
	if touched.subcategory {
		want.category, want.subcategory = after.category, after.subcategory
	}
	if touched.item {
		want.item = after.item
	}
	if touched.account {
		want.account, want.method, want.currency = after.account, after.method, after.currency
	}
	if touched.amount {
		want.amount, want.dim, want.blank = after.amount, after.dim, after.blank
		if after.currency != before.currency {
			want.account, want.method, want.currency = after.account, after.method, after.currency
		}
	}
	if touched.second {
		want.hasSecond, want.second, want.secondCurrency = after.hasSecond, after.second, after.secondCurrency
	}
	if after != want {
		w.failf("取消帶入後沒有還原，要 %+v", want)
	}
	if got := w.notes(); touched == (heldFields{}) && got != notes {
		w.failf("取消帶入後，店家的說明是 %q，原本是 %q", got, notes)
	}
}

func (w *entryWalk) tapPickedOnly() {
	rows := w.e.FrequentItems()
	if len(rows) == 0 {
		return
	}
	if item := pick(w, rows).Item; item != w.e.Item.Peek() {
		w.chooseItem(item)
	} else if w.held.picked != "" {
		w.chooseItem("")
	}
}

type arrivalPlan struct {
	prefs    screen.Preferences
	shortcut string
	acts     []func(w *entryWalk)
}

func planArrivals(w *entryWalk) arrivalPlan {
	p := arrivalPlan{prefs: pick(w, walkPreferences)}
	if w.rnd.IntN(3) == 0 {
		p.shortcut = pick(w, walkShortcuts)
	}
	kind, picked := rules.KindExpense, false
	if strings.Contains(p.shortcut, "kind=income") {
		kind = rules.KindIncome
	}
	add := func(act func(w *entryWalk)) { p.acts = append(p.acts, act) }
	subcategory := func() string {
		if kind == rules.KindIncome {
			return pick(w, []string{"salary", "family"})
		}
		return pick(w, []string{"lunch", "dinner", "bus", "misc"})
	}
	for range 1 + w.rnd.IntN(5) {
		switch n := w.rnd.IntN(12); {
		case n == 0:
			next := pick(w, []rules.Kind{rules.KindExpense, rules.KindIncome, rules.KindTransfer})
			picked = picked && next == kind
			kind = next
			add(func(w *entryWalk) { w.chooseKind(next) })
		case n < 4 && kind != rules.KindTransfer:
			id := pick(w, walkMerchants)
			add(func(w *entryWalk) { w.chooseMerchant(id) })
		case n < 6 && kind != rules.KindTransfer:
			id := subcategory()
			item := pick(w, quickFillItems(id).Items[:4]).Item
			picked = true
			add(func(w *entryWalk) { w.chooseSubcategory(id); w.chooseItem(item) })
		case n == 6 && picked:
			picked = false
			add(func(w *entryWalk) { w.chooseItem("") })
		case n == 7:
			text := pick(w, []string{"便當", "飯糰"})
			picked = false
			add(func(w *entryWalk) { w.typeItem(text, true) })
		case n == 8:
			key := pick(w, []screen.CalcKey{"5", "00", screen.KeyClear})
			add(func(w *entryWalk) { w.readEverything(); w.chooseSecond(false); w.press(key) })
		case n == 9:
			days := w.rnd.IntN(3) - 1
			add(func(w *entryWalk) { w.shiftDate(days) })
		case kind == rules.KindTransfer:
			to := pick(w, []string{"esun", "cash-jpy"})
			add(func(w *entryWalk) { w.chooseAccount("taishin"); w.chooseToAccount(to) })
		case kind == rules.KindIncome:
			account := pick(w, []string{"cash", "esun", "jpy-bank"})
			add(func(w *entryWalk) { w.chooseAccount(account) })
		default:
			account, method := pick(w, []string{"esun", "taishin"}), pick(w, []rules.PaymentMethod{rules.MethodCard, rules.MethodEPay})
			currency, typesSecond := pick(w, []string{"TWD", "JPY"}), w.rnd.IntN(3) == 0
			add(func(w *entryWalk) {
				w.chooseAccount(account)
				w.chooseMethod(method)
				w.chooseCurrency(currency)
				if typesSecond && w.e.HasSecond() {
					w.chooseSecond(true)
					w.press("7")
				}
			})
		}
	}
	return p
}

type arrivalResult struct {
	fields               entryFields
	notes                [2]string
	items, paid, convert string
}

func (w *entryWalk) play(p arrivalPlan) arrivalResult {
	w.openNew(p.prefs, p.shortcut)
	w.readAny()
	for _, act := range p.acts {
		if w.rnd.IntN(2) == 0 {
			w.arrive()
		}
		act(w)
	}
	for range w.rnd.IntN(2) {
		w.arrive()
	}
	w.readEverything()
	f := fieldsOf(w.e)
	if f.kind != rules.KindExpense {
		f.method = ""
	}
	if f.kind == rules.KindTransfer {
		f.category = ""
	}
	var items strings.Builder
	for _, row := range w.e.FrequentItems() {
		items.WriteString(row.Item + " " + row.Detail + "\n")
	}
	return arrivalResult{f, w.notes(), items.String(), w.e.SecondAmount(), w.e.Converted()}
}

func (w *entryWalk) arrive() {
	switch w.rnd.IntN(5) {
	case 0:
		w.readBase()
	case 1:
		w.readAll()
	case 2:
		w.readRate()
	default:
		w.readItems()
	}
}

func TestTheOrderOfReadsNeverChangesTheResultOnAnyWalk(t *testing.T) {
	for trial := range walkTrials / walkRounds {
		first := newWalk(t, 0xC, trial)
		plan := planArrivals(first)
		want := first.play(plan)
		first.assertLegal()
		for round := range walkRounds {
			next := newWalk(t, uint64(0xC0+round), trial)
			got := next.play(plan)
			next.assertLegal()
			if got != want {
				next.steps = slices.Concat(first.steps, []walkStep{{"——", "另一種順序"}}, next.steps)
				next.failf("另一種讀取順序的結果不同\n先前 %+v\n現在 %+v", want, got)
			}
		}
	}
}

func (w *entryWalk) usableLast(id string) bool {
	last := walkMerchantUses.MerchantLast[id]
	sub := slices.IndexFunc(w.settings.Subcategories, func(s rules.Subcategory) bool { return s.ID == last.SubcategoryID })
	kind := w.e.Kind.Peek()
	if sub < 0 || !w.complete || w.e.Editing() || w.settings.Subcategories[sub].Kind != kind {
		return false
	}
	a, _ := w.accountOf(last.PaymentAccountID)
	payable := a.ID != "" && !a.Archived && a.Kind != rules.AccountInvestment
	return last.Item != "" || payable || !w.settings.Subcategories[sub].Archived
}

func (w *entryWalk) assertNoteTellsTheChoice(id string) {
	untouched, note := fieldsOf(w.e), w.e.MerchantNote(id)
	w.log("看店家的說明", id+" "+note)
	if after := fieldsOf(w.e); after != untouched {
		w.failf("看說明改了畫面，原本是 %+v", untouched)
	}
	if usable := w.usableLast(id); usable != (note != "") {
		w.failf("有可以帶入的欄位是 %v，說明卻是 %q", usable, note)
	}
	w.chooseMerchant("")
	base := fieldsOf(w.e)
	if got := w.e.MerchantNote(id); got != note {
		w.failf("不填店家後，說明從 %q 變成 %q", note, got)
	}
	w.chooseMerchant(id)
	filled := fieldsOf(w.e)
	if got := w.e.MerchantNote(id); got != note {
		w.failf("選了店家後，說明從 %q 變成 %q", note, got)
	}
	var named []string
	if list, ok := strings.CutPrefix(note, "帶入："); ok {
		named = strings.Split(list, "・")
	}
	last, account := walkMerchantUses.MerchantLast[id], rules.PaymentAccount{}
	if a, ok := w.accountOf(filled.account); ok {
		account = a
	}
	subcategory := w.e.SubcategoryName()
	method := ""
	if filled.kind == rules.KindExpense && len(rules.AllowedMethods(account.Kind)) > 1 {
		method = filled.method.Label()
	}
	for _, part := range named {
		if !slices.Contains([]string{subcategory, account.Name, method, filled.item}, part) {
			w.failf("說明 %q 寫了 %q，畫面上沒有", note, part)
		}
	}
	names := func(p string) bool { return slices.Contains(named, p) }
	for _, f := range []struct {
		name    string
		changed bool
		shown   string
	}{
		{"子類別", filled.subcategory != base.subcategory, subcategory},
		{"付款帳戶", filled.account != base.account, account.Name},
		{"付款方式", filled.method != base.method && method != "" && w.held.wanted == "", method},
		{"品項", filled.item != base.item, filled.item},
	} {
		if f.changed && !names(f.shown) {
			w.failf("選店家帶入了%s %q，說明 %q 沒有寫", f.name, f.shown, note)
		}
	}
	if account.Name != "" && names(account.Name) {
		if filled.account != last.PaymentAccountID {
			w.failf("說明 %q 寫了付款帳戶，卻不是上次的 %q", note, last.PaymentAccountID)
		}
		if h := w.held; h.account || h.wanted != "" && filled.kind == rules.KindExpense && !slices.Contains(rules.AllowedMethods(account.Kind), h.wanted) {
			w.failf("說明 %q 寫了不該帶入的付款帳戶", note)
		}
	}
	if w.held.subcategory && names(subcategory) && filled.item != subcategory {
		w.failf("說明 %q 寫了已經選過的子類別", note)
	}
}

func TestQuickFillKeepsDecidedFieldsAndTellsWhatItFillsOnAnyWalk(t *testing.T) {
	recorded := recordedTransactions(t)
	for trial := range walkTrials {
		w := newWalk(t, 0xA, trial)
		w.openAny(recorded)
		w.assertLegal()
		w.wander(walkSteps)
		if !w.canChooseMerchant() {
			if note := w.e.MerchantNote(pick(w, walkMerchants)); note != "" {
				w.failf("轉帳時店家的說明 %q，要空的", note)
			}
			w.chooseKind(w.e.Kinds()[0])
		}
		if w.canChooseMerchant() {
			w.assertNoteTellsTheChoice(pick(w, walkMerchants[1:]))
		}
		w.assertLegal()
	}
}
