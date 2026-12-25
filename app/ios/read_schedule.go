package main

import (
	"context"
	"errors"
	"sync"

	"github.com/JayWu07291/kuramai/ledger/view"
)

type readHooks struct {
	overview func(view.OverviewRequest, readStep[view.OverviewResult]) readStep[view.OverviewResult]
	month    func(view.MonthRequest, readStep[view.MonthResult]) readStep[view.MonthResult]
	stats    func(view.StatsRequest, readStep[view.StatsResult]) readStep[view.StatsResult]
	search   func(view.SearchRequest, readStep[view.SearchResult]) readStep[view.SearchResult]
	account  func(view.AccountRequest, readStep[view.AccountResult]) readStep[view.AccountResult]
}

func wrapReadOp[Req, Res any](req Req, op readStep[Res], hook func(Req, readStep[Res]) readStep[Res]) readStep[Res] {
	if hook != nil {
		return hook(req, op)
	}
	return op
}

type readOrder struct {
	mu      sync.Mutex
	current uint64
	reloads uint64
	needSeq uint64
}

func (o *readOrder) nextReload() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reloads++
	o.current++
	return o.current
}

func (o *readOrder) nextRequiredReload() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reloads++
	o.current++
	o.needSeq = o.current
	return o.current
}

func (o *readOrder) reloadMark() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.reloads
}

func (o *readOrder) currentSeq() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.current
}

func (o *readOrder) claimAfterWrite(mark uint64) (uint64, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.reloads != mark {
		return 0, false
	}
	o.current++
	return o.current, true
}

func (o *readOrder) claimRequiredAfterWrite(mark uint64) (uint64, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.reloads != mark {
		o.needSeq = o.current
		return 0, false
	}
	o.current++
	o.needSeq = o.current
	return o.current, true
}

func (o *readOrder) settle(seq uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.needSeq != 0 && seq >= o.needSeq {
		o.needSeq = 0
	}
}

func (o *readOrder) needsCompletion() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.needSeq != 0
}

func (o *readOrder) claimOverview(mark uint64) bool {
	_, ok := o.claimAfterWrite(mark)
	return ok
}

func (o *readOrder) isCurrent(seq uint64) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.current == seq
}

func orderStale(o *readOrder, want uint64) func() bool {
	return func() bool { return !o.isCurrent(want) }
}

func orderStaleUI(o *readOrder, want uint64, same func() bool) func() bool {
	return func() bool { return !o.isCurrent(want) || !same() }
}

type readStep[T any] interface {
	Step(ctx context.Context) (T, bool, error)
}

type readPlan[T any] struct {
	start        func(b *backend) readStep[T]
	staleDB      func() bool
	staleUI      func() bool
	staleRetry   func() bool
	onStaleRetry func() bool
	apply        func(val T, err error)
	done         func()
}

func scheduleRead[T any](a *app, plan readPlan[T]) {
	stepRead(a, nil, false, plan)
}

func finishReadStep[T any](a *app, op readStep[T], val T, retry bool, err error, plan readPlan[T]) {
	if op == nil || (plan.staleUI != nil && plan.staleUI()) {
		callDone(plan.done)
		return
	}
	if retry {
		if plan.staleRetry != nil && plan.staleRetry() {
			if plan.onStaleRetry != nil && plan.onStaleRetry() {
				return
			}
			callDone(plan.done)
			return
		}
		stepRead(a, op, true, plan)
		return
	}
	if errors.Is(err, context.Canceled) {
		callDone(plan.done)
		return
	}
	plan.apply(val, err)
	callDone(plan.done)
	a.readBehind()
}

func stepRead[T any](a *app, op readStep[T], isRetry bool, plan readPlan[T]) {
	var val T
	var retry bool
	var err error
	skipped := false
	abortedRetry := false
	a.ioDBDone(func(ctx context.Context, b *backend) {
		if plan.staleDB != nil && plan.staleDB() {
			skipped = true
			return
		}
		if isRetry && plan.staleRetry != nil && plan.staleRetry() {
			skipped = true
			abortedRetry = true
			return
		}
		if op == nil {
			if plan.start == nil {
				skipped = true
				return
			}
			op = plan.start(b)
			if op == nil {
				skipped = true
				return
			}
		}
		val, retry, err = op.Step(ctx)
	}, func() {
		if skipped {
			if abortedRetry && plan.onStaleRetry != nil && (plan.staleUI == nil || !plan.staleUI()) && plan.onStaleRetry() {
				return
			}
			callDone(plan.done)
			return
		}
		finishReadStep(a, op, val, retry, err, plan)
	}, plan.done)
}
