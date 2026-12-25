package screen

import (
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type CashCountForm struct {
	AccountID string
	Currency  string
	Actual    *Calculator
	Date      *ui.Signal[string]
	Change    *ui.Signal[FormChange]

	gone   bool
	txID   string
	ledger *ui.Signal[view.ReadStamp]
	tried  lookups[CashCountTrial, trialResult]
}

type trialResult struct {
	CashCountResult
	err string
}

func (f *CashCountForm) Editing() bool { return f.txID != "" }

func (f *CashCountForm) Press(key CalcKey) { f.Actual.Press(key) }

func (f *CashCountForm) Trial() CashCountTrial { return f.trial() }

func (f *CashCountForm) UnaskedTrial() CashCountTrial {
	t := f.trial()
	if !f.tried.needs(t) || f.gone {
		return CashCountTrial{}
	}
	return t
}

func (f *CashCountForm) trial() CashCountTrial {
	return CashCountTrial{
		AccountDateKey: AccountDateKey{AccountID: f.AccountID, Date: f.Date.Get(), TxID: f.txID, Stamp: f.ledger.Get()},
		Currency:       f.Currency,
	}
}

func (f *CashCountForm) counted() (rules.CashCount, bool) {
	actual, ok := settledAmount(f.Actual)
	return rules.CashCount{Date: f.Date.Peek(), PaymentAccountID: f.AccountID, ActualAmount: actual}, ok
}

func (f *CashCountForm) result() (trialResult, bool) {
	r, ok := f.tried.get(f.trial())
	if f.gone {
		return trialResult{}, false
	}
	return r, ok
}

func (f *CashCountForm) book() (CashCountResult, bool) {
	r, ok := f.result()
	return r.CashCountResult, ok && r.err == ""
}

func (f *CashCountForm) difference() (int64, CashCountResult, bool) {
	r, ok := f.book()
	actual, settled := settledAmount(f.Actual)
	if !ok || !settled || f.Actual.Blank() {
		return 0, r, false
	}
	return actual - r.BookBalance, r, true
}

func (f *CashCountForm) TrialError() string {
	r, _ := f.result()
	return r.err
}

func (f *CashCountForm) BookBalance() string {
	r, ok := f.book()
	if !ok {
		return Unknown
	}
	return FormatAmount(r.BookBalance, f.Currency)
}

func (f *CashCountForm) Difference() string {
	d, _, ok := f.difference()
	if !ok {
		return Unknown
	}
	return FormatAmount(d, f.Currency)
}

func (f *CashCountForm) HomeDifference() string {
	d, r, ok := f.difference()
	switch {
	case !ok:
		return Unknown
	case f.Currency == rules.HomeCurrency:
		return FormatAmount(d, rules.HomeCurrency)
	case r.Rate == nil:
		return Unknown
	}
	return FormatAmount(rules.MulRate(d, *r.Rate), rules.HomeCurrency)
}

func (f *CashCountForm) HasDifference() bool {
	d, _, ok := f.difference()
	return ok && d != 0
}

func (f *CashCountForm) HomeBook() string {
	r, ok := f.book()
	if !ok || f.Currency == rules.HomeCurrency || r.Rate == nil {
		return ""
	}
	return FormatConverted(rules.MulRate(r.BookBalance, *r.Rate), false)
}

func (f *CashCountForm) HomeDifferenceNote() string {
	d, r, ok := f.difference()
	if !ok || d == 0 || f.Currency == rules.HomeCurrency || r.Rate == nil {
		return ""
	}
	return FormatConverted(rules.MulRate(d, *r.Rate), false)
}

func (a *App) OpenCashCount(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || p.Kind == rules.AccountInvestment {
		return
	}
	a.AccountsState.CashCount.Set(&CashCountForm{
		AccountID: p.ID,
		Currency:  p.Currency,
		Actual:    newCalculator(p.Currency),
		Date:      ui.NewSignal(a.today.Peek()),
		Change:    ui.NewSignal(FormChange{}),
		ledger:    a.ledger.stamp,
		tried:     newLookups[CashCountTrial, trialResult](),
	})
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
	a.AccountsState.CashCount.Set(&CashCountForm{
		AccountID: count.PaymentAccountID,
		Currency:  account.Currency,
		Actual:    showing(account.Currency, count.ActualAmount),
		Date:      ui.NewSignal(count.Date),
		Change:    ui.NewSignal(FormChange{}),
		txID:      tx.ID,
		ledger:    a.ledger.stamp,
		tried:     newLookups[CashCountTrial, trialResult](),
	})
}

func (a *App) refreshCashCount() {
	f := a.AccountsState.CashCount.Peek()
	if f == nil {
		return
	}
	p, ok := a.settingsAccount(f.AccountID)
	f.gone = !ok || p.Kind == rules.AccountInvestment || p.Archived && !f.Editing()
	switch {
	case f.gone:
		f.tried.clear()
	case f.Currency != p.Currency:
		f.Currency = p.Currency
		f.Actual.Currency.Set(p.Currency)
		f.tried.clear()
	default:
		f.tried.bump()
	}
}

func (a *App) refreshAccountSheets() {
	a.refreshSettlement()
	a.refreshCashCount()
}

func (a *App) CashCountWanted() (CashCountTrial, bool) {
	f := a.AccountsState.CashCount.Peek()
	if f == nil || f.gone {
		return CashCountTrial{}, false
	}
	t := ui.Untrack(f.trial)
	return t, f.tried.want(t)
}

func (a *App) CashCountTried(t CashCountTrial, r CashCountResult, err error) {
	f := a.AccountsState.CashCount.Peek()
	if f == nil || f.gone || f.AccountID != t.AccountID || f.txID != t.TxID || t.Stamp != f.ledger.Peek() || a.ledger.retired.has(t.Stamp.StoreID) {
		return
	}
	result := trialResult{CashCountResult: r}
	if err != nil {
		result = trialResult{err: errorText(err)}
	}
	f.tried.got(t, result)
}

func (a *App) CashCountSave(now time.Time) (Submission, bool) {
	f := a.AccountsState.CashCount.Peek()
	if f == nil {
		return Submission{}, false
	}
	if equalsWhereWaiting(f.Actual) {
		return Submission{}, false
	}
	if f.gone {
		return a.changeFailed(f.Change, "這個付款帳戶不能再盤點")
	}
	count, ok := f.counted()
	if !ok || f.Actual.blankPeek() {
		return a.changeFailed(f.Change, "請輸入實際金額")
	}
	txID := f.txID
	if !f.Editing() {
		txID = NewID()
	}
	return a.sendChanges(f.Change, newOrEdit(txID, f.Editing(), count, now))
}

func (a *App) CashCountDelete() (Submission, bool) {
	f := a.AccountsState.CashCount.Peek()
	if f == nil || !f.Editing() {
		return Submission{}, false
	}
	return a.sendChanges(f.Change, rules.DeleteTransaction{TxID: f.txID})
}
