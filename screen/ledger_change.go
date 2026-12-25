package screen

import (
	"sync"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type retiredStores struct {
	mu  sync.Mutex
	ids map[uint64]bool
}

func (r *retiredStores) has(id uint64) bool {
	if r == nil || id == 0 {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ids[id]
}

func (r *retiredStores) add(id uint64) {
	if r == nil || id == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ids[id] = true
}

type ledgerState struct {
	stamp   *ui.Signal[view.ReadStamp]
	retired *retiredStores

	settings, home, search, account view.ReadStamp

	overviewAt view.ReadStamp
	homeAt     view.ReadStamp
	searchAt   view.ReadStamp
	accountAt  view.ReadStamp
	statsAt    view.ReadStamp
	firstAt    view.ReadStamp
}

func newLedgerState() ledgerState {
	return ledgerState{
		stamp:   ui.NewSignal(view.ReadStamp{}),
		retired: &retiredStores{ids: map[uint64]bool{}},
	}
}

func (l *ledgerState) covered(at *view.ReadStamp) { *at = l.stamp.Peek() }

func (l *ledgerState) claimRefresh(at *view.ReadStamp) bool {
	behind := *at != l.stamp.Peek()
	l.covered(at)
	return behind
}

func sameLedger(a, b view.ReadStamp) bool {
	return a.StoreID == b.StoreID && a.Generation == b.Generation
}

func (a *App) RetireStore(storeID uint64) {
	a.ledger.retired.add(storeID)
	r := &a.Reads
	for _, order := range []*ReadOrder{&r.Home, &r.Search, &r.Account, &r.Stats, &r.Store} {
		order.Next()
	}
}

func (a *App) SetLedgerStamp(next view.ReadStamp) bool {
	if !a.advanceLedger(next) {
		return false
	}
	a.forgetSwappedFirst()
	return true
}

func (a *App) advanceLedger(next view.ReadStamp) bool {
	current := a.ledger.stamp.Peek()
	if a.ledger.retired.has(next.StoreID) {
		return false
	}
	if next == current {
		return true
	}
	if next.IsZero() {
		return false
	}
	if order, same := next.Compare(current); same && order < 0 {
		return false
	}
	a.ledger.stamp.Set(next)
	switch {
	case current.IsZero():
		a.dropLedgerCaches()
	case next.StoreID != current.StoreID:
		a.ledger.retired.add(current.StoreID)
		a.dropStoreCaches()
	default:
		a.dropLedgerCaches()
		a.dropOverviewCaches()
		if !ui.Untrack(a.homeShown) {
			a.dropHome()
		}
	}
	return true
}

func (a *App) DropReplacedStore() {
	a.ledger.stamp.Set(view.ReadStamp{})
	a.dropStoreCaches()
}

func (a *App) dropLedgerCaches() {
	a.HomeState.Search.Set(SearchResults{})
	a.AccountsState.AccountDetail.Set(nil)
	a.AccountsState.detailError = ""
	a.refreshAccountPage()
	st := &a.StatsState
	st.order = nil
	st.results.Set(nil)
	st.Stats.Set(StatsResults{})
	st.StatsDrill.Set(StatsDrillResults{})
	if !ui.Untrack(a.StatsOpen) {
		a.forgetFirstTransaction()
	}
	st.budget.Set(nil)
	st.budgetErr.Set("")
	a.BudgetState.page.Set(budgetPage{})
}

func (a *App) dropOverviewCaches() {
	a.subcategoryUses, a.merchantTagUses, a.usesReady = rules.Uses{}, rules.MerchantTagUses{}, false
	a.HomeState.Streak.Set(view.StreakInfo{})
	a.HomeState.streakReceived.Set(false)
	a.AccountsState.accountsData.Set(view.AccountsData{})
	a.AccountsState.accountsRead = false
	a.AccountsState.Accounts.Set(Accounts{})
	a.refreshAccountPage()
}

func (a *App) dropHome() {
	h := &a.HomeState
	h.Home.Set(Home{})
	h.homeData, h.homeReceived = view.HomeMonthData{}, false
	h.Calendar.Set(view.CalendarMonthData{})
	a.BudgetState.Budget.Set(nil)
}

func (a *App) dropFormLookups() {
	if f := a.AccountsState.CashCount.Peek(); f != nil {
		f.tried.clear()
	}
	if f := a.AccountsState.SellForm.Peek(); f != nil {
		f.costs.clear()
	}
	if e := a.EntryState.Entry.Peek(); e != nil {
		e.clearItems()
	}
}

func (a *App) dropStoreCaches() {
	l := &a.ledger
	l.settings, l.home, l.search, l.account = view.ReadStamp{}, view.ReadStamp{}, view.ReadStamp{}, view.ReadStamp{}
	a.dropLedgerCaches()
	a.forgetFirstTransaction()
	a.settingsBase.Set(rules.Settings{})
	a.settingsReady.Set(false)
	a.CategoriesState.Categories.Set(Categories{})
	a.dropOverviewCaches()
	a.dropHome()
	a.dropFormLookups()
}

func (a *App) forgetFirstTransaction() {
	a.StatsState.known.Set(false)
	a.StatsState.first.Set("")
}

func (a *App) forgetSwappedFirst() {
	if at := a.ledger.firstAt; !at.IsZero() && !sameLedger(at, a.ledger.stamp.Peek()) {
		a.forgetFirstTransaction()
	}
}

func (a *App) SearchWanted() (string, bool) {
	query := a.HomeState.SearchQuery.Peek()
	if !a.HomeState.SearchOpen.Peek() || query == "" {
		return "", false
	}
	return query, a.ledger.claimRefresh(&a.ledger.searchAt)
}

func (a *App) AccountWanted() (string, bool) {
	id := a.AccountsState.accountPageID.Peek()
	if id == "" {
		return "", false
	}
	return id, a.ledger.claimRefresh(&a.ledger.accountAt)
}

func (a *App) StatsOpen() bool { return a.Tab.Get() == TabStats || a.BudgetOpen() }

func (a *App) StatsReading() { a.ledger.covered(&a.ledger.statsAt) }

func (a *App) StatsWanted() bool {
	return ui.Untrack(a.StatsOpen) && a.ledger.claimRefresh(&a.ledger.statsAt)
}

func (a *App) homeShown() bool {
	return a.Tab.Get() == TabHome && !a.HomeState.SearchOpen.Get()
}

type ShownView struct {
	Tab           Tab
	Search, Entry bool
}

func (a *App) ShownView() ShownView {
	return ShownView{Tab: a.Tab.Get(), Search: a.HomeState.SearchOpen.Get(), Entry: a.EntryState.Entry.Get() != nil}
}

func (a *App) OverviewReading() {
	if !a.ledger.stamp.Peek().IsZero() {
		a.ledger.covered(&a.ledger.overviewAt)
		a.ledger.covered(&a.ledger.homeAt)
	}
}

func (a *App) overviewBehind(entered bool) bool {
	l := &a.ledger
	stamp := l.stamp.Peek()
	if stamp.IsZero() {
		return false
	}
	if seen := l.overviewAt.StoreID; seen != 0 && seen != stamp.StoreID {
		return true
	}
	behind := l.overviewAt != stamp
	if e := a.EntryState.Entry.Peek(); behind && e != nil && !e.usesShown {
		return true
	}
	if ui.Untrack(a.homeShown) {
		return l.homeAt != stamp || entered && behind
	}
	return a.Tab.Peek() == TabAccounts && behind
}

func (a *App) claimOverview(entered bool) bool {
	if !a.overviewBehind(entered) {
		return false
	}
	a.OverviewReading()
	return true
}

func (a *App) OverviewWanted() bool { return a.claimOverview(false) }

func (a *App) OverviewWantedOnEnter() bool { return a.claimOverview(true) }
