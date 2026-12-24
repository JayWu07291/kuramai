package screen

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func assertSameSignal[T any](t *testing.T, name string, flat, grouped *ui.Signal[T]) {
	t.Helper()
	if flat == nil || grouped == nil {
		t.Fatalf("%s 訊號指標不可為 nil：flat=%p grouped=%p", name, flat, grouped)
	}
	if flat != grouped {
		t.Errorf("%s 訊號指標不一致：flat=%p grouped=%p", name, flat, grouped)
	}
}

func TestDomainSubStructsShareSignalPointers(t *testing.T) {
	a := New(true, "2026-11-12", Preferences{}, DefaultThemeStore())

	assertSameSignal(t, "HomeState.Month", a.Month, a.HomeState.Month)
	assertSameSignal(t, "HomeState.Home", a.Home, a.HomeState.Home)
	assertSameSignal(t, "HomeState.Calendar", a.Calendar, a.HomeState.Calendar)
	assertSameSignal(t, "HomeState.Search", a.Search, a.HomeState.Search)
	assertSameSignal(t, "HomeState.SearchOpen", a.SearchOpen, a.HomeState.SearchOpen)
	assertSameSignal(t, "HomeState.SearchQuery", a.SearchQuery, a.HomeState.SearchQuery)
	assertSameSignal(t, "HomeState.Streak", a.Streak, a.HomeState.Streak)
	assertSameSignal(t, "HomeState.RingMode", a.RingMode, a.HomeState.RingMode)
	assertSameSignal(t, "HomeState.CalendarOpen", a.CalendarOpen, a.HomeState.CalendarOpen)
	assertSameSignal(t, "HomeState.PickedDay", a.PickedDay, a.HomeState.PickedDay)
	assertSameSignal(t, "HomeState.streakReceived", a.streakReceived, a.HomeState.streakReceived)

	assertSameSignal(t, "EntryState.Entry", a.Entry, a.EntryState.Entry)
	assertSameSignal(t, "EntryState.Preferences", a.Preferences, a.EntryState.Preferences)
	assertSameSignal(t, "EntryState.PreferencesError", a.PreferencesError, a.EntryState.PreferencesError)

	assertSameSignal(t, "AccountsState.Accounts", a.Accounts, a.AccountsState.Accounts)
	assertSameSignal(t, "AccountsState.AccountForm", a.AccountForm, a.AccountsState.AccountForm)
	assertSameSignal(t, "AccountsState.OpeningForm", a.OpeningForm, a.AccountsState.OpeningForm)
	assertSameSignal(t, "AccountsState.CashCount", a.CashCount, a.AccountsState.CashCount)
	assertSameSignal(t, "AccountsState.SellForm", a.SellForm, a.AccountsState.SellForm)
	assertSameSignal(t, "AccountsState.AccountDetail", a.AccountDetail, a.AccountsState.AccountDetail)
	assertSameSignal(t, "AccountsState.AccountPage", a.AccountPage, a.AccountsState.AccountPage)
	assertSameSignal(t, "AccountsState.accountsData", a.accountsData, a.AccountsState.accountsData)
	assertSameSignal(t, "AccountsState.ratesVer", a.ratesVer, a.AccountsState.ratesVer)
	assertSameSignal(t, "AccountsState.accountPageID", a.accountPageID, a.AccountsState.accountPageID)

	assertSameSignal(t, "CategoriesState.CategoriesOpen", a.CategoriesOpen, a.CategoriesState.CategoriesOpen)
	assertSameSignal(t, "CategoriesState.CategoriesKind", a.CategoriesKind, a.CategoriesState.CategoriesKind)
	assertSameSignal(t, "CategoriesState.Categories", a.Categories, a.CategoriesState.Categories)
	assertSameSignal(t, "CategoriesState.CategoryForm", a.CategoryForm, a.CategoriesState.CategoryForm)
	assertSameSignal(t, "CategoriesState.SubcategoryForm", a.SubcategoryForm, a.CategoriesState.SubcategoryForm)
	assertSameSignal(t, "CategoriesState.TagForm", a.TagForm, a.CategoriesState.TagForm)
	assertSameSignal(t, "CategoriesState.MerchantForm", a.MerchantForm, a.CategoriesState.MerchantForm)
	assertSameSignal(t, "CategoriesState.CategoriesChange", a.CategoriesChange, a.CategoriesState.CategoriesChange)

	assertSameSignal(t, "StatsState.Stats", a.Stats, a.StatsState.Stats)
	assertSameSignal(t, "StatsState.StatsDrill", a.StatsDrill, a.StatsState.StatsDrill)
	assertSameSignal(t, "StatsState.tab", a.stats.tab, a.StatsState.tab)
	assertSameSignal(t, "StatsState.period", a.stats.period, a.StatsState.period)
	assertSameSignal(t, "StatsState.month", a.stats.month, a.StatsState.month)
	assertSameSignal(t, "StatsState.year", a.stats.year, a.StatsState.year)
	assertSameSignal(t, "StatsState.span", a.stats.span, a.StatsState.span)
	assertSameSignal(t, "StatsState.charts", a.stats.charts, a.StatsState.charts)
	assertSameSignal(t, "StatsState.ascending", a.stats.ascending, a.StatsState.ascending)
	assertSameSignal(t, "StatsState.pick", a.stats.pick, a.StatsState.pick)
	assertSameSignal(t, "StatsState.results", a.stats.results, a.StatsState.results)
	assertSameSignal(t, "StatsState.first", a.stats.first, a.StatsState.first)
	assertSameSignal(t, "StatsState.known", a.stats.known, a.StatsState.known)
	assertSameSignal(t, "StatsState.budget", a.stats.budget, a.StatsState.budget)
	assertSameSignal(t, "StatsState.budgetErr", a.stats.budgetErr, a.StatsState.budgetErr)
	assertSameSignal(t, "StatsState.pages", a.stats.pages, a.StatsState.pages)
	assertSameSignal(t, "StatsState.draft", a.stats.draft, a.StatsState.draft)

	assertSameSignal(t, "BudgetState.Budget", a.Budget, a.BudgetState.Budget)
	assertSameSignal(t, "BudgetState.BudgetForm", a.BudgetForm, a.BudgetState.BudgetForm)
	assertSameSignal(t, "BudgetState.open", a.budget.open, a.BudgetState.open)
	assertSameSignal(t, "BudgetState.month", a.budget.month, a.BudgetState.month)
	assertSameSignal(t, "BudgetState.page", a.budget.page, a.BudgetState.page)

	assertSameSignal(t, "RecurringState.Recurring", a.Recurring, a.RecurringState.Recurring)
	assertSameSignal(t, "RecurringState.RecurringForm", a.RecurringForm, a.RecurringState.RecurringForm)
	assertSameSignal(t, "RecurringState.recurringOpen", a.recurringOpen, a.RecurringState.recurringOpen)

	assertSameSignal(t, "SyncState.Sync", a.Sync, a.SyncState.Sync)
	assertSameSignal(t, "SyncState.Snapshots", a.Snapshots, a.SyncState.Snapshots)
	assertSameSignal(t, "SyncState.PairError", a.PairError, a.SyncState.PairError)
	assertSameSignal(t, "SyncState.PairText", a.PairText, a.SyncState.PairText)
	assertSameSignal(t, "SyncState.Snapshot", a.Snapshot, a.SyncState.Snapshot)
	assertSameSignal(t, "SyncState.syncing", a.sync.syncing, a.SyncState.syncing)
	assertSameSignal(t, "SyncState.open", a.sync.open, a.SyncState.open)
	assertSameSignal(t, "SyncState.divergence", a.sync.divergence, a.SyncState.divergence)
	assertSameSignal(t, "SyncState.snapshots", a.sync.snapshots, a.SyncState.snapshots)
	assertSameSignal(t, "SyncState.pair", a.sync.pair, a.SyncState.pair)
	assertSameSignal(t, "SyncState.keyID", a.sync.keyID, a.SyncState.keyID)
	assertSameSignal(t, "SyncState.update", a.sync.update, a.SyncState.update)

	assertSameSignal(t, "ThemeState.Themes", a.Themes, a.ThemeState.Themes)
	assertSameSignal(t, "ThemeState.ThemeDraft", a.ThemeDraft, a.ThemeState.ThemeDraft)
	assertSameSignal(t, "ThemeState.open", a.themes.open, a.ThemeState.open)
	assertSameSignal(t, "ThemeState.picker", a.themes.picker, a.ThemeState.picker)
}
