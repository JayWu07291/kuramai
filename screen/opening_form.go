package screen

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type OpeningForm struct {
	AccountID  string
	Currency   string
	Amount     Calculator
	Orig       Calculator
	CostActive bool
	Date       string
	Change     FormChange

	version int
}

func (f *OpeningForm) Foreign() bool { return f.Currency != rules.HomeCurrency }

func (f *OpeningForm) Press(key CalcKey) {
	box := &f.Amount
	if f.Foreign() && !f.CostActive {
		box = &f.Orig
	}
	box.Press(key)
}

func (a *App) OpenOpening(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || a.accountsBase.Openings == nil {
		return
	}
	f := &OpeningForm{AccountID: p.ID, Currency: p.Currency, Date: a.today}
	f.Amount = Calculator{Currency: rules.HomeCurrency}
	if f.Foreign() {
		f.Orig = Calculator{Currency: p.Currency}
	}
	if o, found := a.accountsBase.Openings[p.ID]; found {
		f.version, f.Date = o.Version, o.Date
		f.Amount = showing(rules.HomeCurrency, o.Amount)
		if f.Foreign() {
			f.Orig = showing(p.Currency, o.OrigAmount)
		}
	}
	a.OpeningForm = f
}

func (a *App) OpeningSave(now time.Time) (syncer.Submission, bool) {
	f := a.OpeningForm
	if f == nil {
		return syncer.Submission{}, false
	}
	if equalsWhereWaiting(&f.Amount, &f.Orig) {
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
		if e.OrigAmount != 0 && f.Amount.blank() {
			return a.changeFailed(&f.Change, "請輸入期初的台幣成本")
		}
	}
	if err := a.checkOpening(e, now); err != nil && a.online {
		return a.changeFailed(&f.Change, errorText(err))
	}
	return a.sendAccountChange(&f.Change, newOrEdit(rules.OpeningTxID(f.AccountID), f.version, e, now))
}

func (a *App) checkOpening(e rules.OpeningBalance, now time.Time) error {
	l, err := rules.Replay(0, rules.Settings{PaymentAccounts: a.accountsBase.PaymentAccounts}, nil)
	if err != nil {
		return err
	}
	_, err = l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: rules.OpeningTxID(e.PaymentAccountID), Entry: e, CreatedAt: now}}, Now: now})
	return err
}
