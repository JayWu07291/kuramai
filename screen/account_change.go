package screen

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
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

type entryLastUse struct {
	kind rules.Kind
	use  LastUse
	save func(Preferences) error
}

type sendingChange struct {
	id       string
	change   *ui.Signal[FormChange]
	settings rules.Change
	forEntry bool
	remember *entryLastUse
}

func (a *App) CanChangeAccounts() bool { return true }

func (a *App) ChangeSending() bool { return a.changeSending != nil }

func (a *App) changeFailed(change *ui.Signal[FormChange], text string) (Submission, bool) {
	if a.changeSending == nil {
		change.Set(FormChange{State: ChangeFailed, Error: text})
	}
	return Submission{}, false
}

func (a *App) sendChanges(change *ui.Signal[FormChange], cs ...rules.Change) (Submission, bool) {
	if a.changeSending != nil {
		return Submission{}, false
	}
	sub := Submission{ID: NewID(), Changes: cs}
	change.Set(FormChange{State: ChangeSending})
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
		sent.change.Set(FormChange{State: ChangeFailed, Error: errorText(err)})
		a.RefreshEntryDefaults()
		return
	}
	sent.change.Set(FormChange{})
	if sent.remember != nil {
		a.remember(*sent.remember)
	}
	if sent.settings != nil {
		a.settingsChanged(sent.settings, sent.forEntry)
	}
	switch {
	case a.EntryState.Entry.Peek() != nil && a.EntryState.Entry.Peek().Change == sent.change:
		a.CloseEntry()
	case a.AccountsState.AccountForm.Peek() != nil && a.AccountsState.AccountForm.Peek().Change == sent.change:
		a.AccountsState.AccountForm.Set(nil)
	case a.AccountsState.OpeningForm.Peek() != nil && a.AccountsState.OpeningForm.Peek().Change == sent.change:
		a.AccountsState.OpeningForm.Set(nil)
	case a.AccountsState.CashCount.Peek() != nil && a.AccountsState.CashCount.Peek().Change == sent.change:
		a.AccountsState.CashCount.Set(nil)
	case a.AccountsState.SellForm.Peek() != nil && a.AccountsState.SellForm.Peek().Change == sent.change:
		a.AccountsState.SellForm.Set(nil)
	case a.BudgetState.BudgetForm.Peek() != nil && a.BudgetState.BudgetForm.Peek().Change == sent.change:
		a.BudgetState.BudgetForm.Set(nil)
	case a.RecurringState.RecurringForm.Peek() != nil && a.RecurringState.RecurringForm.Peek().Change == sent.change:
		a.RecurringState.RecurringForm.Set(nil)
	}
	a.closeCategoryForm(sent.change)
}

func (a *App) CloseAccountSheets() {
	a.AccountsState.OpeningForm.Set(nil)
	a.AccountsState.CashCount.Set(nil)
	a.AccountsState.SellForm.Set(nil)
}

func (a *App) CloseAccountForms() {
	a.AccountsState.AccountForm.Set(nil)
	a.CloseAccountSheets()
}

func newOrEdit(txID string, recorded bool, e rules.Entry, now time.Time) rules.Change {
	if !recorded {
		return rules.NewTransaction{TxID: txID, Entry: e, CreatedAt: now}
	}
	return rules.EditTransaction{TxID: txID, Entry: e}
}

func equalsWhereWaiting(boxes ...*Calculator) bool {
	pending := false
	for _, b := range boxes {
		if b.waitingPeek() {
			b.Press(KeyEquals)
			pending = true
		}
	}
	return pending
}

func settledAmount(box *Calculator) (int64, bool) {
	return box.amount(), !box.waiting()
}
