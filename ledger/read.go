package ledger

import (
	"context"
	"errors"
	"slices"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

const MaxReadAttempts = 4

type ReadOp[T any] struct {
	store    *Store
	run      func(ctx context.Context) (T, error)
	setStamp func(*T, view.ReadStamp)
	attempts int
	done     bool
	result   T
	finalErr error
}

func newReadOp[T any](store *Store, run func(ctx context.Context) (T, error), setStamp func(*T, view.ReadStamp)) *ReadOp[T] {
	return &ReadOp[T]{store: store, run: run, setStamp: setStamp}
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

func (s *Store) notifyReadStep(step string) {
	if s.afterReadStep != nil {
		s.afterReadStep(step)
	}
}

func (op *ReadOp[T]) Step(ctx context.Context) (T, bool, error) {
	var zero T
	if op.done {
		return op.result, false, op.finalErr
	}
	if err := ctx.Err(); err != nil {
		op.done = true
		op.finalErr = err
		return zero, false, err
	}
	before, err := op.store.stamp(ctx)
	if err != nil {
		op.done = true
		op.finalErr = err
		return zero, false, err
	}
	op.attempts++
	val, readErr := op.run(ctx)
	if err := ctx.Err(); err != nil {
		op.done = true
		op.finalErr = err
		return zero, false, err
	}
	after, stampErr := op.store.stamp(ctx)
	if err := ctx.Err(); err != nil {
		op.done = true
		op.finalErr = err
		return zero, false, err
	}
	if stampErr == nil && after != before {
		if op.attempts >= MaxReadAttempts {
			op.done = true
			op.finalErr = view.ErrVersionConflict
			return zero, false, view.ErrVersionConflict
		}
		return zero, true, view.ErrVersionConflict
	}
	op.done = true
	if stampErr != nil {
		if readErr != nil {
			op.finalErr = readErr
			return zero, false, readErr
		}
		op.finalErr = stampErr
		return zero, false, stampErr
	}
	if readErr != nil {
		op.finalErr = readErr
		return zero, false, readErr
	}
	if op.setStamp != nil {
		op.setStamp(&val, after)
	}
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
	set     rules.Settings
	hasSet  bool
	budgets map[budgetKey]view.BudgetStatus
}

func (r *readRound) settings(ctx context.Context) (rules.Settings, error) {
	if r.hasSet {
		return r.set, nil
	}
	if err := ctx.Err(); err != nil {
		return rules.Settings{}, err
	}
	set, err := r.store.Settings(ctx)
	r.store.notifyReadStep("settings")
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
	if err := ctx.Err(); err != nil {
		return view.BudgetStatus{}, err
	}
	b, err := r.store.BudgetStatus(ctx, month, today, set)
	r.store.notifyReadStep("budget")
	if err != nil {
		return view.BudgetStatus{}, err
	}
	if r.budgets == nil {
		r.budgets = map[budgetKey]view.BudgetStatus{}
	}
	r.budgets[key] = cloneBudgetStatus(b)
	return b, nil
}

func (s *Store) StartMonthRead(req view.MonthRequest) *ReadOp[view.MonthResult] {
	return newReadOp(s, func(ctx context.Context) (view.MonthResult, error) {
		return s.readMonthRound(ctx, req)
	}, func(res *view.MonthResult, stamp view.ReadStamp) {
		res.Stamp = stamp
	})
}

func (s *Store) ReadMonth(ctx context.Context, req view.MonthRequest) (view.MonthResult, error) {
	return s.StartMonthRead(req).Run(ctx)
}

func (s *Store) readMonthRound(ctx context.Context, req view.MonthRequest) (view.MonthResult, error) {
	var out view.MonthResult
	r := &readRound{store: s}
	set, err := r.settings(ctx)
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	home, err := s.HomeMonth(ctx, req.Month)
	s.notifyReadStep("home_month")
	if err != nil {
		return out, err
	}
	budget, err := r.budget(ctx, req.Month, req.Today)
	if err != nil {
		return out, err
	}
	out.Settings = set
	out.Home = home
	out.Budget = budget
	return out, nil
}

func (s *Store) StartSearchRead(req view.SearchRequest) *ReadOp[view.SearchResult] {
	return newReadOp(s, func(ctx context.Context) (view.SearchResult, error) {
		return s.readSearchRound(ctx, req)
	}, func(res *view.SearchResult, stamp view.ReadStamp) {
		res.Stamp = stamp
	})
}

func (s *Store) ReadSearch(ctx context.Context, req view.SearchRequest) (view.SearchResult, error) {
	return s.StartSearchRead(req).Run(ctx)
}

func (s *Store) readSearchRound(ctx context.Context, req view.SearchRequest) (view.SearchResult, error) {
	var out view.SearchResult
	r := &readRound{store: s}
	set, err := r.settings(ctx)
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	rows, err := s.Search(ctx, req.Query, req.Limit)
	s.notifyReadStep("search")
	if err != nil {
		return out, err
	}
	out.Query = req.Query
	out.Rows = rows
	out.Settings = set
	return out, nil
}

func (s *Store) StartAccountRead(req view.AccountRequest) *ReadOp[view.AccountResult] {
	return newReadOp(s, func(ctx context.Context) (view.AccountResult, error) {
		return s.readAccountRound(ctx, req)
	}, func(res *view.AccountResult, stamp view.ReadStamp) {
		res.Stamp = stamp
	})
}

func (s *Store) ReadAccount(ctx context.Context, req view.AccountRequest) (view.AccountResult, error) {
	return s.StartAccountRead(req).Run(ctx)
}

func (s *Store) readAccountRound(ctx context.Context, req view.AccountRequest) (view.AccountResult, error) {
	var out view.AccountResult
	r := &readRound{store: s}
	set, err := r.settings(ctx)
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	detail, err := s.AccountDetail(ctx, req.AccountID)
	s.notifyReadStep("account_detail")
	if err != nil {
		return out, err
	}
	out.Settings = set
	out.Detail = detail
	return out, nil
}

func monthOf(date string) string {
	if len(date) >= len("2006-01") {
		return date[:len("2006-01")]
	}
	return date
}

func (s *Store) StartStatsRead(req view.StatsRequest) *ReadOp[view.StatsResult] {
	return newReadOp(s, func(ctx context.Context) (view.StatsResult, error) {
		r := &readRound{store: s}
		return r.readStats(ctx, req)
	}, func(res *view.StatsResult, stamp view.ReadStamp) {
		res.Stamp = stamp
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
	out.Settings = set

	if err := ctx.Err(); err != nil {
		return out, err
	}
	data, dataErr := r.store.Stats(ctx, req.Query)
	r.store.notifyReadStep("stats")
	if err := ctx.Err(); err != nil {
		return out, err
	}
	var prev *view.StatsData
	var prevErr error
	if req.Prev != nil {
		p, err := r.store.Stats(ctx, *req.Prev)
		r.store.notifyReadStep("stats_prev")
		if err := ctx.Err(); err != nil {
			return out, err
		}
		prevErr = err
		if err == nil {
			prev = &p
		}
	}
	first, firstErr := r.store.FirstTransactionDate(ctx)
	r.store.notifyReadStep("first_tx_date")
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
		rows, err := r.store.StatsDrillDown(ctx, *req.Drill)
		r.store.notifyReadStep("stats_drill")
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
		spent, spentErr := r.store.Stats(ctx, view.StatsQuery{
			Tab:    view.TabExpense,
			Period: view.PeriodMonth,
			Anchor: req.BudgetMonth,
		})
		r.store.notifyReadStep("budget_spent")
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
	return newReadOp(s, func(ctx context.Context) (view.OverviewResult, error) {
		return s.readOverviewRound(ctx, req)
	}, func(res *view.OverviewResult, stamp view.ReadStamp) {
		res.Stamp = stamp
		if res.Search != nil {
			res.Search.Stamp = stamp
		}
		if res.Stats != nil {
			res.Stats.Stamp = stamp
		}
	})
}

func (s *Store) ReadOverview(ctx context.Context, req view.OverviewRequest) (view.OverviewResult, error) {
	return s.StartOverviewRead(req).Run(ctx)
}

func (s *Store) readOverviewRound(ctx context.Context, req view.OverviewRequest) (view.OverviewResult, error) {
	var out view.OverviewResult
	r := &readRound{store: s}
	set, err := r.settings(ctx)
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	subUses, err := s.SubcategoryUses(ctx)
	s.notifyReadStep("subcategory_uses")
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	mtUses, err := s.MerchantTagUses(ctx)
	s.notifyReadStep("merchant_tag_uses")
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	home, err := s.HomeMonth(ctx, req.Month)
	s.notifyReadStep("home_month")
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	accounts, err := s.Accounts(ctx)
	s.notifyReadStep("accounts")
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	streakInfo, err := s.Streak(ctx, req.Today)
	s.notifyReadStep("streak")
	if err != nil {
		return out, err
	}
	budget, err := r.budget(ctx, req.Month, req.Today)
	if err != nil {
		return out, err
	}

	out.Settings = set
	out.SubcategoryUses = subUses
	out.MerchantTagUses = mtUses
	out.Home = home
	out.Accounts = accounts
	out.Streak = streakInfo
	out.Budget = budget

	if req.SearchQuery != "" {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		rows, err := s.Search(ctx, req.SearchQuery, req.SearchLimit)
		s.notifyReadStep("search")
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err != nil {
			out.SearchErr = err
		} else {
			out.Search = &view.SearchResult{
				Query:    req.SearchQuery,
				Rows:     rows,
				Settings: set,
			}
		}
	}

	if req.AccountID != "" {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		detail, err := s.AccountDetail(ctx, req.AccountID)
		s.notifyReadStep("account_detail")
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err != nil {
			out.AccountErr = err
		} else {
			out.Account = &detail
		}
	}

	if req.Stats != nil {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		statsRes, err := r.readStats(ctx, *req.Stats)
		if err != nil {
			return out, err
		}
		out.Stats = &statsRes
	}

	return out, nil
}
