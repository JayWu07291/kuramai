package screen

import (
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

	// UpdateRequired: the Worker answered UPDATE_REQUIRED. Sending stops and the queue stays until the APP is updated.
	UpdateRequired bool

	Month    string
	Home     Page[Home]
	Accounts Page[Accounts]

	Entry         *Entry
	EntrySettings Page[rules.Settings]

	AccountForm   *AccountForm
	OpeningForm   *OpeningForm
	CashCount     *CashCountForm
	changeSending *sendingChange

	Categories      Page[Categories]
	CategoryForm    *CategoryForm
	SubcategoryForm *SubcategoryForm
	TagForm         *NameForm
	MerchantForm    *NameForm
	settingsBase    rules.Settings

	LogoutWarning string

	Preferences      Preferences
	PreferencesError string

	CacheMessage, CacheError string

	homeBase                 syncer.Month
	accountsBase             syncer.Accounts
	homeLoads, accountsLoads int

	queue    *syncer.Queue
	outgoing []*Outgoing
	editing  *Outgoing

	thisMonth string
	today     string
	online    bool

	itemPreferences map[string]rules.SaveItemPreference
	persist         func(Preferences) error
}

func New(loggedIn, online bool, today string, p Preferences) App {
	month := MonthOf(today)
	queue, _ := syncer.OpenQueue("")
	a := App{Phase: PhaseLogin, Month: month, thisMonth: month, today: today, Preferences: p, online: online, queue: queue}
	if loggedIn {
		a.Phase = PhaseReady
	}
	return a
}

func (a *App) KeepPreferences(save func(Preferences) error) {
	a.persist = save
	if a.Phase == PhaseReady {
		a.reloginMonth("")
	}
}

func (a *App) reloginMonth(month string) {
	if a.Preferences.ReloginMonth == month {
		return
	}
	p := a.Preferences
	p.ReloginMonth = month
	if a.persist == nil {
		a.Preferences = p
		return
	}
	a.keep(p, a.persist)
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
	var editing *Outgoing
	var outgoing []*Outgoing
	month := a.thisMonth
	relogin := a.Phase == PhaseRelogin
	if relogin {
		entry, editing, outgoing, month = a.Entry, a.editing, a.outgoing, a.Month
	}
	if phase == PhaseReady && a.Preferences.ReloginMonth != "" && !relogin {
		month = a.Preferences.ReloginMonth
	}
	*a = App{
		Entry: entry, editing: editing, outgoing: outgoing, queue: a.queue, homeLoads: a.homeLoads, accountsLoads: a.accountsLoads,
		Phase: phase, Month: month, UpdateRequired: a.UpdateRequired, thisMonth: a.thisMonth, today: a.today, Preferences: a.Preferences, online: a.online, persist: a.persist,
	}
	a.reloginMonth("")
	if !relogin {
		a.UseQueue(a.queue)
	}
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
	a.Categories.reopen()
	a.Open(a.Tab)
}

func (a *App) CameOnline(online bool) bool {
	was := a.online
	a.online = online
	a.entryFx()
	return online && !was
}

func (a *App) ShowMonth(month string) {
	a.Month, a.Home, a.homeBase = month, Page[Home]{}, syncer.Month{}
}

func (a *App) HomeCached(m syncer.Month, ok bool) {
	if ok {
		a.homeBase = m
	}
	h, err := a.home()
	a.Home.show(h, ok && err == nil)
}

func (a *App) HomeLoading() {
	a.homeLoads++
	a.Home.load()
}

func (a *App) HomeRead(month string, m syncer.Month, err error) {
	a.blocked(err)
	if a.Phase != PhaseReady || month != a.Month {
		return
	}
	var h Home
	if err == nil {
		a.homeBase = m
		a.homeConfirmed()
		h, err = a.home()
	}
	a.Home.finish(h, err)
}

func (a *App) AccountsCached(acc syncer.Accounts, ok bool) {
	if ok && (!a.sending() || !a.Accounts.Loaded) {
		a.accountsBase = acc
	}
	a.entryFx()
	a.Accounts.show(a.accountRows(), ok)
}

func (a *App) AccountsLoading() {
	a.accountsLoads++
	a.Accounts.load()
}

func (a *App) AccountsRead(acc syncer.Accounts, err error) {
	a.blocked(err)
	if a.Phase != PhaseReady {
		return
	}
	if a.sending() {
		a.Accounts.stop(err)
		return
	}
	if err == nil {
		a.accountsBase = acc
		a.accountsConfirmed()
		a.entryFx()
	}
	a.Accounts.finish(a.accountRows(), err)
}

func (a *App) blocked(err error) {
	if syncer.IsUpdateRequired(err) {
		a.UpdateRequired = true
	}
	if a.Phase == PhaseReady && syncer.IsLoginRequired(err) {
		a.Phase = PhaseRelogin
		a.reloginMonth(a.Month)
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
	a.homeBase, a.accountsBase = syncer.Month{}, syncer.Accounts{}
}

func (a *App) ToggleBalance(save func(Preferences) error) {
	p := a.Preferences
	p.HideBalance = !p.HideBalance
	a.keep(p, save)
}
