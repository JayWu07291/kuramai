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
	e.original = o
	e.settings.Set(s)
	m := entryFSM{kind: tx.Kind, amount: srcEditOriginal}
	var currency, item, accountID, toAccountID string
	var method rules.PaymentMethod
	switch c := content.(type) {
	case rules.Expense:
		e.Date.Set(c.Date)
		e.Note.Set(c.Note)
		e.TagIDs.Set(slices.Clone(c.TagIDs))
		o.subcategoryID, m.merchant.id = c.SubcategoryID, c.MerchantID
		item, accountID, method = c.Item, c.PaymentAccountID, c.PaymentMethod
		o.amount, currency = c.Amount, c.Currency
		o.accountIDs, o.second = []string{c.PaymentAccountID}, recordedAmount{c.HomeAmount, rules.HomeCurrency}
		o.settledHome = c.SettledHomeAmount
	case rules.Income:
		e.Date.Set(c.Date)
		e.Note.Set(c.Note)
		e.TagIDs.Set(slices.Clone(c.TagIDs))
		o.subcategoryID, m.merchant.id = c.SubcategoryID, c.MerchantID
		item, accountID = c.Item, c.PaymentAccountID
		o.amount, currency = c.Amount, c.Currency
		o.accountIDs, o.settledHome = []string{c.PaymentAccountID}, c.SettledHomeAmount
	case rules.Transfer:
		e.Date.Set(c.Date)
		e.Note.Set(c.Note)
		e.TagIDs.Set(slices.Clone(c.TagIDs))
		item, accountID, toAccountID = c.Item, c.FromAccountID, c.ToAccountID
		o.amount, currency = c.Amount, accountCurrency(s, c.FromAccountID)
		o.accountIDs, o.second = []string{c.FromAccountID, c.ToAccountID}, recordedAmount{c.ToAmount, accountCurrency(s, c.ToAccountID)}
	default:
		return nil, fmt.Errorf("修改表單不能打開 %s 的交易", tx.Kind)
	}
	if sub, ok := o.subcategory(s); ok && item == sub.Name {
		o.unfilledItem, item = item, ""
	}
	e.Amount.setShowing(currency, o.amount, false)
	if o.second.amount != 0 {
		e.Second.setShowing(o.second.currency, o.second.amount, false)
		m.second = srcEditOriginal
	}
	m.subcategory = layer2Slot[string]{o.subcategoryID, srcEditOriginal}
	m.item = layer2Slot[string]{item, srcEditOriginal}
	m.account = layer2Slot[string]{accountID, srcEditOriginal}
	m.toAccount = layer2Slot[string]{toAccountID, srcEditOriginal}
	m.currency = layer2Slot[string]{currency, srcEditOriginal}
	if method != "" {
		m.method = layer2Slot[rules.PaymentMethod]{method, srcEditOriginal}
	}
	e.sync(m, ui.Untrack(e.facts))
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

func (o *original) uses(accountID string) bool {
	return o != nil && slices.Contains(o.accountIDs, accountID)
}

func (e *Entry) keptSettledHome(amount int64) *int64 {
	return ui.Untrack(func() *int64 {
		if home, ok := e.settledHomePreview(amount); ok {
			return &home
		}
		return nil
	})
}

func (o *original) subcategory(s rules.Settings) (rules.Subcategory, bool) {
	if o == nil {
		return rules.Subcategory{}, false
	}
	return subcategoryIn(s, o.subcategoryID)
}

func subcategoryIn(s rules.Settings, id string) (rules.Subcategory, bool) {
	i := slices.IndexFunc(s.Subcategories, func(sub rules.Subcategory) bool { return sub.ID == id })
	if i < 0 {
		return rules.Subcategory{}, false
	}
	return s.Subcategories[i], true
}

func paymentAccountIn(s rules.Settings, id string) (rules.PaymentAccount, bool) {
	i := slices.IndexFunc(s.PaymentAccounts, func(a rules.PaymentAccount) bool { return a.ID == id })
	if i < 0 {
		return rules.PaymentAccount{}, false
	}
	return s.PaymentAccounts[i], true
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
	a, _ := paymentAccountIn(s, id)
	return a.Currency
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
