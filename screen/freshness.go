package screen

import (
	"errors"
	"sync"
	"sync/atomic"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type (
	ReadSeq  uint64
	ReadMark uint64
)

type ReadOrder struct {
	mu      sync.Mutex
	current ReadSeq
	pending ReadSeq
	reloads ReadMark
}

func (o *ReadOrder) Next() ReadSeq {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reloads++
	o.current++
	o.pending = o.current
	return o.current
}

func (o *ReadOrder) Cancel() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reloads++
	o.current++
	o.pending = 0
}

func (o *ReadOrder) Finish(seq ReadSeq) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.pending == seq {
		o.pending = 0
	}
}

func (o *ReadOrder) InFlight() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.pending != 0
}

func (o *ReadOrder) Current() ReadSeq {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.current
}

func (o *ReadOrder) IsCurrent(seq ReadSeq) bool { return o.Current() == seq }

func (o *ReadOrder) Mark() ReadMark {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.reloads
}

func (o *ReadOrder) IsMark(mark ReadMark) bool { return o.Mark() == mark }

func (o *ReadOrder) Claim(mark ReadMark) (ReadSeq, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.reloads != mark {
		return 0, false
	}
	o.current++
	o.pending = o.current
	return o.current, true
}

type syncReadOrder struct {
	begun    atomic.Uint64
	accepted uint64
	stamp    view.ReadStamp
}

func (a *App) BeginSyncRead() uint64 { return a.syncReads.begun.Add(1) }

func (a *App) AcceptSyncRead(seq uint64, stamp view.ReadStamp) (ledgerVersion int64, ok bool) {
	r := &a.syncReads
	if seq <= r.accepted || a.ledger.retired.has(stamp.StoreID) {
		return 0, false
	}
	newest := stamp
	for _, seen := range []view.ReadStamp{a.ledger.stamp.Peek(), r.stamp} {
		if !seen.SameStore(stamp) || seen.Generation < stamp.Generation {
			continue
		}
		if seen.Generation > stamp.Generation {
			return 0, false
		}
		newest.Version = max(newest.Version, seen.Version)
	}
	r.accepted = seq
	if !newest.IsZero() {
		r.stamp = newest
	}
	return newest.Version, true
}

type ReadOrders struct {
	Home, Search, Account, Stats ReadOrder
	Overview, Store              ReadOrder
}

type OverviewSeqs struct {
	Overview, Home, Store              ReadSeq
	SearchMark, AccountMark, StatsMark ReadMark
	Start                              view.ReadStamp
}

func (a *App) OverviewSeqs() OverviewSeqs {
	return OverviewSeqs{
		Start:       a.LedgerStamp(),
		Overview:    a.Reads.Overview.Current(),
		Home:        a.Reads.Home.Current(),
		Store:       a.Reads.Store.Current(),
		SearchMark:  a.Reads.Search.Mark(),
		AccountMark: a.Reads.Account.Mark(),
		StatsMark:   a.Reads.Stats.Mark(),
	}
}

type OverviewRead struct {
	Seqs    OverviewSeqs
	Request view.OverviewRequest
	Result  view.OverviewResult
	Found   SearchResults
}

func notOlder(stamp, last view.ReadStamp) bool {
	if last.IsZero() {
		return true
	}
	if stamp.IsZero() {
		return false
	}
	if stamp.StoreID != last.StoreID {
		return true
	}
	c, ok := stamp.Compare(last)
	return ok && c >= 0
}

type ReadOutcome int

const (
	ReadAccepted ReadOutcome = iota
	ReadIgnored
	ReadAgain
)

func refused(stillWanted bool) ReadOutcome {
	if stillWanted {
		return ReadAgain
	}
	return ReadIgnored
}

type claim func() bool

func settled(current bool) ReadOutcome {
	if current {
		return ReadAccepted
	}
	return ReadIgnored
}

func currentOrder(o *ReadOrder, seq ReadSeq) claim {
	return func() bool { return o.IsCurrent(seq) }
}

func claimed(o *ReadOrder, mark ReadMark) claim {
	return func() bool {
		seq, ok := o.Claim(mark)
		o.Finish(seq)
		return ok
	}
}

func readError(err error) error {
	if errors.Is(err, view.ErrVersionConflict) {
		return errors.New("帳本正在更新，請稍後重試")
	}
	return err
}

func (a *App) settingsFresh(stamp view.ReadStamp) bool {
	if stamp.IsZero() || !notOlder(stamp, a.ledger.settings) {
		return false
	}
	a.ledger.settings = stamp
	return true
}

func (a *App) readSettings(stamp view.ReadStamp, s rules.Settings) bool {
	if !a.settingsFresh(stamp) {
		return false
	}
	a.SetSettingsBase(s)
	a.refreshOpenCategories()
	a.RefreshEntryDefaults()
	return true
}

func (a *App) readHome(seq ReadSeq, stamp view.ReadStamp, today string, home view.HomeMonthData, budget view.BudgetStatus) bool {
	if !a.wantsHome(seq, home.Month) {
		return false
	}
	if a.HomeState.homeReceived && !notOlder(stamp, a.ledger.home) {
		return false
	}
	a.ledger.home = stamp
	a.SetHomeMonth(home)
	if today == a.today.Peek() {
		a.SetBudget(budget)
	}
	return true
}

func (a *App) wantsHome(seq ReadSeq, month string) bool {
	return a.Reads.Home.IsCurrent(seq) && month == a.HomeState.Month.Peek()
}

func (a *App) ApplyMonthRead(seq ReadSeq, today string, res view.MonthResult) ReadOutcome {
	defer a.Reads.Home.Finish(seq)
	current := a.Reads.Home.IsCurrent(seq)
	if !a.acceptStamp(res.Stamp, kept(&a.Reads.Home, current)) {
		return refused(ui.Untrack(a.homeShown) && a.wantsHome(seq, res.Home.Month))
	}
	settingsAccepted := a.readSettings(res.Stamp, res.Settings)
	if !a.readHome(seq, res.Stamp, today, res.Home, res.Budget) && settingsAccepted {
		a.RefreshHome()
	}
	return settled(current)
}

func (a *App) MonthReadFailed(seq ReadSeq, start view.ReadStamp, month string, err error) {
	defer a.Reads.Home.Finish(seq)
	if a.wantsHome(seq, month) && !a.ledger.outran(start, a.ledger.homeAt, a.HomeState.homeReceived) {
		a.SetHomeError(readError(err).Error())
		a.ledger.homeAt.failed = start
	}
}

func (a *App) wantsSearch(query string) bool {
	return query != "" && query == a.HomeState.SearchQuery.Peek()
}

func (a *App) searchShown() bool {
	r := a.HomeState.Search.Peek()
	return r.Ready && r.Error == ""
}

func (a *App) readSearch(mine claim, stamp view.ReadStamp, query string, found SearchResults, err error) {
	if !a.wantsSearch(query) || (a.searchShown() && !notOlder(stamp, a.ledger.search)) || !mine() {
		return
	}
	a.ledger.search = stamp
	if err != nil {
		a.SearchFailed(query, readError(err))
		return
	}
	a.ShowSearch(found)
}

func (a *App) ApplySearchRead(seq ReadSeq, stamp view.ReadStamp, s rules.Settings, found SearchResults) ReadOutcome {
	defer a.Reads.Search.Finish(seq)
	current := a.Reads.Search.IsCurrent(seq)
	if !a.acceptStamp(stamp, kept(&a.Reads.Search, current)) {
		return refused(a.wantsSearch(found.Query) && current)
	}
	a.readSettings(stamp, s)
	a.readSearch(currentOrder(&a.Reads.Search, seq), stamp, found.Query, found, nil)
	return settled(current)
}

func (a *App) SearchReadFailed(seq ReadSeq, start view.ReadStamp, query string, err error) {
	defer a.Reads.Search.Finish(seq)
	if a.Reads.Search.IsCurrent(seq) {
		a.searchFailed(start, query, err)
	}
}

func (a *App) searchFailed(start view.ReadStamp, query string, err error) {
	if a.wantsSearch(query) && !a.ledger.outran(start, a.ledger.searchAt, a.searchShown()) {
		a.SearchFailed(query, readError(err))
		a.ledger.searchAt.failed = start
	}
}

func (a *App) wantsAccount(id string) bool {
	return id != "" && id == a.AccountsState.accountPageID.Peek()
}

func (a *App) accountShown(id string) bool {
	d := a.AccountsState.AccountDetail.Peek()
	return d != nil && d.Summary.Account.ID == id && a.AccountsState.detailError == ""
}

func (a *App) readAccount(mine claim, stamp view.ReadStamp, id string, detail *view.AccountDetailData, err error) {
	d := a.AccountsState.AccountDetail.Peek()
	shown := d != nil && d.Summary.Account.ID == id
	if !a.wantsAccount(id) || (shown && !notOlder(stamp, a.ledger.account)) || !mine() {
		return
	}
	a.ledger.account = stamp
	if detail != nil {
		a.SetAccountDetail(*detail)
	}
	a.AccountDetailFailed(id, readError(err))
}

func (a *App) ApplyAccountRead(seq ReadSeq, id string, res view.AccountResult) ReadOutcome {
	defer a.Reads.Account.Finish(seq)
	current := a.Reads.Account.IsCurrent(seq)
	if !a.acceptStamp(res.Stamp, kept(&a.Reads.Account, current)) {
		return refused(a.wantsAccount(id) && current)
	}
	a.readSettings(res.Stamp, res.Settings)
	a.readAccount(currentOrder(&a.Reads.Account, seq), res.Stamp, id, &res.Detail, nil)
	return settled(current)
}

func (a *App) AccountReadFailed(seq ReadSeq, start view.ReadStamp, id string, err error) {
	defer a.Reads.Account.Finish(seq)
	if a.Reads.Account.IsCurrent(seq) {
		a.accountFailed(start, id, err)
	}
}

func (a *App) accountFailed(start view.ReadStamp, id string, err error) {
	if a.wantsAccount(id) && !a.ledger.outran(start, a.ledger.accountAt, a.accountShown(id)) {
		a.AccountDetailFailed(id, readError(err))
		a.ledger.accountAt.failed = start
	}
}

func asks[T comparable](got *T, want T, ok bool) bool {
	if got == nil {
		return !ok
	}
	return ok && *got == want
}

func (a *App) wantsStats(req view.StatsRequest) bool {
	if req.Today != a.today.Peek() {
		return false
	}
	return ui.Untrack(func() bool {
		if month, open := a.BudgetWanted(); open {
			return req == view.StatsRequest{BudgetMonth: month, Today: req.Today}
		}
		prev, hasPrev := a.StatsPrevWanted()
		drill, hasDrill := a.StatsDrillWanted()
		return a.Tab.Get() == TabStats && req.Query == a.StatsQuery() && req.BudgetMonth == "" &&
			asks(req.Prev, prev, hasPrev) && asks(req.Drill, drill, hasDrill)
	})
}

func (a *App) readStats(mine claim, req view.StatsRequest, res view.StatsResult) {
	if notOlder(res.Stamp, a.ledger.stamp.Peek()) && mine() {
		a.fillStats(req, res)
	}
}

func (a *App) fillStats(req view.StatsRequest, res view.StatsResult) {
	a.ledger.received(&a.ledger.statsAt)
	if req.Query != (view.StatsQuery{}) {
		a.fillStatsQuery(req, res)
	}
	if req.Drill != nil {
		if res.DrillErr != nil {
			a.StatsDrillFailed(*req.Drill, readError(res.DrillErr))
		} else {
			a.SetStatsDrillDown(*req.Drill, res.DrillRows)
		}
	}
	if req.BudgetMonth != "" {
		if res.BudgetErr != nil {
			a.BudgetPageFailed(req.BudgetMonth, readError(res.BudgetErr))
		} else {
			a.SetBudgetPage(req.BudgetMonth, res.BudgetStatus, res.BudgetSpent)
		}
	}
}

func (a *App) fillStatsQuery(req view.StatsRequest, res view.StatsResult) {
	if res.StatsErr != nil {
		a.StatsFailed(req.Query, readError(res.StatsErr))
	} else {
		a.SetFirstTransactionDate(res.FirstTransactionDate)
		a.SetStats(req.Query, res.Data)
		if req.Prev != nil && res.PrevData != nil {
			a.SetStats(*req.Prev, *res.PrevData)
		}
	}
	if res.ThisMonthBudgetErr != nil {
		a.ThisMonthBudgetFailed(readError(res.ThisMonthBudgetErr))
	} else {
		a.SetThisMonthBudget(res.ThisMonthBudget)
	}
}

func (a *App) statsShown(req view.StatsRequest) bool {
	if req.BudgetMonth != "" {
		p := a.BudgetState.page.Peek()
		return p.ready && p.err == "" && p.month == req.BudgetMonth
	}
	r := a.StatsState.results.Peek()[req.Query]
	return r.Ready && r.Error == ""
}

func (a *App) statsFailed(start view.ReadStamp, req view.StatsRequest, err error) {
	at := a.ledger.statsAt
	if a.wantsStats(req) && !a.ledger.outran(start, at, a.statsShown(req)) {
		a.fillStats(req, view.StatsResult{StatsErr: err, DrillErr: err, ThisMonthBudgetErr: err, BudgetErr: err})
		at.failed = start
		a.ledger.statsAt = at
	}
}

func (a *App) ApplyStatsRead(seq ReadSeq, req view.StatsRequest, res view.StatsResult) ReadOutcome {
	defer a.Reads.Stats.Finish(seq)
	wanted, current := a.wantsStats(req), a.Reads.Stats.IsCurrent(seq)
	if !a.advanceLedger(res.Stamp, kept(&a.Reads.Stats, current)) {
		return refused(wanted && current)
	}
	a.readSettings(res.Stamp, res.Settings)
	if wanted {
		a.readStats(currentOrder(&a.Reads.Stats, seq), req, res)
	}
	a.forgetSwappedFirst()
	return settled(current)
}

func (a *App) StatsReadFailed(seq ReadSeq, start view.ReadStamp, req view.StatsRequest, err error) {
	defer a.Reads.Stats.Finish(seq)
	if a.Reads.Stats.IsCurrent(seq) {
		a.statsFailed(start, req, err)
	}
}

func (a *App) FinishOverview(seqs OverviewSeqs) {
	a.Reads.Overview.Finish(seqs.Overview)
	a.Reads.Home.Finish(seqs.Home)
}

func (a *App) overviewKeeps(seqs OverviewSeqs) []*ReadOrder {
	r := &a.Reads
	return []*ReadOrder{
		kept(&r.Overview, r.Overview.IsCurrent(seqs.Overview)),
		kept(&r.Home, r.Home.IsCurrent(seqs.Home)),
		kept(&r.Search, r.Search.IsMark(seqs.SearchMark)),
		kept(&r.Account, r.Account.IsMark(seqs.AccountMark)),
		kept(&r.Stats, r.Stats.IsMark(seqs.StatsMark)),
	}
}

func overviewClaim(o *ReadOrder, mark ReadMark, failed bool) claim {
	if failed {
		return func() bool { return unclaimed(o, mark) }
	}
	return claimed(o, mark)
}

func statsHasError(res view.StatsResult) bool {
	return res.StatsErr != nil || res.DrillErr != nil || res.ThisMonthBudgetErr != nil || res.BudgetErr != nil
}

func (a *App) ApplyOverviewRead(r OverviewRead) ReadOutcome {
	defer a.FinishOverview(r.Seqs)
	req, res := r.Request, r.Result
	current := a.Reads.Overview.IsCurrent(r.Seqs.Overview) && a.Reads.Store.IsCurrent(r.Seqs.Store)
	statsWanted := req.Stats != nil && res.Stats != nil && a.wantsStats(*req.Stats)
	if !a.advanceLedger(res.Stamp, a.overviewKeeps(r.Seqs)...) {
		return refused(a.ledger.unread())
	}
	settingsAccepted := a.settingsFresh(res.Stamp)
	if settingsAccepted {
		a.SetSettings(res.Settings, res.SubcategoryUses, res.MerchantTagUses)
		a.RefreshSettingsDomains()
	}
	if !current {
		if settingsAccepted {
			a.RefreshHome()
		}
		a.forgetSwappedFirst()
		return ReadIgnored
	}
	if !a.readHome(r.Seqs.Home, res.Stamp, req.Today, res.Home, res.Budget) && settingsAccepted {
		a.RefreshHome()
	}
	a.SetAccounts(res.Accounts)
	if req.Today == a.today.Peek() {
		a.SetStreak(res.Streak)
	}
	a.readAccount(overviewClaim(&a.Reads.Account, r.Seqs.AccountMark, res.AccountErr != nil), res.Stamp, req.AccountID, res.Account, res.AccountErr)
	if req.Search != nil {
		a.readSearch(overviewClaim(&a.Reads.Search, r.Seqs.SearchMark, res.SearchErr != nil), res.Stamp, req.Search.Query, r.Found, res.SearchErr)
	}
	if statsWanted {
		a.readStats(overviewClaim(&a.Reads.Stats, r.Seqs.StatsMark, statsHasError(*res.Stats)), *req.Stats, *res.Stats)
	}
	a.forgetSwappedFirst()
	return ReadAccepted
}

func (a *App) OverviewReadFailed(seqs OverviewSeqs, req view.OverviewRequest, err error) ReadOutcome {
	defer a.FinishOverview(seqs)
	if !a.Reads.Overview.IsCurrent(seqs.Overview) || !a.Reads.Store.IsCurrent(seqs.Store) || a.ledger.replaced(seqs.Start) {
		return refused(a.ledger.unread())
	}
	a.MonthReadFailed(seqs.Home, seqs.Start, req.Month, err)
	if !a.ledger.outran(seqs.Start, a.ledger.overviewAt, a.AccountsState.accountsRead) {
		a.AccountsFailed(readError(err))
		a.ledger.overviewAt.failed = seqs.Start
	}
	if unclaimed(&a.Reads.Account, seqs.AccountMark) {
		a.accountFailed(seqs.Start, req.AccountID, err)
	}
	if !errors.Is(err, view.ErrVersionConflict) {
		return ReadAccepted
	}
	if req.Search != nil && unclaimed(&a.Reads.Search, seqs.SearchMark) {
		a.searchFailed(seqs.Start, req.Search.Query, err)
	}
	if req.Stats != nil && unclaimed(&a.Reads.Stats, seqs.StatsMark) {
		a.statsFailed(seqs.Start, *req.Stats, err)
	}
	return ReadAccepted
}

func unclaimed(o *ReadOrder, mark ReadMark) bool { return o.IsMark(mark) && !o.InFlight() }
