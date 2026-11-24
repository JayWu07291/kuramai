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

type FormChange struct {
	State ChangeState
	Error string
}

type sendingChange struct {
	id       string
	change   *FormChange
	settings rules.Change
	forEntry bool
}

const needsOnline = "修改帳戶需要連線"

func (a *App) CanChangeAccounts() bool { return a.online }

func (a *App) ChangeSending() bool { return a.changeSending != nil }

func (a *App) changeFailed(change *FormChange, text string) (syncer.Submission, bool) {
	if a.changeSending == nil {
		*change = FormChange{State: ChangeFailed, Error: text}
	}
	return syncer.Submission{}, false
}

func (a *App) sendAccountChange(change *FormChange, c rules.Change) (syncer.Submission, bool) {
	return a.sendChange(change, c, needsOnline)
}

func (a *App) sendChange(change *FormChange, c rules.Change, offline string) (syncer.Submission, bool) {
	switch {
	case a.changeSending != nil:
		return syncer.Submission{}, false
	case !a.online:
		return a.changeFailed(change, offline)
	}
	sub := syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{c}}
	*change = FormChange{State: ChangeSending}
	a.changeSending = &sendingChange{id: sub.ID, change: change}
	return sub, true
}

func (a *App) ChangeSent(id string, err error) {
	sent := a.changeSending
	if sent == nil || id != sent.id {
		return
	}
	a.changeSending = nil
	a.reloginOrUpdate(err)
	if err != nil {
		*sent.change = FormChange{State: ChangeFailed, Error: errorText(err)}
		return
	}
	*sent.change = FormChange{}
	if sent.settings != nil {
		a.settingsChanged(sent.settings, sent.forEntry)
	}
	switch {
	case a.AccountForm != nil && &a.AccountForm.Change == sent.change:
		a.AccountForm = nil
	case a.OpeningForm != nil && &a.OpeningForm.Change == sent.change:
		a.OpeningForm = nil
	case a.CashCount != nil && &a.CashCount.Change == sent.change:
		a.CashCount = nil
	}
	a.closeCategoryForm(sent.change)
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
	if key == rules.KeyDot && !takesDot(box.Currency) {
		return
	}
	*box = rules.PressAmount(*box, key)
}

func takesDot(currency string) bool {
	return currency == rules.HomeCurrency || rules.DecimalsOf(currency) > 0
}

func settledAmount(box rules.AmountInput) (int64, bool) {
	s := box.Settle()
	return s.Amount, s.HasAmount && (box.Negative || s.Amount >= 0)
}

func prefilled(amount int64, currency string, negative bool) rules.AmountInput {
	return rules.AmountInput{Currency: currency, Expr: amountExpr(amount, currency), Negative: negative}
}
