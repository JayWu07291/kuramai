package screen

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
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

func (a *App) CanChangeAccounts() bool { return true }

func (a *App) ChangeSending() bool { return a.changeSending != nil }

func (a *App) changeFailed(change *FormChange, text string) (Submission, bool) {
	if a.changeSending == nil {
		*change = FormChange{State: ChangeFailed, Error: text}
	}
	return Submission{}, false
}

func (a *App) sendAccountChange(change *FormChange, c rules.Change) (Submission, bool) {
	return a.sendChange(change, c)
}

func (a *App) sendChange(change *FormChange, c rules.Change) (Submission, bool) {
	if a.changeSending != nil {
		return Submission{}, false
	}
	sub := Submission{ID: NewID(), Changes: []rules.Change{c}}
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

func equalsWhereWaiting(boxes ...*Calculator) bool {
	pending := false
	for _, b := range boxes {
		if b.waiting() {
			b.Press(KeyEquals)
			pending = true
		}
	}
	return pending
}

func settledAmount(box Calculator) (int64, bool) {
	return box.amount(), !box.waiting()
}
