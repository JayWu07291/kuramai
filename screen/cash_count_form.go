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
	Actual    string
	Date      string
	Error     string
	Sending   bool

	txID    string
	version int
	tried   map[syncer.CashCountTrial]syncer.CashCountResult
}

func (f *CashCountForm) Editing() bool { return f.txID != "" }

func (f *CashCountForm) trial() (syncer.CashCountTrial, bool) {
	actual, ok := parseAmount(f.Actual, f.Currency)
	if !ok || actual < 0 {
		return syncer.CashCountTrial{}, false
	}
	return syncer.CashCountTrial{TxID: f.txID, SeenVersion: f.version, Count: rules.CashCount{
		Date: f.Date, PaymentAccountID: f.AccountID, ActualAmount: actual,
	}}, true
}

func (f *CashCountForm) result() (syncer.CashCountResult, bool) {
	t, ok := f.trial()
	if !ok {
		return syncer.CashCountResult{}, false
	}
	r, ok := f.tried[t]
	return r, ok
}

func (f *CashCountForm) BookBalance() string {
	r, ok := f.result()
	if !ok {
		return Unknown
	}
	return FormatAmount(r.BookBalance, f.Currency)
}

func (f *CashCountForm) Difference() string {
	r, ok := f.result()
	if !ok {
		return Unknown
	}
	return FormatAmount(r.Difference, f.Currency)
}

func (f *CashCountForm) HomeDifference() string {
	r, ok := f.result()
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
	a.CashCount = &CashCountForm{AccountID: p.ID, Currency: p.Currency, Date: a.today}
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
	currency := s.PaymentAccounts[i].Currency
	a.CashCount = &CashCountForm{
		AccountID: count.PaymentAccountID, Currency: currency, Actual: amountExpr(count.ActualAmount, currency), Date: count.Date,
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
	a.relogin(err)
	f := a.CashCount
	if f == nil || f.AccountID != t.Count.PaymentAccountID || f.txID != t.TxID {
		return
	}
	if err != nil {
		f.Error = errorText(err)
		return
	}
	f.Error = ""
	if f.tried == nil {
		f.tried = map[syncer.CashCountTrial]syncer.CashCountResult{}
	}
	f.tried[t] = r
}

func (a *App) CashCountSave(now time.Time) (syncer.Submission, bool) {
	f := a.CashCount
	if f == nil {
		return syncer.Submission{}, false
	}
	t, ok := f.trial()
	if !ok {
		f.Error = "請輸入錢包裡的現金"
		return syncer.Submission{}, false
	}
	var c rules.Change = rules.NewTransaction{TxID: syncer.NewID(), Entry: t.Count, CreatedAt: now}
	if f.Editing() {
		c = rules.EditTransaction{TxID: f.txID, Entry: t.Count, SeenVersion: f.version}
	}
	return a.sendAccountChange(&f.Error, &f.Sending, c)
}

func (a *App) CashCountDelete() (syncer.Submission, bool) {
	f := a.CashCount
	if f == nil || !f.Editing() {
		return syncer.Submission{}, false
	}
	return a.sendAccountChange(&f.Error, &f.Sending, rules.DeleteTransaction{TxID: f.txID, SeenVersion: f.version})
}
