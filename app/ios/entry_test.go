package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/internal/fakeworker"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo/ui"
)

func entrySettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, SortOrder: 1},
			{ID: "esun", Name: "玉山", Currency: "TWD", SortOrder: 2},
			{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true, SortOrder: 3},
			{ID: "old", Name: "舊帳戶", Currency: "TWD", SortOrder: 4, Archived: true},
		},
		Categories: []rules.Category{
			{ID: "food", Kind: rules.KindExpense, Name: "飲食"},
			{ID: "transport", Kind: rules.KindExpense, Name: "交通"},
			{ID: "pay", Kind: rules.KindIncome, Name: "薪水"},
		},
		Subcategories: []rules.Subcategory{
			{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐"},
			{ID: "dinner", CategoryID: "food", Kind: rules.KindExpense, Name: "晚餐"},
			{ID: "gone", CategoryID: "food", Kind: rules.KindExpense, Name: "封存的點心", Archived: true},
			{ID: "bus", CategoryID: "transport", Kind: rules.KindExpense, Name: "公車"},
			{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資"},
			{ID: rules.FxGainLossID, CategoryID: "food", Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true},
		},
		Tags:      []rules.Tag{{ID: "non-essential", Name: "非必要"}, {ID: "trip", Name: "旅行"}},
		Merchants: []rules.Merchant{{ID: "bakery", Name: "麵包店", Last: rules.Prefill{SubcategoryID: "bus", PaymentAccountID: "esun", Item: "可頌"}}},
	}
}

func entryApp(t *testing.T, p screen.Preferences) (*app, *ui.Tester) {
	t.Helper()
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	a.state.Preferences = p
	tt := ui.NewTester(a.view, 402, 874)
	click(t, tt, "記一筆")
	a.state.EntrySettingsRead(entrySettings(), nil)
	tt.Frame()
	return a, tt
}

func tap(t *testing.T, tt *ui.Tester, names ...string) {
	t.Helper()
	for _, name := range names {
		err := tt.Click(name)
		for i := 0; err != nil && i < 20; i++ {
			dy := float32(120)
			if i >= 10 {
				dy = -120
			}
			tt.Scroll(200, 300, 0, dy)
			err = tt.Click(name)
		}
		if err != nil {
			t.Fatalf("點不到 %q：%v", name, err)
		}
	}
}

func saved(t *testing.T, a *app) rules.Entry {
	t.Helper()
	if e := a.state.Entry; e.SubcategoryID == "" && e.Kind != rules.KindTransfer {
		e.ChooseSubcategory(e.Subcategories()[0].ID)
	}
	sub := saveEntry(t, a)
	return sub.Changes[0].(rules.NewTransaction).Entry
}

func TestTheAmountKeypadCalculates(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "1", "2", "0", "+", "3", "5")
	wantTexts(t, tt, "120+35", "= TWD 155")
	tap(t, tt, "退格", "退格", "1", "00")
	wantTexts(t, tt, "120+100", "= TWD 220")
	if e := saved(t, a).(rules.Expense); e.Amount != 220 || e.Currency != "TWD" {
		t.Errorf("金額 %s %d", e.Currency, e.Amount)
	}
}

func TestAnAmountThatCannotBeSavedSaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		keys []string
		want string
	}{
		"沒有金額":  {nil, "請輸入完整的金額"},
		"算式沒打完": {[]string{"8", "+"}, "請輸入完整的金額"},
		"除以 0":  {[]string{"8", "÷", "0"}, "不能除以 0"},
		"是 0":   {[]string{"0"}, "金額要大於 0"},
	} {
		t.Run(name, func(t *testing.T) {
			a, tt := entryApp(t, screen.Preferences{})
			tap(t, tt, c.keys...)
			click(t, tt, "儲存")
			tt.Frame()
			wantTexts(t, tt, "沒有存成："+c.want)
			if a.state.Entry == nil {
				t.Error("還是送出了")
			}
		})
	}
}

func TestTypingTextHidesTheKeypadAndTheAmountBringsItBack(t *testing.T) {
	_, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "品項")
	tt.Frame()
	if _, ok := tt.Find("AC"); ok {
		t.Error("打字時計算機鍵盤還在")
	}
	tap(t, tt, "金額")
	tt.Frame()
	if _, ok := tt.Find("AC"); !ok {
		t.Error("點金額後沒有計算機鍵盤")
	}
	if tt.Focused("品項") {
		t.Error("點金額後，品項還有焦點")
	}
}

func TestArchivedAndForeignChoicesAreNotShown(t *testing.T) {
	_, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "收起")
	wantTexts(t, tt, "午餐", "晚餐", "玉山")
	for _, name := range []string{"封存的點心", "舊帳戶", "現金（JPY）"} {
		if slices.Contains(tt.Texts(), name) {
			t.Errorf("有 %q", name)
		}
	}
}

func TestAnExpenseHasEverythingTheUserChose(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "0", "收起", "交通", "公車", "玉山", "電子支付", "前一天", "非必要", "旅行", "非必要")
	tap(t, tt, "品項")
	tt.Type("悠遊卡加值")
	tap(t, tt, "備註")
	tt.Type("車站")
	want := rules.Expense{
		Date: "2026-11-11", Item: "悠遊卡加值", Note: "車站", SubcategoryID: "bus", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodEPay, Amount: 90, Currency: "TWD", TagIDs: []string{"trip"},
	}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func sameEntry(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && string(x) == string(y)
}

func TestAnIncomeHasNoPaymentMethod(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "5", "00", "收起", "收入", "薪資", "玉山")
	tt.Frame()
	for _, method := range []string{"刷卡", "付款方式"} {
		if slices.Contains(tt.Texts(), method) {
			t.Errorf("收入有 %q", method)
		}
	}
	want := rules.Income{Date: today, SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 500, Currency: "TWD"}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestATransferHasTwoAccountsAndNoMerchantOrSubcategory(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun"}})
	tap(t, tt, "收起", "轉帳")
	tt.Frame()
	for _, text := range []string{"店家", "子類別", "付款方式"} {
		if slices.Contains(tt.Texts(), text) {
			t.Errorf("轉帳有 %q", text)
		}
	}
	a.state.Entry.Press("7")
	a.state.Entry.MerchantID = "bakery"
	a.state.Entry.ToAccountID = "cash"
	want := rules.Transfer{Date: today, FromAccountID: "esun", ToAccountID: "cash", Amount: 7}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAnItemLeftEmptyIsSavedAsTheSubcategoryName(t *testing.T) {
	a, commits := workerApp(t)
	tt := ui.NewTester(a.view, 402, 874)
	openEntry(t, a, tt)
	tap(t, tt, "8", "0", "收起", "飲食", "午餐", "玉山")
	sendEntry(t, a)
	c := commits()
	if len(c) != 1 || c[0].Rows.Transactions[0].Item != "午餐" {
		t.Errorf("送出 %+v", c)
	}
}

func TestAMerchantFillsTheSubcategoryAccountAndItem(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "收起", "不填店家", "麵包店")
	want := rules.Expense{
		Date: today, Item: "可頌", MerchantID: "bakery", SubcategoryID: "bus", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodCard, Amount: 9, Currency: "TWD",
	}
	if got := saved(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAMerchantKeepsTheItemTheUserTyped(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "品項")
	tt.Type("吐司")
	tap(t, tt, "不填店家", "麵包店")
	if got := saved(t, a).(rules.Expense).Item; got != "吐司" {
		t.Errorf("品項 %q", got)
	}
}

func TestACashAccountAllowsOnlyCash(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "收起", "玉山", "電子支付")
	tap(t, tt, "現金")
	tt.Frame()
	for _, method := range []string{"刷卡", "電子支付"} {
		if slices.Contains(tt.Texts(), method) {
			t.Errorf("現金帳戶有 %q", method)
		}
	}
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "cash" || got.PaymentMethod != rules.MethodCash {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestANewEntryStartsWithTheAccountAndMethodUsedLast(t *testing.T) {
	a, _ := entryApp(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}})
	a.state.Entry.Press("9")
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestAnAccountUsedLastThatIsArchivedIsNotTheDefault(t *testing.T) {
	a, _ := entryApp(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "old", PaymentMethod: rules.MethodCard}})
	a.state.Entry.Press("9")
	if got := saved(t, a).(rules.Expense); got.PaymentAccountID != "cash" || got.PaymentMethod != rules.MethodCash {
		t.Errorf("付款帳戶 %s、付款方式 %s", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestANewerReadOfTheSettingsKeepsWhatTheUserChose(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "收起", "交通", "公車", "玉山", "電子支付")
	a.state.EntrySettingsRead(entrySettings(), nil)
	if got := saved(t, a).(rules.Expense); got.SubcategoryID != "bus" || got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("記下 %+v", got)
	}
}

func TestANewerReadOfTheSettingsKeepsThePaymentMethodOfTheDefaultAccount(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard}})
	tap(t, tt, "9", "收起", "電子支付")
	a.state.EntrySettingsRead(entrySettings(), nil)
	if got := saved(t, a).(rules.Expense); got.PaymentMethod != rules.MethodEPay {
		t.Errorf("付款方式 %s，要電子支付", got.PaymentMethod)
	}
}

func TestAChosenAccountArchivedElsewhereIsNotReplacedByAnother(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "收起", "玉山")
	s := entrySettings()
	s.PaymentAccounts[1].Archived = true
	a.state.EntrySettingsRead(s, nil)
	a.state.Entry.ChooseSubcategory("lunch")
	if _, ok := a.state.EntrySave(noon(), a.savePreferences); ok || a.state.Entry.Error != "必須選擇一個付款帳戶" {
		t.Errorf("儲存 %v：%q", ok, a.state.Entry.Error)
	}
}

func TestTheItemOfAMerchantLeavesWithTheMerchant(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "收起", "不填店家", "麵包店", "麵包店", "不填店家")
	if got := saved(t, a).(rules.Expense); got.MerchantID != "" || got.Item != "" {
		t.Errorf("店家 %q、品項 %q", got.MerchantID, got.Item)
	}
}

func TestTheItemOfAMerchantIsNotInATransfer(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "收起", "不填店家", "麵包店")
	a.state.Entry.ChooseKind(rules.KindTransfer)
	a.state.Entry.ToAccountID = "cash"
	a.state.Entry.ChooseAccount("esun")
	if got := saved(t, a).(rules.Transfer); got.Item != "" {
		t.Errorf("品項 %q", got.Item)
	}
}

func TestSwitchingTheKindStartsWithTheAccountUsedLastForThatKind(t *testing.T) {
	last := screen.Preferences{
		LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay},
		LastIncome:  screen.LastUse{PaymentAccountID: "cash"},
	}
	for name, chosen := range map[string]string{"沒有選": "午餐", "選過付款方式": "刷卡", "選過付款帳戶": "玉山"} {
		t.Run(name, func(t *testing.T) {
			a, tt := entryApp(t, last)
			tap(t, tt, "9", "收起", chosen)
			a.state.Entry.ChooseKind(rules.KindIncome)
			if got := a.state.Entry.AccountID; got != "cash" {
				t.Errorf("存入帳戶 %s，要 cash", got)
			}
			a.state.Entry.ChooseKind(rules.KindExpense)
			if e := a.state.Entry; e.AccountID != "esun" || e.Method != rules.MethodEPay {
				t.Errorf("付款帳戶 %s、付款方式 %s，要 esun、epay", e.AccountID, e.Method)
			}
		})
	}
}

type sentCommit struct {
	CommitID string     `json:"commitId"`
	Rows     rules.Rows `json:"rows"`
}

func workerApp(t *testing.T) (*app, func() []sentCommit) {
	t.Helper()
	reads := fakeworker.New(t)
	var commits []sentCommit
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			reads.Config.Handler.ServeHTTP(w, r)
			return
		}
		var c sentCommit
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			t.Error(err)
		}
		commits = append(commits, c)
		_, _ = w.Write([]byte(`{"ledgerVersion":10}`))
	}))
	t.Cleanup(srv.Close)
	return newApp(t, srv.URL, t.TempDir(), t.TempDir()), func() []sentCommit { return commits }
}

func openEntry(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	click(t, tt, "記一筆")
	s, err := a.sync.ReadSettings(t.Context())
	a.state.EntrySettingsRead(s, err)
	tt.Frame()
}

func saveEntry(t *testing.T, a *app) syncer.Submission {
	t.Helper()
	sub, ok := a.state.EntrySave(noon(), a.savePreferences)
	if !ok {
		t.Fatalf("不能儲存：%s", a.state.Entry.Error)
	}
	return sub
}

func sendEntry(t *testing.T, a *app) {
	t.Helper()
	sub := saveEntry(t, a)
	version, err := a.sync.Send(t.Context(), sub)
	a.entrySent(sub, version, err)
	if err != nil {
		t.Fatal(err)
	}
}

func homeWithEntry(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, _ := workerApp(t)
	m, err := a.sync.ReadMonth(t.Context(), "2026-11")
	a.state.HomeRead("2026-11", m, err)
	acc, err := a.sync.ReadAccounts(t.Context())
	a.state.AccountsRead(acc, err)
	tt := ui.NewTester(a.view, 402, 874)
	openEntry(t, a, tt)
	tap(t, tt, "8", "0", "收起", "飲食", "晚餐", "玉山")
	return a, tt
}

func TestSavingReturnsToTheHomeScreenWithTheTransactionBeforeItIsSent(t *testing.T) {
	a, tt := homeWithEntry(t)
	tap(t, tt, "儲存")
	tt.Frame()
	wantTexts(t, tt, "月支出", "晚餐", "TWD -80", "TWD -260")
	for _, spinner := range []string{"儲存中", "讀取中"} {
		if _, ok := tt.Find(spinner); ok {
			t.Errorf("有 %q", spinner)
		}
	}
	if a.state.Entry != nil {
		t.Error("記帳頁還開著")
	}
}

func TestASentTransactionStaysOnTheHomeScreenWithoutReading(t *testing.T) {
	a, tt := homeWithEntry(t)
	sendEntry(t, a)
	tt.Frame()
	wantTexts(t, tt, "晚餐", "TWD -80", "TWD -260")
	if a.state.Home.NeedsRead() || a.state.Unsent() != 0 {
		t.Errorf("首頁要再讀 %v、還有 %d 筆沒有存好", a.state.Home.NeedsRead(), a.state.Unsent())
	}
}

func TestASavedTransactionMovesTheAccountsScreenBeforeItIsSent(t *testing.T) {
	_, tt := homeWithEntry(t)
	tap(t, tt, "儲存", "帳戶")
	tt.Frame()
	wantTexts(t, tt, "TWD -14,580")
}

func TestABalanceReadWhileSendingDoesNotCountTheTransactionTwice(t *testing.T) {
	a, tt := homeWithEntry(t)
	sub := saveEntry(t, a)
	tap(t, tt, "帳戶")
	version, err := a.sync.Send(t.Context(), sub)
	if err != nil {
		t.Fatal(err)
	}
	withTransaction, _ := a.sync.CachedAccounts()
	a.state.AccountsRead(withTransaction, nil)
	tt.Frame()
	wantTexts(t, tt, "TWD -14,580")
	a.state.EntrySent(sub.ID, version, nil)
	if got := a.state.Accounts.Content.Active[1].Balance; got != "TWD -14,580" {
		t.Errorf("送出後玉山的餘額 %s", got)
	}
	a.state.AccountsCached(withTransaction, true)
	if got := a.state.Accounts.Content.Active[1].Balance; got != "TWD -14,580" {
		t.Errorf("送出後讀快取，玉山的餘額 %s", got)
	}
}

func TestAReadThatAlreadyHasTheTransactionShowsItOnce(t *testing.T) {
	a, tt := homeWithEntry(t)
	sub := saveEntry(t, a)
	if _, err := a.sync.Send(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	m, _ := a.sync.CachedMonth("2026-11")
	a.state.HomeRead("2026-11", m, nil)
	tt.Frame()
	wantTexts(t, tt, "TWD -260")
}

func TestTwoTransactionsCanBeSavedInARow(t *testing.T) {
	a, tt := homeWithEntry(t)
	tap(t, tt, "儲存")
	tt.Frame()
	openEntry(t, a, tt)
	tap(t, tt, "7", "收起", "飲食", "宵夜", "玉山", "儲存")
	tt.Frame()
	wantTexts(t, tt, "晚餐", "宵夜", "TWD -267")
}

func TestTheAccountUsedIsRememberedOnThisIPhone(t *testing.T) {
	a, _ := workerApp(t)
	tt := ui.NewTester(a.view, 402, 874)
	openEntry(t, a, tt)
	tap(t, tt, "8", "收起", "飲食", "晚餐", "台新", "電子支付")
	saveEntry(t, a)
	if got := screen.LoadPreferences(a.dataDir).LastExpense; got != (screen.LastUse{PaymentAccountID: "taishin", PaymentMethod: rules.MethodEPay}) {
		t.Errorf("記住 %+v", got)
	}
}

func failedEntry(t *testing.T, err error) (*app, *ui.Tester) {
	t.Helper()
	a, tt := homeWithEntry(t)
	a.entrySent(saveEntry(t, a), 0, err)
	tt.Frame()
	return a, tt
}

func TestAnInputErrorIsShownInTheEntryWithoutSending(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "9", "收起", "儲存")
	tt.Frame()
	wantTexts(t, tt, "沒有存成：支出必須記在一個支出子類別上")
	if a.state.Unsent() != 0 {
		t.Error("還是送出了")
	}
	tap(t, tt, "取消")
	tt.Frame()
	wantTexts(t, tt, "月支出")
}

func TestATransactionThatFailedLeavesTheListAndShowsWhy(t *testing.T) {
	_, tt := failedEntry(t, &rules.InputError{Code: rules.CodeInvalidSubcategory, Message: "子類別已封存"})
	wantTexts(t, tt, "沒有存成：晚餐 TWD 80", "子類別已封存", "TWD -180")
	if tt.HasText("TWD -260") {
		t.Error("沒有存成的交易還算在月支出")
	}
}

func TestAFailedTransactionCanBeChangedAndSavedAgain(t *testing.T) {
	a, tt := failedEntry(t, &rules.InputError{Message: "子類別已封存"})
	tap(t, tt, "修改")
	s, err := a.sync.ReadSettings(t.Context())
	a.state.EntrySettingsRead(s, err)
	tt.Frame()
	tap(t, tt, "午餐", "儲存")
	tt.Frame()
	wantTexts(t, tt, "TWD -260")
	if a.state.Unsent() != 1 || len(a.state.Failed()) != 0 {
		t.Errorf("沒有存好的交易 %d 筆，失敗的 %d 筆", a.state.Unsent(), len(a.state.Failed()))
	}
}

func TestLeavingAFailedTransactionsEntryKeepsItOnTheHomeScreen(t *testing.T) {
	_, tt := failedEntry(t, &rules.InputError{Message: "子類別已封存"})
	tap(t, tt, "修改", "金額", "00", "取消")
	tt.Frame()
	wantTexts(t, tt, "沒有存成：晚餐 TWD 80", "子類別已封存")
	if tt.HasText("TWD 8,000") {
		t.Error("取消的修改留在首頁")
	}
	tap(t, tt, "修改")
	tt.Frame()
	if tt.HasText("8000") {
		t.Error("取消的修改留在記帳頁")
	}
}

func TestManyFailedTransactionsLeaveTheTabsAndTheNextEntryInReach(t *testing.T) {
	a, tt := homeWithEntry(t)
	for range 9 {
		draft := *a.state.Entry
		a.entrySent(saveEntry(t, a), 0, errors.New("連不上"))
		a.state.OpenEntry(today)
		a.state.Entry = &draft
	}
	a.state.CloseEntry()
	tt.Frame()
	click(t, tt, "設定")
	click(t, tt, "首頁")
	click(t, tt, "記一筆")
}

func TestASentTransactionStaysWhenTheCacheIsOfAnotherLedgerVersion(t *testing.T) {
	a, tt := homeWithEntry(t)
	sub := saveEntry(t, a)
	a.entrySent(sub, 20, nil)
	m, _ := a.sync.CachedMonth("2026-11")
	a.state.HomeCached(m, true)
	acc, _ := a.sync.CachedAccounts()
	a.state.AccountsCached(acc, true)
	tt.Frame()
	wantTexts(t, tt, "晚餐", "TWD -260")
	if got := a.state.Accounts.Content.Active[1].Balance; got != "TWD -14,580" {
		t.Errorf("玉山的餘額 %s", got)
	}
}

func TestAReadAfterSendingReplacesWhatWasShown(t *testing.T) {
	a, tt := homeWithEntry(t)
	old, _ := a.sync.CachedMonth("2026-11")
	acc, _ := a.sync.CachedAccounts()
	a.entrySent(saveEntry(t, a), 20, nil)
	a.state.HomeLoading()
	a.state.HomeRead("2026-11", old, nil)
	a.state.AccountsLoading()
	a.state.AccountsRead(acc, nil)
	tt.Frame()
	if tt.HasText("晚餐") || a.state.Accounts.Content.Active[1].Balance != "TWD -14,500" {
		t.Errorf("在另一台刪除的交易還在：%q、%s", tt.Texts(), a.state.Accounts.Content.Active[1].Balance)
	}
}

func TestAReadAfterLoggingInAgainReplacesWhatWasShown(t *testing.T) {
	a, tt := homeWithEntry(t)
	old, _ := a.sync.CachedMonth("2026-11")
	a.state.HomeLoading()
	a.state.HomeRead("2026-11", old, nil)
	a.entrySent(saveEntry(t, a), 20, nil)
	a.state.HomeLoading()
	a.state.HomeRead("2026-11", syncer.Month{}, auth.ErrLoginRequired)
	a.state.AuthStarted()
	a.state.LoginFinished(nil)
	a.state.HomeLoading()
	a.state.HomeRead("2026-11", old, nil)
	tt.Frame()
	if tt.HasText("晚餐") {
		t.Errorf("在另一台刪除的交易還在：%q", tt.Texts())
	}
}

func TestAFailureIsVisibleWhenTheHomeListIsScrolled(t *testing.T) {
	a, tt := homeWithEntry(t)
	m, _ := a.sync.CachedMonth("2026-11")
	for range 40 {
		tx := transactions(t, lunchTx)[0]
		tx.ID = syncer.NewID()
		m.Transactions = append(m.Transactions, tx)
	}
	a.state.HomeRead("2026-11", m, nil)
	sub := saveEntry(t, a)
	tt.Frame()
	tt.Scroll(200, 600, 0, 600)
	a.entrySent(sub, 0, errors.New("連不上"))
	tt.Frame()
	if r, ok := tt.Find("有 1 筆沒有存成，請看列表最上面。"); !ok || r.H == 0 {
		t.Errorf("看不到失敗的提示：%v", r)
	}
}

func TestAReadStartedBeforeSendingDoesNotHideTheTransaction(t *testing.T) {
	a, tt := homeWithEntry(t)
	old, _ := a.sync.CachedMonth("2026-11")
	a.state.HomeLoading()
	a.entrySent(saveEntry(t, a), 20, nil)
	a.state.HomeRead("2026-11", old, nil)
	tt.Frame()
	wantTexts(t, tt, "晚餐", "TWD -260")
}

func TestABalanceCachedWhileSendingDoesNotCountTheTransactionTwice(t *testing.T) {
	a, _ := homeWithEntry(t)
	sub := saveEntry(t, a)
	if _, err := a.sync.Send(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	acc, _ := a.sync.CachedAccounts()
	a.state.AccountsCached(acc, true)
	if got := a.state.Accounts.Content.Active[1].Balance; got != "TWD -14,580" {
		t.Errorf("玉山的餘額 %s", got)
	}
}

func TestSendingAnUnknownResultAgainDoesNotCountTheBalanceTwice(t *testing.T) {
	a, _ := homeWithEntry(t)
	sub := saveEntry(t, a)
	if _, err := a.sync.Send(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	a.entrySent(sub, 0, unconfirmed(t))
	acc, _ := a.sync.CachedAccounts()
	a.state.AccountsRead(acc, nil)
	a.state.SendAgain(a.state.Failed()[0])
	if got := a.state.Accounts.Content.Active[1].Balance; got != "TWD -14,580" {
		t.Errorf("玉山的餘額 %s", got)
	}
}

func TestSavingIntoAnotherMonthDoesNotReadTheHomeScreen(t *testing.T) {
	a, _ := homeWithEntry(t)
	a.state.Entry.Date = "2026-10-31"
	sendEntry(t, a)
	if a.state.Home.NeedsRead() {
		t.Error("記到別的月份後，首頁重讀")
	}
}

func TestAFailedTransactionCanBeDropped(t *testing.T) {
	a, tt := failedEntry(t, errors.New("連不上"))
	tap(t, tt, "不存")
	tt.Frame()
	if a.state.Unsent() != 0 || tt.HasText("沒有存成") {
		t.Errorf("texts %q", tt.Texts())
	}
}

func unconfirmed(t *testing.T) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer srv.Close()
	reads := fakeworker.New(t)
	s := newApp(t, proxy(t, reads, srv), t.TempDir(), t.TempDir()).sync
	_, err := s.Send(t.Context(), syncer.Submission{ID: "x", Changes: []rules.Change{rules.NewTransaction{TxID: "x", CreatedAt: time.Now(), Entry: rules.Transfer{
		Date: today, FromAccountID: "esun", ToAccountID: "taishin", Amount: 1,
	}}}})
	var unconfirmed *syncer.UnconfirmedError
	if !errors.As(err, &unconfirmed) {
		t.Fatalf("錯誤 %v", err)
	}
	return err
}

func proxy(t *testing.T, reads, writes *httptest.Server) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writes.Config.Handler.ServeHTTP(w, r)
			return
		}
		reads.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestAnUnknownResultSendsTheSameTransactionAgain(t *testing.T) {
	a, tt := homeWithEntry(t)
	first := saveEntry(t, a)
	a.entrySent(first, 0, unconfirmed(t))
	tt.Frame()
	wantTexts(t, tt, "不知道有沒有存到：晚餐 TWD 80")
	if _, ok := tt.Find("修改"); ok {
		t.Error("不知道結果的交易可以修改")
	}
	again := a.state.SendAgain(a.state.Failed()[0])
	a.entrySent(again, 0, unconfirmed(t))
	if third := a.state.SendAgain(a.state.Failed()[0]); third.ID != first.ID || again.ID != first.ID {
		t.Errorf("送出編號 %s、%s、%s", first.ID, again.ID, third.ID)
	}
	tt.Frame()
	wantTexts(t, tt, "TWD -260")
}

func TestATransactionWithAnUnknownResultCanBeAbandoned(t *testing.T) {
	a, tt := failedEntry(t, unconfirmed(t))
	tap(t, tt, "不再送")
	tt.Frame()
	if a.state.Unsent() != 0 {
		t.Error("還在")
	}
}

func TestARejectedLoginKeepsTheTransactionUntilTheUserLogsInAgain(t *testing.T) {
	a, tt := failedEntry(t, auth.ErrLoginRequired)
	wantTexts(t, tt, "需要重新登入")
	a.state.AuthStarted()
	a.state.LoginFinished(nil)
	tt.Frame()
	wantTexts(t, tt, "沒有存成：晚餐 TWD 80")
}

func TestLoggingOutWaitsForUnsentTransactions(t *testing.T) {
	_, tt := failedEntry(t, errors.New("連不上"))
	tap(t, tt, "設定")
	tt.Frame()
	wantTexts(t, tt, "還有 1 筆沒有存好。在首頁再送或放棄後，才能登出。", "有 1 筆沒有存成，請看首頁。")
}

func TestLoggingOutDropsTheEntry(t *testing.T) {
	a, _ := entryApp(t, screen.Preferences{})
	a.state.AuthStarted()
	a.state.LogoutFinished(nil)
	if a.state.Entry != nil {
		t.Error("登出後還有記帳頁的內容")
	}
}

func TestTheEntryDateMovesByOneDay(t *testing.T) {
	a, tt := entryApp(t, screen.Preferences{})
	tap(t, tt, "收起", "後一天")
	tt.Frame()
	wantTexts(t, tt, "11/13 星期五")
	if a.state.Entry.Date != "2026-11-13" {
		t.Errorf("交易日 %s", a.state.Entry.Date)
	}
}
