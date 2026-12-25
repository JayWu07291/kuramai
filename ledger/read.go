package ledger

import (
	"context"

	"github.com/JayWu07291/kuramai/ledger/view"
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
	if err := ctx.Err(); err != nil {
		return out, err
	}
	set, err := s.Settings(ctx)
	s.notifyReadStep("settings")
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
	budget, err := s.BudgetStatus(ctx, req.Month, req.Today, set)
	s.notifyReadStep("budget")
	if err != nil {
		return out, err
	}
	out.Settings = set
	out.Home = home
	out.Budget = budget
	return out, nil
}
