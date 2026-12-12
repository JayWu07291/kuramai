package screen

import (
	"fmt"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
)

type original struct {
	tx            rules.TransactionRow
	accountIDs    []string
	subcategoryID string
	unfilledItem  string
	amount        int64
	second        recordedAmount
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
	e := &Entry{Kind: tx.Kind, original: o, settings: s, paymentChosen: true}
	var amount int64
	var currency string
	switch c := content.(type) {
	case rules.Expense:
		e.Date, e.Item, e.Note, e.TagIDs = c.Date, c.Item, c.Note, c.TagIDs
		e.SubcategoryID, e.MerchantID, e.AccountID, e.Method = c.SubcategoryID, c.MerchantID, c.PaymentAccountID, c.PaymentMethod
		amount, currency = c.Amount, c.Currency
		o.accountIDs, o.second = []string{c.PaymentAccountID}, recordedAmount{c.HomeAmount, rules.HomeCurrency}
	case rules.Income:
		e.Date, e.Item, e.Note, e.TagIDs = c.Date, c.Item, c.Note, c.TagIDs
		e.SubcategoryID, e.MerchantID, e.AccountID = c.SubcategoryID, c.MerchantID, c.PaymentAccountID
		amount, currency = c.Amount, c.Currency
		o.accountIDs = []string{c.PaymentAccountID}
	case rules.Transfer:
		e.Date, e.Item, e.Note, e.TagIDs = c.Date, c.Item, c.Note, c.TagIDs
		e.AccountID, e.ToAccountID = c.FromAccountID, c.ToAccountID
		from, _ := e.paymentAccount(c.FromAccountID)
		to, _ := e.paymentAccount(c.ToAccountID)
		amount, currency = c.Amount, from.Currency
		o.accountIDs, o.second = []string{c.FromAccountID, c.ToAccountID}, recordedAmount{c.ToAmount, to.Currency}
	default:
		return nil, fmt.Errorf("修改表單不能打開 %s 的交易", tx.Kind)
	}
	e.Amount = showing(currency, amount)
	e.currency, o.amount = currency, amount
	if o.second.amount != 0 {
		e.Second = showing(o.second.currency, o.second.amount)
	}
	o.subcategoryID = e.SubcategoryID
	if sub, ok := e.recordedSubcategory(); ok {
		e.CategoryID = sub.CategoryID
		if e.Item == sub.Name {
			e.Item, o.unfilledItem = "", e.Item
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
	case e.Kind == rules.KindTransfer:
		return []rules.Kind{rules.KindTransfer}
	}
	return []rules.Kind{rules.KindExpense, rules.KindIncome}
}

func (e *Entry) keepsAccount(id string) bool {
	return e.Editing() && slices.Contains(e.original.accountIDs, id)
}

func (e *Entry) recordedSubcategory() (rules.Subcategory, bool) {
	if !e.Editing() {
		return rules.Subcategory{}, false
	}
	i := slices.IndexFunc(e.settings.Subcategories, func(s rules.Subcategory) bool { return s.ID == e.original.subcategoryID })
	if i < 0 {
		return rules.Subcategory{}, false
	}
	return e.settings.Subcategories[i], true
}

func (e *Entry) paymentAccount(id string) (rules.PaymentAccount, bool) {
	i := slices.IndexFunc(e.settings.PaymentAccounts, func(a rules.PaymentAccount) bool { return a.ID == id })
	if i < 0 {
		return rules.PaymentAccount{}, false
	}
	return e.settings.PaymentAccounts[i], true
}

func (e *Entry) itemToSave() string {
	if e.Editing() && e.Item == "" && e.SubcategoryID == e.original.subcategoryID {
		return e.original.unfilledItem
	}
	return e.Item
}

func (a *App) OpenTransaction(id string) {
	tx, ok := a.shownTransaction(id)
	if !ok || !a.settingsReady {
		return
	}
	if tx.Kind == rules.KindCashCount {
		a.openRecordedCount(tx, a.settingsBase)
		return
	}
	if sale, ok := a.recordedSale(tx); ok {
		a.openRecordedSale(tx, sale)
		return
	}
	e, err := editEntry(tx, a.settingsBase)
	if err != nil {
		return
	}
	a.openEntry(e)
}

func (a *App) EntryDelete() (Submission, bool) {
	e := a.Entry
	if e == nil || !e.Editing() {
		return Submission{}, false
	}
	tx := e.original.tx
	sub, err := e.prepare(rules.DeleteTransaction{TxID: tx.ID}, tx)
	if err != nil {
		e.Error = errorText(err)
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
