package main

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo/ui"
)

func stored(t *testing.T, e rules.Entry, currencies ...string) rules.StoredTransaction {
	t.Helper()
	l := rules.NewLedger(0, entrySettings())
	for _, a := range entrySettings().PaymentAccounts {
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
		Changes: []rules.Change{rules.NewTransaction{TxID: "tx", Entry: e, CreatedAt: noon()}}, Now: noon(),
		Rates: rules.Rates{Market: map[string]map[string]int64{"JPY": {"2026-11-11": 21_000_000}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tx, _ := l.Apply(commit, 1).Transaction("tx")
	return tx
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
	a := offlineApp(t)
	a.state.HomeRead("2026-11", syncer.Month{Transactions: []rules.StoredTransaction{tx}, Settings: entrySettings()}, nil)
	tt := tester(a)
	click(t, tt, title)
	a.state.EntrySettingsRead(entrySettings(), nil)
	tt.Frame()
	if a.state.Entry == nil {
		t.Fatal("點了交易，沒有打開修改表單")
	}
	return a, tt
}

func TestEditingStartsWithWhatWasRecorded(t *testing.T) {
	for name, c := range map[string]struct {
		entry rules.Entry
		title string
		want  []string
	}{
		"支出": {expense(func(e *rules.Expense) { e.MerchantID = "bakery" }), "麵包店・拉麵", []string{"修改交易", "240", "11/11 星期三", "麵包店", "付款帳戶"}},
		"收入": {rules.Income{Date: "2026-11-05", Item: "十一月薪資", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 48000, Currency: "TWD"}, "十一月薪資", []string{"修改交易", "48000", "存入帳戶"}},
		"轉帳": {transfer(nil), "提款", []string{"修改交易", "5000", "轉出帳戶", "轉入帳戶"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, tt := editing(t, stored(t, c.entry), c.title)
			wantTexts(t, tt, c.want...)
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
	_, tt := editing(t, stored(t, expense(nil)), "拉麵")
	if got := kindChoices(tt); !slices.Equal(got, []string{"支出", "收入"}) {
		t.Errorf("修改支出時的種類 %q", got)
	}
	_, tt = editing(t, stored(t, transfer(nil)), "提款")
	if got := kindChoices(tt); len(got) != 0 {
		t.Errorf("修改轉帳時的種類 %q", got)
	}
}

func TestEditingTheNoteOfAForeignTransactionKeepsItsAmounts(t *testing.T) {
	tx := stored(t, expense(func(e *rules.Expense) { e.Amount, e.Currency, e.HomeAmount = 100000, "JPY", 220 }), "JPY")
	_, tt := editing(t, tx, "拉麵")
	wantTexts(t, tt, "金額（JPY）", "1000", "實際台幣金額 TWD 220")
}

func TestACashCountDoesNotOpenTheEditForm(t *testing.T) {
	a, tt := homeShows(t, oneRow(screen.HomeRow{Title: "現金盤點", Detail: "現金", Amount: shown("差額 0")}))
	_ = tt.Click("現金盤點")
	if a.state.Entry != nil {
		t.Error("現金盤點打開了修改表單")
	}
}

func deleting(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, tt := editing(t, stored(t, expense(nil)), "拉麵")
	tap(t, tt, "刪除這筆交易")
	tt.Frame()
	wantTexts(t, tt, "刪除這筆交易？")
	return a, tt
}

func TestCancellingTheDeleteKeepsTheTransaction(t *testing.T) {
	a, tt := deleting(t)
	click(t, tt, "不刪除")
	tt.Frame()
	if a.state.Entry == nil || a.state.Unsent() != 0 || tt.HasText("刪除這筆交易？") {
		t.Errorf("表單 %v、沒有存好的 %d 筆", a.state.Entry, a.state.Unsent())
	}
}

func TestADeletedTransactionLeavesTheHomeScreenBeforeItIsSent(t *testing.T) {
	a, tt := deleting(t)
	click(t, tt, "刪除")
	tt.Frame()
	if a.state.Entry != nil || a.state.Unsent() != 1 {
		t.Errorf("表單 %v、沒有存好的 %d 筆", a.state.Entry, a.state.Unsent())
	}
	wantTexts(t, tt, "這個月還沒有交易")
}

func TestADeleteThatFailedPutsTheTransactionBackAndShowsWhy(t *testing.T) {
	a, tt := failedApp(t, func(o *screen.Outgoing) { o.Delete = true })
	wantTexts(t, tt, "沒有刪除：晚餐 TWD 80", "連不上")
	noButtons(t, tt, "修改")
	tap(t, tt, "不刪除")
	tt.Frame()
	if a.state.Unsent() != 0 || tt.HasText("沒有刪除：晚餐 TWD 80") {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestADeleteWithAnUnknownResultSaysSo(t *testing.T) {
	_, tt := failedApp(t, func(o *screen.Outgoing) { o.Delete, o.Unconfirmed = true, true })
	wantTexts(t, tt, "不知道有沒有刪除：晚餐 TWD 80")
	if _, ok := tt.Find("不再送"); !ok {
		t.Error("沒有「不再送」")
	}
}

func TestAConflictCanOnlyBeDropped(t *testing.T) {
	for name, deleted := range map[string]bool{"修改": false, "刪除": true} {
		t.Run(name, func(t *testing.T) {
			_, tt := failedApp(t, func(o *screen.Outgoing) { o.Delete, o.Conflict = deleted, true })
			noButtons(t, tt, "再送 1 次", "修改")
		})
	}
}
