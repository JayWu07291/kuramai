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

	settings, home, accounts, search, account, stats view.ReadStamp

	searchAt      view.ReadStamp
	accountAt     view.ReadStamp
	statsAt       view.ReadStamp
	firstAt       view.ReadStamp
	overviewStore uint64
}

func newLedgerState() ledgerState {
	return ledgerState{
		stamp:   ui.NewSignal(view.ReadStamp{}),
		retired: &retiredStores{ids: map[uint64]bool{}},
	}
}

func (l *ledgerState) covered(at *view.ReadStamp) { *at = l.stamp.Peek() }

func (l *ledgerState) want(at *view.ReadStamp) bool {
	behind := *at != l.stamp.Peek()
	l.covered(at)
	return behind
}

func sameLedger(a, b view.ReadStamp) bool {
	return a.StoreID == b.StoreID && a.Generation == b.Generation
}

func (a *App) RetireStore(storeID uint64) {
	a.ledger.retired.add(storeID)
}

func (a *App) SetLedgerStamp(next view.ReadStamp) bool {
	current := a.ledger.stamp.Peek()
	if next.IsZero() || next == current {
		return true
	}
	if a.ledger.retired.has(next.StoreID) {
		return false
	}
	if order, same := next.Compare(current); same && order < 0 {
		return false
	}
	a.ledger.stamp.Set(next)
	a.dropLedgerCaches()
	if !current.IsZero() && next.StoreID != current.StoreID {
		a.ledger.retired.add(current.StoreID)
		a.ledger.settings = view.ReadStamp{}
		a.ledger.home = view.ReadStamp{}
		a.ledger.accounts = view.ReadStamp{}
		a.ledger.search = view.ReadStamp{}
		a.ledger.account = view.ReadStamp{}
		a.ledger.stats = view.ReadStamp{}
		a.dropStoreCaches()
	}
	return true
}

func (a *App) observeStamp(stamp view.ReadStamp) (usable bool, current bool) {
	if stamp.IsZero() {
		return true, true
	}
	if a.ledger.retired.has(stamp.StoreID) {
		return false, false
	}
	return true, a.SetLedgerStamp(stamp)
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

func (a *App) dropStoreCaches() {
	a.settingsBase.Set(rules.Settings{})
	a.settingsReady.Set(false)
	a.subcategoryUses, a.merchantTagUses = rules.Uses{}, rules.MerchantTagUses{}
	h := &a.HomeState
	h.Home.Set(Home{})
	h.homeData, h.homeReceived = view.HomeMonthData{}, false
	h.Calendar.Set(view.CalendarMonthData{})
	h.Streak.Set(view.StreakInfo{})
	h.streakReceived.Set(false)
	a.BudgetState.Budget.Set(nil)
	a.AccountsState.accountsData.Set(view.AccountsData{})
	a.AccountsState.accountsRead = false
	a.AccountsState.Accounts.Set(Accounts{})
	a.refreshAccountPage()
}

func (a *App) forgetFirstTransaction() {
	a.StatsState.first.Set("")
	a.StatsState.known.Set(false)
}

func (a *App) SearchWanted() (string, bool) {
	query := a.HomeState.SearchQuery.Peek()
	if !a.HomeState.SearchOpen.Peek() || query == "" {
		return "", false
	}
	return query, a.ledger.want(&a.ledger.searchAt)
}

func (a *App) AccountWanted() (string, bool) {
	id := a.AccountsState.accountPageID.Peek()
	if id == "" {
		return "", false
	}
	return id, a.ledger.want(&a.ledger.accountAt)
}

func (a *App) StatsOpen() bool { return a.Tab.Get() == TabStats || a.BudgetOpen() }

func (a *App) StatsReading() { a.ledger.covered(&a.ledger.statsAt) }

func (a *App) StatsWanted() bool {
	return ui.Untrack(a.StatsOpen) && a.ledger.want(&a.ledger.statsAt)
}

func (a *App) OverviewWanted() bool {
	store := a.ledger.stamp.Peek().StoreID
	if a.ledger.overviewStore == 0 || a.ledger.overviewStore == store {
		return false
	}
	a.ledger.overviewStore = store
	return true
}
