package screen

import (
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type CashCountForm struct {
	AccountID string
	Currency  string
	Actual    Calculator
	Date      string
	Change    FormChange

	txID  string
	tried map[CashCountTrial]trialResult
}

type trialResult struct {
	CashCountResult
	err string
}

func (f *CashCountForm) Editing() bool { return f.txID != "" }

func (f *CashCountForm) Press(key CalcKey) { f.Actual.Press(key) }

func (f *CashCountForm) trial() (CashCountTrial, bool) {
	if f.Actual.blank() {
		return CashCountTrial{}, false
	}
	return f.counted()
}

func (f *CashCountForm) counted() (CashCountTrial, bool) {
	actual, ok := settledAmount(f.Actual)
	if !ok {
		return CashCountTrial{}, false
	}
	return CashCountTrial{TxID: f.txID, Currency: f.Currency, Count: rules.CashCount{
		Date: f.Date, PaymentAccountID: f.AccountID, ActualAmount: actual,
	}}, true
}

func (f *CashCountForm) result() (trialResult, bool) {
	t, ok := f.trial()
	if !ok {
		return trialResult{}, false
	}
	r, ok := f.tried[t]
	return r, ok
}

func (f *CashCountForm) succeeded() (CashCountResult, bool) {
	r, ok := f.result()
	return r.CashCountResult, ok && r.err == ""
}

func (f *CashCountForm) TrialError() string {
	r, _ := f.result()
	return r.err
}

func (f *CashCountForm) BookBalance() string {
	r, ok := f.succeeded()
	if !ok {
		return Unknown
	}
	return FormatAmount(r.BookBalance, f.Currency)
}

func (f *CashCountForm) Difference() string {
	r, ok := f.succeeded()
	if !ok {
		return Unknown
	}
	return FormatAmount(r.Difference, f.Currency)
}

func (f *CashCountForm) HomeDifference() string {
	r, ok := f.succeeded()
	switch {
	case !ok:
		return Unknown
	case f.Currency == rules.HomeCurrency:
		return FormatAmount(r.Difference, rules.HomeCurrency)
	case r.HomeDifference == nil:
		return Unknown
	}
	return FormatAmount(*r.HomeDifference, rules.HomeCurrency)
}

func (f *CashCountForm) HasDifference() bool {
	r, ok := f.succeeded()
	return ok && r.Difference != 0
}

func (f *CashCountForm) HomeBook() string {
	r, ok := f.succeeded()
	if !ok || f.Currency == rules.HomeCurrency || r.HomeBook == nil {
		return ""
	}
	return FormatConverted(*r.HomeBook, false)
}

func (f *CashCountForm) HomeDifferenceNote() string {
	r, ok := f.succeeded()
	if !ok || f.Currency == rules.HomeCurrency || r.HomeDifference == nil || r.Difference == 0 {
		return ""
	}
	return FormatConverted(*r.HomeDifference, false)
}

func (a *App) OpenCashCount(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || p.Kind == rules.AccountInvestment {
		return
	}
	a.CashCount = &CashCountForm{AccountID: p.ID, Currency: p.Currency, Actual: Calculator{Currency: p.Currency}, Date: a.today}
}

func (a *App) openRecordedCount(tx rules.TransactionRow, s rules.Settings) {
	content, err := rules.DecodeRow(tx, "")
	count, ok := content.(rules.CashCount)
	if err != nil || !ok {
		return
	}
	i := slices.IndexFunc(s.PaymentAccounts, func(p rules.PaymentAccount) bool { return p.ID == count.PaymentAccountID })
	if i < 0 {
		return
	}
	account := s.PaymentAccounts[i]
	a.CashCount = &CashCountForm{
		AccountID: count.PaymentAccountID, Currency: account.Currency, Actual: showing(account.Currency, count.ActualAmount), Date: count.Date,
		txID: tx.ID,
	}
}

func (a *App) CashCountWanted() (CashCountTrial, bool) {
	f := a.CashCount
	if f == nil {
		return CashCountTrial{}, false
	}
	t, ok := f.trial()
	if !ok {
		return CashCountTrial{}, false
	}
	_, tried := f.tried[t]
	return t, !tried
}

func (a *App) CashCountTried(t CashCountTrial, r CashCountResult, err error) {
	f := a.CashCount
	if f == nil || f.AccountID != t.Count.PaymentAccountID || f.txID != t.TxID {
		return
	}
	if f.tried == nil {
		f.tried = map[CashCountTrial]trialResult{}
	}
	result := trialResult{CashCountResult: r}
	if err != nil {
		result = trialResult{err: errorText(err)}
	}
	f.tried[t] = result
}

func (a *App) CashCountSave(now time.Time) (Submission, bool) {
	f := a.CashCount
	if f == nil {
		return Submission{}, false
	}
	if equalsWhereWaiting(&f.Actual) {
		return Submission{}, false
	}
	t, ok := f.counted()
	if !ok {
		return a.changeFailed(&f.Change, "請輸入手上的現金")
	}
	txID := f.txID
	if !f.Editing() {
		txID = NewID()
	}
	return a.sendChanges(&f.Change, newOrEdit(txID, f.Editing(), t.Count, now))
}

func (a *App) CashCountDelete() (Submission, bool) {
	f := a.CashCount
	if f == nil || !f.Editing() {
		return Submission{}, false
	}
	return a.sendChanges(&f.Change, rules.DeleteTransaction{TxID: f.txID})
}
