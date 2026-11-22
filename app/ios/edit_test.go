package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo/ui"
)

func stored(t *testing.T, id string, version int, e rules.Entry, currencies ...string) rules.StoredTransaction {
	t.Helper()
	l := rules.NewLedger(0, openedSettings())
	for _, a := range openedSettings().PaymentAccounts {
		var err error
		if l, err = l.WithAccount(0, a.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range currencies {
		var err error
		if l, err = l.WithCurrency(0, c, nil); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := l.Assemble(rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: id, Entry: e, CreatedAt: noon()}}, Now: noon(),
		Rates: rules.Rates{Market: map[string]map[string]int64{"JPY": {"2026-11-11": 21_000_000}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tx, _ := l.Apply(commit, 1).Transaction(id)
	tx.Version = version
	return tx
}

func openedSettings() rules.Settings {
	s := entrySettings()
	s.PaymentAccounts = slices.Clone(s.PaymentAccounts)
	for i := range s.PaymentAccounts {
		s.PaymentAccounts[i].Archived = false
	}
	s.Subcategories = slices.Clone(s.Subcategories)
	for i := range s.Subcategories {
		s.Subcategories[i].Archived = false
	}
	return s
}

func expense(change func(*rules.Expense)) rules.Expense {
	e := rules.Expense{
		Date: "2026-11-11", Item: "拉麵", SubcategoryID: "lunch", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodEPay, Amount: 240, Currency: "TWD",
	}
	if change != nil {
		change(&e)
	}
	return e
}

func transfer(change func(*rules.Transfer)) rules.Transfer {
	e := rules.Transfer{Date: "2026-11-11", Item: "提款", FromAccountID: "esun", ToAccountID: "cash", Amount: 5000}
	if change != nil {
		change(&e)
	}
	return e
}

func editing(t *testing.T, tx rules.StoredTransaction, title string) (*app, *ui.Tester) {
	t.Helper()
	a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
	a.state.Preferences = screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}}
	a.state.HomeRead("2026-11", syncer.Month{Transactions: []rules.StoredTransaction{tx}, Settings: entrySettings()}, nil)
	tt := ui.NewTester(a.view, 402, 874)
	click(t, tt, title)
	a.state.EntrySettingsRead(entrySettings(), nil)
	tt.Frame()
	if a.state.Entry == nil {
		t.Fatal("點了交易，沒有打開修改表單")
	}
	return a, tt
}

func edited(t *testing.T, a *app) rules.Entry {
	t.Helper()
	return saveEntry(t, a).Changes[0].(rules.EditTransaction).Entry
}

func TestEditingStartsWithWhatWasRecorded(t *testing.T) {
	for name, c := range map[string]struct {
		entry rules.Entry
		title string
		want  []string
	}{
		"支出": {expense(func(e *rules.Expense) {
			e.Note, e.MerchantID, e.TagIDs = "和朋友", "bakery", []string{"trip"}
		}), "麵包店・拉麵", []string{"修改交易", "240", "11/11 星期三", "麵包店"}},
		"收入": {rules.Income{Date: "2026-11-05", Item: "十一月薪資", Note: "加班", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 48000, Currency: "TWD"}, "十一月薪資", []string{"48000", "存入帳戶"}},
		"轉帳": {transfer(func(e *rules.Transfer) { e.Note = "車站" }), "提款", []string{"5000", "轉出帳戶", "轉入帳戶"}},
	} {
		t.Run(name, func(t *testing.T) {
			a, tt := editing(t, stored(t, "tx", 3, c.entry), c.title)
			wantTexts(t, tt, c.want...)
			if got := edited(t, a); !sameEntry(got, c.entry) {
				t.Errorf("沒有改就儲存，記下 %+v，要 %+v", got, c.entry)
			}
		})
	}
}

func TestAnEditSendsTheVersionThatWasRead(t *testing.T) {
	a, _ := editing(t, stored(t, "tx", 3, expense(nil)), "拉麵")
	a.state.HomeRead("2026-11", syncer.Month{Transactions: []rules.StoredTransaction{stored(t, "tx", 4, expense(nil))}, Settings: entrySettings()}, nil)
	a.state.Entry.Note = "車站"
	sub := saveEntry(t, a)
	if got, ok := sub.Changes[0].(rules.EditTransaction); !ok || got.TxID != "tx" || got.SeenVersion != 3 {
		t.Errorf("送出 %+v", sub.Changes[0])
	}
}

func TestEditingOffersTheArchivedSubcategoryAndAccountOfTheTransaction(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 1, expense(func(e *rules.Expense) {
		e.SubcategoryID, e.PaymentAccountID, e.PaymentMethod = "gone", "old", rules.MethodCard
	})), "拉麵")
	wantTexts(t, tt, "封存的點心", "舊帳戶")
	tap(t, tt, "午餐", "封存的點心", "玉山", "舊帳戶", "轉帳")
	got := edited(t, a).(rules.Expense)
	if got.SubcategoryID != "gone" || got.PaymentAccountID != "old" || got.PaymentMethod != rules.MethodTransfer {
		t.Errorf("記下 %+v", got)
	}
}

func TestEditingOffersTheArchivedAccountsOfATransfer(t *testing.T) {
	a, _ := editing(t, stored(t, "tx", 1, transfer(func(e *rules.Transfer) { e.ToAccountID = "old" })), "提款")
	if got := edited(t, a).(rules.Transfer); got.ToAccountID != "old" {
		t.Errorf("記下 %+v", got)
	}
}

func TestAnArchivedSubcategoryIsStillOfferedAfterSwitchingTheKindAndBack(t *testing.T) {
	_, tt := editing(t, stored(t, "tx", 1, expense(func(e *rules.Expense) { e.SubcategoryID = "gone" })), "拉麵")
	tap(t, tt, "收入", "支出")
	tt.Frame()
	wantTexts(t, tt, "封存的點心")
}

func TestAnItemEqualToItsSubcategoryNameIsEmptyAndFollowsTheSubcategory(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 1, expense(func(e *rules.Expense) { e.Item = "" })), "午餐")
	if got := a.state.Entry.Item; got != "" {
		t.Errorf("品項框 %q，要空的", got)
	}
	tap(t, tt, "晚餐", "儲存")
	tt.Frame()
	wantTexts(t, tt, "晚餐")
	if tt.HasText("午餐") {
		t.Errorf("品項沒有跟著變：%q", tt.Texts())
	}
}

func TestAnItemStaysWhenItsSubcategoryWasRenamed(t *testing.T) {
	renamed := entrySettings()
	renamed.Subcategories[0].Name = "中餐"
	for name, read := range map[string]func(a *app){
		"打開前改名":   func(a *app) { a.state.HomeRead("2026-11", homeOf(t, renamed), nil) },
		"打開後讀到改名": func(*app) {},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(t, "http://127.0.0.1:1", t.TempDir(), t.TempDir())
			a.state.HomeRead("2026-11", homeOf(t, entrySettings()), nil)
			read(a)
			click(t, ui.NewTester(a.view, 402, 874), "午餐")
			a.state.EntrySettingsRead(renamed, nil)
			a.state.Entry.Note = "車站"
			if got := edited(t, a).(rules.Expense).Item; got != "午餐" {
				t.Errorf("品項 %q，要午餐", got)
			}
		})
	}
}

func homeOf(t *testing.T, s rules.Settings) syncer.Month {
	t.Helper()
	return syncer.Month{Transactions: []rules.StoredTransaction{stored(t, "tx", 1, expense(func(e *rules.Expense) { e.Item = "" }))}, Settings: s}
}

func TestAnItemTheUserClearsIsSavedAsTheSubcategoryName(t *testing.T) {
	a, _ := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	a.state.Entry.Item = ""
	if got := edited(t, a).(rules.Expense).Item; got != "" {
		t.Errorf("品項 %q，要空的，由組裝補成子類別名", got)
	}
}

func TestSwitchingTheKindClearsTheItem(t *testing.T) {
	for _, kind := range []string{"收入", "轉帳"} {
		t.Run(kind, func(t *testing.T) {
			a, tt := entryApp(t, screen.Preferences{})
			tap(t, tt, "品項")
			tt.Type("拉麵")
			tap(t, tt, kind)
			tt.Frame()
			if got := a.state.Entry.Item; got != "" {
				t.Errorf("切到%s後，品項 %q", kind, got)
			}
		})
	}
}

func kindChoices(tt *ui.Tester) []string {
	var names []string
	for _, i := range tt.AccessAll() {
		if i.Role == ui.RoleRadio {
			names = append(names, i.Name)
		}
	}
	return names
}

func TestAnEditedTransactionSwitchesOnlyBetweenExpenseAndIncome(t *testing.T) {
	_, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	if got := kindChoices(tt); !slices.Equal(got, []string{"支出", "收入"}) {
		t.Errorf("修改支出時的種類 %q", got)
	}
	_, tt = editing(t, stored(t, "tx", 1, transfer(nil)), "提款")
	if got := kindChoices(tt); len(got) != 0 {
		t.Errorf("修改轉帳時的種類 %q", got)
	}
}

func TestSwitchingTheKindOfAnEditedTransactionClearsTheItem(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	tap(t, tt, "收入", "薪資")
	if got := edited(t, a).(rules.Income); got.Item != "" || got.SubcategoryID != "salary" || got.Amount != 240 {
		t.Errorf("記下 %+v", got)
	}
}

func TestSwitchingTheKindOfAnEditedTransactionKeepsItsAccountAndMethod(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	tap(t, tt, "收入")
	if got := a.state.Entry.AccountID; got != "esun" {
		t.Errorf("存入帳戶 %s，要 esun", got)
	}
	tap(t, tt, "支出", "午餐")
	if got := edited(t, a).(rules.Expense); got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("記下 %+v", got)
	}
}

func TestEditingKeepsTheOtherFieldsWhenTheMerchantChanges(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	tap(t, tt, "不填店家", "麵包店")
	want := expense(func(e *rules.Expense) { e.MerchantID = "bakery" })
	if got := edited(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAnEditDoesNotChangeTheAccountUsedLast(t *testing.T) {
	a, _ := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	before := a.state.Preferences
	edited(t, a)
	if a.state.Preferences != before {
		t.Errorf("上次使用變成 %+v", a.state.Preferences)
	}
}

func TestEditingTheNoteOfAForeignTransactionKeepsItsAmounts(t *testing.T) {
	for name, c := range map[string]struct {
		entry rules.Entry
		want  []string
	}{
		"外幣帳戶付款": {expense(func(e *rules.Expense) {
			e.PaymentAccountID, e.PaymentMethod, e.Amount, e.Currency = "cash-jpy", rules.MethodCash, 100000, "JPY"
		}), []string{"金額（JPY）", "1000", "現金（JPY）"}},
		"估算":   {expense(func(e *rules.Expense) { e.PaymentMethod, e.Amount, e.Currency = rules.MethodCard, 180000, "JPY" }), []string{"金額（JPY）", "1800"}},
		"電子支付": {expense(func(e *rules.Expense) { e.Amount, e.Currency, e.HomeAmount = 100000, "JPY", 220 }), []string{"金額（JPY）", "實際台幣金額 TWD 220"}},
		"兌換": {transfer(func(e *rules.Transfer) {
			e.Item, e.ToAccountID, e.Amount, e.ToAmount = "拉麵", "cash-jpy", 14500, 5000000
		}), []string{"金額（TWD）", "換到的金額 JPY 50,000"}},
		"換回台幣": {transfer(func(e *rules.Transfer) {
			e.Item, e.FromAccountID, e.ToAccountID, e.Amount, e.ToAmount = "拉麵", "cash-jpy", "esun", 1000000, 2800
		}), []string{"金額（JPY）", "換到的金額 TWD 2,800"}},
	} {
		t.Run(name, func(t *testing.T) {
			tx := stored(t, "tx", 1, c.entry, "JPY")
			a, tt := editing(t, tx, "拉麵")
			wantTexts(t, tt, c.want...)
			a.state.Entry.Note = "車站"
			got := edited(t, a)
			withNote, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(withNote, &fields); err != nil {
				t.Fatal(err)
			}
			if fields["note"] != "車站" {
				t.Errorf("備註 %v", fields["note"])
			}
			fields["note"] = ""
			want, err := json.Marshal(c.entry)
			if err != nil {
				t.Fatal(err)
			}
			var wanted map[string]any
			if err := json.Unmarshal(want, &wanted); err != nil {
				t.Fatal(err)
			}
			for k, v := range wanted {
				if !sameEntry(fields[k], v) {
					t.Errorf("%s 變成 %v，要 %v", k, fields[k], v)
				}
			}
		})
	}
}

func TestTheSecondAmountLeavesWhenTheAccountsHaveOneCurrency(t *testing.T) {
	a, _ := editing(t, stored(t, "tx", 1, transfer(func(e *rules.Transfer) {
		e.ToAccountID, e.Amount, e.ToAmount = "cash-jpy", 14500, 5000000
	}), "JPY"), "提款")
	a.state.Entry.ToAccountID = "cash"
	if got := edited(t, a).(rules.Transfer); got.ToAmount != 0 || got.ToAccountID != "cash" {
		t.Errorf("記下 %+v", got)
	}
}

func TestTheSecondAmountIsNotUsedForAnotherCurrency(t *testing.T) {
	a, _ := editing(t, stored(t, "tx", 1, transfer(func(e *rules.Transfer) {
		e.ToAccountID, e.Amount, e.ToAmount = "cash-jpy", 14500, 5000000
	}), "JPY"), "提款")
	a.state.Entry.ChooseAccount("cash-jpy")
	a.state.Entry.ToAccountID = "esun"
	if _, ok := a.state.EntrySave(noon(), a.savePreferences); ok {
		t.Error("5,000,000 JPY 的 2 位小數金額被當成台幣送出")
	}
}

func TestACashCountDoesNotOpenTheEditForm(t *testing.T) {
	a := homeApp(t, syncer.Month{Transactions: transactions(t, zeroCountTx)})
	tt := homeTester(t, a)
	_ = tt.Click("現金盤點")
	if a.state.Entry != nil {
		t.Error("現金盤點打開了修改表單")
	}
}

func TestATransactionBeingSentCannotBeOpened(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	sub := saveEntry(t, a)
	tt.Frame()
	_ = tt.Click("拉麵")
	if a.state.Entry != nil {
		t.Error("送出中的交易打開了修改表單")
	}
	a.entrySent(sub, 10, nil)
	tt.Frame()
	click(t, tt, "拉麵")
	if a.state.Entry == nil {
		t.Error("送出後打不開修改表單")
	}
}

func TestATransactionWithAnUnknownResultCannotBeOpened(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	a.entrySent(saveEntry(t, a), 0, unconfirmed(t))
	a.state.OpenTransaction("tx")
	if a.state.Entry != nil {
		t.Error("不知道結果的修改還在，卻打開了修改表單")
	}
	tt.Frame()
	tap(t, tt, "不再送")
	a.state.OpenTransaction("tx")
	if a.state.Entry == nil {
		t.Error("放棄後打不開修改表單")
	}
}

func deleting(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, commits := workerApp(t)
	m, err := a.sync.ReadMonth(t.Context(), "2026-11")
	a.state.HomeRead("2026-11", m, err)
	tt := ui.NewTester(a.view, 402, 874)
	click(t, tt, "午餐")
	s, err := a.sync.ReadSettings(t.Context())
	a.state.EntrySettingsRead(s, err)
	tt.Frame()
	tap(t, tt, "刪除這筆交易")
	tt.Frame()
	wantTexts(t, tt, "刪除這筆交易？")
	if n := len(commits()); n != 0 {
		t.Errorf("確認前送出 %d 次", n)
	}
	return a, tt
}

func TestCancellingTheDeleteKeepsTheTransaction(t *testing.T) {
	a, tt := deleting(t)
	click(t, tt, "不刪除")
	tt.Frame()
	if a.state.Entry == nil || a.state.Unsent() != 0 || tt.HasText("刪除這筆交易？") {
		t.Errorf("表單 %v、沒有存好的 %d 筆", a.state.Entry, a.state.Unsent())
	}
	a.state.CloseEntry()
	tt.Frame()
	wantTexts(t, tt, "午餐", "TWD -180")
}

func TestADeletedTransactionLeavesTheHomeScreenBeforeItIsSent(t *testing.T) {
	a, tt := deleting(t)
	click(t, tt, "刪除")
	tt.Frame()
	if a.state.Entry != nil || tt.HasText("午餐") || a.state.Unsent() != 1 {
		t.Errorf("texts %q", tt.Texts())
	}
	wantTexts(t, tt, "這個月還沒有交易", "TWD 0")
}

func deleted(t *testing.T) (*app, *ui.Tester, syncer.Submission) {
	t.Helper()
	a, tt := deleting(t)
	sub, ok := a.state.EntryDelete()
	if !ok {
		t.Fatalf("不能刪除：%s", a.state.Entry.Error)
	}
	tt.Frame()
	return a, tt, sub
}

func TestADeleteSendsTheVersionThatWasRead(t *testing.T) {
	_, _, sub := deleted(t)
	if got, ok := sub.Changes[0].(rules.DeleteTransaction); !ok || got.SeenVersion != 1 || got.TxID == "" {
		t.Errorf("送出 %+v", sub.Changes[0])
	}
}

func TestADeleteThatFailedPutsTheTransactionBackAndShowsWhy(t *testing.T) {
	a, tt, sub := deleted(t)
	a.entrySent(sub, 0, errors.New("連不上"))
	tt.Frame()
	wantTexts(t, tt, "午餐", "TWD -180", "沒有刪除：午餐 TWD 180", "連不上")
	if _, ok := tt.Find("修改"); ok {
		t.Error("沒有刪除的交易有「修改」")
	}
	tap(t, tt, "不刪除")
	tt.Frame()
	if a.state.Unsent() != 0 || tt.HasText("沒有刪除：午餐 TWD 180") {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestADeleteWithAnUnknownResultSaysSo(t *testing.T) {
	a, tt, sub := deleted(t)
	a.entrySent(sub, 0, unconfirmed(t))
	tt.Frame()
	wantTexts(t, tt, "不知道有沒有刪除：午餐 TWD 180")
	if _, ok := tt.Find("不再送"); !ok {
		t.Error("沒有「不再送」")
	}
}

var conflictable = map[string]func(t *testing.T) (*app, *ui.Tester, syncer.Submission){
	"修改": func(t *testing.T) (*app, *ui.Tester, syncer.Submission) {
		a, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
		return a, tt, saveEntry(t, a)
	},
	"刪除": deleted,
}

func TestAConflictShowsAnErrorAndReadsTheMonthAgain(t *testing.T) {
	for name, open := range conflictable {
		t.Run(name, func(t *testing.T) {
			a, tt, sub := open(t)
			a.entrySent(sub, 0, &rules.ConflictError{TxID: "tx", Seen: 1, Current: 2})
			if !a.state.Home.NeedsRead() {
				t.Error("衝突後首頁不重讀")
			}
			tt.Frame()
			wantTexts(t, tt, "另一台裝置改過或刪除了這筆交易")
		})
	}
}

func TestAConflictCanOnlyBeDropped(t *testing.T) {
	for name, open := range conflictable {
		t.Run(name, func(t *testing.T) {
			a, tt, sub := open(t)
			a.entrySent(sub, 0, &rules.ConflictError{TxID: "tx", Seen: 1, Current: 2})
			tt.Frame()
			for _, button := range []string{"再送 1 次", "修改"} {
				if _, ok := tt.Find(button); ok {
					t.Errorf("衝突有 %q", button)
				}
			}
		})
	}
}

func TestAnUnansweredEditThatWasNeverWrittenHasAKnownResult(t *testing.T) {
	for name, err := range map[string]error{
		"衝突":   &rules.ConflictError{TxID: "tx", Seen: 1, Current: 2},
		"被拒絕":  &syncer.StatusError{Status: http.StatusBadRequest, Message: "格式錯誤"},
		"輸入錯誤": &rules.InputError{Message: "付款帳戶已封存"},
	} {
		t.Run(name, func(t *testing.T) {
			a, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
			sub := saveEntry(t, a)
			a.entrySent(sub, 0, unconfirmed(t))
			a.state.SendAgain(a.state.Failed()[0])
			a.entrySent(sub, 0, err)
			tt.Frame()
			wantTexts(t, tt, "沒有存成：拉麵 TWD 240")
		})
	}
}

func TestAFailedEditCanBeChangedAndStillEditsTheSameTransaction(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 3, expense(nil)), "拉麵")
	a.state.Entry.Note = "車站"
	a.entrySent(saveEntry(t, a), 0, errors.New("連不上"))
	tt.Frame()
	tap(t, tt, "修改")
	a.state.EntrySettingsRead(entrySettings(), nil)
	tt.Frame()
	wantTexts(t, tt, "修改交易")
	if a.state.Entry.Note != "車站" {
		t.Errorf("備註 %q", a.state.Entry.Note)
	}
	sub := saveEntry(t, a)
	if got, ok := sub.Changes[0].(rules.EditTransaction); !ok || got.SeenVersion != 3 || a.state.Unsent() != 1 {
		t.Errorf("送出 %+v，沒有存好的 %d 筆", sub.Changes[0], a.state.Unsent())
	}
}

func TestTheEditFormIsNotInTheNextNewEntry(t *testing.T) {
	a, tt := editing(t, stored(t, "tx", 1, expense(nil)), "拉麵")
	tap(t, tt, "取消")
	tt.Frame()
	click(t, tt, "記一筆")
	tt.Frame()
	if tt.HasText("刪除這筆交易") || a.state.Entry.Item != "" {
		t.Errorf("texts %q", tt.Texts())
	}
}
