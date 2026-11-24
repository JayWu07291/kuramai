package screen

import (
	"fmt"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type original struct {
	tx            rules.StoredTransaction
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

func editEntry(tx rules.StoredTransaction, s rules.Settings) (*Entry, error) {
	content, err := rules.Decode(tx)
	if err != nil {
		return nil, err
	}
	return entryOf(tx, content, s)
}

func entryOf(tx rules.StoredTransaction, content rules.Entry, s rules.Settings) (*Entry, error) {
	o := &original{tx: tx}
	e := &Entry{Kind: rules.Kind(tx.Kind), original: o, settings: s, paymentChosen: true}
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
	e.Amount = rules.AmountInput{Currency: currency, Expr: amountExpr(amount, currency)}
	e.currency, o.amount = currency, amount
	if o.second.amount != 0 {
		e.Second = rules.AmountInput{Currency: o.second.currency, Expr: amountExpr(o.second.amount, o.second.currency)}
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

func amountExpr(amount int64, currency string) string {
	continued := rules.PressAmount(rules.AmountInput{Currency: currency, Last: &amount}, rules.KeyPlus)
	return rules.DropTrailingOperator(continued.Expr)
}

func (e *Entry) Editing() bool { return e.original != nil }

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
	m, _ := a.month()
	i := slices.IndexFunc(m.Transactions, func(t rules.StoredTransaction) bool { return t.ID == id })
	if i < 0 || a.resultUnknown(id) {
		return
	}
	if rules.Kind(m.Transactions[i].Kind) == rules.KindCashCount {
		a.openRecordedCount(m.Transactions[i], m.Settings)
		return
	}
	e, err := editEntry(m.Transactions[i], m.Settings)
	if err != nil {
		return
	}
	a.openEntry(e, nil)
}

func (a *App) EntryDelete() (syncer.Submission, bool) {
	e := a.Entry
	if e == nil || !e.Editing() {
		return syncer.Submission{}, false
	}
	tx := e.original.tx
	recorded, err := editEntry(tx, e.settings)
	if err != nil {
		e.Error = errorText(err)
		return syncer.Submission{}, false
	}
	sub, preview, err := e.prepare(rules.DeleteTransaction{TxID: tx.ID, SeenVersion: tx.Version}, tx)
	if err != nil {
		e.Error = errorText(err)
		return syncer.Submission{}, false
	}
	return a.put(&Outgoing{Title: recorded.title(), Delete: true, submission: sub, preview: preview, seen: []rules.StoredTransaction{tx}})
}
