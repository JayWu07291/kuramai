package ledger

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

const MaxReadAttempts = 4

type readStep string

const (
	stepSettings        readStep = "settings"
	stepHomeMonth       readStep = "home_month"
	stepBudget          readStep = "budget"
	stepSearch          readStep = "search"
	stepAccount         readStep = "account_detail"
	stepAccounts        readStep = "accounts"
	stepStreak          readStep = "streak"
	stepSubcategoryUses readStep = "subcategory_uses"
	stepMerchantTagUses readStep = "merchant_tag_uses"
	stepStats           readStep = "stats"
	stepStatsPrev       readStep = "stats_prev"
	stepStatsDrill      readStep = "stats_drill"
	stepStatsFirstDate  readStep = "first_tx_date"
	stepStatsBudget     readStep = "budget_spent"
	stepRecent          readStep = "recent_transactions"
	stepExport          readStep = "export_transactions"
	stepTransaction     readStep = "transaction"
	stepFiltered        readStep = "filtered_transactions"
	stepCalendar        readStep = "calendar_month"
	stepRecurring       readStep = "recurring"
	stepPrefill         readStep = "prefill"
	stepCountBook       readStep = "count_book_balance"
	stepAccountBalance  readStep = "account_balance_at"
	stepPendingRates    readStep = "pending_rate_keys"
)

type ReadOp[T any] struct {
	mu       sync.Mutex
	store    *Store
	run      func(ctx context.Context, r *readRound) (T, error)
	clone    func(T) T
	attempts int
	done     bool
	result   T
	finalErr error
}

func newRoundReadOp[T any](store *Store, clone func(T) T, run func(ctx context.Context, r *readRound) (T, error)) *ReadOp[T] {
	return &ReadOp[T]{store: store, run: run, clone: clone}
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func clonePtrWith[T any](p *T, fn func(T) T) *T {
	if p == nil {
		return nil
	}
	v := fn(*p)
	return &v
}

func cloneSlice[T any](in []T, fn func(T) T) []T {
	if in == nil {
		return nil
	}
	out := make([]T, len(in))
	for i, v := range in {
		out[i] = fn(v)
	}
	return out
}

func cloneStatsRequest(req view.StatsRequest) view.StatsRequest {
	req.Prev = clonePtr(req.Prev)
	req.Drill = clonePtr(req.Drill)
	return req
}

func cloneOverviewRequest(req view.OverviewRequest) view.OverviewRequest {
	req.Search = clonePtr(req.Search)
	req.Stats = clonePtrWith(req.Stats, cloneStatsRequest)
	return req
}

func cloneRecurringRule(r rules.RecurringRule) rules.RecurringRule {
	r.TagIDs = slices.Clone(r.TagIDs)
	r.Weekdays = slices.Clone(r.Weekdays)
	r.MonthDays = slices.Clone(r.MonthDays)
	return r
}

func cloneSettings(s rules.Settings) rules.Settings {
	s.PaymentAccounts = slices.Clone(s.PaymentAccounts)
	s.Categories = slices.Clone(s.Categories)
	s.Subcategories = slices.Clone(s.Subcategories)
	s.Tags = slices.Clone(s.Tags)
	s.Merchants = slices.Clone(s.Merchants)
	s.RecurringRules = cloneSlice(s.RecurringRules, cloneRecurringRule)
	s.Budget.ByCategory = maps.Clone(s.Budget.ByCategory)
	return s
}

func cloneTransactionRow(r rules.TransactionRow) rules.TransactionRow {
	r.SubcategoryID = clonePtr(r.SubcategoryID)
	r.ToAccountID = clonePtr(r.ToAccountID)
	r.MerchantID = clonePtr(r.MerchantID)
	r.Note = clonePtr(r.Note)
	r.PaymentMethod = clonePtr(r.PaymentMethod)
	r.ToOrigCurrency = clonePtr(r.ToOrigCurrency)
	r.ToOrigAmount = clonePtr(r.ToOrigAmount)
	r.ToAccountDelta = clonePtr(r.ToAccountDelta)
	r.MarketRate = clonePtr(r.MarketRate)
	r.ActualAmount = clonePtr(r.ActualAmount)
	r.RecurringID = clonePtr(r.RecurringID)
	r.ScheduledDate = clonePtr(r.ScheduledDate)
	r.DeletedAt = clonePtr(r.DeletedAt)
	r.TagIDs = slices.Clone(r.TagIDs)
	return r
}

func cloneTransactionView(tx view.TransactionView) view.TransactionView {
	tx.Row = cloneTransactionRow(tx.Row)
	tx.TagNames = slices.Clone(tx.TagNames)
	return tx
}

func cloneDayGroup(d view.DayGroup) view.DayGroup {
	d.Transactions = cloneSlice(d.Transactions, cloneTransactionView)
	return d
}

func cloneHomeMonthData(h view.HomeMonthData) view.HomeMonthData {
	h.Days = cloneSlice(h.Days, cloneDayGroup)
	return h
}

func cloneAccountsData(a view.AccountsData) view.AccountsData {
	a.CashAndBank = slices.Clone(a.CashAndBank)
	a.Foreign = slices.Clone(a.Foreign)
	a.ICCard = slices.Clone(a.ICCard)
	a.Investment = slices.Clone(a.Investment)
	a.Archived = slices.Clone(a.Archived)
	return a
}

func cloneAccountMonthGroup(g view.AccountMonthGroup) view.AccountMonthGroup {
	g.Transactions = cloneSlice(g.Transactions, cloneTransactionView)
	return g
}

func cloneAccountDetailData(d view.AccountDetailData) view.AccountDetailData {
	d.OpeningRow = clonePtrWith(d.OpeningRow, cloneTransactionView)
	d.MonthGroups = cloneSlice(d.MonthGroups, cloneAccountMonthGroup)
	return d
}

func cloneCategoryStat(c view.CategoryStat) view.CategoryStat {
	c.Subcategories = slices.Clone(c.Subcategories)
	return c
}

func cloneStatsData(d view.StatsData) view.StatsData {
	d.PrevTotal = clonePtr(d.PrevTotal)
	d.Categories = cloneSlice(d.Categories, cloneCategoryStat)
	d.Merchants = slices.Clone(d.Merchants)
	d.BalanceLine = slices.Clone(d.BalanceLine)
	return d
}

func cloneUses(u rules.Uses) rules.Uses {
	u.Counts = maps.Clone(u.Counts)
	u.LastCreatedAt = maps.Clone(u.LastCreatedAt)
	return u
}

func cloneMerchantTagUses(u rules.MerchantTagUses) rules.MerchantTagUses {
	u.Merchants = cloneUses(u.Merchants)
	u.Tags = cloneUses(u.Tags)
	u.MerchantLast = maps.Clone(u.MerchantLast)
	return u
}

func cloneMonthResult(r view.MonthResult) view.MonthResult {
	r.Settings = cloneSettings(r.Settings)
	r.Home = cloneHomeMonthData(r.Home)
	r.Budget = cloneBudgetStatus(r.Budget)
	return r
}

func cloneSearchResult(r view.SearchResult) view.SearchResult {
	r.Rows = cloneSlice(r.Rows, cloneTransactionView)
	r.Settings = cloneSettings(r.Settings)
	return r
}

func cloneAccountResult(r view.AccountResult) view.AccountResult {
	r.Settings = cloneSettings(r.Settings)
	r.Detail = cloneAccountDetailData(r.Detail)
	return r
}

func cloneStatsResult(r view.StatsResult) view.StatsResult {
	r.Settings = cloneSettings(r.Settings)
	r.Data = cloneStatsData(r.Data)
	r.PrevData = clonePtrWith(r.PrevData, cloneStatsData)
	r.DrillRows = cloneSlice(r.DrillRows, cloneTransactionView)
	r.ThisMonthBudget = cloneBudgetStatus(r.ThisMonthBudget)
	r.BudgetStatus = cloneBudgetStatus(r.BudgetStatus)
	r.BudgetSpent = cloneStatsData(r.BudgetSpent)
	return r
}

func cloneOverviewResult(r view.OverviewResult) view.OverviewResult {
	r.Settings = cloneSettings(r.Settings)
	r.SubcategoryUses = cloneUses(r.SubcategoryUses)
	r.MerchantTagUses = cloneMerchantTagUses(r.MerchantTagUses)
	r.Home = cloneHomeMonthData(r.Home)
	r.Accounts = cloneAccountsData(r.Accounts)
	r.Budget = cloneBudgetStatus(r.Budget)
	r.Search = clonePtrWith(r.Search, cloneSearchResult)
	r.Account = clonePtrWith(r.Account, cloneAccountDetailData)
	r.Stats = clonePtrWith(r.Stats, cloneStatsResult)
	return r
}

func (s *Store) Stamp(ctx context.Context) (view.ReadStamp, error) {
	if err := ctx.Err(); err != nil {
		return view.ReadStamp{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	known := view.NewReadStamp(s.id, s.generation, 0)
	db, err := s.conn()
	if err != nil {
		return known, err
	}
	v, err := scalar(ctx, db, ledgerVersionSQL)
	if err != nil {
		return known, err
	}
	return view.NewReadStamp(s.id, s.generation, integer(v)), nil
}

func (s *Store) notifyReadStep(step readStep) {
	if s.afterReadStep != nil {
		s.afterReadStep(step)
	}
}

func (op *ReadOp[T]) fail(err error) (T, bool, error) {
	var zero T
	op.done = true
	op.finalErr = err
	return zero, false, err
}

func (op *ReadOp[T]) Step(ctx context.Context) (T, bool, error) {
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.done {
		if op.finalErr != nil {
			var zero T
			return zero, false, op.finalErr
		}
		return op.clone(op.result), false, nil
	}
	if err := ctx.Err(); err != nil {
		return op.fail(err)
	}
	before, err := op.store.Stamp(ctx)
	if err != nil {
		return op.fail(err)
	}
	op.attempts++
	val, readErr := op.run(ctx, &readRound{store: op.store, stamp: before})
	if err := ctx.Err(); err != nil {
		return op.fail(err)
	}
	after, stampErr := op.store.Stamp(ctx)
	if err := ctx.Err(); err != nil {
		return op.fail(err)
	}
	generationChanged := after.Generation != 0 && (after.StoreID != before.StoreID || after.Generation != before.Generation)
	if generationChanged || (stampErr == nil && after != before) {
		if op.attempts >= MaxReadAttempts {
			return op.fail(view.ErrVersionConflict)
		}
		var zero T
		return zero, true, view.ErrVersionConflict
	}
	if stampErr != nil {
		return op.fail(stampErr)
	}
	if readErr != nil {
		return op.fail(readErr)
	}
	op.done = true
	op.result = op.clone(val)
	return val, false, nil
}

func (op *ReadOp[T]) Run(ctx context.Context) (T, error) {
	for {
		val, retry, err := op.Step(ctx)
		if !retry {
			return val, err
		}
	}
}

type budgetKey struct {
	month string
	today string
}

type readRound struct {
	store   *Store
	stamp   view.ReadStamp
	set     rules.Settings
	hasSet  bool
	budgets map[budgetKey]view.BudgetStatus
}

func runStep[T any](ctx context.Context, s *Store, step readStep, fn func() (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	v, err := fn()
	s.notifyReadStep(step)
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return v, err
}

func (r *readRound) settings(ctx context.Context) (rules.Settings, error) {
	if r.hasSet {
		return cloneSettings(r.set), nil
	}
	set, err := runStep(ctx, r.store, stepSettings, func() (rules.Settings, error) {
		return r.store.Settings(ctx)
	})
	if err != nil {
		return rules.Settings{}, err
	}
	r.set = cloneSettings(set)
	r.hasSet = true
	return set, nil
}

func cloneBudgetStatus(b view.BudgetStatus) view.BudgetStatus {
	b.ByCategory = slices.Clone(b.ByCategory)
	return b
}

func (r *readRound) budget(ctx context.Context, month, today string) (view.BudgetStatus, error) {
	set, err := r.settings(ctx)
	if err != nil {
		return view.BudgetStatus{}, err
	}
	key := budgetKey{month: month, today: today}
	if cached, ok := r.budgets[key]; ok {
		return cloneBudgetStatus(cached), nil
	}
	b, err := runStep(ctx, r.store, stepBudget, func() (view.BudgetStatus, error) {
		return r.store.BudgetStatus(ctx, month, today, set)
	})
	if err != nil {
		return view.BudgetStatus{}, err
	}
	if r.budgets == nil {
		r.budgets = map[budgetKey]view.BudgetStatus{}
	}
	r.budgets[key] = cloneBudgetStatus(b)
	return b, nil
}

func (r *readRound) readMonth(ctx context.Context, req view.MonthRequest) (view.MonthResult, error) {
	var out view.MonthResult
	set, err := r.settings(ctx)
	if err != nil {
		return out, err
	}
	home, err := runStep(ctx, r.store, stepHomeMonth, func() (view.HomeMonthData, error) {
		return r.store.HomeMonth(ctx, req.Month)
	})
	if err != nil {
		return out, err
	}
	budget, err := r.budget(ctx, req.Month, req.Today)
	if err != nil {
		return out, err
	}
	out.Stamp = r.stamp
	out.Settings = set
	out.Home = home
	out.Budget = budget
	return out, nil
}

func (s *Store) StartMonthRead(req view.MonthRequest) *ReadOp[view.MonthResult] {
	return newRoundReadOp(s, cloneMonthResult, func(ctx context.Context, r *readRound) (view.MonthResult, error) {
		return r.readMonth(ctx, req)
	})
}

func (s *Store) ReadMonth(ctx context.Context, req view.MonthRequest) (view.MonthResult, error) {
	return s.StartMonthRead(req).Run(ctx)
}

func (r *readRound) readSearch(ctx context.Context, req view.SearchRequest) (view.SearchResult, error) {
	var out view.SearchResult
	set, err := r.settings(ctx)
	if err != nil {
		return out, err
	}
	rows, err := runStep(ctx, r.store, stepSearch, func() ([]view.TransactionView, error) {
		return r.store.Search(ctx, req.Query, req.Limit)
	})
	if err != nil {
		return out, err
	}
	out.Stamp = r.stamp
	out.Query = req.Query
	out.Rows = rows
	out.Settings = set
	return out, nil
}

func (s *Store) StartSearchRead(req view.SearchRequest) *ReadOp[view.SearchResult] {
	return newRoundReadOp(s, cloneSearchResult, func(ctx context.Context, r *readRound) (view.SearchResult, error) {
		return r.readSearch(ctx, req)
	})
}

func (s *Store) ReadSearch(ctx context.Context, req view.SearchRequest) (view.SearchResult, error) {
	return s.StartSearchRead(req).Run(ctx)
}

func (r *readRound) readAccount(ctx context.Context, req view.AccountRequest) (view.AccountResult, error) {
	var out view.AccountResult
	set, err := r.settings(ctx)
	if err != nil {
		return out, err
	}
	detail, err := runStep(ctx, r.store, stepAccount, func() (view.AccountDetailData, error) {
		return r.store.AccountDetail(ctx, req.AccountID)
	})
	if err != nil {
		return out, err
	}
	out.Stamp = r.stamp
	out.Settings = set
	out.Detail = detail
	return out, nil
}

func (s *Store) StartAccountRead(req view.AccountRequest) *ReadOp[view.AccountResult] {
	return newRoundReadOp(s, cloneAccountResult, func(ctx context.Context, r *readRound) (view.AccountResult, error) {
		return r.readAccount(ctx, req)
	})
}

func (s *Store) ReadAccount(ctx context.Context, req view.AccountRequest) (view.AccountResult, error) {
	return s.StartAccountRead(req).Run(ctx)
}

func monthOf(date string) string {
	if len(date) >= len("2006-01") {
		return date[:len("2006-01")]
	}
	return date
}

func (s *Store) StartStatsRead(req view.StatsRequest) *ReadOp[view.StatsResult] {
	cloned := cloneStatsRequest(req)
	return newRoundReadOp(s, cloneStatsResult, func(ctx context.Context, r *readRound) (view.StatsResult, error) {
		return r.readStats(ctx, cloned)
	})
}

func (s *Store) ReadStats(ctx context.Context, req view.StatsRequest) (view.StatsResult, error) {
	return s.StartStatsRead(req).Run(ctx)
}

func (r *readRound) readStats(ctx context.Context, req view.StatsRequest) (view.StatsResult, error) {
	var out view.StatsResult
	set, err := r.settings(ctx)
	if err != nil {
		return out, err
	}
	out.Stamp = r.stamp
	out.Settings = set

	if req.Query != (view.StatsQuery{}) {
		if err := r.readStatsQuery(ctx, req, &out); err != nil {
			return out, err
		}
	}

	if req.Drill != nil {
		rows, err := runStep(ctx, r.store, stepStatsDrill, func() ([]view.TransactionView, error) {
			return r.store.StatsDrillDown(ctx, *req.Drill)
		})
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err != nil {
			out.DrillErr = err
		} else {
			out.DrillRows = rows
		}
	}

	if req.Query != (view.StatsQuery{}) {
		thisBudget, err := r.budget(ctx, monthOf(req.Today), req.Today)
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err != nil {
			out.ThisMonthBudgetErr = err
		} else {
			out.ThisMonthBudget = thisBudget
		}
	}

	if req.BudgetMonth != "" {
		bStatus, bErr := r.budget(ctx, req.BudgetMonth, req.Today)
		if err := ctx.Err(); err != nil {
			return out, err
		}
		spent, spentErr := runStep(ctx, r.store, stepStatsBudget, func() (view.StatsData, error) {
			return r.store.Stats(ctx, view.StatsQuery{
				Tab:    view.TabExpense,
				Period: view.PeriodMonth,
				Anchor: req.BudgetMonth,
			})
		})
		if err := ctx.Err(); err != nil {
			return out, err
		}
		out.BudgetErr = errors.Join(bErr, spentErr)
		if out.BudgetErr == nil {
			out.BudgetStatus = bStatus
			out.BudgetSpent = spent
		}
	}
	return out, nil
}

func (r *readRound) readStatsQuery(ctx context.Context, req view.StatsRequest, out *view.StatsResult) error {
	data, dataErr := runStep(ctx, r.store, stepStats, func() (view.StatsData, error) {
		return r.store.Stats(ctx, req.Query)
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	var prev *view.StatsData
	var prevErr error
	if req.Prev != nil {
		p, err := runStep(ctx, r.store, stepStatsPrev, func() (view.StatsData, error) {
			return r.store.Stats(ctx, *req.Prev)
		})
		if err := ctx.Err(); err != nil {
			return err
		}
		prevErr = err
		if err == nil {
			prev = &p
		}
	}
	first, firstErr := runStep(ctx, r.store, stepStatsFirstDate, func() (string, error) {
		return r.store.FirstTransactionDate(ctx)
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	out.StatsErr = errors.Join(dataErr, prevErr, firstErr)
	if out.StatsErr == nil {
		out.Data = data
		out.PrevData = prev
		out.FirstTransactionDate = first
	}
	return nil
}

func (s *Store) StartOverviewRead(req view.OverviewRequest) *ReadOp[view.OverviewResult] {
	cloned := cloneOverviewRequest(req)
	return newRoundReadOp(s, cloneOverviewResult, func(ctx context.Context, r *readRound) (view.OverviewResult, error) {
		return r.readOverview(ctx, cloned)
	})
}

func (s *Store) ReadOverview(ctx context.Context, req view.OverviewRequest) (view.OverviewResult, error) {
	return s.StartOverviewRead(req).Run(ctx)
}

func (r *readRound) readOverview(ctx context.Context, req view.OverviewRequest) (view.OverviewResult, error) {
	var out view.OverviewResult
	monthRes, err := r.readMonth(ctx, view.MonthRequest{Month: req.Month, Today: req.Today})
	if err != nil {
		return out, err
	}
	subUses, err := runStep(ctx, r.store, stepSubcategoryUses, func() (rules.Uses, error) {
		return r.store.SubcategoryUses(ctx)
	})
	if err != nil {
		return out, err
	}
	mtUses, err := runStep(ctx, r.store, stepMerchantTagUses, func() (rules.MerchantTagUses, error) {
		return r.store.MerchantTagUses(ctx)
	})
	if err != nil {
		return out, err
	}
	accounts, err := runStep(ctx, r.store, stepAccounts, func() (view.AccountsData, error) {
		return r.store.Accounts(ctx)
	})
	if err != nil {
		return out, err
	}
	streakInfo, err := runStep(ctx, r.store, stepStreak, func() (view.StreakInfo, error) {
		return r.store.Streak(ctx, req.Today)
	})
	if err != nil {
		return out, err
	}

	out.Stamp = r.stamp
	out.Settings = monthRes.Settings
	out.Home = monthRes.Home
	out.Budget = monthRes.Budget
	out.SubcategoryUses = subUses
	out.MerchantTagUses = mtUses
	out.Accounts = accounts
	out.Streak = streakInfo

	if req.Search != nil {
		searchRes, err := r.readSearch(ctx, *req.Search)
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err != nil {
			out.SearchErr = err
		} else {
			out.Search = &searchRes
		}
	}

	if req.AccountID != "" {
		accountRes, err := r.readAccount(ctx, view.AccountRequest{AccountID: req.AccountID})
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err != nil {
			out.AccountErr = err
		} else {
			detail := accountRes.Detail
			out.Account = &detail
		}
	}

	if req.Stats != nil {
		statsRes, err := r.readStats(ctx, *req.Stats)
		if err != nil {
			return out, err
		}
		out.Stats = &statsRes
	}

	return out, nil
}

func readStamped[T any](ctx context.Context, s *Store, step readStep, read func() (T, error)) (T, view.ReadStamp, error) {
	type stamped struct {
		val   T
		stamp view.ReadStamp
	}
	keep := func(v stamped) stamped { return v }
	out, err := newRoundReadOp(s, keep, func(ctx context.Context, r *readRound) (stamped, error) {
		val, err := runStep(ctx, s, step, read)
		return stamped{val: val, stamp: r.stamp}, err
	}).Run(ctx)
	return out.val, out.stamp, err
}

func (s *Store) ReadRecentTransactions(ctx context.Context, month string, limit int) ([]view.TransactionView, view.ReadStamp, error) {
	return readStamped(ctx, s, stepRecent, func() ([]view.TransactionView, error) { return s.RecentTransactions(ctx, month, limit) })
}

func (s *Store) ReadExportTransactions(ctx context.Context) ([]view.ExportRow, view.ReadStamp, error) {
	return readStamped(ctx, s, stepExport, func() ([]view.ExportRow, error) { return s.ExportTransactions(ctx) })
}

func (s *Store) ReadSettings(ctx context.Context) (rules.Settings, view.ReadStamp, error) {
	return readStamped(ctx, s, stepSettings, func() (rules.Settings, error) { return s.Settings(ctx) })
}

func (s *Store) ReadTransaction(ctx context.Context, id string) (view.TransactionView, view.ReadStamp, error) {
	return readStamped(ctx, s, stepTransaction, func() (view.TransactionView, error) { return s.Transaction(ctx, id) })
}

func (s *Store) ReadFilteredTransactions(ctx context.Context, f view.TxFilter) ([]view.TransactionView, view.ReadStamp, error) {
	return readStamped(ctx, s, stepFiltered, func() ([]view.TransactionView, error) { return s.FilteredTransactions(ctx, f) })
}

func (s *Store) ReadAccounts(ctx context.Context) (view.AccountsData, view.ReadStamp, error) {
	return readStamped(ctx, s, stepAccounts, func() (view.AccountsData, error) { return s.Accounts(ctx) })
}

func (s *Store) ReadCalendarMonth(ctx context.Context, month string) (view.CalendarMonthData, view.ReadStamp, error) {
	return readStamped(ctx, s, stepCalendar, func() (view.CalendarMonthData, error) { return s.CalendarMonth(ctx, month) })
}

func (s *Store) ReadBudgetStatus(ctx context.Context, month, today string) (view.BudgetStatus, view.ReadStamp, error) {
	return readStamped(ctx, s, stepBudget, func() (view.BudgetStatus, error) {
		set, err := s.Settings(ctx)
		if err != nil {
			return view.BudgetStatus{}, err
		}
		return s.BudgetStatus(ctx, month, today, set)
	})
}

func (s *Store) ReadRecurring(ctx context.Context) ([]rules.RecurringRule, view.ReadStamp, error) {
	return readStamped(ctx, s, stepRecurring, func() ([]rules.RecurringRule, error) { return s.RecurringList(ctx) })
}

func (s *Store) ReadPrefill(ctx context.Context, subcategoryID string) (view.PrefillResult, error) {
	out, stamp, err := readStamped(ctx, s, stepPrefill, func() (view.PrefillResult, error) { return s.prefill(ctx, subcategoryID) })
	out.Stamp = stamp
	return out, err
}

func (s *Store) prefill(ctx context.Context, subcategoryID string) (view.PrefillResult, error) {
	var out view.PrefillResult
	var err error
	if out.Settings, err = s.Settings(ctx); err != nil {
		return out, err
	}
	if out.SubcategoryUses, err = s.SubcategoryUses(ctx); err != nil {
		return out, err
	}
	if out.MerchantTagUses, err = s.MerchantTagUses(ctx); err != nil {
		return out, err
	}
	if subcategoryID == "" {
		return out, nil
	}
	usage, err := s.ItemUsage(ctx, subcategoryID)
	if err != nil {
		return out, err
	}
	out.ItemUsage = &usage
	return out, nil
}

func (s *Store) ReadStatsDrill(ctx context.Context, f view.StatsDrillFilter) ([]view.TransactionView, view.ReadStamp, error) {
	return readStamped(ctx, s, stepStatsDrill, func() ([]view.TransactionView, error) { return s.StatsDrillDown(ctx, f) })
}

func (s *Store) ReadCountBookBalance(ctx context.Context, accountID, date, txID string) (int64, view.ReadStamp, error) {
	return readStamped(ctx, s, stepCountBook, func() (int64, error) { return s.CountBookBalance(ctx, accountID, date, txID) })
}

func (s *Store) ReadAccountBalanceAt(ctx context.Context, accountID, date, excludeTxID string) (int64, view.ReadStamp, error) {
	return readStamped(ctx, s, stepAccountBalance, func() (int64, error) { return s.AccountBalanceAt(ctx, accountID, date, excludeTxID) })
}

func (s *Store) ReadPendingRateKeys(ctx context.Context) (map[view.PendingRateKey][]string, view.ReadStamp, error) {
	return readStamped(ctx, s, stepPendingRates, func() (map[view.PendingRateKey][]string, error) { return s.PendingRateKeys(ctx) })
}
