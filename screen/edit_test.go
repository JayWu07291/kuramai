package screen_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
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
		Rates: rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {"2026-11-11": 0.21}}},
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
		PaymentMethod: rules.MethodEPay, Amount: 240_000, Currency: "TWD",
	}
	if change != nil {
		change(&e)
	}
	return e
}

func transfer(change func(*rules.Transfer)) rules.Transfer {
	e := rules.Transfer{Date: "2026-11-11", Item: "提款", FromAccountID: "esun", ToAccountID: "cash", Amount: 5_000_000}
	if change != nil {
		change(&e)
	}
	return e
}

func editing(t *testing.T, tx rules.StoredTransaction) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
	a.HomeRead("2026-11", screen.Month{Transactions: []rules.StoredTransaction{tx}, Settings: entrySettings()}, nil)
	a.OpenTransaction(tx.ID)
	a.EntrySettingsRead(entrySettings(), nil)
	if a.Entry == nil {
		t.Fatal("打開交易，沒有打開修改表單")
	}
	return a
}

func edited(t *testing.T, a *screen.App) rules.Entry {
	t.Helper()
	return save(t, a).Changes[0].(rules.EditTransaction).Entry
}

func TestEditingStartsWithWhatWasRecorded(t *testing.T) {
	for name, c := range map[string]struct {
		entry      rules.Entry
		kind       rules.Kind
		amount     string
		date       string
		merchantID string
	}{
		"支出": {expense(func(e *rules.Expense) {
			e.Note, e.MerchantID, e.TagIDs = "和朋友", "bakery", []string{"trip"}
		}), rules.KindExpense, "240", "11/11 星期三", "bakery"},
		"收入": {rules.Income{Date: "2026-11-05", Item: "十一月薪資", Note: "加班", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 48_000_000, Currency: "TWD"}, rules.KindIncome, "48,000", "11/5 星期四", ""},
		"轉帳": {transfer(func(e *rules.Transfer) { e.Note = "車站" }), rules.KindTransfer, "5,000", "11/11 星期三", ""},
	} {
		t.Run(name, func(t *testing.T) {
			a := editing(t, stored(t, "tx", 3, c.entry))
			e := a.Entry
			if !e.Editing() || e.Kind != c.kind || e.Amount.Display() != c.amount || e.DateLabel() != c.date || e.MerchantID != c.merchantID {
				t.Errorf("修改 %v：種類 %s、金額 %q、交易日 %q、店家 %q", e.Editing(), e.Kind, e.Amount.Display(), e.DateLabel(), e.MerchantID)
			}
			if got := edited(t, a); !sameEntry(got, c.entry) {
				t.Errorf("沒有改就儲存，記下 %+v，要 %+v", got, c.entry)
			}
		})
	}
}

func TestAnEditSendsTheVersionThatWasRead(t *testing.T) {
	a := editing(t, stored(t, "tx", 3, expense(nil)))
	a.HomeRead("2026-11", screen.Month{Transactions: []rules.StoredTransaction{stored(t, "tx", 4, expense(nil))}, Settings: entrySettings()}, nil)
	a.Entry.Note = "車站"
	sub := save(t, a)
	if got, ok := sub.Changes[0].(rules.EditTransaction); !ok || got.TxID != "tx" || got.SeenVersion != 3 {
		t.Errorf("送出 %+v", sub.Changes[0])
	}
}

func TestEditingOffersTheArchivedSubcategoryAndAccountOfTheTransaction(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(func(e *rules.Expense) {
		e.SubcategoryID, e.PaymentAccountID, e.PaymentMethod = "gone", "old", rules.MethodCard
	})))
	e := a.Entry
	if !slices.Contains(names(e.Subcategories()), "封存的點心") || !slices.Contains(names(e.Accounts()), "舊帳戶") {
		t.Errorf("子類別 %q、帳戶 %q", names(e.Subcategories()), names(e.Accounts()))
	}
	e.ChooseSubcategory("lunch")
	e.ChooseSubcategory("gone")
	e.ChooseAccount("esun")
	e.ChooseAccount("old")
	e.ChooseMethod(rules.MethodTransfer)
	got := edited(t, a).(rules.Expense)
	if got.SubcategoryID != "gone" || got.PaymentAccountID != "old" || got.PaymentMethod != rules.MethodTransfer {
		t.Errorf("記下 %+v", got)
	}
}

func TestEditingOffersTheArchivedAccountsOfATransfer(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, transfer(func(e *rules.Transfer) { e.ToAccountID = "old" })))
	if got := edited(t, a).(rules.Transfer); got.ToAccountID != "old" {
		t.Errorf("記下 %+v", got)
	}
}

func TestAnArchivedSubcategoryIsStillOfferedAfterSwitchingTheKindAndBack(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(func(e *rules.Expense) { e.SubcategoryID = "gone" })))
	a.Entry.ChooseKind(rules.KindIncome)
	a.Entry.ChooseKind(rules.KindExpense)
	if got := names(a.Entry.Subcategories()); !slices.Contains(got, "封存的點心") {
		t.Errorf("子類別 %q", got)
	}
}

func TestAnItemEqualToItsSubcategoryNameIsEmptyAndFollowsTheSubcategory(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(func(e *rules.Expense) { e.Item = "" })))
	if got := a.Entry.Item; got != "" {
		t.Errorf("品項框 %q，要空的", got)
	}
	a.Entry.ChooseSubcategory("dinner")
	if got := edited(t, a).(rules.Expense); got.SubcategoryID != "dinner" || got.Item != "" {
		t.Errorf("記下 %+v", got)
	}
}

func TestAnItemStaysWhenItsSubcategoryWasRenamed(t *testing.T) {
	renamed := entrySettings()
	for i := range renamed.Subcategories {
		if renamed.Subcategories[i].ID == "lunch" {
			renamed.Subcategories[i].Name = "中餐"
		}
	}
	for name, read := range map[string]func(a *screen.App){
		"打開前改名":   func(a *screen.App) { a.HomeRead("2026-11", homeOf(t, renamed), nil) },
		"打開後讀到改名": func(*screen.App) {},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			a.HomeRead("2026-11", homeOf(t, entrySettings()), nil)
			read(a)
			a.OpenTransaction("tx")
			a.EntrySettingsRead(renamed, nil)
			a.Entry.Note = "車站"
			if got := edited(t, a).(rules.Expense).Item; got != "午餐" {
				t.Errorf("品項 %q，要午餐", got)
			}
		})
	}
}

func homeOf(t *testing.T, s rules.Settings) screen.Month {
	t.Helper()
	return screen.Month{Transactions: []rules.StoredTransaction{stored(t, "tx", 1, expense(func(e *rules.Expense) { e.Item = "" }))}, Settings: s}
}

func TestAnItemTheUserClearsIsSavedAsTheSubcategoryName(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(nil)))
	a.Entry.Item = ""
	if got := edited(t, a).(rules.Expense).Item; got != "" {
		t.Errorf("品項 %q，要空的，由組裝補成子類別名", got)
	}
}

func TestAnEditedTransactionSwitchesOnlyBetweenExpenseAndIncome(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(nil)))
	if got := a.Entry.Kinds(); !slices.Equal(got, []rules.Kind{rules.KindExpense, rules.KindIncome}) {
		t.Errorf("修改支出時的種類 %q", got)
	}
	a = editing(t, stored(t, "tx", 1, transfer(nil)))
	if got := a.Entry.Kinds(); !slices.Equal(got, []rules.Kind{rules.KindTransfer}) {
		t.Errorf("修改轉帳時的種類 %q", got)
	}
}

func TestSwitchingTheKindOfAnEditedTransactionClearsTheItem(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(nil)))
	a.Entry.ChooseKind(rules.KindIncome)
	a.Entry.ChooseSubcategory("salary")
	if got := edited(t, a).(rules.Income); got.Item != "" || got.SubcategoryID != "salary" || got.Amount != 240_000 {
		t.Errorf("記下 %+v", got)
	}
}

func TestSwitchingTheKindOfAnEditedTransactionKeepsItsAccountAndMethod(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(nil)))
	a.Entry.ChooseKind(rules.KindIncome)
	if got := a.Entry.AccountID; got != "esun" {
		t.Errorf("存入帳戶 %s，要 esun", got)
	}
	a.Entry.ChooseKind(rules.KindExpense)
	a.Entry.ChooseSubcategory("lunch")
	if got := edited(t, a).(rules.Expense); got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("記下 %+v", got)
	}
}

func TestEditingKeepsTheOtherFieldsWhenTheMerchantChanges(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(nil)))
	a.Entry.ChooseMerchant("bakery")
	want := expense(func(e *rules.Expense) { e.MerchantID = "bakery" })
	if got := edited(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAnEditDoesNotChangeTheAccountUsedLast(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(nil)))
	before := a.Preferences
	edited(t, a)
	if a.Preferences != before {
		t.Errorf("上次使用變成 %+v", a.Preferences)
	}
}

func TestEditingTheNoteOfAForeignTransactionKeepsItsAmounts(t *testing.T) {
	for name, c := range map[string]struct {
		entry                    rules.Entry
		currency, amount, second string
		account                  string
	}{
		"外幣帳戶付款": {entry: expense(func(e *rules.Expense) {
			e.PaymentAccountID, e.PaymentMethod, e.Amount, e.Currency = "cash-jpy", rules.MethodCash, 1_000_000, "JPY"
		}), currency: "JPY", amount: "1,000", account: "現金（JPY）"},
		"估算":   {entry: expense(func(e *rules.Expense) { e.PaymentMethod, e.Amount, e.Currency = rules.MethodCard, 1_800_000, "JPY" }), currency: "JPY", amount: "1,800"},
		"電子支付": {entry: expense(func(e *rules.Expense) { e.Amount, e.Currency, e.HomeAmount = 1_000_000, "JPY", 220_000 }), currency: "JPY", second: "實際台幣金額 TWD 220"},
		"兌換": {entry: transfer(func(e *rules.Transfer) {
			e.Item, e.ToAccountID, e.Amount, e.ToAmount = "拉麵", "cash-jpy", 14_500_000, 50_000_000
		}), currency: "TWD", second: "換到的金額 JPY 50,000"},
		"換回台幣": {entry: transfer(func(e *rules.Transfer) {
			e.Item, e.FromAccountID, e.ToAccountID, e.Amount, e.ToAmount = "拉麵", "cash-jpy", "esun", 10_000_000, 2_800_000
		}), currency: "JPY", second: "換到的金額 TWD 2,800"},
	} {
		t.Run(name, func(t *testing.T) {
			a := editing(t, stored(t, "tx", 1, c.entry, "JPY"))
			e := a.Entry
			if e.Amount.Currency != c.currency {
				t.Errorf("金額的幣別 %s，要 %s", e.Amount.Currency, c.currency)
			}
			if c.amount != "" && e.Amount.Display() != c.amount {
				t.Errorf("金額 %q，要 %q", e.Amount.Display(), c.amount)
			}
			if c.second != "" && e.SecondAmount() != c.second {
				t.Errorf("第二個金額 %q，要 %q", e.SecondAmount(), c.second)
			}
			if c.account != "" && !slices.Contains(names(e.Accounts()), c.account) {
				t.Errorf("帳戶沒有 %q：%q", c.account, names(e.Accounts()))
			}
			e.Note = "車站"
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
	a := editing(t, stored(t, "tx", 1, transfer(func(e *rules.Transfer) {
		e.ToAccountID, e.Amount, e.ToAmount = "cash-jpy", 14500, 5000000
	}), "JPY"))
	a.Entry.ToAccountID = "cash"
	if got := edited(t, a).(rules.Transfer); got.ToAmount != 0 || got.ToAccountID != "cash" {
		t.Errorf("記下 %+v", got)
	}
}

func TestTheSecondAmountIsNotUsedForAnotherCurrency(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, transfer(func(e *rules.Transfer) {
		e.ToAccountID, e.Amount, e.ToAmount = "cash-jpy", 14500, 5000000
	}), "JPY"))
	a.Entry.ChooseAccount("cash-jpy")
	a.Entry.ToAccountID = "esun"
	if _, ok := a.EntrySave(noon(), noSave); ok {
		t.Error("5,000,000 JPY 的 2 位小數金額被當成台幣送出")
	}
}

func TestACashCountDoesNotOpenTheEditForm(t *testing.T) {
	a := homeApp(t, screen.Month{Transactions: transactions(t, zeroCountTx)})
	if r := row(t, a, "現金盤點"); r.TxID != "" {
		t.Errorf("現金盤點的列可以打開 %s", r.TxID)
	}
	a.OpenTransaction("count")
	if a.Entry != nil {
		t.Error("現金盤點打開了修改表單")
	}
}

func TestDeletingATransactionProducesDeleteChange(t *testing.T) {
	a := editing(t, stored(t, "tx", 2, expense(nil)))
	a.Entry.AskingDelete = true
	sub, ok := a.EntryDelete()
	if !ok {
		t.Fatalf("不能刪除：%s", a.Entry.Error)
	}
	if a.Entry != nil {
		t.Error("刪除後表單沒有關閉")
	}
	if got, ok := sub.Changes[0].(rules.DeleteTransaction); !ok || got.TxID != "tx" || got.SeenVersion != 2 {
		t.Errorf("送出 %+v", sub.Changes[0])
	}
}

func TestTheEditFormIsNotInTheNextNewEntry(t *testing.T) {
	a := editing(t, stored(t, "tx", 1, expense(nil)))
	a.CloseEntry()
	a.OpenEntry(today)
	if a.Entry.Editing() || a.Entry.Item != "" {
		t.Errorf("新的一筆是修改 %v、品項 %q", a.Entry.Editing(), a.Entry.Item)
	}
}
