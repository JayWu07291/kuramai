package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func esunEPayLast() screen.Preferences {
	return screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}}
}

func globalLast(account string, method rules.PaymentMethod) rules.ItemUsage {
	return rules.ItemUsage{LastPayment: rules.LastPayments{Expense: &rules.LastPayment{PaymentAccountID: account, PaymentMethod: method}}}
}

func settingsWithAccounts(ids ...string) rules.Settings {
	s := quickFillSettings()
	s.PaymentAccounts = slices.DeleteFunc(slices.Clone(s.PaymentAccounts), func(a rules.PaymentAccount) bool { return !slices.Contains(ids, a.ID) })
	return s
}

func assertMoney(t *testing.T, e *screen.Entry, account, amount, currency string) {
	t.Helper()
	if e.AccountID.Get() != account || e.Amount.Display() != amount || e.Amount.Currency.Get() != currency {
		t.Errorf("付款帳戶 %q 的 %s %s，要 %q 的 %s %s", e.AccountID.Get(), e.Amount.Display(), e.Amount.Currency.Get(), account, amount, currency)
	}
}

func assertSavedMoney(t *testing.T, a *screen.App, amount int64, currency string) {
	t.Helper()
	if got := savedEntry(t, a).(rules.Expense); got.Amount != amount || got.Currency != currency {
		t.Errorf("記下 %d %s，要 %d %s", got.Amount, got.Currency, amount, currency)
	}
}

func TestAChosenCurrencySurvivesTheHiddenDefaultAccountBeingArchived(t *testing.T) {
	a, e := quickFillEntry(t, esunEPayLast(), "")
	e.ChooseCurrency("JPY")
	e.ChooseMerchant("drugstore")
	readQuickFill(a, archivedIn(quickFillSettings(), "esun"))
	e.ChooseMerchant("")
	if got := e.Amount.Currency.Get(); got != "JPY" {
		t.Errorf("幣別 %s、付款帳戶 %q，要留住選過的 JPY", got, e.AccountID.Get())
	}
}

func TestATypedAmountKeepsItsCurrencyWhenAMerchantUsedAnotherOne(t *testing.T) {
	a, e := quickFillEntry(t, cashLast(), "")
	press(e, "1", "6", "0")
	if got := e.MerchantNote("izakaya"); got != "帶入：晚餐・烤雞串" {
		t.Errorf("說明 %q，要不寫日圓現金", got)
	}
	e.ChooseMerchant("izakaya")
	assertShown(t, e, shownFields{"dinner", "izakaya", "烤雞串", "cash", "TWD", "160", rules.MethodCash})
	assertSavedMoney(t, a, 160_000, "TWD")
}

func TestATypedAmountKeepsItsCurrencyWhenTheDefaultAccountArrivesLate(t *testing.T) {
	yenLast := screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash-jpy", PaymentMethod: rules.MethodCash}}
	for name, tc := range map[string]struct {
		prefs    screen.Preferences
		accounts []string
		read     func(a *screen.App)
	}{
		"全域上次使用": {screen.Preferences{}, []string{"cash", "cash-jpy"}, func(a *screen.App) {
			key, _ := a.EntryState.Entry.Get().ItemsWanted()
			a.SetItemUsage(key, globalLast("cash-jpy", rules.MethodCash))
		}},
		"這台上次使用": {yenLast, []string{"cash"}, func(a *screen.App) { useSettings(a, settingsWithAccounts("cash", "cash-jpy")) }},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(tc.prefs)
			a.OpenEntry(today)
			useSettings(a, settingsWithAccounts(tc.accounts...))
			press(a.EntryState.Entry.Get(), "1", "6", "0")
			tc.read(a)
			assertMoney(t, a.EntryState.Entry.Get(), "cash", "160", "TWD")
			assertSavedMoney(t, a, 160_000, "TWD")
		})
	}
}

func TestATypedAmountKeepsItsCurrencyAfterAFrequentItemIsLeft(t *testing.T) {
	a, e := quickFillEntry(t, cashLast(), "")
	e.ChooseMerchant("izakaya")
	readItemsShown(a)
	e.ChooseItem("招牌dinner")
	press(e, "9", "0")
	e.ChooseItem("")
	assertMoney(t, e, "cash", "90", "TWD")
	assertSavedMoney(t, a, 90_000, "TWD")
}

func TestATypedForeignAmountKeepsItsCurrencyAfterTheMerchantIsLeft(t *testing.T) {
	a, e := quickFillEntry(t, cashLast(), "")
	e.ChooseMerchant("izakaya")
	press(e, "9", "0")
	e.ChooseMerchant("")
	assertMoney(t, e, "esun", "90", "JPY")
	assertSavedMoney(t, a, 90_000, "JPY")
}

func TestATypedAmountWithNoAccountForItsCurrencyAsksForAnAccount(t *testing.T) {
	_, e := quickFillEntry(t, esunEPayLast(), "")
	e.ChooseCurrency("USD")
	press(e, "4", "2")
	e.ChooseKind(rules.KindTransfer)
	assertMoney(t, e, "", "42", "USD")
	e.ChooseAccount("esun")
	assertMoney(t, e, "esun", "42", "TWD")
}

func TestClearingATypedAmountFreesOnlyTheCurrencyItHeld(t *testing.T) {
	t.Run("沒有選過幣別", func(t *testing.T) {
		_, e := quickFillEntry(t, cashLast(), "")
		press(e, "1", "6", "0")
		e.ChooseMerchant("izakaya")
		press(e, screen.KeyClear)
		assertMoney(t, e, "cash-jpy", "0", "JPY")
	})
	t.Run("選過幣別", func(t *testing.T) {
		_, e := quickFillEntry(t, esunEPayLast(), "")
		e.ChooseCurrency("USD")
		press(e, "1", "6", "0")
		e.ChooseMerchant("izakaya")
		press(e, screen.KeyClear)
		assertMoney(t, e, "esun", "0", "USD")
	})
}

func TestChoosingAnAccountOrCurrencyMovesATypedAmountToIt(t *testing.T) {
	_, e := quickFillEntry(t, cashLast(), "")
	press(e, "9", "0")
	e.ChooseAccount("jpy-bank")
	assertMoney(t, e, "jpy-bank", "90", "JPY")
	e.ChooseAccount("esun")
	assertMoney(t, e, "esun", "90", "JPY")
	e.ChooseCurrency("USD")
	e.ChooseMerchant("ramen")
	assertMoney(t, e, "esun", "90", "USD")
}

func TestALateShortcutAccountNeverChangesTheCurrencyTheUserDecided(t *testing.T) {
	for name, tc := range map[string]struct {
		query            string
		act              func(e *screen.Entry)
		account, showing string
		amount           string
	}{
		"選了美元再輸入":   {"account=cash-jpy", func(e *screen.Entry) { e.ChooseCurrency("USD"); press(e, "4", "2") }, "esun", "USD", "42"},
		"只輸入金額":     {"account=cash-jpy", func(e *screen.Entry) { press(e, "4", "2") }, "esun", "TWD", "42"},
		"捷徑金額選了美元":  {"amount=120&account=cash-jpy", func(e *screen.Entry) { e.ChooseCurrency("USD") }, "esun", "USD", "120"},
		"捷徑金額沒有選幣別": {"amount=120&account=cash-jpy", func(*screen.Entry) {}, "cash-jpy", "JPY", "120"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			a.OpenShortcut("kuramai://new?"+tc.query, today)
			useSettings(a, settingsWithAccounts("esun"))
			e := a.EntryState.Entry.Get()
			tc.act(e)
			useSettings(a, settingsWithAccounts("esun", "cash-jpy"))
			assertMoney(t, e, tc.account, tc.amount, tc.showing)
		})
	}
}

func TestAShortcutAmountKeepsItsCurrencyWhenAMerchantUsedAnotherOne(t *testing.T) {
	_, e := quickFillEntry(t, cashLast(), "amount=120")
	e.ChooseMerchant("izakaya")
	assertMoney(t, e, "cash", "120", "TWD")
}

func assertNothingFromTheBakery(t *testing.T, e *screen.Entry) {
	t.Helper()
	if got := e.MerchantNote("bakery"); got != "" {
		t.Errorf("說明 %q，讀到這個版本的交易前要空的", got)
	}
	assertShown(t, e, shownFields{"breakfast", "bakery", "", "cash", "TWD", "9", rules.MethodCash})
}

func TestAMerchantChosenBeforeTheOverviewNeverSavesItsDeletedTransaction(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	a.SetSettingsBase(entrySettings())
	a.RefreshEntryDefaults()
	e := a.EntryState.Entry.Get()
	e.Press("9")
	e.ChooseMerchant("bakery")
	assertNothingFromTheBakery(t, e)
	got := savedEntry(t, a).(rules.Expense)
	if got.Item != "" || got.SubcategoryID != "breakfast" || got.PaymentAccountID != "cash" {
		t.Errorf("記下 %+v，要沒有刪除的可頌、公車和玉山", got)
	}
}

func TestAMerchantChosenAfterTheLedgerMovedOnWaitsForItsOverview(t *testing.T) {
	a := newApp(screen.Preferences{})
	changeLedger(t, a, at(7, 1, 1))
	a.OpenEntry(today)
	useSettings(a, entrySettings())
	e := a.EntryState.Entry.Get()
	e.Press("9")
	changeLedger(t, a, at(7, 1, 2))
	a.SetSettingsBase(entrySettings())
	a.RefreshEntryDefaults()
	e.ChooseMerchant("bakery")
	assertNothingFromTheBakery(t, e)
	a.ApplySettings(entrySettings(), rules.Uses{}, rules.MerchantTagUses{MerchantLast: map[string]rules.Prefill{}})
	assertNothingFromTheBakery(t, e)
}

var lunchArchives = map[string]func(s *rules.Settings){
	"封存子類別": func(s *rules.Settings) { *s = archivedIn(*s, "lunch") },
	"封存主類別": func(s *rules.Settings) {
		s.Categories = slices.Clone(s.Categories)
		s.Categories[0].Archived = true
	},
}

func lunchMerchantSettings() rules.Settings {
	s := entrySettings()
	s.Merchants[1].Last = rules.Prefill{SubcategoryID: "lunch", PaymentAccountID: "cash"}
	return s
}

func archivedLunchEntry(t *testing.T, archive func(s *rules.Settings)) (*screen.App, *screen.Entry) {
	t.Helper()
	s := lunchMerchantSettings()
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	useSettings(a, s)
	e := a.EntryState.Entry.Get()
	e.ChooseMerchant("dintaifung")
	key, _ := e.ItemsWanted()
	a.SetItemUsage(key, sampleLunchUsage())
	e.ChooseItem("牛肉麵")
	assertShown(t, e, shownFields{"lunch", "dintaifung", "牛肉麵", "esun", "TWD", "160", rules.MethodCard})
	archive(&s)
	useSettings(a, s)
	return a, e
}

func TestAFrequentItemWhoseSubcategoryIsArchivedIsNeverSavedUnderAnother(t *testing.T) {
	for name, archive := range lunchArchives {
		t.Run(name, func(t *testing.T) {
			a, e := archivedLunchEntry(t, archive)
			if e.SubcategoryID.Get() != "" || e.Item.Get() != "" || e.Amount.Display() != "0" {
				t.Errorf("封存後子類別 %q 品項 %q 金額 %q，要清掉並重選", e.SubcategoryID.Get(), e.Item.Get(), e.Amount.Display())
			}
			if _, ok := a.EntrySave(noon(), noSave); ok {
				t.Error("沒有重選子類別就儲存")
			}
			e.ChooseMerchant("bakery")
			if got := e.SubcategoryID.Get(); got != "" {
				t.Errorf("沒有重選，卻由別的店家帶入子類別 %q", got)
			}
			e.ChooseMerchant("")
			e.ChooseSubcategory("taxi")
			if got := savedEntry(t, a).(rules.Expense); got.SubcategoryID != "taxi" || got.Item != "" || got.Amount != 0 {
				t.Errorf("重選後記下 %+v，要沒有牛肉麵和 160", got)
			}
		})
	}
}

func TestArchivingTheTappedSubcategoryOfAFrequentItemAsksToChooseAgain(t *testing.T) {
	tapLunch := func(e *screen.Entry) { e.ChooseSubcategory("lunch") }
	tapBeef := func(e *screen.Entry) { e.ChooseItem("牛肉麵") }
	for order, acts := range map[string][]func(e *screen.Entry){
		"先點子類別":  {tapLunch, tapBeef},
		"先點常用品項": {tapBeef, tapLunch},
	} {
		for how, archive := range lunchArchives {
			for typed, want := range map[string]struct {
				keys   []screen.CalcKey
				amount string
				saved  int64
			}{"沒有輸入金額": {nil, "0", 0}, "輸入過金額": {[]screen.CalcKey{"9", "0"}, "90", 90_000}} {
				t.Run(order+"・"+how+"・"+typed, func(t *testing.T) {
					s := lunchMerchantSettings()
					a := newApp(cashLast())
					a.OpenEntry(today)
					a.ApplySettings(s, usesOf("lunch", 9), recordedUses(s))
					e := a.EntryState.Entry.Get()
					key, _ := e.ItemsWanted()
					a.SetItemUsage(key, sampleLunchUsage())
					for _, act := range acts {
						act(e)
					}
					assertShown(t, e, shownFields{"lunch", "", "牛肉麵", "esun", "TWD", "160", rules.MethodCard})
					press(e, want.keys...)

					archived := s
					archive(&archived)
					useSettings(a, archived)
					left := shownFields{"", "", "", "cash", "TWD", want.amount, rules.MethodCash}
					assertShown(t, e, left)
					if _, ok := a.EntrySave(noon(), noSave); ok {
						t.Error("沒有重選子類別就儲存")
					}
					useSettings(a, s)
					assertShown(t, e, left)
					e.ChooseSubcategory("lunch")
					if got := savedEntry(t, a).(rules.Expense); got.SubcategoryID != "lunch" || got.Item != "" || got.PaymentAccountID != "cash" || got.Amount != want.saved {
						t.Errorf("重選後記下 %+v，要午餐、沒有牛肉麵、現金和 %d", got, want.saved)
					}
				})
			}
		}
	}
}

func TestAnArchivedTappedSubcategoryOffersNoFrequentItems(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	if len(e.FrequentItems()) == 0 {
		t.Fatal("封存前沒有常用品項")
	}
	useSettings(a, archivedIn(entrySettings(), "lunch"))
	if got := e.FrequentItems(); len(got) != 0 {
		t.Errorf("子類別封存後還列出常用品項 %+v", got)
	}
}

func TestAMerchantOfAnotherAccountKeepsTheMethodOfALockedAccount(t *testing.T) {
	a, e := quickFillEntry(t, esunEPayLast(), "amount=160&item=%E6%8B%89%E9%BA%B5&account=esun")
	e.ChooseSubcategory("lunch")
	if got := e.MerchantNote("ramen"); got != "保留已選欄位" {
		t.Errorf("說明 %q，要保留已選欄位", got)
	}
	e.ChooseMerchant("ramen")
	assertShown(t, e, shownFields{"lunch", "ramen", "拉麵", "esun", "TWD", "160", rules.MethodEPay})
	if got := savedEntry(t, a).(rules.Expense); got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("記下 %s %s，要 esun epay", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestAMerchantOfTheLockedAccountFillsItsOpenMethod(t *testing.T) {
	last := screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard}}
	_, e := quickFillEntry(t, last, "account=esun")
	if got := e.MerchantNote("bakery"); got != "帶入：公車・電子支付・可頌" {
		t.Errorf("說明 %q", got)
	}
	e.ChooseMerchant("bakery")
	assertShown(t, e, shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay})
}

func TestChoosingACurrencyKeepsTheAccountShownForATypedAmount(t *testing.T) {
	_, e := quickFillEntry(t, cashLast(), "")
	e.ChooseMerchant("izakaya")
	press(e, "9", "0")
	e.ChooseMerchant("")
	e.ChooseCurrency("TWD")
	assertMoney(t, e, "esun", "90", "TWD")
}

func TestChoosingACurrencyLeavesTheMethodOfAShortcutAccountOpen(t *testing.T) {
	_, e := quickFillEntry(t, cashLast(), "account=esun")
	e.ChooseCurrency("JPY")
	e.ChooseMerchant("bakery")
	assertShown(t, e, shownFields{"bus", "bakery", "可頌", "esun", "JPY", "0", rules.MethodEPay})
}

func replaceStore(a *screen.App) {
	a.RetireStore(ledgerNow.StoreID)
	a.DropReplacedStore(8)
}

func TestReplacingAStoreForgetsAMerchantHiddenByAFrequentItem(t *testing.T) {
	a := newApp(cashLast())
	changeLedger(t, a, ledgerNow)
	a.OpenEntry(today)
	readQuickFill(a, quickFillSettings())
	e := a.EntryState.Entry.Get()
	e.ChooseMerchant("izakaya")
	readItemsShown(a)
	e.ChooseItem("招牌dinner")
	shown := shownFields{"dinner", "izakaya", "招牌dinner", "esun", "TWD", "160", rules.MethodRemit}
	assertShown(t, e, shown)

	replaceStore(a)
	assertShown(t, e, shown)
	changeLedger(t, a, at(8, 1, 1))
	a.ApplySettings(quickFillSettings(), usesOf("lunch", 9), rules.MerchantTagUses{MerchantLast: map[string]rules.Prefill{}})
	assertShown(t, e, shown)
	e.ChooseItem("")
	assertShown(t, e, shownFields{"lunch", "izakaya", "", "cash", "TWD", "0", rules.MethodCash})
}

func entryAtLedger(t *testing.T) (*screen.App, *screen.Entry) {
	t.Helper()
	a := newApp(cashLast())
	changeLedger(t, a, ledgerNow)
	a.OpenEntry(today)
	readQuickFill(a, quickFillSettings())
	readItemsShown(a)
	return a, a.EntryState.Entry.Get()
}

func readLast(a *screen.App, last map[string]rules.Prefill) {
	a.ApplySettings(quickFillSettings(), usesOf("lunch", 9), rules.MerchantTagUses{MerchantLast: last})
}

func TestALedgerChangeForgetsWhatAFrequentItemHidOfAMerchant(t *testing.T) {
	for name, tc := range map[string]struct {
		last map[string]rules.Prefill
		want shownFields
	}{
		"交易刪了": {map[string]rules.Prefill{}, shownFields{"lunch", "bakery", "", "cash", "TWD", "0", rules.MethodCash}},
		"改成較早的交易": {
			map[string]rules.Prefill{"bakery": {SubcategoryID: "dinner", PaymentAccountID: "taishin", PaymentMethod: rules.MethodCard, Item: "吐司"}},
			shownFields{"dinner", "bakery", "吐司", "taishin", "TWD", "0", rules.MethodCard},
		},
	} {
		t.Run(name, func(t *testing.T) {
			eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
				waiting := shownFields{"lunch", "bakery", "", "cash", "TWD", "0", rules.MethodCash}
				hidden := shownFields{"lunch", "bakery", "招牌lunch", "esun", "TWD", "160", rules.MethodRemit}
				pick := func(t *testing.T) (*screen.App, *screen.Entry) {
					a, e := entryAtLedger(t)
					e.ChooseItem("招牌lunch")
					e.ChooseMerchant("bakery")
					changeLedger(t, a, next)
					assertShown(t, e, hidden)
					return a, e
				}
				t.Run("讀完再取消", func(t *testing.T) {
					a, e := pick(t)
					readLast(a, tc.last)
					assertShown(t, e, hidden)
					e.ChooseItem("")
					assertShown(t, e, tc.want)
				})
				t.Run("取消後才讀到", func(t *testing.T) {
					a, e := pick(t)
					e.ChooseItem("")
					assertShown(t, e, waiting)
					readLast(a, tc.last)
					assertShown(t, e, tc.want)
				})
			})
		})
	}
}

func TestALedgerChangeKeepsWhatAMerchantShows(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		shown := shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay}
		a, e := entryAtLedger(t)
		e.ChooseMerchant("bakery")
		changeLedger(t, a, next)
		assertShown(t, e, shown)
		readLast(a, map[string]rules.Prefill{"bakery": {SubcategoryID: "dinner", PaymentAccountID: "taishin", PaymentMethod: rules.MethodCard, Item: "吐司"}})
		assertShown(t, e, shown)
	})
}

func TestALedgerChangeRefillsOnlyTheHiddenFieldsOfAMerchant(t *testing.T) {
	cash := shownFields{"dinner", "izakaya", "烤雞串", "cash", "TWD", "0", rules.MethodCash}
	for name, tc := range map[string]struct {
		last map[string]rules.Prefill
		want shownFields
	}{
		"交易刪了": {map[string]rules.Prefill{}, cash},
		"改成較早的交易": {
			map[string]rules.Prefill{"izakaya": {SubcategoryID: "lunch", PaymentAccountID: "jpy-bank", PaymentMethod: rules.MethodCard, Item: "定食"}},
			shownFields{"dinner", "izakaya", "烤雞串", "jpy-bank", "JPY", "0", rules.MethodCard},
		},
		"改成另一種類的交易": {map[string]rules.Prefill{"izakaya": {SubcategoryID: "salary", PaymentAccountID: "jpy-bank", Item: "獎金"}}, cash},
	} {
		t.Run(name, func(t *testing.T) {
			eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
				a, e := entryAtLedger(t)
				press(e, "1", "6", "0")
				e.ChooseMerchant("izakaya")
				shown := shownFields{"dinner", "izakaya", "烤雞串", "cash", "TWD", "160", rules.MethodCash}
				assertShown(t, e, shown)
				changeLedger(t, a, next)
				readLast(a, tc.last)
				assertShown(t, e, shown)
				press(e, screen.KeyClear)
				assertShown(t, e, tc.want)
			})
		})
	}
}

func TestAMerchantWaitsUntilItsLastTransactionsAreReadAtTheSameStamp(t *testing.T) {
	a := newApp(cashLast())
	changeLedger(t, a, ledgerNow)
	a.OpenEntry(today)
	e := a.EntryState.Entry.Get()
	empty := shownFields{"lunch", "bakery", "", "cash", "TWD", "0", rules.MethodCash}
	readLast(a, nil)
	e.ChooseMerchant("bakery")
	assertShown(t, e, empty)
	readLast(a, quickFillLast())
	if got := e.MerchantNote("bakery"); got != "帶入：公車・玉山・電子支付・可頌" {
		t.Errorf("說明 %q", got)
	}
	assertShown(t, e, shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay})
}

func TestNoLastTransactionsStaysAnAnswerAtTheSameStamp(t *testing.T) {
	a := newApp(cashLast())
	changeLedger(t, a, ledgerNow)
	a.OpenEntry(today)
	e := a.EntryState.Entry.Get()
	empty := shownFields{"lunch", "bakery", "", "cash", "TWD", "0", rules.MethodCash}
	readLast(a, map[string]rules.Prefill{})
	e.ChooseMerchant("bakery")
	for _, last := range []map[string]rules.Prefill{nil, quickFillLast()} {
		readLast(a, last)
		assertShown(t, e, empty)
	}
}

func TestReplacingAStoreKeepsWhatAMerchantShows(t *testing.T) {
	a := newApp(cashLast())
	changeLedger(t, a, ledgerNow)
	a.OpenEntry(today)
	readQuickFill(a, quickFillSettings())
	e := a.EntryState.Entry.Get()
	e.TypeItem("吐司")
	e.ChooseMerchant("bakery")
	shown := shownFields{"bus", "bakery", "吐司", "esun", "TWD", "0", rules.MethodEPay}
	replaceStore(a)
	changeLedger(t, a, at(8, 1, 1))
	a.ApplySettings(quickFillSettings(), usesOf("lunch", 9), rules.MerchantTagUses{MerchantLast: map[string]rules.Prefill{}})
	assertShown(t, e, shown)
}

func TestAMarketRateReadWhileAStoreIsReplacedKeepsTheMerchantWaiting(t *testing.T) {
	a := newApp(cashLast())
	changeLedger(t, a, ledgerNow)
	a.OpenEntry(today)
	a.SetSettingsBase(quickFillSettings())
	a.RefreshEntryDefaults()
	e := a.EntryState.Entry.Get()
	e.ChooseMerchant("bakery")
	replaceStore(a)
	a.EntryRateRead("JPY", today, 0.2, nil)
	changeLedger(t, a, at(8, 1, 1))
	readQuickFill(a, quickFillSettings())
	assertShown(t, e, shownFields{"bus", "bakery", "可頌", "esun", "TWD", "0", rules.MethodEPay})
}

func TestTheKeypadStaysOnTheSecondAmountWhileAStoreIsReplaced(t *testing.T) {
	a := newApp(screen.Preferences{})
	changeLedger(t, a, ledgerNow)
	useSettings(a, entrySettings())
	a.OpenEntry(today)
	e := a.EntryState.Entry.Get()
	e.ChooseKind(rules.KindTransfer)
	e.ChooseAccount("esun")
	e.ChooseToAccount("cash-jpy")
	press(e, "9", "0")
	e.ChooseSecond(true)
	press(e, "4", "0")
	replaceStore(a)
	if !e.HasSecond() || !e.SecondActive.Get() || e.ActiveBox() != e.Second {
		t.Errorf("空窗期間有第 2 個金額 %v、選著它 %v、按鍵寫到它 %v，都要是", e.HasSecond(), e.SecondActive.Get(), e.ActiveBox() == e.Second)
	}
	e.Press("0")
	changeLedger(t, a, at(8, 1, 1))
	useSettings(a, entrySettings())
	if got := savedEntry(t, a).(rules.Transfer); got.Amount != 90_000 || got.ToAmount != 400_000 {
		t.Errorf("記下 %d 換 %d，要 90 換 400", got.Amount, got.ToAmount)
	}
}

func TestTheAccountUsedLastOnThisIPhoneWinsOnceAllAccountsAreRead(t *testing.T) {
	a := newApp(esunEPayLast())
	a.OpenEntry(today)
	useSettings(a, settingsWithAccounts("cash"))
	e := a.EntryState.Entry.Get()
	assertMoney(t, e, "cash", "0", "TWD")
	useSettings(a, settingsWithAccounts("cash", "esun"))
	key, _ := e.ItemsWanted()
	a.SetItemUsage(key, globalLast("cash", rules.MethodCash))
	if e.AccountID.Get() != "esun" || e.Method.Get() != rules.MethodEPay {
		t.Errorf("付款 %s %s，要這台上次使用的 esun epay", e.AccountID.Get(), e.Method.Get())
	}
}

func assertPayment(t *testing.T, when string, e *screen.Entry, account string, method rules.PaymentMethod) {
	t.Helper()
	if e.AccountID.Get() != account || e.Method.Get() != method {
		t.Errorf("%s付款 %q %q，要 %q %q", when, e.AccountID.Get(), e.Method.Get(), account, method)
	}
}

func globalLastBeforeAllAccounts(t *testing.T, accounts ...string) (*screen.App, *screen.Entry) {
	t.Helper()
	a := newApp(esunEPayLast())
	a.OpenEntry(today)
	a.SetSettingsBase(settingsWithAccounts(accounts...))
	a.RefreshEntryDefaults()
	e := a.EntryState.Entry.Get()
	key, _ := e.ItemsWanted()
	a.SetItemUsage(key, globalLast("cash", rules.MethodCash))
	assertPayment(t, "讀到全域上次使用後", e, "cash", rules.MethodCash)
	return a, e
}

func TestTheAccountUsedLastOnThisIPhoneWinsOverAnEarlierGlobalDefault(t *testing.T) {
	a, e := globalLastBeforeAllAccounts(t, "cash")
	useSettings(a, settingsWithAccounts("cash", "esun"))
	press(e, "1", "6", "0")
	if got := savedEntry(t, a).(rules.Expense); got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay || got.Amount != 160_000 {
		t.Errorf("記下 %s %s %d，要這台上次使用的 esun epay 160", got.PaymentAccountID, got.PaymentMethod, got.Amount)
	}
}

func TestAGlobalDefaultStaysUntilTheAccountOfThisIPhoneIsFirstRead(t *testing.T) {
	t.Run("另一個子類別的全域上次使用不同", func(t *testing.T) {
		a, e := globalLastBeforeAllAccounts(t, "cash", "taishin")
		e.ChooseSubcategory("dinner")
		key, _ := e.ItemsWanted()
		a.SetItemUsage(key, globalLast("taishin", rules.MethodCard))
		assertPayment(t, "換子類別後", e, "cash", rules.MethodCash)
	})
	t.Run("第一次讀到時已經封存", func(t *testing.T) {
		a, e := globalLastBeforeAllAccounts(t, "cash")
		useSettings(a, archivedIn(settingsWithAccounts("cash", "esun"), "esun"))
		assertPayment(t, "讀到已封存的帳戶後", e, "cash", rules.MethodCash)
		useSettings(a, settingsWithAccounts("cash", "esun"))
		assertPayment(t, "取消封存後", e, "cash", rules.MethodCash)
	})
	t.Run("已經選過付款帳戶", func(t *testing.T) {
		a, e := globalLastBeforeAllAccounts(t, "cash")
		e.ChooseAccount("cash")
		useSettings(a, settingsWithAccounts("cash", "esun"))
		assertPayment(t, "讀到全部帳戶後", e, "cash", rules.MethodCash)
	})
	t.Run("正在要求重選付款帳戶", func(t *testing.T) {
		a, e := globalLastBeforeAllAccounts(t, "cash", "taishin")
		useSettings(a, archivedIn(settingsWithAccounts("cash", "taishin"), "cash"))
		useSettings(a, settingsWithAccounts("cash", "taishin", "esun"))
		assertPayment(t, "讀到全部帳戶後", e, "", "")
	})
}

func TestAnInvestmentAccountPaysOnlyInATransfer(t *testing.T) {
	brokerLast := screen.LastUse{PaymentAccountID: "broker"}
	for name, tc := range map[string]struct {
		prefs    screen.Preferences
		shortcut string
	}{
		"捷徑":     {cashLast(), "amount=120&account=broker"},
		"收入的捷徑":  {screen.Preferences{}, "kind=income&account=broker"},
		"這台上次使用": {screen.Preferences{LastExpense: brokerLast, LastIncome: brokerLast}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, e := quickFillEntry(t, tc.prefs, tc.shortcut)
			if got := e.AccountID.Get(); got == "broker" || got == "" {
				t.Errorf("付款帳戶 %q，要能付款的帳戶", got)
			}
		})
	}
	listed := func(e *screen.Entry) bool {
		return slices.ContainsFunc(e.PayAccounts(), func(c screen.AccountChoice) bool { return c.ID == "broker" })
	}
	t.Run("付款頁", func(t *testing.T) {
		_, e := quickFillEntry(t, cashLast(), "")
		for _, kind := range []rules.Kind{rules.KindExpense, rules.KindIncome} {
			e.ChooseKind(kind)
			before := e.AccountID.Get()
			if e.ChooseAccount("broker"); e.AccountID.Get() != before || listed(e) {
				t.Errorf("%s頁選投資帳戶後是 %q，列出它 %v，要留在 %q、不列出", kind, e.AccountID.Get(), listed(e), before)
			}
		}
		e.ChooseKind(rules.KindTransfer)
		if e.ChooseAccount("broker"); e.AccountID.Get() != "broker" || !listed(e) {
			t.Errorf("轉帳選投資帳戶後是 %q，列出它 %v", e.AccountID.Get(), listed(e))
		}
	})
}

func TestSavingAnUnfinishedSumUpdatesTheTWDTaken(t *testing.T) {
	a := yenEPay(t)
	a.EntryRateRead("JPY", today, 0.2, nil)
	e := a.EntryState.Entry.Get()
	press(e, screen.KeyClear, "1", "0", "0", screen.KeyPlus, "5", "0")
	if _, ok := a.EntrySave(noon(), noSave); ok {
		t.Fatal("算式還沒結束就儲存")
	}
	if e.Amount.Display() != "150" || e.Second.Display() != "30" {
		t.Errorf("金額 %q、實際扣款 %q，要 150 和 30", e.Amount.Display(), e.Second.Display())
	}
	if _, ok := a.EntrySave(noon(), noSave); ok {
		t.Fatal("沒有先確認實際扣款就儲存")
	}
	if got := savedEntry(t, a).(rules.Expense); got.Amount != 150_000 || got.HomeAmount != 30_000 {
		t.Errorf("記下 %d JPY、%d TWD，要 150 和 30", got.Amount, got.HomeAmount)
	}
}

func TestChangingTheSubcategoryTakesBackAFrequentItem(t *testing.T) {
	for query, want := range map[string]string{"item=%E6%8B%89%E9%BA%B5": "拉麵", "": ""} {
		t.Run(want, func(t *testing.T) {
			_, e := quickFillEntry(t, cashLast(), query)
			e.ChooseItem("招牌lunch")
			e.ChooseSubcategory("dinner")
			assertShown(t, e, shownFields{"dinner", "", want, "cash", "TWD", "0", rules.MethodCash})
		})
	}
}
