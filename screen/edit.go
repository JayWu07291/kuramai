package screen

import (
	"fmt"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type original struct {
	tx            rules.TransactionRow
	accountIDs    []string
	subcategoryID string
	unfilledItem  string
	amount        int64
	second        recordedAmount
	settledHome   *int64
}

type recordedAmount struct {
	amount   int64
	currency string
}

func editEntry(tx rules.TransactionRow, s rules.Settings) (*Entry, error) {
	content, err := rules.DecodeRow(tx, accountCurrency(s, tx.AccountID))
	if err != nil {
		return nil, err
	}
	return entryOf(tx, content, s)
}

func entryOf(tx rules.TransactionRow, content rules.Entry, s rules.Settings) (*Entry, error) {
	o := &original{tx: tx}
	e := initEntry(tx.Kind, false, "", "", Preferences{}, "")
	e.original, e.paymentChosen = o, true
	e.settings.Set(s)
	var amount int64
	var currency string
	switch c := content.(type) {
	case rules.Expense:
		e.Date.Set(c.Date)
		e.Item.Set(c.Item)
		e.Note.Set(c.Note)
		e.TagIDs.Set(slices.Clone(c.TagIDs))
		e.SubcategoryID.Set(c.SubcategoryID)
		e.MerchantID.Set(c.MerchantID)
		e.AccountID.Set(c.PaymentAccountID)
		e.Method.Set(c.PaymentMethod)
		amount, currency = c.Amount, c.Currency
		o.accountIDs, o.second = []string{c.PaymentAccountID}, recordedAmount{c.HomeAmount, rules.HomeCurrency}
		o.settledHome = c.SettledHomeAmount
	case rules.Income:
		e.Date.Set(c.Date)
		e.Item.Set(c.Item)
		e.Note.Set(c.Note)
		e.TagIDs.Set(slices.Clone(c.TagIDs))
		e.SubcategoryID.Set(c.SubcategoryID)
		e.MerchantID.Set(c.MerchantID)
		e.AccountID.Set(c.PaymentAccountID)
		amount, currency = c.Amount, c.Currency
		o.accountIDs, o.settledHome = []string{c.PaymentAccountID}, c.SettledHomeAmount
	case rules.Transfer:
		e.Date.Set(c.Date)
		e.Item.Set(c.Item)
		e.Note.Set(c.Note)
		e.TagIDs.Set(slices.Clone(c.TagIDs))
		e.AccountID.Set(c.FromAccountID)
		e.ToAccountID.Set(c.ToAccountID)
		from, _ := e.paymentAccount(c.FromAccountID)
		to, _ := e.paymentAccount(c.ToAccountID)
		amount, currency = c.Amount, from.Currency
		o.accountIDs, o.second = []string{c.FromAccountID, c.ToAccountID}, recordedAmount{c.ToAmount, to.Currency}
	default:
		return nil, fmt.Errorf("修改表單不能打開 %s 的交易", tx.Kind)
	}
	e.Amount.setShowing(currency, amount, false)
	e.currency, o.amount = currency, amount
	if o.second.amount != 0 {
		e.Second.setShowing(o.second.currency, o.second.amount, false)
	}
	o.subcategoryID = e.SubcategoryID.Peek()
	if sub, ok := e.recordedSubcategory(); ok {
		e.CategoryID.Set(sub.CategoryID)
		if e.Item.Peek() == sub.Name {
			o.unfilledItem = e.Item.Peek()
			e.Item.Set("")
		}
	}
	return e, nil
}

func (e *Entry) Editing() bool { return e.original != nil }

func (e *Entry) TxID() string {
	if e.original == nil {
		return ""
	}
	return e.original.tx.ID
}

func (e *Entry) Kinds() []rules.Kind {
	switch {
	case !e.Editing():
		return []rules.Kind{rules.KindExpense, rules.KindIncome, rules.KindTransfer}
	case e.Kind.Get() == rules.KindTransfer:
		return []rules.Kind{rules.KindTransfer}
	}
	return []rules.Kind{rules.KindExpense, rules.KindIncome}
}

func (e *Entry) keepsAccount(id string) bool {
	return e.Editing() && slices.Contains(e.original.accountIDs, id)
}

func (e *Entry) keptSettledHome(amount int64) *int64 {
	return ui.Untrack(func() *int64 {
		if home, ok := e.settledHomePreview(amount); ok {
			return &home
		}
		return nil
	})
}

func (e *Entry) recordedSubcategory() (rules.Subcategory, bool) {
	if !e.Editing() {
		return rules.Subcategory{}, false
	}
	subs := e.settings.Get().Subcategories
	i := slices.IndexFunc(subs, func(s rules.Subcategory) bool { return s.ID == e.original.subcategoryID })
	if i < 0 {
		return rules.Subcategory{}, false
	}
	return subs[i], true
}

func (e *Entry) paymentAccount(id string) (rules.PaymentAccount, bool) {
	accounts := e.settings.Get().PaymentAccounts
	i := slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.ID == id })
	if i < 0 {
		return rules.PaymentAccount{}, false
	}
	return accounts[i], true
}

func (e *Entry) itemToSave() string {
	if e.Editing() && e.Item.Peek() == "" && e.SubcategoryID.Peek() == e.original.subcategoryID {
		return e.original.unfilledItem
	}
	return e.Item.Peek()
}

func (a *App) OpenTransaction(id string) {
	tx, ok := a.shownTransaction(id)
	if !ok || !a.settingsReady.Peek() {
		return
	}
	s := a.settingsBase.Peek()
	if tx.Kind == rules.KindCashCount {
		a.openRecordedCount(tx, s)
		return
	}
	if sale, ok := a.recordedSale(tx); ok {
		a.openRecordedSale(tx, sale)
		return
	}
	e, err := editEntry(tx, s)
	if err != nil {
		return
	}
	a.openEntry(e)
}

func (a *App) EntryDelete() (Submission, bool) {
	e := a.EntryState.Entry.Peek()
	if e == nil || !e.Editing() || e.isSending() {
		return Submission{}, false
	}
	tx := e.original.tx
	sub, err := e.prepare(rules.DeleteTransaction{TxID: tx.ID}, tx)
	if err != nil {
		e.Change.Set(FormChange{State: ChangeFailed, Error: errorText(err)})
		return Submission{}, false
	}
	a.CloseEntry()
	return sub, true
}

func accountCurrency(s rules.Settings, id string) string {
	i := slices.IndexFunc(s.PaymentAccounts, func(a rules.PaymentAccount) bool { return a.ID == id })
	if i < 0 {
		return ""
	}
	return s.PaymentAccounts[i].Currency
}

func (a *App) recordedSale(tx rules.TransactionRow) (rules.Transfer, bool) {
	from, ok := a.paymentAccount(tx.AccountID)
	if tx.Kind != rules.KindTransfer || !ok || from.Kind != rules.AccountInvestment {
		return rules.Transfer{}, false
	}
	content, err := rules.DecodeRow(tx, from.Currency)
	t, isTransfer := content.(rules.Transfer)
	return t, err == nil && isTransfer
}
