package screen_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
)

func workerEntry(t *testing.T) *screen.App {
	t.Helper()
	reads := newSync(t, fakeworker.New(t).URL)
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	s, err := reads.ReadSettings(t.Context())
	a.EntrySettingsRead(s, err)
	if a.Entry == nil || !a.EntrySettings.Loaded {
		t.Fatalf("記一筆沒有讀到設定：%v", err)
	}
	return a
}

func TestSwitchingTheKindClearsTheItem(t *testing.T) {
	for _, kind := range []rules.Kind{rules.KindIncome, rules.KindTransfer} {
		t.Run(string(kind), func(t *testing.T) {
			a := workerEntry(t)
			a.Entry.Item = "拉麵"
			a.Entry.ChooseKind(kind)
			if got := a.Entry.Item; got != "" {
				t.Errorf("切到 %s 後，品項 %q", kind, got)
			}
		})
	}
}

func TestTheAmountKeypadCalculates(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	press(a.Entry, "1", "2", "0", rules.KeyPlus, "3", "5")
	if total, _ := a.Entry.Total(); a.Entry.Amount.Expr != "120+35" || total != "TWD 155" {
		t.Errorf("算式 %q = %q", a.Entry.Amount.Expr, total)
	}
	press(a.Entry, rules.KeyBack, rules.KeyBack, "1", "00")
	if total, _ := a.Entry.Total(); a.Entry.Amount.Expr != "120+100" || total != "TWD 220" {
		t.Errorf("算式 %q = %q", a.Entry.Amount.Expr, total)
	}
	if e := saved(t, a).(rules.Expense); e.Amount != 220_000 || e.Currency != "TWD" {
		t.Errorf("金額 %s %d", e.Currency, e.Amount)
	}
}

func TestAnAmountThatCannotBeSavedSaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		keys []rules.CalcKey
		want string
	}{
		"算式沒打完": {[]rules.CalcKey{"8", rules.KeyPlus}, "請輸入完整的金額"},
		"除以 0":  {[]rules.CalcKey{"8", rules.KeyDivide, "0"}, "不能除以 0"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newEntry(t, screen.Preferences{})
			press(a.Entry, c.keys...)
			if _, ok := a.EntrySave(noon(), noSave); ok || a.Entry == nil {
				t.Fatal("還是送出了")
			}
			if a.Entry.Error != c.want {
				t.Errorf("錯誤 %q，要 %q", a.Entry.Error, c.want)
			}
		})
	}
}

func TestArchivedChoicesAreNotShown(t *testing.T) {
	e := newEntry(t, screen.Preferences{}).Entry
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
	e := a.Entry
	press(e, "9", "0")
	e.ChooseCategory("transport")
	e.ChooseSubcategory("bus")
	e.ChooseAccount("esun")
	e.ChooseMethod(rules.MethodEPay)
	e.ShiftDate(-1)
	e.ToggleTag("non-essential")
	e.ToggleTag("trip")
	e.ToggleTag("non-essential")
	e.Item, e.Note = "悠遊卡加值", "車站"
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
	press(a.Entry, "5", "00")
	a.Entry.ChooseKind(rules.KindIncome)
	a.Entry.ChooseSubcategory("salary")
	a.Entry.ChooseAccount("esun")
	if m := a.Entry.Methods(); len(m) != 0 {
		t.Errorf("收入有付款方式 %q", m)
	}
	want := rules.Income{Date: today, SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 500_000, Currency: "TWD"}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestATransferHasTwoAccountsAndNoMerchantOrSubcategory(t *testing.T) {
	a := newEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun"}})
	a.Entry.ChooseKind(rules.KindTransfer)
	if m := a.Entry.Methods(); len(m) != 0 {
		t.Errorf("轉帳有付款方式 %q", m)
	}
	a.Entry.Press("7")
	a.Entry.MerchantID = "bakery"
	a.Entry.ToAccountID = "cash"
	want := rules.Transfer{Date: today, FromAccountID: "esun", ToAccountID: "cash", Amount: 7_000}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAnItemLeftEmptyIsSavedAsTheSubcategoryName(t *testing.T) {
	s, commits := workerSync(t)
	a := newApp(screen.Preferences{})
	openEntry(t, a, s)
	press(a.Entry, "8", "0")
	a.Entry.ChooseCategory("food")
	a.Entry.ChooseSubcategory("lunch")
	a.Entry.ChooseAccount("esun")
	send(t, a, s)
	c := commits()
	if len(c) != 1 || c[0].Rows.Transactions[0].Item != "午餐" {
		t.Errorf("送出 %+v", c)
	}
}

func TestAMerchantFillsTheSubcategoryAccountAndItem(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.Entry.Press("9")
	a.Entry.ChooseMerchant("bakery")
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
	a.Entry.Press("9")
	a.Entry.Item = "吐司"
	a.Entry.ChooseMerchant("bakery")
	if got := saved(t, a).(rules.Expense).Item; got != "吐司" {
		t.Errorf("品項 %q", got)
	}
}

func TestACashAccountAllowsOnlyCash(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.Entry.Press("9")
	a.Entry.ChooseAccount("esun")
	a.Entry.ChooseMethod(rules.MethodEPay)
	a.Entry.ChooseAccount("cash")
	if m := a.Entry.Methods(); !slices.Equal(m, []rules.PaymentMethod{rules.MethodCash}) {
		t.Errorf("現金帳戶的付款方式 %q", m)
	}
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "cash" || got.PaymentMethod != rules.MethodCash {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestANewEntryStartsWithTheAccountAndMethodUsedLast(t *testing.T) {
	a := newEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}})
	a.Entry.Press("9")
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestAnAccountUsedLastThatIsArchivedIsNotTheDefault(t *testing.T) {
	a := newEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "old", PaymentMethod: rules.MethodCard}})
	a.Entry.Press("9")
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "cash" || got.PaymentMethod != rules.MethodCash {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestANewerReadOfTheSettingsKeepsWhatTheUserChose(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.Entry.Press("9")
	a.Entry.ChooseCategory("transport")
	a.Entry.ChooseSubcategory("bus")
	a.Entry.ChooseAccount("esun")
	a.Entry.ChooseMethod(rules.MethodEPay)
	a.EntrySettingsRead(entrySettings(), nil)
	if got := saved(t, a).(rules.Expense); got.SubcategoryID != "bus" || got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("記下 %+v", got)
	}
}

func TestANewerReadOfTheSettingsKeepsThePaymentMethodOfTheDefaultAccount(t *testing.T) {
	a := newEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard}})
	a.Entry.Press("9")
	a.Entry.ChooseMethod(rules.MethodEPay)
	a.EntrySettingsRead(entrySettings(), nil)
	if got := saved(t, a).(rules.Expense); got.PaymentMethod != rules.MethodEPay {
		t.Errorf("付款方式 %s，要電子支付", got.PaymentMethod)
	}
}

func TestAChosenAccountArchivedElsewhereIsNotReplacedByAnother(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.Entry.Press("9")
	a.Entry.ChooseAccount("esun")
	s := entrySettings()
	s.PaymentAccounts[1].Archived = true
	a.EntrySettingsRead(s, nil)
	a.Entry.ChooseSubcategory("lunch")
	if _, ok := a.EntrySave(noon(), noSave); ok || a.Entry.Error != "必須選擇一個付款帳戶" {
		t.Errorf("儲存 %v：%q", ok, a.Entry.Error)
	}
}

func TestTheItemOfAMerchantLeavesWithTheMerchant(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.Entry.Press("9")
	a.Entry.ChooseMerchant("bakery")
	a.Entry.ChooseMerchant("")
	if got := saved(t, a).(rules.Expense); got.MerchantID != "" || got.Item != "" {
		t.Errorf("店家 %q、品項 %q", got.MerchantID, got.Item)
	}
}

func TestTheItemOfAMerchantIsNotInATransfer(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.Entry.Press("9")
	a.Entry.ChooseMerchant("bakery")
	a.Entry.ChooseKind(rules.KindTransfer)
	a.Entry.ToAccountID = "cash"
	a.Entry.ChooseAccount("esun")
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
			a.Entry.Press("9")
			choose(a.Entry)
			a.Entry.ChooseKind(rules.KindIncome)
			if got := a.Entry.AccountID; got != "cash" {
				t.Errorf("存入帳戶 %s，要 cash", got)
			}
			a.Entry.ChooseKind(rules.KindExpense)
			if e := a.Entry; e.AccountID != "esun" || e.Method != rules.MethodEPay {
				t.Errorf("付款帳戶 %s、付款方式 %s，要 esun、epay", e.AccountID, e.Method)
			}
		})
	}
}

func TestSavingReturnsToTheHomeScreenWithTheTransactionBeforeItIsSent(t *testing.T) {
	a, _ := homeWithEntry(t)
	save(t, a)
	if a.Entry != nil {
		t.Error("記帳頁還開著")
	}
	if a.Home.Loading {
		t.Error("首頁在讀取")
	}
	wantMoney(t, "晚餐", row(t, a, "晚餐").Amount, "TWD -80")
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -260")
}

func TestASentTransactionStaysOnTheHomeScreenWithoutReading(t *testing.T) {
	a, s := homeWithEntry(t)
	send(t, a, s)
	wantMoney(t, "晚餐", row(t, a, "晚餐").Amount, "TWD -80")
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -260")
	if a.Home.NeedsRead() || a.Unsent() != 0 {
		t.Errorf("首頁要再讀 %v、還有 %d 筆沒有存好", a.Home.NeedsRead(), a.Unsent())
	}
}

func TestASavedTransactionMovesTheAccountsScreenBeforeItIsSent(t *testing.T) {
	a, _ := homeWithEntry(t)
	save(t, a)
	a.Open(screen.TabAccounts)
	if got := account(t, a, "esun").Balance; got != "TWD -14,580" {
		t.Errorf("玉山的餘額 %s", got)
	}
}

func TestABalanceReadWhileSendingDoesNotCountTheTransactionTwice(t *testing.T) {
	a, s := homeWithEntry(t)
	sub := save(t, a)
	a.Open(screen.TabAccounts)
	version, err := s.Send(t.Context(), sub)
	if err != nil {
		t.Fatal(err)
	}
	withTransaction, _ := s.CachedAccounts()
	a.AccountsRead(withTransaction, nil)
	if got := account(t, a, "esun").Balance; got != "TWD -14,580" {
		t.Errorf("送出中讀到的玉山餘額 %s", got)
	}
	a.EntrySent(sub.ID, version, nil)
	if got := account(t, a, "esun").Balance; got != "TWD -14,580" {
		t.Errorf("送出後玉山的餘額 %s", got)
	}
	a.AccountsCached(withTransaction, true)
	if got := account(t, a, "esun").Balance; got != "TWD -14,580" {
		t.Errorf("送出後讀快取，玉山的餘額 %s", got)
	}
}

func TestAReadThatAlreadyHasTheTransactionShowsItOnce(t *testing.T) {
	a, s := homeWithEntry(t)
	sub := save(t, a)
	if _, err := s.Send(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	m, _ := s.CachedMonth("2026-11")
	a.HomeRead("2026-11", m, nil)
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -260")
}

func TestTwoTransactionsCanBeSavedInARow(t *testing.T) {
	a, s := homeWithEntry(t)
	save(t, a)
	openEntry(t, a, s)
	a.Entry.Press("7")
	a.Entry.ChooseCategory("food")
	a.Entry.ChooseSubcategory("late-night")
	a.Entry.ChooseAccount("esun")
	save(t, a)
	row(t, a, "晚餐")
	row(t, a, "宵夜")
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -267")
}

func TestTheAccountUsedIsRememberedOnThisIPhone(t *testing.T) {
	s, _ := workerSync(t)
	dir := t.TempDir()
	a := newApp(screen.Preferences{})
	openEntry(t, a, s)
	a.Entry.Press("8")
	a.Entry.ChooseCategory("food")
	a.Entry.ChooseSubcategory("dinner")
	a.Entry.ChooseAccount("taishin")
	a.Entry.ChooseMethod(rules.MethodEPay)
	if _, ok := a.EntrySave(noon(), saveTo(dir)); !ok {
		t.Fatalf("不能儲存：%s", a.Entry.Error)
	}
	if got := screen.LoadPreferences(dir).LastExpense; got != (screen.LastUse{PaymentAccountID: "taishin", PaymentMethod: rules.MethodEPay}) {
		t.Errorf("記住 %+v", got)
	}
}

func TestAnInputErrorIsShownInTheEntryWithoutSending(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.Entry.ChooseSubcategory("")
	a.Entry.Press("9")
	if _, ok := a.EntrySave(noon(), noSave); ok || a.Entry.Error != "支出必須記在一個支出子類別上" {
		t.Errorf("儲存 %v：%q", ok, a.Entry.Error)
	}
	if a.Unsent() != 0 {
		t.Error("還是送出了")
	}
	a.CloseEntry()
	if a.Entry != nil || a.Tab != screen.TabHome {
		t.Errorf("取消後沒有回到首頁：分頁 %v", a.Tab)
	}
}

func TestATransactionThatFailedLeavesTheListAndShowsWhy(t *testing.T) {
	a, _ := failedEntry(t, &rules.InputError{Code: rules.CodeInvalidSubcategory, Message: "子類別已封存"})
	if f := a.Failed(); len(f) != 1 || f[0].Title != "晚餐 TWD 80" || f[0].Error != "子類別已封存" {
		t.Fatalf("沒有存成的交易 %+v", f)
	}
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -180")
	if hasRow(a, "晚餐") {
		t.Error("沒有存成的交易還在列表")
	}
}

func TestAFailedTransactionCanBeChangedAndSavedAgain(t *testing.T) {
	a, s := failedEntry(t, &rules.InputError{Message: "子類別已封存"})
	a.EditFailed(a.Failed()[0])
	st, err := s.ReadSettings(t.Context())
	a.EntrySettingsRead(st, err)
	a.Entry.ChooseSubcategory("lunch")
	save(t, a)
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -260")
	if a.Unsent() != 1 || len(a.Failed()) != 0 {
		t.Errorf("沒有存好的交易 %d 筆，失敗的 %d 筆", a.Unsent(), len(a.Failed()))
	}
}

func TestLeavingAFailedTransactionsEntryKeepsItOnTheHomeScreen(t *testing.T) {
	a, _ := failedEntry(t, &rules.InputError{Message: "子類別已封存"})
	a.EditFailed(a.Failed()[0])
	a.Entry.Press("00")
	a.CloseEntry()
	if f := a.Failed(); len(f) != 1 || f[0].Title != "晚餐 TWD 80" || f[0].Error != "子類別已封存" {
		t.Fatalf("取消的修改留在首頁：%+v", f)
	}
	a.EditFailed(a.Failed()[0])
	if got := a.Entry.Amount.Expr; got != "80" {
		t.Errorf("取消的修改留在記帳頁：金額 %q", got)
	}
}

func TestASentTransactionStaysWhenTheCacheIsOfAnotherLedgerVersion(t *testing.T) {
	a, s := homeWithEntry(t)
	entrySent(a, s, save(t, a), 20, nil)
	a.HomeCached(s.CachedMonth("2026-11"))
	a.AccountsCached(s.CachedAccounts())
	row(t, a, "晚餐")
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -260")
	if got := account(t, a, "esun").Balance; got != "TWD -14,580" {
		t.Errorf("玉山的餘額 %s", got)
	}
}

func TestAReadAfterSendingReplacesWhatWasShown(t *testing.T) {
	a, s := homeWithEntry(t)
	old, _ := s.CachedMonth("2026-11")
	acc, _ := s.CachedAccounts()
	entrySent(a, s, save(t, a), 20, nil)
	a.HomeLoading()
	a.HomeRead("2026-11", old, nil)
	a.AccountsLoading()
	a.AccountsRead(acc, nil)
	if hasRow(a, "晚餐") || account(t, a, "esun").Balance != "TWD -14,500" {
		t.Errorf("在另一台刪除的交易還在：%+v、%s", allRows(a), account(t, a, "esun").Balance)
	}
}

func TestAReadAfterLoggingInAgainReplacesWhatWasShown(t *testing.T) {
	a, s := homeWithEntry(t)
	old, _ := s.CachedMonth("2026-11")
	a.HomeLoading()
	a.HomeRead("2026-11", old, nil)
	entrySent(a, s, save(t, a), 20, nil)
	a.HomeLoading()
	a.HomeRead("2026-11", syncer.Month{}, auth.ErrLoginRequired)
	a.AuthStarted()
	a.LoginFinished(nil)
	a.HomeLoading()
	a.HomeRead("2026-11", old, nil)
	if hasRow(a, "晚餐") {
		t.Errorf("在另一台刪除的交易還在：%+v", allRows(a))
	}
}

func TestAReadStartedBeforeSendingDoesNotHideTheTransaction(t *testing.T) {
	a, s := homeWithEntry(t)
	old, _ := s.CachedMonth("2026-11")
	a.HomeLoading()
	entrySent(a, s, save(t, a), 20, nil)
	a.HomeRead("2026-11", old, nil)
	row(t, a, "晚餐")
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -260")
}

func TestABalanceCachedWhileSendingDoesNotCountTheTransactionTwice(t *testing.T) {
	a, s := homeWithEntry(t)
	sub := save(t, a)
	if _, err := s.Send(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	a.AccountsCached(s.CachedAccounts())
	if got := account(t, a, "esun").Balance; got != "TWD -14,580" {
		t.Errorf("玉山的餘額 %s", got)
	}
}

func TestSendingAnUnknownResultAgainDoesNotCountTheBalanceTwice(t *testing.T) {
	a, s := homeWithEntry(t)
	sub := save(t, a)
	if _, err := s.Send(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	entrySent(a, s, sub, 0, unconfirmed(t))
	acc, _ := s.CachedAccounts()
	a.AccountsRead(acc, nil)
	a.SendAgain(a.Failed()[0])
	if got := account(t, a, "esun").Balance; got != "TWD -14,580" {
		t.Errorf("玉山的餘額 %s", got)
	}
}

func TestSavingIntoAnotherMonthDoesNotReadTheHomeScreen(t *testing.T) {
	a, s := homeWithEntry(t)
	a.Entry.Date = "2026-10-31"
	send(t, a, s)
	if a.Home.NeedsRead() {
		t.Error("記到別的月份後，首頁重讀")
	}
}

func TestAFailedTransactionCanBeDropped(t *testing.T) {
	a, _ := failedEntry(t, errors.New("連不上"))
	a.DropFailed(a.Failed()[0])
	if a.Unsent() != 0 || len(a.Failed()) != 0 {
		t.Errorf("還有 %d 筆沒有存好", a.Unsent())
	}
}

func TestAnUnknownResultSendsTheSameTransactionAgain(t *testing.T) {
	a, s := homeWithEntry(t)
	first := save(t, a)
	entrySent(a, s, first, 0, unconfirmed(t))
	if f := a.Failed(); len(f) != 1 || !f[0].Unconfirmed || f[0].Title != "晚餐 TWD 80" {
		t.Fatalf("不知道結果的交易 %+v", f)
	}
	again := a.SendAgain(a.Failed()[0])
	entrySent(a, s, again, 0, unconfirmed(t))
	if third := a.SendAgain(a.Failed()[0]); third.ID != first.ID || again.ID != first.ID {
		t.Errorf("送出編號 %s、%s、%s", first.ID, again.ID, third.ID)
	}
	wantMoney(t, "月支出", a.Home.Content.Expense, "TWD -260")
}

func TestATransactionWithAnUnknownResultCanBeAbandoned(t *testing.T) {
	a, _ := failedEntry(t, unconfirmed(t))
	a.DropFailed(a.Failed()[0])
	if a.Unsent() != 0 {
		t.Error("還在")
	}
}

func TestARejectedLoginKeepsTheTransactionUntilTheUserLogsInAgain(t *testing.T) {
	a, s := failedEntry(t, auth.ErrLoginRequired)
	if a.Phase != screen.PhaseRelogin {
		t.Errorf("階段 %v，要重新登入", a.Phase)
	}
	a.AuthStarted()
	a.LoginFinished(nil)
	showCached(a, s)
	if r := row(t, a, "晚餐"); !r.Queued || a.Unsent() != 1 || len(a.Failed()) != 0 {
		t.Errorf("重新登入後 %+v，沒有送出 %d 筆，送出失敗 %d 筆", r, a.Unsent(), len(a.Failed()))
	}
}

func TestLoggingOutDropsTheEntry(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.AuthStarted()
	a.LogoutFinished(nil)
	if a.Entry != nil {
		t.Error("登出後還有記帳頁的內容")
	}
}

func TestTheEntryDateMovesByOneDay(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.Entry.ShiftDate(1)
	if a.Entry.Date != "2026-11-13" || a.Entry.DateLabel() != "11/13 星期五" {
		t.Errorf("交易日 %s（%s）", a.Entry.Date, a.Entry.DateLabel())
	}
}

func TestASubcategoryGivesItsIconCode(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenEntry(today)
	s := entrySettings()
	s.Subcategories[0].Icon = "utensils"
	a.EntrySettingsRead(s, nil)
	if got := a.Entry.SubcategoryIcon("lunch"); got != "utensils" {
		t.Errorf("午餐的圖示 %q", got)
	}
	if got := a.Entry.SubcategoryIcon("dinner"); got != "" {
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
		keys []rules.CalcKey
		want int64
	}{
		"0":    {[]rules.CalcKey{"0"}, 0},
		"算出負數": {[]rules.CalcKey{"5", "0", rules.KeyMinus, "8", "0"}, -30_000},
	} {
		t.Run(name, func(t *testing.T) {
			a := newEntry(t, screen.Preferences{})
			press(a.Entry, c.keys...)
			if got := saved(t, a).(rules.Expense).Amount; got != c.want {
				t.Errorf("金額是 %d，要 %d", got, c.want)
			}
		})
	}
}
