package screen

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type ChangeState int

const (
	ChangeEditing ChangeState = iota
	ChangeSending
	ChangeFailed
)

type AccountChange struct {
	State ChangeState
	Error string
}

type sendingChange struct {
	id     string
	change *AccountChange
}

const needsOnline = "修改帳戶需要連線"

func (a *App) CanChangeAccounts() bool { return a.online }

func (a *App) AccountChangeSending() bool { return a.accountSending != nil }

func (a *App) changeFailed(change *AccountChange, text string) (syncer.Submission, bool) {
	if a.accountSending == nil {
		*change = AccountChange{State: ChangeFailed, Error: text}
	}
	return syncer.Submission{}, false
}

func (a *App) sendAccountChange(change *AccountChange, c rules.Change) (syncer.Submission, bool) {
	switch {
	case a.accountSending != nil:
		return syncer.Submission{}, false
	case !a.online:
		return a.changeFailed(change, needsOnline)
	}
	sub := syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{c}}
	*change = AccountChange{State: ChangeSending}
	a.accountSending = &sendingChange{id: sub.ID, change: change}
	return sub, true
}

func (a *App) AccountChangeSent(id string, err error) {
	sent := a.accountSending
	if sent == nil || id != sent.id {
		return
	}
	a.accountSending = nil
	a.relogin(err)
	if err != nil {
		*sent.change = AccountChange{State: ChangeFailed, Error: errorText(err)}
		return
	}
	*sent.change = AccountChange{}
	switch {
	case a.AccountForm != nil && &a.AccountForm.Change == sent.change:
		a.AccountForm = nil
	case a.OpeningForm != nil && &a.OpeningForm.Change == sent.change:
		a.OpeningForm = nil
	case a.CashCount != nil && &a.CashCount.Change == sent.change:
		a.CashCount = nil
	}
	a.Accounts.reopen()
	a.Home.reopen()
	a.EntrySettings.reopen()
}

func (a *App) CloseAccountForms() {
	a.AccountForm, a.OpeningForm, a.CashCount = nil, nil, nil
}

func newOrEdit(txID string, version int, e rules.Entry, now time.Time) rules.Change {
	if version == 0 {
		return rules.NewTransaction{TxID: txID, Entry: e, CreatedAt: now}
	}
	return rules.EditTransaction{TxID: txID, Entry: e, SeenVersion: version}
}

func pressAmount(box *rules.AmountInput, key rules.CalcKey) {
	if key == rules.KeyDot && box.Currency != rules.HomeCurrency && rules.DecimalsOf(box.Currency) == 0 {
		return
	}
	*box = rules.PressAmount(*box, key)
}

func settledAmount(box rules.AmountInput) (int64, bool) {
	s := box.Settle()
	return s.Amount, s.HasAmount && (box.Negative || s.Amount >= 0)
}

func prefilled(amount int64, currency string, negative bool) rules.AmountInput {
	return rules.AmountInput{Currency: currency, Expr: amountExpr(amount, currency), Negative: negative}
}
