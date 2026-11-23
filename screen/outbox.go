package screen

import (
	"errors"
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

	version                int
	homeLoad, accountsLoad int
	homeDone, accountsDone bool
}

func (a *App) EntrySave(now time.Time, save func(Preferences) error) (syncer.Submission, bool) {
	e := a.Entry
	if e == nil {
		return syncer.Submission{}, false
	}
	sub, preview, err := e.submit(now)
	if err != nil {
		e.Error = errorText(err)
		return syncer.Submission{}, false
	}
	e.Error = ""
	a.remember(e, save)
	a.queue(&Outgoing{Title: e.title(), entry: *e, submission: sub, preview: preview})
	return sub, true
}

func (a *App) queue(o *Outgoing) {
	a.remove(a.editing)
	a.outgoing = append(a.outgoing, o)
	a.CloseEntry()
	a.redraw()
}

func (a *App) EntrySent(id string, version int, err error) (syncer.Preview, bool) {
	a.relogin(err)
	i := slices.IndexFunc(a.outgoing, func(o *Outgoing) bool { return o.state == outgoingSending && o.submission.ID == id })
	if i < 0 {
		return syncer.Preview{}, false
	}
	o := a.outgoing[i]
	if err != nil {
		var unconfirmed *syncer.UnconfirmedError
		var conflict *rules.ConflictError
		o.state, o.Error, o.Conflict = outgoingFailed, errorText(err), errors.As(err, &conflict)
		o.Unconfirmed = errors.As(err, &unconfirmed)
		if o.Conflict {
			a.Home.reopen()
		}
	} else {
		o.Unconfirmed = false
		o.state, o.version, o.homeLoad, o.accountsLoad = outgoingSent, version, a.homeLoads, a.accountsLoads
	}
	a.Accounts.reopen()
	a.redraw()
	return o.preview, err == nil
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

func (a *App) SendAgain(o *Outgoing) syncer.Submission {
	o.state, o.Error = outgoingSending, ""
	a.redraw()
	return o.submission
}

func (a *App) EditFailed(o *Outgoing) {
	e := o.entry
	e.subcategoryChosen = true
	a.openEntry(&e, o)
}

func (a *App) DropFailed(o *Outgoing) {
	a.remove(o)
	a.redraw()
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

func (a *App) month() syncer.Month {
	m := a.homeBase
	for _, o := range a.outgoing {
		if o.state != outgoingFailed && !o.homeDone {
			m = o.preview.Month(m, a.Month)
		}
	}
	return m
}

func (a *App) home() (Home, error) { return BuildHome(a.month()) }

func (a *App) accountRows() Accounts {
	acc := a.accountsBase
	for _, o := range a.outgoing {
		sending := o.state == outgoingSending && !o.Unconfirmed
		newer := o.state == outgoingSent && !o.accountsDone && o.version > a.accountsBase.LedgerVersion
		if sending || newer {
			acc = o.preview.Accounts(acc)
		}
	}
	return BuildAccounts(acc)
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
