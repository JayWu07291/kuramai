package screen

import (
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type Phase int

const (
	PhaseLogin Phase = iota
	PhaseRelogin
	PhaseReady
)

type Tab int

const (
	TabHome Tab = iota
	TabAccounts
	TabSettings
)

type App struct {
	Phase     Phase
	Tab       Tab
	AuthBusy  bool
	AuthError string

	Month    string
	Home     Page[Home]
	Accounts Page[Accounts]

	Entry         *Entry
	EntrySettings Page[rules.Settings]
	Unsent        []*Entry

	Preferences      Preferences
	PreferencesError string

	CacheMessage, CacheError string

	month    syncer.Month
	accounts syncer.Accounts

	thisMonth string
	online    bool
}

func New(loggedIn, online bool, today string, p Preferences) App {
	month := MonthOf(today)
	a := App{Phase: PhaseLogin, Month: month, thisMonth: month, Preferences: p, online: online}
	if loggedIn {
		a.Phase = PhaseReady
	}
	return a
}

func (a *App) AuthStarted() {
	a.AuthBusy, a.AuthError = true, ""
}

func (a *App) BrowserOpened(err error) {
	a.authDone(err)
}

func (a *App) LoginFinished(err error) {
	if a.authDone(err) {
		a.restart(PhaseReady)
	}
}

func (a *App) LogoutFinished(err error) {
	if a.authDone(err) {
		a.restart(PhaseLogin)
	}
}

func (a *App) restart(phase Phase) {
	var entry *Entry
	var unsent []*Entry
	if a.Phase == PhaseRelogin {
		entry, unsent = a.Entry, a.Unsent
	}
	*a = App{Entry: entry, Unsent: unsent, Phase: phase, Month: a.thisMonth, thisMonth: a.thisMonth, Preferences: a.Preferences, online: a.online}
}

func (a *App) authDone(err error) bool {
	a.AuthBusy = false
	if err != nil {
		a.AuthError = err.Error()
		return false
	}
	a.AuthError = ""
	return true
}

func (a *App) Open(tab Tab) {
	a.Tab = tab
	a.CacheMessage, a.CacheError = "", ""
	switch tab {
	case TabHome:
		a.Home.reopen()
	case TabAccounts:
		a.Accounts.reopen()
	}
}

func (a *App) Reopen(today string) {
	month := MonthOf(today)
	if a.Month == a.thisMonth && month != a.thisMonth {
		a.ShowMonth(month)
	}
	a.thisMonth = month
	a.EntrySettings.reopen()
	a.Open(a.Tab)
}

func (a *App) CameOnline(online bool) bool {
	was := a.online
	a.online = online
	return online && !was
}

func (a *App) ShowMonth(month string) {
	a.Month, a.Home, a.month = month, Page[Home]{}, syncer.Month{}
}

func (a *App) HomeCached(m syncer.Month, ok bool) {
	if ok {
		a.month = m
	}
	h, err := a.home()
	a.Home.show(h, ok && err == nil)
}

func (a *App) HomeLoading() { a.Home.load() }

func (a *App) HomeRead(month string, m syncer.Month, err error) {
	a.relogin(err)
	if a.Phase != PhaseReady || month != a.Month {
		return
	}
	var h Home
	if err == nil {
		a.month = m
		h, err = a.home()
	}
	a.Home.finish(h, err)
}

func (a *App) AccountsCached(acc syncer.Accounts, ok bool) {
	if ok {
		a.accounts = acc
	}
	a.Accounts.show(a.accountRows(), ok)
}

func (a *App) AccountsLoading() { a.Accounts.load() }

func (a *App) AccountsRead(acc syncer.Accounts, err error) {
	a.relogin(err)
	if a.Phase != PhaseReady {
		return
	}
	if err == nil && !a.saving() {
		a.accounts = acc
	}
	if a.saving() {
		a.Accounts.keep(err)
		return
	}
	a.Accounts.finish(a.accountRows(), err)
}

func (a *App) saving() bool {
	return slices.ContainsFunc(a.Unsent, func(e *Entry) bool { return e.Saving })
}

func (a *App) home() (Home, error) {
	m := a.month
	for _, e := range a.Unsent {
		if e.Saving {
			m = e.preview.Month(m, a.Month)
		}
	}
	return BuildHome(m)
}

func (a *App) accountRows() Accounts {
	acc := a.accounts
	for _, e := range a.Unsent {
		if e.Saving {
			acc = e.preview.Accounts(acc)
		}
	}
	return BuildAccounts(acc)
}

func (a *App) redraw() {
	if h, err := a.home(); a.Home.Loaded && err == nil {
		a.Home.Content = h
	}
	if a.Accounts.Loaded {
		a.Accounts.Content = a.accountRows()
	}
}

func (a *App) relogin(err error) {
	if a.Phase == PhaseReady && syncer.IsLoginRequired(err) {
		a.Phase = PhaseRelogin
	}
}

func (a *App) CacheCleared(err error) {
	a.CacheMessage, a.CacheError = "", ""
	if err != nil {
		a.CacheError = err.Error()
		return
	}
	a.CacheMessage = "已清除快取"
	a.Home, a.Accounts = Page[Home]{}, Page[Accounts]{}
	a.month, a.accounts = syncer.Month{}, syncer.Accounts{}
}

func (a *App) ToggleBalance(save func(Preferences) error) {
	p := a.Preferences
	p.HideBalance = !p.HideBalance
	a.keep(p, save)
}
