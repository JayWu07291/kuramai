package screen

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type outgoingState int

const (
	outgoingSending outgoingState = iota
	outgoingFailed
	outgoingSent
	outgoingQueued
)

type Outgoing struct {
	Title       string
	Delete      bool
	Unconfirmed bool
	Conflict    bool
	Error       string

	state      outgoingState
	entry      Entry
	submission syncer.Submission
	preview    syncer.Preview
	txID       string
	seen       []rules.StoredTransaction
	theirs     rules.StoredTransaction
	restored   bool

	version                int
	homeLoad, accountsLoad int
	homeDone, accountsDone bool
}

const restoredTitle = "排隊中的交易"

func (a *App) UseQueue(q *syncer.Queue) {
	a.queue, a.outgoing = q, nil
	for _, it := range q.Items() {
		o := &Outgoing{Title: restoredTitle, state: outgoingQueued, submission: it.Submission(), txID: it.TxID(), restored: true}
		_, o.Delete = it.Change.(rules.DeleteTransaction)
		if it.Failed != "" || it.Conflict {
			o.state, o.Error, o.Conflict, o.theirs = outgoingFailed, it.Failed, it.Conflict, it.Theirs
		}
		a.outgoing = append(a.outgoing, o)
	}
	a.redraw()
}

func (a *App) EntrySave(now time.Time, save func(Preferences) error) (syncer.Submission, bool) {
	e := a.Entry
	if e == nil {
		return syncer.Submission{}, false
	}
	if equalsWhereWaiting(&e.Amount, &e.Second) {
		e.Error = ""
		return syncer.Submission{}, false
	}
	sub, preview, err := e.submit(now)
	if err != nil {
		e.Error = errorText(err)
		return syncer.Submission{}, false
	}
	e.Error = ""
	a.remember(e, save)
	return a.put(&Outgoing{Title: e.title(), entry: *e, submission: sub, preview: preview, seen: e.seen()})
}

func (e *Entry) seen() []rules.StoredTransaction {
	if !e.Editing() || e.original.tx.Version == 0 {
		return nil
	}
	return []rules.StoredTransaction{e.original.tx}
}

func (a *App) put(o *Outgoing) (syncer.Submission, bool) {
	e := a.Entry
	o.txID = syncer.TxIDOf(o.submission.Changes[0])
	if a.editing != nil && a.editing.txID != o.txID {
		if err := a.queue.Drop(a.editing.txID); err != nil {
			e.Error = errorText(err)
			return syncer.Submission{}, false
		}
		a.remove(a.editing)
	}
	if err := a.queue.Put(o.submission); err != nil {
		e.Error = errorText(err)
		return syncer.Submission{}, false
	}
	old := a.unsentOf(o.txID)
	a.remove(old)
	a.CloseEntry()
	item, kept := a.queue.Item(o.txID)
	if !kept {
		a.redraw()
		return syncer.Submission{}, false
	}
	if old != nil {
		o.seen = old.seen
		o.submission = item.Submission()
		if p, err := syncer.NewPreview(e.settings, o.submission, o.seen...); err == nil {
			o.preview = p
		}
	}
	o.state = outgoingQueued
	if a.online {
		o.state = outgoingSending
	}
	a.outgoing = append(a.outgoing, o)
	a.redraw()
	return o.submission, true
}

func (a *App) unsentOf(txID string) *Outgoing {
	i := slices.IndexFunc(a.outgoing, func(o *Outgoing) bool { return o.state != outgoingSent && o.txID == txID })
	if i < 0 {
		return nil
	}
	return a.outgoing[i]
}

func (a *App) EntrySent(id string, version int, err error) (syncer.Preview, bool) {
	a.reloginOrUpdate(err)
	_ = a.queue.Sent(id, err)
	i := slices.IndexFunc(a.outgoing, func(o *Outgoing) bool { return o.state != outgoingSent && o.submission.ID == id })
	if i < 0 {
		return syncer.Preview{}, false
	}
	o := a.outgoing[i]
	if syncer.DeletedOnBothSides(o.submission.Changes[0], err) {
		a.remove(o)
		a.Home.reopen()
		a.Accounts.reopen()
		a.redraw()
		return syncer.Preview{}, false
	}
	var unconfirmed *syncer.UnconfirmedError
	var conflict *rules.ConflictError
	switch {
	case err == nil:
		o.Unconfirmed, o.Error = false, ""
		o.state, o.version, o.homeLoad, o.accountsLoad = outgoingSent, version, a.homeLoads, a.accountsLoads
	case errors.As(err, &unconfirmed):
		o.state, o.Error, o.Conflict, o.Unconfirmed = outgoingFailed, errorText(err), false, true
	case syncer.IsTemporary(err) || syncer.IsLoginRequired(err) || syncer.IsUpdateRequired(err):
		for _, w := range a.outgoing {
			if w.state == outgoingSending {
				w.state = outgoingQueued
			}
		}
		o.state, o.Error = outgoingQueued, ""
	default:
		o.state, o.Error, o.Conflict = outgoingFailed, errorText(err), errors.As(err, &conflict)
		o.Unconfirmed, o.theirs = false, rules.StoredTransaction{}
		if o.Conflict {
			o.theirs = conflict.Theirs
			a.Home.reopen()
		}
	}
	a.Accounts.reopen()
	a.redraw()
	return o.preview, err == nil
}

func (a *App) SendQueued() bool {
	queued := false
	for _, o := range a.outgoing {
		if o.state == outgoingQueued {
			o.state, queued = outgoingSending, true
		}
	}
	a.redraw()
	return queued
}

func (a *App) SentMonthCached(p syncer.Preview, m syncer.Month, ok bool) {
	switch {
	case ok && p.AppliedTo(m, a.Month):
		a.homeBase = m
		a.redraw()
	case p.Touches(a.Month):
		a.Home.reopen()
	}
}

func (a *App) Failed() []*Outgoing {
	var out []*Outgoing
	for _, o := range a.outgoing {
		if o.state == outgoingFailed {
			out = append(out, o)
		}
	}
	return out
}

func (a *App) Unsent() int {
	n := 0
	for _, o := range a.outgoing {
		if o.state != outgoingSent {
			n++
		}
	}
	return n
}

func (a *App) queued() int {
	n := 0
	for _, o := range a.outgoing {
		if o.state == outgoingQueued {
			n++
		}
	}
	return n
}

func (a *App) queuedNote() string {
	if n := a.queued(); n > 0 {
		return fmt.Sprintf("另有 %d 筆排隊中", n)
	}
	return ""
}

func (a *App) SendAgain(o *Outgoing) syncer.Submission {
	a.queue.Retry(o.txID)
	o.state, o.Error = outgoingSending, ""
	a.redraw()
	return o.submission
}

func (a *App) EditFailed(o *Outgoing) {
	a.restore(o, a.homeBase)
	if o.restored {
		return
	}
	e := o.entry
	e.subcategoryChosen = true
	a.openEntry(&e, o)
}

func (a *App) DropFailed(o *Outgoing) {
	if err := a.queue.Drop(o.txID); err != nil {
		o.Error = "丟棄不了：" + errorText(err)
		return
	}
	a.remove(o)
	a.redraw()
}

func (a *App) AskLogout() bool {
	n := a.Unsent()
	a.LogoutWarning = ""
	if n == 0 {
		return true
	}
	a.LogoutWarning = fmt.Sprintf("還有 %d 筆排隊中的交易沒送出", n)
	return false
}

func (a *App) CancelLogout() { a.LogoutWarning = "" }

func (a *App) DropQueueAndLogout() bool {
	if err := a.queue.Clear(); err != nil {
		a.LogoutWarning = "丟棄不了排隊中的交易：" + errorText(err)
		return false
	}
	a.outgoing, a.LogoutWarning = nil, ""
	a.redraw()
	return true
}

func (a *App) remove(o *Outgoing) {
	a.outgoing = slices.DeleteFunc(a.outgoing, func(x *Outgoing) bool { return x == o })
}

func (a *App) sending() bool {
	return slices.ContainsFunc(a.outgoing, func(o *Outgoing) bool { return o.state == outgoingSending })
}

func (a *App) resultUnknown(id string) bool {
	return slices.ContainsFunc(a.outgoing, func(o *Outgoing) bool {
		return (o.state == outgoingSending || o.Unconfirmed) && o.preview.Has(id)
	})
}

func (a *App) restore(o *Outgoing, m syncer.Month) {
	if !o.restored || len(m.Settings.PaymentAccounts) == 0 {
		return
	}
	var seen []rules.StoredTransaction
	if i := slices.IndexFunc(m.Transactions, func(t rules.StoredTransaction) bool { return t.ID == o.txID }); i >= 0 {
		seen = m.Transactions[i : i+1]
	}
	p, err := syncer.NewPreview(m.Settings, o.submission, seen...)
	if err != nil {
		return
	}
	var e *Entry
	switch c := o.submission.Changes[0].(type) {
	case rules.NewTransaction:
		e, err = queuedEntry(c.TxID, 0, c.Entry, m.Settings)
	case rules.EditTransaction:
		e, err = queuedEntry(c.TxID, c.SeenVersion, c.Entry, m.Settings)
	case rules.DeleteTransaction:
		if len(seen) == 1 {
			e, err = editEntry(seen[0], m.Settings)
		}
	}
	if err != nil {
		return
	}
	o.preview, o.seen, o.restored = p, slices.Clone(seen), false
	if e != nil {
		o.entry, o.Title = *e, e.title()
	}
}

func queuedEntry(id string, version int, content rules.Entry, s rules.Settings) (*Entry, error) {
	kind, err := syncer.KindOf(content)
	if err != nil {
		return nil, err
	}
	return entryOf(rules.StoredTransaction{TransactionRow: rules.TransactionRow{ID: id, Kind: string(kind)}, Version: version}, content, s)
}

func (a *App) month() (syncer.Month, map[string]bool) {
	m := a.homeBase
	queued := map[string]bool{}
	for _, o := range a.outgoing {
		a.restore(o, a.homeBase)
		if o.restored || o.state == outgoingFailed || o.homeDone {
			continue
		}
		if o.state != outgoingQueued {
			m = o.preview.Month(m, a.Month)
			continue
		}
		summary := m.Summary
		m = o.preview.Month(m, a.Month)
		m.Summary, queued[o.txID] = summary, true
	}
	return m, queued
}

func (a *App) home() (Home, error) {
	m, queued := a.month()
	h, err := buildHome(m, queued, a.homeBase.Transactions)
	h.QueuedNote = a.queuedNote()
	return h, err
}

func (a *App) accountRows() Accounts {
	acc := a.accountsBase
	for _, o := range a.outgoing {
		sending := o.state == outgoingSending && !o.Unconfirmed
		newer := o.state == outgoingSent && !o.accountsDone && o.version > a.accountsBase.LedgerVersion
		if !o.restored && (sending || newer) {
			acc = o.preview.Accounts(acc)
		}
	}
	rows := BuildAccounts(acc)
	rows.QueuedNote = a.queuedNote()
	return rows
}

func (a *App) homeConfirmed() {
	for _, o := range a.outgoing {
		o.homeDone = o.homeDone || o.state == outgoingSent && o.homeLoad < a.homeLoads
	}
	a.forgetConfirmed()
}

func (a *App) accountsConfirmed() {
	for _, o := range a.outgoing {
		o.accountsDone = o.accountsDone || o.state == outgoingSent && o.accountsLoad < a.accountsLoads
	}
	a.forgetConfirmed()
}

func (a *App) forgetConfirmed() {
	a.outgoing = slices.DeleteFunc(a.outgoing, func(o *Outgoing) bool { return o.homeDone && o.accountsDone })
}

func (a *App) redraw() {
	if h, err := a.home(); a.Home.Loaded && err == nil {
		a.Home.Content = h
	}
	if a.Accounts.Loaded {
		a.Accounts.Content = a.accountRows()
	}
}
