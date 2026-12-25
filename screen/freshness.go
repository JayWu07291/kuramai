package screen

import (
	"errors"
	"sync"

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
	reloads ReadMark
}

func (o *ReadOrder) Next() ReadSeq {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reloads++
	o.current++
	return o.current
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

func (o *ReadOrder) Claim(mark ReadMark) (ReadSeq, bool) {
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
	Store                        ReadOrder
}

type OverviewSeqs struct {
	Home, Store                        ReadSeq
	SearchMark, AccountMark, StatsMark ReadMark
}

func (a *App) OverviewSeqs() OverviewSeqs {
	return OverviewSeqs{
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
	ReadDropped
	ReadAgain
)

func refused(stillWanted bool) ReadOutcome {
	if stillWanted {
		return ReadAgain
	}
	return ReadDropped
}

type claim func() bool

func currentOrder(o *ReadOrder, seq ReadSeq) claim {
	return func() bool { return o.IsCurrent(seq) }
}

func claimed(o *ReadOrder, mark ReadMark) claim {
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

func (a *App) readHome(seq ReadSeq, stamp view.ReadStamp, today string, home view.HomeMonthData, budget view.BudgetStatus) bool {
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

func (a *App) wantsHome(seq ReadSeq, month string) bool {
	return a.Reads.Home.IsCurrent(seq) && month == a.HomeState.Month.Peek()
}

func (a *App) ApplyMonthRead(seq ReadSeq, today string, res view.MonthResult) ReadOutcome {
	if !a.acceptsStamp(res.Stamp) {
		return refused(a.wantsHome(seq, res.Home.Month))
	}
	settingsAccepted := a.readSettings(res.Stamp, res.Settings)
	if !a.readHome(seq, res.Stamp, today, res.Home, res.Budget) && settingsAccepted {
		a.RefreshHome()
	}
	return ReadAccepted
}

func (a *App) MonthReadFailed(seq ReadSeq, month string, err error) {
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

func (a *App) ApplySearchRead(seq ReadSeq, stamp view.ReadStamp, s rules.Settings, found SearchResults) ReadOutcome {
	if !a.acceptsStamp(stamp) {
		return refused(a.wantsSearch(found.Query) && a.Reads.Search.IsCurrent(seq))
	}
	a.readSettings(stamp, s)
	a.readSearch(currentOrder(&a.Reads.Search, seq), stamp, found.Query, found, nil)
	return ReadAccepted
}

func (a *App) SearchReadFailed(seq ReadSeq, query string, err error) {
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

func (a *App) ApplyAccountRead(seq ReadSeq, id string, res view.AccountResult) ReadOutcome {
	if !a.acceptsStamp(res.Stamp) {
		return refused(a.wantsAccount(id) && a.Reads.Account.IsCurrent(seq))
	}
	a.readSettings(res.Stamp, res.Settings)
	a.readAccount(currentOrder(&a.Reads.Account, seq), res.Stamp, id, &res.Detail, nil)
	return ReadAccepted
}

func (a *App) AccountReadFailed(seq ReadSeq, id string, err error) {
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
	if !a.wantsStats(req) || !notOlder(res.Stamp, a.ledger.stamp.Peek()) || !mine() {
		return
	}
	a.fillStats(req, res)
}

func (a *App) fillStats(req view.StatsRequest, res view.StatsResult) {
	if res.StatsErr != nil {
		a.StatsFailed(req.Query, readError(res.StatsErr))
	} else {
		a.SetFirstTransactionDate(res.FirstTransactionDate)
		a.SetStats(req.Query, res.Data)
		if req.Prev != nil && res.PrevData != nil {
			a.SetStats(*req.Prev, *res.PrevData)
		}
	}
	if req.Drill != nil {
		if res.DrillErr != nil {
			a.StatsDrillFailed(*req.Drill, readError(res.DrillErr))
		} else {
			a.SetStatsDrillDown(*req.Drill, res.DrillRows)
		}
	}
	if res.ThisMonthBudgetErr != nil {
		a.ThisMonthBudgetFailed(readError(res.ThisMonthBudgetErr))
	} else {
		a.SetThisMonthBudget(res.ThisMonthBudget)
	}
	if req.BudgetMonth != "" {
		if res.BudgetErr != nil {
			a.BudgetPageFailed(req.BudgetMonth, readError(res.BudgetErr))
		} else {
			a.SetBudgetPage(req.BudgetMonth, res.BudgetStatus, res.BudgetSpent)
		}
	}
}

func (a *App) statsFailed(mine claim, req view.StatsRequest, err error) {
	if a.wantsStats(req) && mine() {
		a.fillStats(req, view.StatsResult{StatsErr: err, DrillErr: err, ThisMonthBudgetErr: err, BudgetErr: err})
	}
}

func (a *App) ApplyStatsRead(seq ReadSeq, req view.StatsRequest, res view.StatsResult) ReadOutcome {
	if !a.acceptsStamp(res.Stamp) {
		return refused(a.wantsStats(req) && a.Reads.Stats.IsCurrent(seq))
	}
	a.readSettings(res.Stamp, res.Settings)
	a.readStats(currentOrder(&a.Reads.Stats, seq), req, res)
	return ReadAccepted
}

func (a *App) StatsReadFailed(seq ReadSeq, req view.StatsRequest, err error) {
	a.statsFailed(currentOrder(&a.Reads.Stats, seq), req, err)
}

func (a *App) ApplyOverviewRead(r OverviewRead) ReadOutcome {
	req, res := r.Request, r.Result
	if !a.acceptsStamp(res.Stamp) {
		return ReadAgain
	}
	settingsAccepted := a.settingsFresh(res.Stamp)
	if settingsAccepted {
		a.SetSettings(res.Settings, res.SubcategoryUses, res.MerchantTagUses)
		a.RefreshSettingsDomains()
	}
	if !a.readHome(r.Seqs.Home, res.Stamp, req.Today, res.Home, res.Budget) && settingsAccepted {
		a.RefreshHome()
	}
	accountsAccepted := !a.AccountsState.accountsRead || notOlder(res.Stamp, a.ledger.accounts)
	if accountsAccepted {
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
	if !accountsAccepted {
		return refused(!res.Stamp.IsZero())
	}
	return ReadAccepted
}

func (a *App) OverviewReadFailed(seqs OverviewSeqs, req view.OverviewRequest, err error) ReadOutcome {
	if !a.Reads.Store.IsCurrent(seqs.Store) {
		return ReadAgain
	}
	a.MonthReadFailed(seqs.Home, req.Month, err)
	a.AccountsFailed(readError(err))
	if !errors.Is(err, view.ErrVersionConflict) {
		if a.wantsAccount(req.AccountID) && a.Reads.Account.Mark() == seqs.AccountMark {
			a.AccountDetailFailed(req.AccountID, readError(err))
		}
		return ReadAccepted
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
	return ReadAccepted
}
