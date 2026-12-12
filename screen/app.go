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
	SellForm      *SellForm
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
	AccountPage   *AccountPage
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
	rates           todayRates
	accountsRead    bool
	ledgerVersion   int64
	detailError     string
	accountPageID   string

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
	if today != a.today {
		a.rates = todayRates{}
		a.buildAccounts()
	}
	a.thisMonth = month
	a.today = today
}

func (a *App) CameOnline(online bool) bool {
	was := a.online
	a.online = online
	if online && !was {
		a.rates.asked = nil
	}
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
	if a.accountPageID != "" {
		a.buildAccountPage()
	}
	a.entryUse()
	a.buildHome()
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
	a.accountsData, a.accountsRead = data, true
	a.Accounts.Error = ""
	a.buildAccounts()
	a.refreshOpeningText()
}

func (a *App) AccountsFailed(err error) {
	if err != nil {
		a.Accounts.Error = errorText(err)
	}
}

func (a *App) buildAccounts() {
	if a.accountsRead {
		failed := a.Accounts.Error
		a.Accounts = BuildAccounts(a.accountsData, a.rates.known)
		a.Accounts.Error = failed
	}
	if a.accountPageID != "" {
		a.buildAccountPage()
	}
}

func (a *App) TodayRatesWanted() []string {
	if !a.online {
		return nil
	}
	var out []string
	for _, s := range allSummaries(a.accountsData) {
		c := s.Account.Currency
		if c == rules.HomeCurrency || a.rates.asked[c] {
			continue
		}
		if a.rates.asked == nil {
			a.rates.asked = map[string]bool{}
		}
		a.rates.asked[c] = true
		out = append(out, c)
	}
	return out
}

func (a *App) SetTodayRate(currency string, rate rules.Rate) {
	if a.rates.known == nil {
		a.rates.known = map[string]rules.Rate{}
	}
	a.rates.known[currency] = rate
	a.buildAccounts()
}

func (a *App) TodayRateFailed(currency string) {
	delete(a.rates.known, currency)
	a.buildAccounts()
}
