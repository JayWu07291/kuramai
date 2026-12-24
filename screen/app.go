package screen

import (
	"slices"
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

type HomeState struct {
	Month          *ui.Signal[string]
	Home           *ui.Signal[Home]
	Calendar       *ui.Signal[view.CalendarMonthData]
	Search         *ui.Signal[SearchResults]
	SearchOpen     *ui.Signal[bool]
	SearchQuery    *ui.Signal[string]
	Streak         *ui.Signal[view.StreakInfo]
	RingMode       *ui.Signal[RingMode]
	CalendarOpen   *ui.Signal[bool]
	PickedDay      *ui.Signal[string]
	streakReceived *ui.Signal[bool]
	homeData       view.HomeMonthData
	homeReceived   bool
}

type EntryState struct {
	Entry            *ui.Signal[*Entry]
	Preferences      *ui.Signal[Preferences]
	PreferencesError *ui.Signal[string]
}

type AccountsState struct {
	Accounts      *ui.Signal[Accounts]
	AccountForm   *ui.Signal[*AccountForm]
	OpeningForm   *ui.Signal[*OpeningForm]
	CashCount     *ui.Signal[*CashCountForm]
	SellForm      *ui.Signal[*SellForm]
	AccountDetail *ui.Signal[*view.AccountDetailData]
	AccountPage   *ui.Signal[*AccountPage]
	accountsData  *ui.Signal[view.AccountsData]
	ratesVer      *ui.Signal[int]
	accountPageID *ui.Signal[string]
	rates         todayRates
	accountsRead  bool
	detailError   string
}

type CategoriesState struct {
	CategoriesOpen   *ui.Signal[bool]
	CategoriesKind   *ui.Signal[rules.Kind]
	Categories       *ui.Signal[Categories]
	CategoryForm     *ui.Signal[*CategoryForm]
	SubcategoryForm  *ui.Signal[*SubcategoryForm]
	TagForm          *ui.Signal[*NameForm]
	MerchantForm     *ui.Signal[*NameForm]
	CategoriesChange *ui.Signal[FormChange]
}

type StatsState struct {
	Stats      *ui.Signal[StatsResults]
	StatsDrill *ui.Signal[StatsDrillResults]
	tab        *ui.Signal[string]
	period     *ui.Signal[view.StatsPeriod]
	month      *ui.Signal[string]
	year       *ui.Signal[string]
	span       *ui.Signal[DateRange]
	charts     *ui.Signal[[4]ChartMode]
	ascending  *ui.Signal[bool]
	pick       *ui.Signal[string]
	results    *ui.Signal[map[view.StatsQuery]StatsResults]
	order      []view.StatsQuery
	version    int64
	first      *ui.Signal[string]
	known      *ui.Signal[bool]
	budget     *ui.Signal[*view.BudgetStatus]
	budgetErr  *ui.Signal[string]
	pages      *ui.Signal[[]StatsPage]
	draft      *ui.Signal[*RangeDraft]
}

type BudgetState struct {
	Budget     *ui.Signal[*view.BudgetStatus]
	BudgetForm *ui.Signal[*BudgetForm]
	open       *ui.Signal[bool]
	month      *ui.Signal[string]
	page       *ui.Signal[budgetPage]
}

type RecurringState struct {
	Recurring     *ui.Signal[[]rules.RecurringRule]
	RecurringForm *ui.Signal[*RecurringForm]
	recurringOpen *ui.Signal[bool]
}

type SyncState struct {
	Sync       *ui.Signal[SyncStatus]
	Snapshots  *ui.Signal[SnapshotList]
	PairError  *ui.Signal[string]
	PairText   *ui.Signal[string]
	Snapshot   *ui.Signal[*SnapshotSheet]
	syncing    *ui.Signal[bool]
	open       *ui.Signal[bool]
	divergence *ui.Signal[bool]
	snapshots  *ui.Signal[bool]
	pair       *ui.Signal[PairMode]
	keyID      *ui.Signal[string]
	update     *ui.Signal[bool]
}

type ThemeState struct {
	Themes     *ui.Signal[ThemeStore]
	ThemeDraft *ui.Signal[*ThemeDraft]
	open       *ui.Signal[bool]
	picker     *ui.Signal[string]
}

type App struct {
	Tab *ui.Signal[Tab]

	HomeState       HomeState
	EntryState      EntryState
	AccountsState   AccountsState
	CategoriesState CategoriesState
	StatsState      StatsState
	BudgetState     BudgetState
	RecurringState  RecurringState
	SyncState       SyncState
	ThemeState      ThemeState

	changeSending   *sendingChange
	settingsBase    *ui.Signal[rules.Settings]
	settingsReady   *ui.Signal[bool]
	subcategoryUses rules.Uses
	merchantTagUses rules.MerchantTagUses
	ledgerVersion   int64
	thisMonth       *ui.Signal[string]
	today           *ui.Signal[string]
	online          *ui.Signal[bool]
}

func New(online bool, today string, prefs Preferences, themes ThemeStore) App {
	month := MonthOf(today)
	home := HomeState{
		Month:          ui.NewSignal(month),
		Home:           ui.NewSignalFunc(Home{}, nil),
		Calendar:       ui.NewSignalFunc(view.CalendarMonthData{}, nil),
		Search:         ui.NewSignalFunc(SearchResults{}, nil),
		SearchOpen:     ui.NewSignal(false),
		SearchQuery:    ui.NewSignal(""),
		Streak:         ui.NewSignal(view.StreakInfo{}),
		RingMode:       ui.NewSignal(RingBalance),
		CalendarOpen:   ui.NewSignal(false),
		PickedDay:      ui.NewSignal(""),
		streakReceived: ui.NewSignal(false),
	}
	entry := EntryState{
		Entry:            ui.NewSignal[*Entry](nil),
		Preferences:      ui.NewSignal(prefs),
		PreferencesError: ui.NewSignal(""),
	}
	accounts := AccountsState{
		Accounts:      ui.NewSignalFunc(Accounts{}, nil),
		AccountForm:   ui.NewSignal[*AccountForm](nil),
		OpeningForm:   ui.NewSignal[*OpeningForm](nil),
		CashCount:     ui.NewSignal[*CashCountForm](nil),
		SellForm:      ui.NewSignal[*SellForm](nil),
		AccountDetail: ui.NewSignal[*view.AccountDetailData](nil),
		AccountPage:   ui.NewSignal[*AccountPage](nil),
		accountsData:  ui.NewSignalFunc(view.AccountsData{}, nil),
		ratesVer:      ui.NewSignal(0),
		accountPageID: ui.NewSignal(""),
	}
	categories := CategoriesState{
		CategoriesOpen:   ui.NewSignal(false),
		CategoriesKind:   ui.NewSignal(rules.Kind("")),
		Categories:       ui.NewSignalFunc(Categories{}, nil),
		CategoryForm:     ui.NewSignal[*CategoryForm](nil),
		SubcategoryForm:  ui.NewSignal[*SubcategoryForm](nil),
		TagForm:          ui.NewSignal[*NameForm](nil),
		MerchantForm:     ui.NewSignal[*NameForm](nil),
		CategoriesChange: ui.NewSignal(FormChange{}),
	}
	stats := StatsState{
		Stats:      ui.NewSignalFunc(StatsResults{}, nil),
		StatsDrill: ui.NewSignalFunc(StatsDrillResults{}, nil),
		tab:        ui.NewSignal(view.TabExpense),
		period:     ui.NewSignal(view.PeriodMonth),
		month:      ui.NewSignal(month),
		year:       ui.NewSignal(today[:4]),
		span:       ui.NewSignal(DateRange{Start: month + "-01", End: today}),
		charts:     ui.NewSignal([4]ChartMode{ChartRing, ChartBars, ChartBars, ChartBars}),
		ascending:  ui.NewSignal(false),
		pick:       ui.NewSignal(""),
		results:    ui.NewSignalFunc(map[view.StatsQuery]StatsResults(nil), nil),
		first:      ui.NewSignal(""),
		known:      ui.NewSignal(false),
		budget:     ui.NewSignal[*view.BudgetStatus](nil),
		budgetErr:  ui.NewSignal(""),
		pages:      ui.NewSignalFunc([]StatsPage(nil), slices.Equal[[]StatsPage]),
		draft:      ui.NewSignal[*RangeDraft](nil),
	}
	budget := BudgetState{
		Budget:     ui.NewSignal[*view.BudgetStatus](nil),
		BudgetForm: ui.NewSignal[*BudgetForm](nil),
		open:       ui.NewSignal(false),
		month:      ui.NewSignal(month),
		page:       ui.NewSignalFunc(budgetPage{}, nil),
	}
	recurring := RecurringState{
		Recurring:     ui.NewSignalFunc([]rules.RecurringRule(nil), nil),
		RecurringForm: ui.NewSignal[*RecurringForm](nil),
		recurringOpen: ui.NewSignal(false),
	}
	syncState := SyncState{
		Sync:       ui.NewSignal(SyncStatus{}),
		Snapshots:  ui.NewSignalFunc(SnapshotList{}, nil),
		PairError:  ui.NewSignal(""),
		PairText:   ui.NewSignal(""),
		Snapshot:   ui.NewSignal[*SnapshotSheet](nil),
		syncing:    ui.NewSignal(false),
		open:       ui.NewSignal(false),
		divergence: ui.NewSignal(false),
		snapshots:  ui.NewSignal(false),
		pair:       ui.NewSignal(PairNone),
		keyID:      ui.NewSignal(""),
		update:     ui.NewSignal(false),
	}
	themeState := ThemeState{
		Themes:     ui.NewSignalFunc(themes, nil),
		ThemeDraft: ui.NewSignal[*ThemeDraft](nil),
		open:       ui.NewSignal(false),
		picker:     ui.NewSignal(""),
	}
	return App{
		Tab:             ui.NewSignal(TabHome),
		HomeState:       home,
		EntryState:      entry,
		AccountsState:   accounts,
		CategoriesState: categories,
		StatsState:      stats,
		BudgetState:     budget,
		RecurringState:  recurring,
		SyncState:       syncState,
		ThemeState:      themeState,
		settingsBase:    ui.NewSignalFunc(rules.Settings{}, nil),
		settingsReady:   ui.NewSignal(false),
		thisMonth:       ui.NewSignal(month),
		today:           ui.NewSignal(today),
		online:          ui.NewSignal(online),
	}
}

func (a *App) Open(tab Tab) {
	a.Tab.Set(tab)
}

func (a *App) Today() string { return a.today.Get() }

func (a *App) Online() bool { return a.online.Get() }

func (a *App) SetHomeError(msg string) {
	h := a.HomeState.Home.Peek()
	h.Error = msg
	a.HomeState.Home.Set(h)
}

func (a *App) Reopen(today string) {
	month := MonthOf(today)
	if a.HomeState.Month.Peek() == a.thisMonth.Peek() && month != a.thisMonth.Peek() {
		a.ShowMonth(month)
	}
	if today != a.today.Peek() {
		a.AccountsState.rates = todayRates{}
		a.AccountsState.ratesVer.Update(func(n int) int { return n + 1 })
		a.buildAccounts()
	}
	a.thisMonth.Set(month)
	a.today.Set(today)
}

func (a *App) CameOnline(online bool) bool {
	was := a.online.Peek()
	a.online.Set(online)
	if online && !was {
		a.AccountsState.rates.asked = nil
		a.AccountsState.ratesVer.Update(func(n int) int { return n + 1 })
	}
	a.entryFx()
	return online && !was
}

func (a *App) ShowMonth(month string) {
	a.HomeState.Month.Set(month)
	a.HomeState.Home.Set(Home{})
	a.HomeState.homeData = view.HomeMonthData{}
	a.HomeState.homeReceived = false
	a.HomeState.PickedDay.Set("")
}

func (a *App) SettingsReady() bool { return a.settingsReady.Get() }

func (a *App) SetSettings(s rules.Settings, subUses rules.Uses, mtUses rules.MerchantTagUses) {
	a.settingsBase.Set(s)
	a.settingsReady.Set(true)
	a.subcategoryUses, a.merchantTagUses = subUses, mtUses
}

func (a *App) RefreshCategories() {
	a.CategoriesState.Categories.Set(BuildCategories(a.settingsBase.Peek(), a.merchantTagUses))
}

func (a *App) RefreshAccountPage() {
	if a.AccountsState.accountPageID.Peek() != "" {
		a.buildAccountPage()
	}
}

func (a *App) RefreshEntryDefaults() {
	a.entryUse()
}

func (a *App) RefreshHome() {
	a.buildHome()
}

func (a *App) FollowRecurringCursor() {
	a.followRecurringCursor(a.settingsBase.Peek())
}

func (a *App) ApplySettings(s rules.Settings, subUses rules.Uses, mtUses rules.MerchantTagUses) {
	a.SetSettings(s, subUses, mtUses)
	a.RefreshCategories()
	a.RefreshAccountPage()
	a.RefreshEntryDefaults()
	a.RefreshHome()
	a.FollowRecurringCursor()
}

func (a *App) SetHomeMonth(data view.HomeMonthData) {
	if data.Month != a.HomeState.Month.Peek() {
		return
	}
	a.HomeState.homeData, a.HomeState.homeReceived = data, true
	a.buildHome()
}

func (a *App) buildHome() {
	if !a.HomeState.homeReceived {
		return
	}
	h, err := BuildHome(a.HomeState.homeData, a.settingsBase.Peek())
	if err != nil {
		h = Home{Error: errorText(err)}
	}
	a.HomeState.Home.Set(h)
}

func (a *App) SetAccounts(data view.AccountsData) {
	a.AccountsState.accountsData.Set(data)
	a.AccountsState.accountsRead = true
	cur := a.AccountsState.Accounts.Peek()
	cur.Error = ""
	a.AccountsState.Accounts.Set(cur)
	a.buildAccounts()
	a.refreshOpeningText()
}

func (a *App) AccountsFailed(err error) {
	if err != nil {
		cur := a.AccountsState.Accounts.Peek()
		cur.Error = errorText(err)
		a.AccountsState.Accounts.Set(cur)
	}
}

func (a *App) buildAccounts() {
	if a.AccountsState.accountsRead {
		failed := a.AccountsState.Accounts.Peek().Error
		built := BuildAccounts(a.AccountsState.accountsData.Peek(), a.AccountsState.rates.known)
		built.Error = failed
		a.AccountsState.Accounts.Set(built)
	}
	if a.AccountsState.accountPageID.Peek() != "" {
		a.buildAccountPage()
	}
}

func (a *App) unaskedTodayRates(data view.AccountsData) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range allSummaries(data) {
		c := s.Account.Currency
		if c == rules.HomeCurrency || a.AccountsState.rates.asked[c] || seen[c] {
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
	data := a.AccountsState.accountsData.Get()
	a.AccountsState.ratesVer.Get()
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
	out := a.unaskedTodayRates(a.AccountsState.accountsData.Peek())
	if len(out) == 0 {
		return nil
	}
	if a.AccountsState.rates.asked == nil {
		a.AccountsState.rates.asked = map[string]bool{}
	}
	for _, c := range out {
		a.AccountsState.rates.asked[c] = true
	}
	a.AccountsState.ratesVer.Update(func(n int) int { return n + 1 })
	return out
}

func (a *App) SetTodayRate(currency string, rate rules.Rate) {
	if a.AccountsState.rates.known == nil {
		a.AccountsState.rates.known = map[string]rules.Rate{}
	}
	a.AccountsState.rates.known[currency] = rate
	a.buildAccounts()
}

func (a *App) TodayRateFailed(currency string) {
	delete(a.AccountsState.rates.known, currency)
	a.buildAccounts()
}
