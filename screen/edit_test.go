package screen_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func stored(t *testing.T, id string, e rules.Entry, _ ...string) rules.TransactionRow {
	t.Helper()
	l := rules.NewLedger(0, openedSettings())
	commit, err := l.Assemble(rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: id, Entry: e, CreatedAt: noon()}}, Now: noon(),
		Rates: rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {"2026-11-11": 0.21}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tx, _ := l.Apply(commit, 1).Transaction(id)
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

func editing(t *testing.T, tx rules.TransactionRow) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
	useSettings(a, entrySettings())
	a.SetHomeMonth(monthOf(tx))
	a.OpenTransaction(tx.ID)
	if a.EntryState.Entry.Get() == nil {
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
			a := editing(t, stored(t, "tx", c.entry))
			e := a.EntryState.Entry.Get()
			if !e.Editing() || e.Kind.Get() != c.kind || e.Amount.Display() != c.amount || e.DateLabel() != c.date || e.MerchantID.Get() != c.merchantID {
				t.Errorf("修改 %v：種類 %s、金額 %q、交易日 %q、店家 %q", e.Editing(), e.Kind.Get(), e.Amount.Display(), e.DateLabel(), e.MerchantID.Get())
			}
			if got := edited(t, a); !sameEntry(got, c.entry) {
				t.Errorf("沒有改就儲存，記下 %+v，要 %+v", got, c.entry)
			}
		})
	}
}

func TestEditingOffersTheArchivedSubcategoryAndAccountOfTheTransaction(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(func(e *rules.Expense) {
		e.SubcategoryID, e.PaymentAccountID, e.PaymentMethod = "gone", "old", rules.MethodCard
	})))
	e := a.EntryState.Entry.Get()
	if !slices.Contains(names(e.Subcategories()), "封存的點心") || !slices.Contains(names(e.Accounts()), "舊帳戶") {
		t.Errorf("子類別 %q、帳戶 %q", names(e.Subcategories()), names(e.Accounts()))
	}
	e.ChooseSubcategory("lunch")
	e.ChooseSubcategory("gone")
	e.ChooseAccount("esun")
	e.ChooseAccount("old")
	e.ChooseMethod(rules.MethodRemit)
	got := edited(t, a).(rules.Expense)
	if got.SubcategoryID != "gone" || got.PaymentAccountID != "old" || got.PaymentMethod != rules.MethodRemit {
		t.Errorf("記下 %+v", got)
	}
}

func TestEditingOffersTheArchivedAccountsOfATransfer(t *testing.T) {
	a := editing(t, stored(t, "tx", transfer(func(e *rules.Transfer) { e.ToAccountID = "old" })))
	if got := edited(t, a).(rules.Transfer); got.ToAccountID != "old" {
		t.Errorf("記下 %+v", got)
	}
}

func TestAnArchivedSubcategoryIsStillOfferedAfterSwitchingTheKindAndBack(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(func(e *rules.Expense) { e.SubcategoryID = "gone" })))
	a.EntryState.Entry.Get().ChooseKind(rules.KindIncome)
	a.EntryState.Entry.Get().ChooseKind(rules.KindExpense)
	if got := names(a.EntryState.Entry.Get().Subcategories()); !slices.Contains(got, "封存的點心") {
		t.Errorf("子類別 %q", got)
	}
}

func TestAnItemEqualToItsSubcategoryNameIsEmptyAndFollowsTheSubcategory(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(func(e *rules.Expense) { e.Item = "" })))
	if got := a.EntryState.Entry.Get().Item.Get(); got != "" {
		t.Errorf("品項框 %q，要空的", got)
	}
	a.EntryState.Entry.Get().ChooseSubcategory("dinner")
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
		"打開前改名":   func(a *screen.App) { useSettings(a, renamed) },
		"打開後讀到改名": func(*screen.App) {},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			useSettings(a, entrySettings())
			a.SetHomeMonth(monthOf(stored(t, "tx", expense(func(e *rules.Expense) { e.Item = "" }))))
			read(a)
			a.OpenTransaction("tx")
			useSettings(a, renamed)
			a.EntryState.Entry.Get().Note.Set("車站")
			if got := edited(t, a).(rules.Expense).Item; got != "午餐" {
				t.Errorf("品項 %q，要午餐", got)
			}
		})
	}
}

func TestAnItemTheUserClearsIsSavedAsTheSubcategoryName(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	a.EntryState.Entry.Get().Item.Set("")
	if got := edited(t, a).(rules.Expense).Item; got != "" {
		t.Errorf("品項 %q，要空的，由組裝補成子類別名", got)
	}
}

func TestAnEditedTransactionSwitchesOnlyBetweenExpenseAndIncome(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	if got := a.EntryState.Entry.Get().Kinds(); !slices.Equal(got, []rules.Kind{rules.KindExpense, rules.KindIncome}) {
		t.Errorf("修改支出時的種類 %q", got)
	}
	a = editing(t, stored(t, "tx", transfer(nil)))
	if got := a.EntryState.Entry.Get().Kinds(); !slices.Equal(got, []rules.Kind{rules.KindTransfer}) {
		t.Errorf("修改轉帳時的種類 %q", got)
	}
}

func TestSwitchingTheKindOfAnEditedTransactionClearsTheItem(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	a.EntryState.Entry.Get().ChooseKind(rules.KindIncome)
	a.EntryState.Entry.Get().ChooseSubcategory("salary")
	if got := edited(t, a).(rules.Income); got.Item != "" || got.SubcategoryID != "salary" || got.Amount != 240_000 {
		t.Errorf("記下 %+v", got)
	}
}

func TestSwitchingTheKindOfAnEditedTransactionKeepsItsAccountAndMethod(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	a.EntryState.Entry.Get().ChooseKind(rules.KindIncome)
	if got := a.EntryState.Entry.Get().AccountID.Get(); got != "esun" {
		t.Errorf("存入帳戶 %s，要 esun", got)
	}
	a.EntryState.Entry.Get().ChooseKind(rules.KindExpense)
	a.EntryState.Entry.Get().ChooseSubcategory("lunch")
	if got := edited(t, a).(rules.Expense); got.PaymentAccountID != "esun" || got.PaymentMethod != rules.MethodEPay {
		t.Errorf("記下 %+v", got)
	}
}

func TestEditingKeepsTheOtherFieldsWhenTheMerchantChanges(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	a.EntryState.Entry.Get().ChooseMerchant("bakery")
	want := expense(func(e *rules.Expense) { e.MerchantID = "bakery" })
	if got := edited(t, a); !sameEntry(got, want) {
		t.Errorf("記下 %+v，要 %+v", got, want)
	}
}

func TestAnEditDoesNotChangeTheAccountUsedLast(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	before := a.EntryState.Preferences.Get()
	edited(t, a)
	if a.EntryState.Preferences.Get() != before {
		t.Errorf("上次使用變成 %+v", a.EntryState.Preferences.Get())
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
		"電子支付": {entry: expense(func(e *rules.Expense) { e.Amount, e.Currency, e.HomeAmount = 1_000_000, "JPY", 220_000 }), currency: "JPY", second: "實際扣款 NT$220"},
		"兌換": {entry: transfer(func(e *rules.Transfer) {
			e.Item, e.ToAccountID, e.Amount, e.ToAmount = "拉麵", "cash-jpy", 14_500_000, 50_000_000
		}), currency: "TWD", second: "換到的金額 ¥50,000"},
		"換回台幣": {entry: transfer(func(e *rules.Transfer) {
			e.Item, e.FromAccountID, e.ToAccountID, e.Amount, e.ToAmount = "拉麵", "cash-jpy", "esun", 10_000_000, 2_800_000
		}), currency: "JPY", second: "換到的金額 $2,800"},
	} {
		t.Run(name, func(t *testing.T) {
			a := editing(t, stored(t, "tx", c.entry, "JPY"))
			e := a.EntryState.Entry.Get()
			if e.Amount.Currency.Get() != c.currency {
				t.Errorf("金額的幣別 %s，要 %s", e.Amount.Currency.Get(), c.currency)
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
			e.Note.Set("車站")
			got := edited(t, a)
			withNote, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(withNote, &fields); err != nil {
				t.Fatal(err)
			}
			if fields["Note"] != "車站" {
				t.Errorf("備註 %v", fields["Note"])
			}
			fields["Note"] = ""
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
	a := editing(t, stored(t, "tx", transfer(func(e *rules.Transfer) {
		e.ToAccountID, e.Amount, e.ToAmount = "cash-jpy", 14500, 5000000
	}), "JPY"))
	a.EntryState.Entry.Get().ToAccountID.Set("cash")
	if got := edited(t, a).(rules.Transfer); got.ToAmount != 0 || got.ToAccountID != "cash" {
		t.Errorf("記下 %+v", got)
	}
}

func TestTheSecondAmountIsNotUsedForAnotherCurrency(t *testing.T) {
	a := editing(t, stored(t, "tx", transfer(func(e *rules.Transfer) {
		e.ToAccountID, e.Amount, e.ToAmount = "cash-jpy", 14500, 5000000
	}), "JPY"))
	a.EntryState.Entry.Get().ChooseAccount("cash-jpy")
	a.EntryState.Entry.Get().ToAccountID.Set("esun")
	if _, ok := a.EntrySave(noon(), noSave); ok {
		t.Error("5,000,000 JPY 的 2 位小數金額被當成台幣送出")
	}
}

func TestACashCountDoesNotOpenTheEditForm(t *testing.T) {
	a := homeApp(t, monthOf(zeroCountTx))
	if r := row(t, a, "盤點"); r.TxID != "" {
		t.Errorf("現金盤點的列可以打開 %s", r.TxID)
	}
	a.OpenTransaction("count")
	if a.EntryState.Entry.Get() != nil {
		t.Error("現金盤點打開了修改表單")
	}
}

func TestDeletingATransactionProducesDeleteChange(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	a.EntryState.Entry.Get().AskingDelete.Set(true)
	sub, ok := a.EntryDelete()
	if !ok {
		t.Fatalf("不能刪除：%s", a.EntryState.Entry.Get().Change.Get().Error)
	}
	if a.EntryState.Entry.Get() != nil {
		t.Error("刪除後表單沒有關閉")
	}
	if got, ok := sub.Changes[0].(rules.DeleteTransaction); !ok || got.TxID != "tx" {
		t.Errorf("送出 %+v", sub.Changes[0])
	}
}

func TestTheEditFormIsNotInTheNextNewEntry(t *testing.T) {
	a := editing(t, stored(t, "tx", expense(nil)))
	a.CloseEntry()
	a.OpenEntry(today)
	if a.EntryState.Entry.Get().Editing() || a.EntryState.Entry.Get().Item.Get() != "" {
		t.Errorf("新的一筆是修改 %v、品項 %q", a.EntryState.Entry.Get().Editing(), a.EntryState.Entry.Get().Item.Get())
	}
}

func settledExpense() rules.Expense {
	home := int64(2_150_000)
	return expense(func(e *rules.Expense) {
		e.PaymentMethod, e.Amount, e.Currency, e.SettledHomeAmount = rules.MethodCard, 10_000_000, "JPY", &home
	})
}

func settledIncome() rules.Income {
	home := int64(2_150_000)
	return rules.Income{
		Date: "2026-11-11", Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "esun",
		Amount: 10_000_000, Currency: "JPY", SettledHomeAmount: &home,
	}
}

const settledShown = "NT$2,150・已核銷"

func editingSettled(t *testing.T, entry rules.Entry) (*screen.App, *screen.Entry) {
	t.Helper()
	a := editing(t, stored(t, "tx", entry))
	useSettings(a, openedSettings())
	e := a.EntryState.Entry.Get()
	if got := e.Converted(); got != settledShown {
		t.Fatalf("打開時換算 %q，要 %q", got, settledShown)
	}
	if currency, date, ok := e.RateWanted(); ok {
		t.Fatalf("打開時要了匯率 %s %s", currency, date)
	}
	return a, e
}

func TestEditingOtherFieldsKeepsTheSettledHomeAmount(t *testing.T) {
	type edit struct {
		change func(e *screen.Entry)
		want   func(e *rules.Expense)
	}
	for name, c := range map[string]edit{
		"沒有改": {func(*screen.Entry) {}, func(*rules.Expense) {}},
		"備註":  {func(e *screen.Entry) { e.Note.Set("車站") }, func(e *rules.Expense) { e.Note = "車站" }},
		"品項":  {func(e *screen.Entry) { e.Item.Set("機票") }, func(e *rules.Expense) { e.Item = "機票" }},
		"店家":  {func(e *screen.Entry) { e.ChooseMerchant("bakery") }, func(e *rules.Expense) { e.MerchantID = "bakery" }},
		"標籤":  {func(e *screen.Entry) { e.ToggleTag("trip") }, func(e *rules.Expense) { e.TagIDs = []string{"trip"} }},
		"改了日期又改回": {func(e *screen.Entry) {
			e.ShiftDate(-1)
			e.ShiftDate(1)
		}, func(*rules.Expense) {}},
	} {
		t.Run("支出／"+name, func(t *testing.T) {
			a, e := editingSettled(t, settledExpense())
			c.change(e)
			assertKeptSettled(t, e)
			want := settledExpense()
			c.want(&want)
			if got := edited(t, a); !sameEntry(got, want) {
				t.Errorf("記下 %+v，要 %+v", got, want)
			}
		})
		t.Run("收入／"+name, func(t *testing.T) {
			a, e := editingSettled(t, settledIncome())
			c.change(e)
			assertKeptSettled(t, e)
			want, fields := settledIncome(), rules.Expense{Item: "退稅"}
			c.want(&fields)
			want.Note, want.Item, want.MerchantID, want.TagIDs = fields.Note, fields.Item, fields.MerchantID, fields.TagIDs
			if got := edited(t, a); !sameEntry(got, want) {
				t.Errorf("記下 %+v，要 %+v", got, want)
			}
		})
	}
	t.Run("支出／子類別", func(t *testing.T) {
		a, e := editingSettled(t, settledExpense())
		e.ChooseSubcategory("dinner")
		assertKeptSettled(t, e)
		want := settledExpense()
		want.SubcategoryID = "dinner"
		if got := edited(t, a); !sameEntry(got, want) {
			t.Errorf("記下 %+v，要 %+v", got, want)
		}
	})
	t.Run("收入／子類別", func(t *testing.T) {
		a, e := editingSettled(t, settledIncome())
		e.ChooseSubcategory("family")
		assertKeptSettled(t, e)
		want := settledIncome()
		want.SubcategoryID = "family"
		if got := edited(t, a); !sameEntry(got, want) {
			t.Errorf("記下 %+v，要 %+v", got, want)
		}
	})
	t.Run("支出／刷卡改匯款", func(t *testing.T) {
		a, e := editingSettled(t, settledExpense())
		e.ChooseMethod(rules.MethodRemit)
		assertKeptSettled(t, e)
		want := settledExpense()
		want.PaymentMethod = rules.MethodRemit
		if got := edited(t, a); !sameEntry(got, want) {
			t.Errorf("記下 %+v，要 %+v", got, want)
		}
	})
}

func assertKeptSettled(t *testing.T, e *screen.Entry) {
	t.Helper()
	if got := e.Converted(); got != settledShown {
		t.Errorf("換算 %q，要 %q", got, settledShown)
	}
	if currency, date, ok := e.RateWanted(); ok {
		t.Errorf("保留實際台幣時要了匯率 %s %s", currency, date)
	}
}

func settledHome(t *testing.T, e rules.Entry) *int64 {
	t.Helper()
	switch e := e.(type) {
	case rules.Expense:
		return e.SettledHomeAmount
	case rules.Income:
		return e.SettledHomeAmount
	}
	t.Fatalf("記下 %T，要支出或收入", e)
	return nil
}

func TestChangingWhatWasSettledGoesBackToTheEstimate(t *testing.T) {
	for name, c := range map[string]struct {
		change     func(e *screen.Entry)
		rateWanted string
	}{
		"交易日":     {func(e *screen.Entry) { e.ShiftDate(-1) }, "JPY 2026-11-10"},
		"幣別":      {func(e *screen.Entry) { e.ChooseCurrency("USD") }, "USD 2026-11-11"},
		"改成台幣":    {func(e *screen.Entry) { e.ChooseCurrency("TWD") }, ""},
		"原幣金額":    {func(e *screen.Entry) { press(e, screen.KeyClear, "9", "0", "0") }, "JPY 2026-11-11"},
		"另一個台幣帳戶": {func(e *screen.Entry) { e.ChooseAccount("old") }, "JPY 2026-11-11"},
		"外幣帳戶":    {func(e *screen.Entry) { e.ChooseAccount("cash-jpy") }, "JPY 2026-11-11"},
		"種類": {func(e *screen.Entry) {
			if e.Kind.Get() == rules.KindExpense {
				e.ChooseKind(rules.KindIncome)
				e.ChooseSubcategory("salary")
				return
			}
			e.ChooseKind(rules.KindExpense)
			e.ChooseMethod(rules.MethodCard)
			e.ChooseSubcategory("lunch")
		}, "JPY 2026-11-11"},
	} {
		for kind, entry := range map[string]rules.Entry{"支出": settledExpense(), "收入": settledIncome()} {
			t.Run(kind+"／"+name, func(t *testing.T) {
				a, e := editingSettled(t, entry)
				c.change(e)
				if got := e.Converted(); strings.Contains(got, "已核銷") {
					t.Errorf("換算 %q，要退回估算", got)
				}
				wanted := ""
				if currency, date, ok := e.RateWanted(); ok {
					wanted = currency + " " + date
				}
				if wanted != c.rateWanted {
					t.Errorf("要的匯率 %q，要 %q", wanted, c.rateWanted)
				}
				if got := settledHome(t, edited(t, a)); got != nil {
					t.Errorf("記下實際台幣 %d，要清掉", *got)
				}
			})
		}
	}
	t.Run("支出／電子支付", func(t *testing.T) {
		a, e := editingSettled(t, settledExpense())
		e.ChooseMethod(rules.MethodEPay)
		if got := e.Converted(); got != "" {
			t.Errorf("換算 %q，要空的", got)
		}
		if currency, date, ok := e.RateWanted(); !ok || currency != "JPY" || date != "2026-11-11" {
			t.Errorf("要的匯率 %s %s %v", currency, date, ok)
		}
		e.ChooseSecond(true)
		press(e, "2", "2", "0", "0")
		if got := edited(t, a).(rules.Expense); got.SettledHomeAmount != nil || got.HomeAmount != 2_200_000 {
			t.Errorf("記下 %+v，要實際扣款 2,200、沒有核銷的實際台幣", got)
		}
	})
}

func TestASettledRefundAndAZeroAreShownAsTheyAre(t *testing.T) {
	for want, home := range map[string]int64{"NT$-2,150・已核銷": -2_150_000, "NT$0・已核銷": 0} {
		t.Run(want, func(t *testing.T) {
			entry := settledExpense()
			entry.Amount, entry.SettledHomeAmount = -10_000_000, &home
			a := editing(t, stored(t, "tx", entry))
			if got := a.EntryState.Entry.Get().Converted(); got != want {
				t.Errorf("換算 %q，要 %q", got, want)
			}
			if got := edited(t, a); !sameEntry(got, entry) {
				t.Errorf("記下 %+v，要 %+v", got, entry)
			}
		})
	}
}
