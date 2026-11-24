package screen

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type OpeningForm struct {
	AccountID  string
	Currency   string
	Amount     rules.AmountInput
	Orig       rules.AmountInput
	CostActive bool
	Date       string
	Change     AccountChange

	version int
}

func (f *OpeningForm) Foreign() bool { return f.Currency != rules.HomeCurrency }

func (f *OpeningForm) Press(key rules.CalcKey) {
	box := &f.Amount
	if f.Foreign() && !f.CostActive {
		box = &f.Orig
	}
	pressAmount(box, key)
}

func (a *App) OpenOpening(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || a.accountsBase.Openings == nil {
		return
	}
	f := &OpeningForm{AccountID: p.ID, Currency: p.Currency, Date: a.today}
	f.Amount = rules.AmountInput{Currency: rules.HomeCurrency, Negative: !f.Foreign()}
	if f.Foreign() {
		f.Orig = rules.AmountInput{Currency: p.Currency}
	}
	if o, found := a.accountsBase.Openings[p.ID]; found {
		f.version, f.Date = o.Version, o.Date
		f.Amount = prefilled(o.Amount, rules.HomeCurrency, !f.Foreign())
		if f.Foreign() {
			f.Orig = prefilled(o.OrigAmount, p.Currency, false)
		}
	}
	a.OpeningForm = f
}

func (a *App) OpeningSave(now time.Time) (syncer.Submission, bool) {
	f := a.OpeningForm
	if f == nil {
		return syncer.Submission{}, false
	}
	amount, ok := settledAmount(f.Amount)
	if !ok {
		return a.changeFailed(&f.Change, "請輸入期初餘額")
	}
	e := rules.OpeningBalance{Date: f.Date, PaymentAccountID: f.AccountID, Amount: amount}
	if f.Foreign() {
		if e.OrigAmount, ok = settledAmount(f.Orig); !ok {
			return a.changeFailed(&f.Change, "請輸入期初的原幣金額")
		}
	}
	return a.sendAccountChange(&f.Change, newOrEdit(rules.OpeningTxID(f.AccountID), f.version, e, now))
}
