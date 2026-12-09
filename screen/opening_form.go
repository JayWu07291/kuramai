package screen

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type OpeningForm struct {
	AccountID string
	Currency  string
	Amount    Calculator
	Date      string
	Change    FormChange

	recorded bool
}

func (f *OpeningForm) Foreign() bool { return f.Currency != rules.HomeCurrency }

func (f *OpeningForm) Press(key CalcKey) { f.Amount.Press(key) }

func (a *App) OpenOpening(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || a.accountsBase.Openings == nil {
		return
	}
	f := &OpeningForm{AccountID: p.ID, Currency: p.Currency, Date: a.today, Amount: Calculator{Currency: p.Currency}}
	if o, found := a.accountsBase.Openings[p.ID]; found {
		f.recorded, f.Date = true, o.Date
		f.Amount = showing(p.Currency, o.Amount)
	}
	a.OpeningForm = f
}

func (a *App) OpeningSave(now time.Time) (Submission, bool) {
	f := a.OpeningForm
	if f == nil {
		return Submission{}, false
	}
	if equalsWhereWaiting(&f.Amount) {
		return Submission{}, false
	}
	amount, ok := settledAmount(f.Amount)
	if !ok {
		return a.changeFailed(&f.Change, "請輸入期初餘額")
	}
	e := rules.OpeningBalance{Date: f.Date, PaymentAccountID: f.AccountID, Amount: amount}
	if err := a.checkOpening(e, now); err != nil {
		return a.changeFailed(&f.Change, errorText(err))
	}
	return a.sendChange(&f.Change, newOrEdit(rules.OpeningTxID(f.AccountID), f.recorded, e, now))
}

func (a *App) checkOpening(e rules.OpeningBalance, now time.Time) error {
	l := rules.NewLedger(0, rules.Settings{PaymentAccounts: a.accountsBase.PaymentAccounts})
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: rules.OpeningTxID(e.PaymentAccountID), Entry: e, CreatedAt: now}}, Now: now})
	return err
}
