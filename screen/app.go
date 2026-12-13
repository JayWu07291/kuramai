package screen

import (
	"strings"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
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
	Tab *ui.Signal[Tab]

	Month    *ui.Signal[string]
	Home     *ui.Signal[Home]
	Accounts *ui.Signal[Accounts]

	Entry *ui.Signal[*Entry]

	AccountForm   *ui.Signal[*AccountForm]
	OpeningForm   *ui.Signal[*OpeningForm]
	CashCount     *ui.Signal[*CashCountForm]
	SellForm      *ui.Signal[*SellForm]
	changeSending *sendingChange

	CategoriesOpen   *ui.Signal[bool]
	CategoriesKind   *ui.Signal[rules.Kind]
	Categories       *ui.Signal[Categories]
	CategoryForm     *ui.Signal[*CategoryForm]
	SubcategoryForm  *ui.Signal[*SubcategoryForm]
	TagForm          *ui.Signal[*NameForm]
	MerchantForm     *ui.Signal[*NameForm]
	CategoriesChange *ui.Signal[FormChange]

	Calendar      *ui.Signal[view.CalendarMonthData]
	Search        *ui.Signal[SearchResults]
	SearchOpen    *ui.Signal[bool]
	SearchQuery   *ui.Signal[string]
	Streak        *ui.Signal[view.StreakInfo]
	RingMode      *ui.Signal[RingMode]
	CalendarOpen  *ui.Signal[bool]
	PickedDay     *ui.Signal[string]
	AccountDetail *ui.Signal[*view.AccountDetailData]
	AccountPage   *ui.Signal[*AccountPage]
	Stats         *ui.Signal[StatsResults]
	StatsDrill    *ui.Signal[StatsDrillResults]
	Budget        *ui.Signal[*view.BudgetStatus]
	Recurring     *ui.Signal[[]rules.RecurringRule]
	Sync          *ui.Signal[SyncStatus]
	Snapshots     *ui.Signal[SnapshotList]
	PairError     *ui.Signal[string]
	PairText      *ui.Signal[string]
	Snapshot      *ui.Signal[*SnapshotSheet]
	sync          syncUI

	Preferences      *ui.Signal[Preferences]
	PreferencesError *ui.Signal[string]
	Themes           *ui.Signal[ThemeStore]

	settingsBase    *ui.Signal[rules.Settings]
	settingsReady   *ui.Signal[bool]
	subcategoryUses rules.Uses
	merchantTagUses rules.MerchantTagUses
	homeData        view.HomeMonthData
	homeReceived    bool
	streakReceived  *ui.Signal[bool]
	accountsData    *ui.Signal[view.AccountsData]
	rates           todayRates
	ratesVer        *ui.Signal[int]
	accountsRead    bool
	ledgerVersion   int64
	detailError     string
	accountPageID   *ui.Signal[string]

	thisMonth *ui.Signal[string]
	today     *ui.Signal[string]
	online    *ui.Signal[bool]

	stats      statsState
	budget     budgetState
	BudgetForm *ui.Signal[*BudgetForm]

	recurringOpen *ui.Signal[bool]
	RecurringForm *ui.Signal[*RecurringForm]

	themes     themeUI
	ThemeDraft *ui.Signal[*ThemeDraft]
}

func New(online bool, today string, prefs Preferences, themes ThemeStore) App {
	month := MonthOf(today)
	return App{
		Tab:              ui.NewSignal(TabHome),
		Month:            ui.NewSignal(month),
		Home:             ui.NewSignalFunc(Home{}, nil),
		Accounts:         ui.NewSignalFunc(Accounts{}, nil),
		Entry:            ui.NewSignal[*Entry](nil),
		AccountForm:      ui.NewSignal[*AccountForm](nil),
		OpeningForm:      ui.NewSignal[*OpeningForm](nil),
		CashCount:        ui.NewSignal[*CashCountForm](nil),
		SellForm:         ui.NewSignal[*SellForm](nil),
		CategoriesOpen:   ui.NewSignal(false),
		CategoriesKind:   ui.NewSignal(rules.Kind("")),
		Categories:       ui.NewSignalFunc(Categories{}, nil),
		CategoryForm:     ui.NewSignal[*CategoryForm](nil),
		SubcategoryForm:  ui.NewSignal[*SubcategoryForm](nil),
		TagForm:          ui.NewSignal[*NameForm](nil),
		MerchantForm:     ui.NewSignal[*NameForm](nil),
		CategoriesChange: ui.NewSignal(FormChange{}),
		Calendar:         ui.NewSignalFunc(view.CalendarMonthData{}, nil),
		Search:           ui.NewSignalFunc(SearchResults{}, nil),
		SearchOpen:       ui.NewSignal(false),
		SearchQuery:      ui.NewSignal(""),
		Streak:           ui.NewSignal(view.StreakInfo{}),
		RingMode:         ui.NewSignal(RingBalance),
		CalendarOpen:     ui.NewSignal(false),
		PickedDay:        ui.NewSignal(""),
		AccountDetail:    ui.NewSignal[*view.AccountDetailData](nil),
		AccountPage:      ui.NewSignal[*AccountPage](nil),
		Stats:            ui.NewSignalFunc(StatsResults{}, nil),
		StatsDrill:       ui.NewSignalFunc(StatsDrillResults{}, nil),
		Budget:           ui.NewSignal[*view.BudgetStatus](nil),
		Recurring:        ui.NewSignalFunc([]rules.RecurringRule(nil), nil),
		Sync:             ui.NewSignal(SyncStatus{}),
		Snapshots:        ui.NewSignalFunc(SnapshotList{}, nil),
		PairError:        ui.NewSignal(""),
		PairText:         ui.NewSignal(""),
		Snapshot:         ui.NewSignal[*SnapshotSheet](nil),
		sync:             newSyncUI(),
		Preferences:      ui.NewSignal(prefs),
		PreferencesError: ui.NewSignal(""),
		Themes:           ui.NewSignalFunc(themes, nil),
		settingsBase:     ui.NewSignalFunc(rules.Settings{}, nil),
		settingsReady:    ui.NewSignal(false),
		streakReceived:   ui.NewSignal(false),
		accountsData:     ui.NewSignalFunc(view.AccountsData{}, nil),
		ratesVer:         ui.NewSignal(0),
		accountPageID:    ui.NewSignal(""),
		thisMonth:        ui.NewSignal(month),
		today:            ui.NewSignal(today),
		online:           ui.NewSignal(online),
		stats:            newStatsState(today),
		budget:           newBudgetState(today),
		BudgetForm:       ui.NewSignal[*BudgetForm](nil),
		recurringOpen:    ui.NewSignal(false),
		RecurringForm:    ui.NewSignal[*RecurringForm](nil),
		themes:           newThemeUI(),
		ThemeDraft:       ui.NewSignal[*ThemeDraft](nil),
	}
}

func (a *App) Open(tab Tab) {
	a.Tab.Set(tab)
}

func (a *App) Today() string { return a.today.Get() }

func (a *App) Online() bool { return a.online.Get() }

func (a *App) SetHomeError(msg string) {
	h := a.Home.Peek()
	h.Error = msg
	a.Home.Set(h)
}

func (a *App) Reopen(today string) {
	month := MonthOf(today)
	if a.Month.Peek() == a.thisMonth.Peek() && month != a.thisMonth.Peek() {
		a.ShowMonth(month)
	}
	if today != a.today.Peek() {
		a.rates = todayRates{}
		a.ratesVer.Update(func(n int) int { return n + 1 })
		a.buildAccounts()
	}
	a.thisMonth.Set(month)
	a.today.Set(today)
}

func (a *App) CameOnline(online bool) bool {
	was := a.online.Peek()
	a.online.Set(online)
	if online && !was {
		a.rates.asked = nil
		a.ratesVer.Update(func(n int) int { return n + 1 })
	}
	a.entryFx()
	return online && !was
}

func (a *App) ShowMonth(month string) {
	a.Month.Set(month)
	a.Home.Set(Home{})
	a.homeData = view.HomeMonthData{}
	a.homeReceived = false
	a.PickedDay.Set("")
}

func (a *App) SettingsReady() bool { return a.settingsReady.Get() }

func (a *App) SetSettings(s rules.Settings, subUses rules.Uses, mtUses rules.MerchantTagUses) {
	a.settingsBase.Set(s)
	a.settingsReady.Set(true)
	a.subcategoryUses, a.merchantTagUses = subUses, mtUses
	a.Categories.Set(BuildCategories(s, mtUses))
	if a.accountPageID.Peek() != "" {
		a.buildAccountPage()
	}
	a.entryUse()
	a.buildHome()
	a.followRecurringCursor(s)
}

func (a *App) SetHomeMonth(data view.HomeMonthData) {
	if data.Month != a.Month.Peek() {
		return
	}
	a.homeData, a.homeReceived = data, true
	a.buildHome()
}

func (a *App) buildHome() {
	if !a.homeReceived {
		return
	}
	h, err := BuildHome(a.homeData, a.settingsBase.Peek())
	if err != nil {
		h = Home{Error: errorText(err)}
	}
	a.Home.Set(h)
}

func (a *App) SetAccounts(data view.AccountsData) {
	a.accountsData.Set(data)
	a.accountsRead = true
	cur := a.Accounts.Peek()
	cur.Error = ""
	a.Accounts.Set(cur)
	a.buildAccounts()
	a.refreshOpeningText()
}

func (a *App) AccountsFailed(err error) {
	if err != nil {
		cur := a.Accounts.Peek()
		cur.Error = errorText(err)
		a.Accounts.Set(cur)
	}
}

func (a *App) buildAccounts() {
	if a.accountsRead {
		failed := a.Accounts.Peek().Error
		built := BuildAccounts(a.accountsData.Peek(), a.rates.known)
		built.Error = failed
		a.Accounts.Set(built)
	}
	if a.accountPageID.Peek() != "" {
		a.buildAccountPage()
	}
}

func (a *App) unaskedTodayRates(data view.AccountsData) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range allSummaries(data) {
		c := s.Account.Currency
		if c == rules.HomeCurrency || a.rates.asked[c] || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

func (a *App) TodayRatesWatchKey() string {
	online := a.online.Get()
	today := a.today.Get()
	data := a.accountsData.Get()
	a.ratesVer.Get()
	if !online {
		return ""
	}
	out := a.unaskedTodayRates(data)
	if len(out) == 0 {
		return ""
	}
	return today + ":" + strings.Join(out, ",")
}

func (a *App) TodayRatesWanted() []string {
	if !a.online.Peek() {
		return nil
	}
	out := a.unaskedTodayRates(a.accountsData.Peek())
	if len(out) == 0 {
		return nil
	}
	if a.rates.asked == nil {
		a.rates.asked = map[string]bool{}
	}
	for _, c := range out {
		a.rates.asked[c] = true
	}
	a.ratesVer.Update(func(n int) int { return n + 1 })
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
