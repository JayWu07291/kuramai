package screen

import (
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type CashCountForm struct {
	AccountID string
	Currency  string
	Actual    Calculator
	Date      string
	Change    FormChange

	txID    string
	version int
	tried   map[syncer.CashCountTrial]trialResult
}

type trialResult struct {
	syncer.CashCountResult
	err string
}

func (f *CashCountForm) Editing() bool { return f.txID != "" }

func (f *CashCountForm) Press(key CalcKey) { f.Actual.Press(key) }

func (f *CashCountForm) trial() (syncer.CashCountTrial, bool) {
	actual, ok := settledAmount(f.Actual)
	if !ok {
		return syncer.CashCountTrial{}, false
	}
	return syncer.CashCountTrial{TxID: f.txID, SeenVersion: f.version, Count: rules.CashCount{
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

func (f *CashCountForm) succeeded() (syncer.CashCountResult, bool) {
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

func (a *App) OpenCashCount(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || !p.IsCash {
		return
	}
	a.CashCount = &CashCountForm{AccountID: p.ID, Currency: p.Currency, Actual: Calculator{Currency: p.Currency}, Date: a.today}
}

func (a *App) openRecordedCount(tx rules.StoredTransaction, s rules.Settings) {
	content, err := rules.Decode(tx)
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
		txID: tx.ID, version: tx.Version,
	}
}

func (a *App) CashCountWanted() (syncer.CashCountTrial, bool) {
	f := a.CashCount
	if f == nil || !a.online {
		return syncer.CashCountTrial{}, false
	}
	t, ok := f.trial()
	if !ok {
		return syncer.CashCountTrial{}, false
	}
	_, tried := f.tried[t]
	return t, !tried
}

func (a *App) CashCountTried(t syncer.CashCountTrial, r syncer.CashCountResult, err error) {
	a.reloginOrUpdate(err)
	f := a.CashCount
	if f == nil || f.AccountID != t.Count.PaymentAccountID || f.txID != t.TxID {
		return
	}
	if f.tried == nil {
		f.tried = map[syncer.CashCountTrial]trialResult{}
	}
	result := trialResult{CashCountResult: r}
	if err != nil {
		result = trialResult{err: errorText(err)}
	}
	f.tried[t] = result
}

func (a *App) CashCountSave(now time.Time) (syncer.Submission, bool) {
	f := a.CashCount
	if f == nil {
		return syncer.Submission{}, false
	}
	if equalsWhereWaiting(&f.Actual) {
		return syncer.Submission{}, false
	}
	t, ok := f.trial()
	if !ok {
		return a.changeFailed(&f.Change, "請輸入錢包裡的現金")
	}
	txID := f.txID
	if !f.Editing() {
		txID = syncer.NewID()
	}
	return a.sendAccountChange(&f.Change, newOrEdit(txID, f.version, t.Count, now))
}

func (a *App) CashCountDelete() (syncer.Submission, bool) {
	f := a.CashCount
	if f == nil || !f.Editing() {
		return syncer.Submission{}, false
	}
	return a.sendAccountChange(&f.Change, rules.DeleteTransaction{TxID: f.txID, SeenVersion: f.version})
}
