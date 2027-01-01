package screen

import (
	"slices"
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

	overviewAt, homeAt, searchAt, accountAt, statsAt coverage

	firstAt view.ReadStamp
}

type coverage struct{ received, failed view.ReadStamp }

func newLedgerState() ledgerState {
	return ledgerState{
		stamp:   ui.NewSignal(view.ReadStamp{}),
		retired: &retiredStores{ids: map[uint64]bool{}},
	}
}

func (l *ledgerState) unread() bool { return l.stamp.Peek().Generation == 0 }

func (l *ledgerState) covered(at *view.ReadStamp) { *at = l.stamp.Peek() }

func (l *ledgerState) received(c *coverage) { *c = coverage{received: l.stamp.Peek()} }

func (l *ledgerState) failed(c *coverage) { c.failed = l.stamp.Peek() }

func (l *ledgerState) behind(c coverage) bool {
	now := l.stamp.Peek()
	return c.received != now && c.failed != now
}

func (l *ledgerState) replaced(start view.ReadStamp) bool {
	now := l.stamp.Peek()
	switch {
	case start.IsZero():
		return false
	case l.retired.has(start.StoreID), start.StoreID != now.StoreID:
		return true
	}
	return start.Generation != 0 && start.Generation != now.Generation
}

func (l *ledgerState) outran(start view.ReadStamp, c coverage, shown bool) bool {
	if l.replaced(start) {
		return true
	}
	if !start.IsZero() {
		if now := l.stamp.Peek(); !now.IsZero() && now != start {
			if order, same := now.Compare(start); same && order > 0 {
				return true
			}
		}
	}
	return shown && c.received != start && notOlder(c.received, start) && !c.received.IsZero()
}

func (a *App) LedgerStamp() view.ReadStamp { return a.ledger.stamp.Peek() }

func sameLedger(a, b view.ReadStamp) bool {
	return a.StoreID == b.StoreID && a.Generation == b.Generation
}

func (a *App) RetireStore(storeID uint64) {
	a.ledger.retired.add(storeID)
	a.cancelReads()
}

func (a *App) cancelReads(keep ...*ReadOrder) {
	r := &a.Reads
	for _, order := range []*ReadOrder{&r.Home, &r.Search, &r.Account, &r.Stats, &r.Store} {
		if !slices.Contains(keep, order) {
			order.Cancel()
		}
	}
}

func kept(o *ReadOrder, keep bool) *ReadOrder {
	if keep {
		return o
	}
	return nil
}

func (a *App) SetLedgerStamp(next view.ReadStamp) bool { return a.acceptStamp(next) }

func (a *App) acceptStamp(next view.ReadStamp, keep ...*ReadOrder) bool {
	if !a.advanceLedger(next, keep...) {
		return false
	}
	a.forgetSwappedFirst()
	return true
}

func (a *App) advanceLedger(next view.ReadStamp, keep ...*ReadOrder) bool {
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
	a.moveStamp(next)
	switch {
	case current.IsZero():
		a.dropLedgerCaches()
	case next.StoreID != current.StoreID:
		a.ledger.retired.add(current.StoreID)
		a.cancelReads(keep...)
		a.dropStoreCaches()
	default:
		swapped := next.Generation != current.Generation
		if swapped {
			if e := a.EntryState.Entry.Peek(); e != nil {
				e.dropUsage()
			}
			a.dropManaged()
		}
		a.dropLedgerCaches()
		a.dropOverviewCaches()
		if swapped || !ui.Untrack(a.homeShown) {
			a.dropHome()
		}
	}
	return true
}

func (a *App) moveStamp(next view.ReadStamp) {
	a.ledger.stamp.Set(next)
	if e := a.EntryState.Entry.Peek(); e != nil {
		e.forgetHiddenMerchant()
	}
}

func (a *App) DropReplacedStore(storeID uint64) {
	if cur := a.ledger.stamp.Peek(); cur.StoreID == storeID && cur.Generation > 0 {
		return
	}
	a.moveStamp(view.NewReadStamp(storeID, 0, 0))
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

func (a *App) dropManaged() {
	a.CategoriesState.Categories.Set(Categories{})
	a.RecurringState.Recurring.Set(nil)
}

func (a *App) dropHome() {
	a.ledger.homeAt = coverage{}
	h := &a.HomeState
	h.Home.Set(Home{})
	h.homeData, h.homeReceived = view.HomeMonthData{}, false
	h.Calendar.Set(view.CalendarMonthData{})
	a.BudgetState.Budget.Set(nil)
}

func (a *App) dropStoreCaches() {
	l := &a.ledger
	l.settings, l.home, l.search, l.account = view.ReadStamp{}, view.ReadStamp{}, view.ReadStamp{}, view.ReadStamp{}
	a.dropLedgerCaches()
	a.forgetFirstTransaction()
	a.settingsBase.Set(rules.Settings{})
	a.settingsReady.Set(false)
	a.dropManaged()
	a.dropOverviewCaches()
	a.dropHome()
	if f := a.AccountsState.SellForm.Peek(); f != nil {
		f.settle(rules.PaymentAccount{})
	}
	if e := a.EntryState.Entry.Peek(); e != nil {
		e.dropStore()
	}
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

func (a *App) claimRefresh(at coverage, order *ReadOrder) bool {
	if !a.ledger.behind(at) || order.InFlight() || a.Reads.Overview.InFlight() {
		return false
	}
	order.Next()
	return true
}

func (a *App) ClaimSearchRefresh() (string, bool) {
	query := a.HomeState.SearchQuery.Peek()
	if !a.HomeState.SearchOpen.Peek() || query == "" {
		return "", false
	}
	return query, a.claimRefresh(a.ledger.searchAt, &a.Reads.Search)
}

func (a *App) ClaimAccountRefresh() (string, bool) {
	id := a.AccountsState.accountPageID.Peek()
	if id == "" {
		return "", false
	}
	return id, a.claimRefresh(a.ledger.accountAt, &a.Reads.Account)
}

func (a *App) StatsOpen() bool { return a.Tab.Get() == TabStats || a.BudgetOpen() }

func (a *App) ClaimStatsRefresh() bool {
	return ui.Untrack(a.StatsOpen) && a.claimRefresh(a.ledger.statsAt, &a.Reads.Stats)
}

func (a *App) homeShown() bool {
	return a.Tab.Get() == TabHome && !a.HomeState.SearchOpen.Get()
}

type ShownView struct {
	Tab                   Tab
	Search, Entry         bool
	Categories, Recurring bool
}

func (a *App) ShownView() ShownView {
	return ShownView{
		Tab: a.Tab.Get(), Search: a.HomeState.SearchOpen.Get(), Entry: a.EntryState.Entry.Get() != nil,
		Categories: a.CategoriesState.CategoriesOpen.Get(), Recurring: a.RecurringState.open.Get(),
	}
}

func (a *App) overviewBehind(entered bool) bool {
	l := &a.ledger
	if l.unread() || a.Reads.Overview.InFlight() {
		return false
	}
	behind := l.behind(l.overviewAt)
	if e := a.EntryState.Entry.Peek(); behind && e != nil && (!e.usesShown || e.usesAt != l.stamp.Peek()) {
		return true
	}
	if behind && (a.CategoriesState.CategoriesOpen.Peek() || a.RecurringState.open.Peek()) {
		return true
	}
	if ui.Untrack(a.homeShown) {
		return l.behind(l.homeAt) && !a.Reads.Home.InFlight() || entered && behind
	}
	return a.Tab.Peek() == TabAccounts && behind
}

func (a *App) claimOverview(entered bool) bool {
	if !a.overviewBehind(entered) {
		return false
	}
	a.Reads.Overview.Next()
	return true
}

func (a *App) ClaimOverviewRefresh() bool { return a.claimOverview(false) }

func (a *App) ClaimOverviewRefreshOnEnter() bool { return a.claimOverview(true) }
