package screen

import "github.com/JayWu07291/kuramai/rules"

type Tab int

const (
	TabHome Tab = iota
	TabAccounts
	TabSettings
)

type App struct {
	Tab Tab

	Month    string
	Home     Page[Home]
	Accounts Page[Accounts]

	Entry         *Entry
	EntrySettings Page[rules.Settings]

	AccountForm   *AccountForm
	OpeningForm   *OpeningForm
	CashCount     *CashCountForm
	changeSending *sendingChange

	CategoriesOpen  bool
	CategoriesKind  rules.Kind
	Categories      Page[Categories]
	CategoryForm    *CategoryForm
	SubcategoryForm *SubcategoryForm
	TagForm         *NameForm
	MerchantForm    *NameForm
	settingsBase    rules.Settings
	merchantTagUses rules.MerchantTagUses

	Preferences      Preferences
	PreferencesError string

	homeBase     Month
	accountsBase AccountsData

	thisMonth string
	today     string
	online    bool

	persist func(Preferences) error
}

func New(online bool, today string, p Preferences) App {
	month := MonthOf(today)
	return App{Month: month, thisMonth: month, today: today, Preferences: p, online: online}
}

func (a *App) KeepPreferences(save func(Preferences) error) {
	a.persist = save
}

func (a *App) Open(tab Tab) {
	a.Tab = tab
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
	a.today = today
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
	a.Month, a.Home, a.homeBase = month, Page[Home]{}, Month{}
}

func (a *App) HomeCached(m Month, ok bool) {
	if ok {
		a.homeBase = m
	}
	h, err := BuildHome(a.homeBase)
	a.Home.show(h, ok && err == nil)
}

func (a *App) HomeLoading() {
	a.Home.load()
}

func (a *App) HomeRead(month string, m Month, err error) {
	if month != a.Month {
		return
	}
	var h Home
	if err == nil {
		a.homeBase = m
		h, err = BuildHome(m)
	}
	a.Home.finish(h, err)
}

func (a *App) AccountsCached(acc AccountsData, ok bool) {
	if ok {
		a.accountsBase = acc
	}
	a.Accounts.show(BuildAccounts(a.accountsBase), ok)
}

func (a *App) AccountsLoading() {
	a.Accounts.load()
}

func (a *App) AccountsRead(acc AccountsData, err error) {
	if err == nil {
		a.accountsBase = acc
	}
	a.Accounts.finish(BuildAccounts(a.accountsBase), err)
}

func (a *App) ToggleBalance(save func(Preferences) error) {
	p := a.Preferences
	p.HideBalance = !p.HideBalance
	a.keep(p, save)
}
