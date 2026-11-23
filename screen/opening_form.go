package screen

import (
	"strings"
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
	Error     string
	Sending   bool

	opening *syncer.Opening
}

func (f *OpeningForm) Foreign() bool { return f.Currency != rules.HomeCurrency }

func (a *App) OpenOpening(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || a.accountsBase.Openings == nil {
		return
	}
	f := &OpeningForm{AccountID: p.ID, Currency: p.Currency, Date: a.today}
	if o, found := a.accountsBase.Openings[p.ID]; found {
		f.opening, f.Date, f.Amount = &o, o.Date, amountExpr(o.Amount, rules.HomeCurrency)
		if f.Foreign() {
			f.Orig = amountExpr(o.OrigAmount, p.Currency)
		}
	}
	a.OpeningForm = f
}

func (a *App) OpeningSave(now time.Time) (syncer.Submission, bool) {
	f := a.OpeningForm
	if f == nil {
		return syncer.Submission{}, false
	}
	amount, ok := parseAmount(f.Amount, rules.HomeCurrency)
	if !ok {
		f.Error = "請輸入期初餘額"
		return syncer.Submission{}, false
	}
	e := rules.OpeningBalance{Date: f.Date, PaymentAccountID: f.AccountID, Amount: amount}
	if f.Foreign() {
		if e.OrigAmount, ok = parseAmount(f.Orig, f.Currency); !ok {
			f.Error = "請輸入期初的原幣金額"
			return syncer.Submission{}, false
		}
	}
	id := rules.OpeningTxID(f.AccountID)
	var c rules.Change = rules.NewTransaction{TxID: id, Entry: e, CreatedAt: now}
	if f.opening != nil {
		c = rules.EditTransaction{TxID: id, Entry: e, SeenVersion: f.opening.Version}
	}
	return a.sendAccountChange(&f.Error, &f.Sending, c)
}

func parseAmount(text, currency string) (int64, bool) {
	text = strings.TrimSpace(text)
	negative := strings.HasPrefix(text, "-")
	settled := rules.Settle(strings.TrimPrefix(text, "-"), currency)
	if !settled.HasAmount || settled.Problem != "" {
		return 0, false
	}
	if negative {
		return -settled.Amount, true
	}
	return settled.Amount, true
}
