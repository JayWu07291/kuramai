package main

import (
	"context"
	"errors"
)

type readStep[T any] interface {
	Step(ctx context.Context) (T, bool, error)
}

type readPlan[T any] struct {
	start   func(b *backend) readStep[T]
	staleDB func() bool
	staleUI func() bool
	apply   func(val T, err error)
	done    func()
}

func scheduleRead[T any](a *app, plan readPlan[T]) {
	stepRead(a, nil, plan)
}

func continueRead[T any](a *app, op readStep[T], plan readPlan[T]) {
	if op == nil || (plan.staleUI != nil && plan.staleUI()) {
		callDone(plan.done)
		return
	}
	stepRead(a, op, plan)
}

func stepRead[T any](a *app, op readStep[T], plan readPlan[T]) {
	var val T
	var retry bool
	var err error
	skipped := false
	a.ioDBDone(func(ctx context.Context, b *backend) {
		if plan.staleDB != nil && plan.staleDB() {
			skipped = true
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
		if skipped || op == nil || (plan.staleUI != nil && plan.staleUI()) {
			callDone(plan.done)
			return
		}
		if retry {
			stepRead(a, op, plan)
			return
		}
		if errors.Is(err, context.Canceled) {
			callDone(plan.done)
			return
		}
		plan.apply(val, err)
		callDone(plan.done)
	}, plan.done)
}
