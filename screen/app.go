package screen

import (
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type Tab int

const (
	TabHome Tab = iota
	TabStats
	TabEntry
	TabAccounts
	TabSettings
)

type App struct {
	Tab Tab

	Month    string
	Home     Home
	Accounts Accounts

	Entry *Entry

	AccountForm   *AccountForm
	OpeningForm   *OpeningForm
	CashCount     *CashCountForm
	changeSending *sendingChange

	CategoriesOpen   bool
	CategoriesKind   rules.Kind
	Categories       Categories
	CategoryForm     *CategoryForm
	SubcategoryForm  *SubcategoryForm
	TagForm          *NameForm
	MerchantForm     *NameForm
	CategoriesChange FormChange

	Calendar      view.CalendarMonthData
	Search        SearchResults
	SearchOpen    bool
	SearchQuery   string
	Streak        view.StreakInfo
	RingMode      RingMode
	CalendarOpen  bool
	PickedDay     string
	AccountDetail *view.AccountDetailData
	Stats         StatsResults
	StatsDrill    StatsDrillResults
	Budget        *view.BudgetStatus
	Recurring     []rules.RecurringRule
	Sync          SyncStatus
	Snapshots     SnapshotList

	Preferences      Preferences
	PreferencesError string
	Themes           ThemeStore

	settingsBase    rules.Settings
	settingsReady   bool
	subcategoryUses rules.Uses
	merchantTagUses rules.MerchantTagUses
	homeData        view.HomeMonthData
	homeReceived    bool
	streakReceived  bool
	accountsData    view.AccountsData

	thisMonth string
	today     string
	online    bool
}

func New(online bool, today string, prefs Preferences, themes ThemeStore) App {
	month := MonthOf(today)
	return App{Month: month, thisMonth: month, today: today, Preferences: prefs, Themes: themes, online: online}
}

func (a *App) Open(tab Tab) {
	a.Tab = tab
}

func (a *App) Today() string { return a.today }

func (a *App) Reopen(today string) {
	month := MonthOf(today)
	if a.Month == a.thisMonth && month != a.thisMonth {
		a.ShowMonth(month)
	}
	a.thisMonth = month
	a.today = today
}

func (a *App) CameOnline(online bool) bool {
	was := a.online
	a.online = online
	a.entryFx()
	return online && !was
}

func (a *App) ShowMonth(month string) {
	a.Month, a.Home, a.homeData, a.homeReceived, a.PickedDay = month, Home{}, view.HomeMonthData{}, false, ""
}

func (a *App) SettingsReady() bool { return a.settingsReady }

func (a *App) SetSettings(s rules.Settings, subUses rules.Uses, mtUses rules.MerchantTagUses) {
	a.settingsBase, a.settingsReady = s, true
	a.subcategoryUses, a.merchantTagUses = subUses, mtUses
	a.Categories = BuildCategories(s, mtUses)
	a.entryUse()
	a.buildHome()
	a.buildSearch()
}

func (a *App) SetHomeMonth(data view.HomeMonthData) {
	if data.Month != a.Month {
		return
	}
	a.homeData, a.homeReceived = data, true
	a.buildHome()
}

func (a *App) buildHome() {
	if !a.homeReceived {
		return
	}
	h, err := BuildHome(a.homeData, a.settingsBase)
	if err != nil {
		h = Home{Error: errorText(err)}
	}
	a.Home = h
}

func (a *App) SetAccounts(data view.AccountsData) {
	a.accountsData = data
	a.Accounts = BuildAccounts(data)
}

func (a *App) ToggleBalance(save func(Preferences) error) {
	p := a.Preferences
	p.HideBalance = !p.HideBalance
	a.keep(p, save)
}
