package main

import (
	"context"
	"errors"
	"sync"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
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

type overviewOrder struct {
	screen.ReadOrder
	mu      sync.Mutex
	needSeq screen.ReadSeq
}

func (o *overviewOrder) nextRequired() screen.ReadSeq {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.needSeq = o.Next()
	return o.needSeq
}

func (o *overviewOrder) claimRequired(mark screen.ReadMark) (screen.ReadSeq, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	seq, ok := o.Claim(mark)
	if !ok {
		o.needSeq = o.Current()
		return 0, false
	}
	o.needSeq = seq
	return seq, true
}

func (o *overviewOrder) settle(seq screen.ReadSeq) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.needSeq != 0 && seq >= o.needSeq {
		o.needSeq = 0
	}
}

func (o *overviewOrder) needsCompletion() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.needSeq != 0
}

func orderStale(o *screen.ReadOrder, want screen.ReadSeq) func() bool {
	return func() bool { return !o.IsCurrent(want) }
}

type retryTurn struct {
	turn uint64
	busy *ui.Signal[bool]
}

func newRetryTurn() retryTurn { return retryTurn{busy: ui.NewSignal(false)} }

func (r *retryTurn) begin() func() {
	r.turn++
	turn := r.turn
	r.busy.Set(true)
	return func() {
		if r.turn == turn {
			r.busy.Set(false)
		}
	}
}

func (r *retryTurn) supersede() {
	r.turn++
	r.busy.Set(false)
}

type readStep[T any] interface {
	Step(ctx context.Context) (T, bool, error)
}

type readPlan[T any] struct {
	start        func(b *backend) readStep[T]
	staleDB      func() bool
	staleUI      func() bool
	lateResult   bool
	staleRetry   func() bool
	onStaleRetry func() bool
	apply        func(val T, err error)
	done         func()
}

func scheduleRead[T any](a *app, plan readPlan[T]) {
	stepRead(a, nil, false, plan)
}

type featureRead[T any] struct {
	order  *screen.ReadOrder
	seq    screen.ReadSeq
	wanted func() bool
	start  func(b *backend) readStep[T]
	failed func(err error)
	apply  func(val T) screen.ReadOutcome
	again  func()
	done   func()
}

func scheduleFeatureRead[T any](a *app, r featureRead[T]) {
	stale := orderStale(r.order, r.seq)
	continued := false
	scheduleRead(a, readPlan[T]{
		start:      r.start,
		staleDB:    stale,
		staleUI:    func() bool { return stale() || !r.wanted() },
		lateResult: true,
		apply: func(val T, err error) {
			if err != nil {
				r.failed(err)
			} else if r.apply(val) == screen.ReadAgain {
				continued = true
				r.again()
			}
		},
		done: func() {
			r.order.Finish(r.seq)
			if !continued {
				callDone(r.done)
			}
		},
	})
}

func finishReadStep[T any](a *app, op readStep[T], val T, retry bool, err error, plan readPlan[T]) {
	stale := plan.staleUI != nil && plan.staleUI()
	if op == nil || stale && (retry || err != nil || !plan.lateResult) {
		callDone(plan.done)
		return
	}
	if retry {
		if plan.staleRetry != nil && plan.staleRetry() {
			if plan.onStaleRetry != nil && plan.onStaleRetry() {
				return
			}
			callDone(plan.done)
			a.readBehind()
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
			if abortedRetry {
				a.readBehind()
			}
			return
		}
		finishReadStep(a, op, val, retry, err, plan)
	}, plan.done)
}
