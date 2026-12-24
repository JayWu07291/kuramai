package screen

import (
	"fmt"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type OpeningForm struct {
	AccountID string
	Currency  string
	Amount    *Calculator
	Date      *ui.Signal[string]
	Change    *ui.Signal[FormChange]

	Tried    *ui.Signal[bool]
	recorded bool
	first    string
}

func (f *OpeningForm) DateProblem() string {
	date := f.Date.Get()
	if f.first == "" || date <= f.first {
		return ""
	}
	t, err := time.Parse(time.DateOnly, f.first)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("第 1 筆交易在 %d/%d，開帳日不能比它晚", int(t.Month()), t.Day())
}

func (f *OpeningForm) Foreign() bool { return f.Currency != rules.HomeCurrency }

func (f *OpeningForm) Press(key CalcKey) { f.Amount.Press(key) }

func (a *App) OpenOpening(accountID string) {
	s, ok := a.accountSummary(accountID)
	if !ok {
		return
	}
	p := s.Account
	f := &OpeningForm{
		AccountID: p.ID,
		Currency:  p.Currency,
		Date:      ui.NewSignal(a.today.Peek()),
		Amount:    newCalculator(p.Currency),
		Change:    ui.NewSignal(FormChange{}),
		Tried:     ui.NewSignal(false),
		first:     a.firstTransactionDate(p.ID),
	}
	if s.OpeningDate != "" {
		amount, ok := a.openingAmount(p)
		if !ok {
			return
		}
		f.recorded = true
		f.Date.Set(s.OpeningDate)
		f.Amount.setShowing(p.Currency, amount, false)
	}
	a.AccountsState.OpeningForm.Set(f)
}

func (a *App) openingAmount(p rules.PaymentAccount) (int64, bool) {
	d := a.AccountsState.AccountDetail.Peek()
	if d == nil || d.Summary.Account.ID != p.ID || d.OpeningRow == nil {
		return 0, false
	}
	e, err := rules.DecodeRow(d.OpeningRow.Row, p.Currency)
	o, ok := e.(rules.OpeningBalance)
	return o.Amount, err == nil && ok
}

func (a *App) OpeningSave(now time.Time) (Submission, bool) {
	f := a.AccountsState.OpeningForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	if equalsWhereWaiting(f.Amount) {
		return Submission{}, false
	}
	amount, ok := settledAmount(f.Amount)
	if !ok {
		return a.changeFailed(f.Change, "請輸入期初餘額")
	}
	if f.DateProblem() != "" {
		f.Tried.Set(true)
		return Submission{}, false
	}
	e := rules.OpeningBalance{Date: f.Date.Peek(), PaymentAccountID: f.AccountID, Amount: amount}
	if err := a.checkOpening(e, now); err != nil {
		return a.changeFailed(f.Change, errorText(err))
	}
	return a.sendChanges(f.Change, newOrEdit(rules.OpeningTxID(f.AccountID), f.recorded, e, now))
}

func (a *App) checkOpening(e rules.OpeningBalance, now time.Time) error {
	l := rules.NewLedger(0, rules.Settings{PaymentAccounts: a.paymentAccounts()})
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: rules.OpeningTxID(e.PaymentAccountID), Entry: e, CreatedAt: now}}, Now: now})
	return err
}

func (a *App) firstTransactionDate(accountID string) string {
	d := a.AccountsState.AccountDetail.Peek()
	if d == nil || d.Summary.Account.ID != accountID {
		return ""
	}
	first := ""
	for _, g := range d.MonthGroups {
		for _, tv := range g.Transactions {
			if first == "" || tv.Row.Date < first {
				first = tv.Row.Date
			}
		}
	}
	return first
}
