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
	entry    *Entry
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
		msg := errorText(err)
		sent.change.Set(FormChange{State: ChangeFailed, Error: msg})
		if sent.entry != nil {
			sent.entry.Error.Set(msg)
		}
		return
	}
	sent.change.Set(FormChange{})
	if sent.entry != nil {
		sent.entry.Error.Set("")
	}
	if sent.remember != nil {
		a.remember(*sent.remember)
	}
	if sent.settings != nil {
		a.settingsChanged(sent.settings, sent.forEntry)
	}
	switch {
	case sent.entry != nil && a.Entry.Peek() == sent.entry:
		a.CloseEntry()
	case a.AccountForm.Peek() != nil && a.AccountForm.Peek().Change == sent.change:
		a.AccountForm.Set(nil)
	case a.OpeningForm.Peek() != nil && a.OpeningForm.Peek().Change == sent.change:
		a.OpeningForm.Set(nil)
	case a.CashCount.Peek() != nil && a.CashCount.Peek().Change == sent.change:
		a.CashCount.Set(nil)
	case a.SellForm.Peek() != nil && a.SellForm.Peek().Change == sent.change:
		a.SellForm.Set(nil)
	case a.BudgetForm.Peek() != nil && a.BudgetForm.Peek().Change == sent.change:
		a.BudgetForm.Set(nil)
	case a.RecurringForm.Peek() != nil && a.RecurringForm.Peek().Change == sent.change:
		a.RecurringForm.Set(nil)
	}
	a.closeCategoryForm(sent.change)
}

func (a *App) CloseAccountSheets() {
	a.OpeningForm.Set(nil)
	a.CashCount.Set(nil)
	a.SellForm.Set(nil)
}

func (a *App) CloseAccountForms() {
	a.AccountForm.Set(nil)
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
