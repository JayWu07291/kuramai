package ledger

import (
	"context"
	"errors"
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
)

type ReadOp[T any] struct {
	mu       sync.Mutex
	store    *Store
	run      func(ctx context.Context, r *readRound) (T, error)
	attempts int
	done     bool
	result   T
	finalErr error
}

func newRoundReadOp[T any](store *Store, run func(ctx context.Context, r *readRound) (T, error)) *ReadOp[T] {
	return &ReadOp[T]{store: store, run: run}
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneStatsRequest(req view.StatsRequest) view.StatsRequest {
	req.Prev = clonePtr(req.Prev)
	req.Drill = clonePtr(req.Drill)
	return req
}

func cloneOverviewRequest(req view.OverviewRequest) view.OverviewRequest {
	req.Search = clonePtr(req.Search)
	if req.Stats != nil {
		cloned := cloneStatsRequest(*req.Stats)
		req.Stats = &cloned
	}
	return req
}

func (s *Store) stamp(ctx context.Context) (view.ReadStamp, error) {
	if err := ctx.Err(); err != nil {
		return view.ReadStamp{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.conn()
	if err != nil {
		return view.ReadStamp{}, err
	}
	v, err := scalar(ctx, db, ledgerVersionSQL)
	if err != nil {
		return view.ReadStamp{}, err
	}
	return view.ReadStamp{StoreID: s.id, Generation: s.generation, Version: integer(v)}, nil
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
		return op.result, false, op.finalErr
	}
	if err := ctx.Err(); err != nil {
		return op.fail(err)
	}
	before, err := op.store.stamp(ctx)
	if err != nil {
		return op.fail(err)
	}
	op.attempts++
	val, readErr := op.run(ctx, &readRound{store: op.store, stamp: before})
	if err := ctx.Err(); err != nil {
		return op.fail(err)
	}
	after, stampErr := op.store.stamp(ctx)
	if err := ctx.Err(); err != nil {
		return op.fail(err)
	}
	if stampErr == nil && after != before {
		if op.attempts >= MaxReadAttempts {
			return op.fail(view.ErrVersionConflict)
		}
		var zero T
		return zero, true, view.ErrVersionConflict
	}
	if stampErr != nil {
		if readErr != nil {
			return op.fail(readErr)
		}
		return op.fail(stampErr)
	}
	if readErr != nil {
		return op.fail(readErr)
	}
	op.done = true
	op.result = val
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
		return r.set, nil
	}
	set, err := runStep(ctx, r.store, stepSettings, func() (rules.Settings, error) {
		return r.store.Settings(ctx)
	})
	if err != nil {
		return rules.Settings{}, err
	}
	r.set = set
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
	return newRoundReadOp(s, func(ctx context.Context, r *readRound) (view.MonthResult, error) {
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
	return newRoundReadOp(s, func(ctx context.Context, r *readRound) (view.SearchResult, error) {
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
	return newRoundReadOp(s, func(ctx context.Context, r *readRound) (view.AccountResult, error) {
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
	return newRoundReadOp(s, func(ctx context.Context, r *readRound) (view.StatsResult, error) {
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

	data, dataErr := runStep(ctx, r.store, stepStats, func() (view.StatsData, error) {
		return r.store.Stats(ctx, req.Query)
	})
	if err := ctx.Err(); err != nil {
		return out, err
	}
	var prev *view.StatsData
	var prevErr error
	if req.Prev != nil {
		p, err := runStep(ctx, r.store, stepStatsPrev, func() (view.StatsData, error) {
			return r.store.Stats(ctx, *req.Prev)
		})
		if err := ctx.Err(); err != nil {
			return out, err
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
		return out, err
	}
	out.StatsErr = errors.Join(dataErr, prevErr, firstErr)
	if out.StatsErr == nil {
		out.Data = data
		out.PrevData = prev
		out.FirstTransactionDate = first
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

	thisBudget, err := r.budget(ctx, monthOf(req.Today), req.Today)
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if err != nil {
		out.ThisMonthBudgetErr = err
	} else {
		out.ThisMonthBudget = thisBudget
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

func (s *Store) StartOverviewRead(req view.OverviewRequest) *ReadOp[view.OverviewResult] {
	cloned := cloneOverviewRequest(req)
	return newRoundReadOp(s, func(ctx context.Context, r *readRound) (view.OverviewResult, error) {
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
