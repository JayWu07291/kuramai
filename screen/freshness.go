package screen

import (
	"errors"
	"sync"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type ReadOrder struct {
	mu      sync.Mutex
	current uint64
	reloads uint64
}

func (o *ReadOrder) Next() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reloads++
	o.current++
	return o.current
}

func (o *ReadOrder) Current() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.current
}

func (o *ReadOrder) IsCurrent(seq uint64) bool { return o.Current() == seq }

func (o *ReadOrder) Mark() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.reloads
}

func (o *ReadOrder) Claim(mark uint64) (uint64, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.reloads != mark {
		return 0, false
	}
	o.current++
	return o.current, true
}

type ReadOrders struct {
	Home, Search, Account, Stats ReadOrder
}

type OverviewSeqs struct {
	Home                               uint64
	SearchMark, AccountMark, StatsMark uint64
}

func (a *App) OverviewSeqs() OverviewSeqs {
	return OverviewSeqs{
		Home:        a.Reads.Home.Current(),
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

type claim func() bool

func currentOrder(o *ReadOrder, seq uint64) claim {
	return func() bool { return o.IsCurrent(seq) }
}

func claimed(o *ReadOrder, mark uint64) claim {
	return func() bool {
		_, ok := o.Claim(mark)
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
	a.RefreshEntryDefaults()
	return true
}

func (a *App) readHome(seq uint64, stamp view.ReadStamp, today string, home view.HomeMonthData, budget view.BudgetStatus) bool {
	if !a.wantsHome(seq, home.Month) || (a.HomeState.homeReceived && !notOlder(stamp, a.ledger.home)) {
		return false
	}
	a.ledger.home = stamp
	a.SetHomeMonth(home)
	if today == a.today.Peek() {
		a.SetBudget(budget)
	}
	return true
}

func (a *App) wantsHome(seq uint64, month string) bool {
	return a.Reads.Home.IsCurrent(seq) && month == a.HomeState.Month.Peek()
}

func (a *App) ApplyMonthRead(seq uint64, today string, res view.MonthResult) bool {
	usable, current := a.observeStamp(res.Stamp)
	if !usable {
		return false
	}
	renamed := a.readSettings(res.Stamp, res.Settings)
	if !a.readHome(seq, res.Stamp, today, res.Home, res.Budget) && renamed {
		a.RefreshHome()
	}
	return current
}

func (a *App) MonthReadFailed(seq uint64, month string, err error) {
	if a.wantsHome(seq, month) {
		a.SetHomeError(readError(err).Error())
	}
}

func (a *App) wantsSearch(query string) bool {
	return query != "" && query == a.HomeState.SearchQuery.Peek()
}

func (a *App) readSearch(mine claim, stamp view.ReadStamp, query string, found SearchResults, err error) {
	r := a.HomeState.Search.Peek()
	shown := r.Ready && r.Error == ""
	if !a.wantsSearch(query) || (shown && !notOlder(stamp, a.ledger.search)) || !mine() {
		return
	}
	a.ledger.search = stamp
	if err != nil {
		a.SearchFailed(query, readError(err))
		return
	}
	a.ShowSearch(found)
}

func (a *App) ApplySearchRead(seq uint64, stamp view.ReadStamp, s rules.Settings, found SearchResults) bool {
	usable, current := a.observeStamp(stamp)
	if !usable || !current {
		return false
	}
	a.readSettings(stamp, s)
	a.readSearch(currentOrder(&a.Reads.Search, seq), stamp, found.Query, found, nil)
	return true
}

func (a *App) SearchReadFailed(seq uint64, query string, err error) {
	if a.wantsSearch(query) && a.Reads.Search.IsCurrent(seq) {
		a.SearchFailed(query, readError(err))
	}
}

func (a *App) wantsAccount(id string) bool {
	return id != "" && id == a.AccountsState.accountPageID.Peek()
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

func (a *App) ApplyAccountRead(seq uint64, id string, res view.AccountResult) bool {
	usable, current := a.observeStamp(res.Stamp)
	if !usable || !current {
		return false
	}
	a.readSettings(res.Stamp, res.Settings)
	a.readAccount(currentOrder(&a.Reads.Account, seq), res.Stamp, id, &res.Detail, nil)
	return true
}

func (a *App) AccountReadFailed(seq uint64, id string, err error) {
	if a.wantsAccount(id) && a.Reads.Account.IsCurrent(seq) {
		a.AccountDetailFailed(id, readError(err))
	}
}

func asks[T comparable](got *T, want T, ok bool) bool {
	if got == nil {
		return !ok
	}
	return ok && *got == want
}

func (a *App) wantsStats(req view.StatsRequest) bool {
	return ui.Untrack(func() bool {
		prev, hasPrev := a.StatsPrevQuery()
		drill, hasDrill := a.StatsDrillWanted()
		month, budgetOpen := a.BudgetWanted()
		if !budgetOpen {
			month = ""
		}
		return (budgetOpen || a.Tab.Get() == TabStats) && req.Query == a.StatsQuery() && req.BudgetMonth == month &&
			asks(req.Prev, prev, hasPrev) && asks(req.Drill, drill, hasDrill)
	})
}

func (a *App) readStats(mine claim, req view.StatsRequest, res view.StatsResult) {
	if !a.wantsStats(req) || !mine() {
		return
	}
	older := !notOlder(res.Stamp, a.ledger.stats) || !notOlder(res.Stamp, a.ledger.stamp.Peek())
	prevStatsAt := a.ledger.statsAt
	if !older {
		a.ledger.stats = res.Stamp
	}
	a.fillStats(req, res, older)
	if older {
		a.ledger.statsAt = prevStatsAt
	}
}

func (a *App) fillStats(req view.StatsRequest, res view.StatsResult, onlyMissing bool) {
	keepsStats := func(q view.StatsQuery) bool {
		r := a.StatsState.results.Peek()[q]
		return onlyMissing && r.Ready && r.Error == ""
	}
	switch {
	case keepsStats(req.Query):
	case res.StatsErr != nil:
		a.StatsFailed(req.Query, readError(res.StatsErr))
	default:
		if !onlyMissing || !a.StatsState.known.Peek() {
			a.SetFirstTransactionDate(res.FirstTransactionDate)
		}
		a.SetStats(req.Query, res.Data)
		if req.Prev != nil && res.PrevData != nil && !keepsStats(*req.Prev) {
			a.SetStats(*req.Prev, *res.PrevData)
		}
	}
	d := a.StatsState.StatsDrill.Peek()
	keepsDrill := onlyMissing && d.Ready && d.Error == ""
	if req.Drill != nil && (!keepsDrill || d.Filter != *req.Drill) {
		if res.DrillErr != nil {
			a.StatsDrillFailed(*req.Drill, readError(res.DrillErr))
		} else {
			a.SetStatsDrillDown(*req.Drill, res.DrillRows)
		}
	}
	if !onlyMissing || a.StatsState.budget.Peek() == nil {
		if res.ThisMonthBudgetErr != nil {
			a.ThisMonthBudgetFailed(readError(res.ThisMonthBudgetErr))
		} else {
			a.SetThisMonthBudget(res.ThisMonthBudget)
		}
	}
	p := a.BudgetState.page.Peek()
	keepsPage := onlyMissing && p.ready && p.err == ""
	if req.BudgetMonth != "" && (!keepsPage || p.month != req.BudgetMonth) {
		switch {
		case res.BudgetErr != nil:
			a.BudgetPageFailed(req.BudgetMonth, readError(res.BudgetErr))
		case onlyMissing:
			a.BudgetState.page.Set(budgetPage{month: req.BudgetMonth, status: res.BudgetStatus, spent: res.BudgetSpent, ready: true})
		default:
			a.SetBudgetPage(req.BudgetMonth, res.BudgetStatus, res.BudgetSpent)
		}
	}
}

func (a *App) statsFailed(mine claim, req view.StatsRequest, err error) {
	if a.wantsStats(req) && mine() {
		a.fillStats(req, view.StatsResult{StatsErr: err, DrillErr: err, ThisMonthBudgetErr: err, BudgetErr: err}, false)
	}
}

func (a *App) ApplyStatsRead(seq uint64, req view.StatsRequest, res view.StatsResult) bool {
	usable, current := a.observeStamp(res.Stamp)
	if !usable {
		return false
	}
	a.readSettings(res.Stamp, res.Settings)
	a.readStats(currentOrder(&a.Reads.Stats, seq), req, res)
	return current
}

func (a *App) StatsReadFailed(seq uint64, req view.StatsRequest, err error) {
	a.statsFailed(currentOrder(&a.Reads.Stats, seq), req, err)
}

func (a *App) ApplyOverviewRead(r OverviewRead) bool {
	req, res := r.Request, r.Result
	usable, current := a.observeStamp(res.Stamp)
	if !usable || !current {
		return false
	}
	renamed := a.settingsFresh(res.Stamp)
	if renamed {
		a.SetSettings(res.Settings, res.SubcategoryUses, res.MerchantTagUses)
		a.RefreshSettingsDomains()
	}
	if !a.readHome(r.Seqs.Home, res.Stamp, req.Today, res.Home, res.Budget) && renamed {
		a.RefreshHome()
	}
	accepted := !a.AccountsState.accountsRead || notOlder(res.Stamp, a.ledger.accounts)
	if accepted {
		a.ledger.accounts = res.Stamp
		a.SetAccounts(res.Accounts)
		if req.Today == a.today.Peek() {
			a.SetStreak(res.Streak)
		}
	}
	a.readAccount(claimed(&a.Reads.Account, r.Seqs.AccountMark), res.Stamp, req.AccountID, res.Account, res.AccountErr)
	if req.Search != nil {
		a.readSearch(claimed(&a.Reads.Search, r.Seqs.SearchMark), res.Stamp, req.Search.Query, r.Found, res.SearchErr)
	}
	if req.Stats != nil && res.Stats != nil {
		a.readStats(claimed(&a.Reads.Stats, r.Seqs.StatsMark), *req.Stats, *res.Stats)
	}
	return accepted
}

func (a *App) OverviewReadFailed(seqs OverviewSeqs, req view.OverviewRequest, err error) {
	a.MonthReadFailed(seqs.Home, req.Month, err)
	a.AccountsFailed(readError(err))
	if !errors.Is(err, view.ErrVersionConflict) {
		if a.wantsAccount(req.AccountID) && a.Reads.Account.Mark() == seqs.AccountMark {
			a.AccountDetailFailed(req.AccountID, readError(err))
		}
		return
	}
	if a.wantsAccount(req.AccountID) && claimed(&a.Reads.Account, seqs.AccountMark)() {
		a.AccountDetailFailed(req.AccountID, readError(err))
	}
	if req.Search != nil && a.wantsSearch(req.Search.Query) && claimed(&a.Reads.Search, seqs.SearchMark)() {
		a.SearchFailed(req.Search.Query, readError(err))
	}
	if req.Stats != nil {
		a.statsFailed(claimed(&a.Reads.Stats, seqs.StatsMark), *req.Stats, err)
	}
}
