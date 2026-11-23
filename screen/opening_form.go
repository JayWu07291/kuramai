package screen

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type OpeningForm struct {
	AccountID string
	Currency  string
	Amount    string
	Orig      string
	Date      string

	version int
}

func (f *OpeningForm) Foreign() bool { return f.Currency != rules.HomeCurrency }

func (a *App) OpenOpening(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || a.accountsBase.Openings == nil {
		return
	}
	f := &OpeningForm{AccountID: p.ID, Currency: p.Currency, Date: a.today}
	if o, found := a.accountsBase.Openings[p.ID]; found {
		f.version, f.Date, f.Amount = o.Version, o.Date, amountText(o.Amount, rules.HomeCurrency)
		if f.Foreign() {
			f.Orig = amountText(o.OrigAmount, p.Currency)
		}
	}
	a.OpeningForm = f
	a.openAccountChange()
}

func (a *App) OpeningSave(now time.Time) (syncer.Submission, bool) {
	f := a.OpeningForm
	if f == nil {
		return syncer.Submission{}, false
	}
	amount, ok := parseAmount(f.Amount, rules.HomeCurrency)
	if !ok {
		return a.changeFailed("請輸入期初餘額")
	}
	e := rules.OpeningBalance{Date: f.Date, PaymentAccountID: f.AccountID, Amount: amount}
	if f.Foreign() {
		if e.OrigAmount, ok = parseAmount(f.Orig, f.Currency); !ok {
			return a.changeFailed("請輸入期初的原幣金額")
		}
	}
	return a.sendAccountChange(newOrEdit(rules.OpeningTxID(f.AccountID), f.version, e, now))
}
