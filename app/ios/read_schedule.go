package main

import "context"

type readStepper[T any] interface {
	Step(ctx context.Context) (T, bool, error)
}

func scheduleRead[T any](a *app, start func(b *backend) readStepper[T], stale func() bool, apply func(val T, err error), done func()) {
	var op readStepper[T]
	var val T
	var retry bool
	var err error
	a.ioDBDone(func(ctx context.Context, b *backend) {
		op = start(b)
		if op == nil {
			return
		}
		val, retry, err = op.Step(ctx)
	}, func() {
		if op == nil || (stale != nil && stale()) {
			callDone(done)
			return
		}
		if retry {
			continueRead(a, op, stale, apply, done)
			return
		}
		apply(val, err)
		callDone(done)
	}, done)
}

func continueRead[T any](a *app, op readStepper[T], stale func() bool, apply func(val T, err error), done func()) {
	if op == nil || (stale != nil && stale()) {
		callDone(done)
		return
	}
	var val T
	var retry bool
	var err error
	a.ioDBDone(func(ctx context.Context, _ *backend) {
		val, retry, err = op.Step(ctx)
	}, func() {
		if stale != nil && stale() {
			callDone(done)
			return
		}
		if retry {
			continueRead(a, op, stale, apply, done)
			return
		}
		apply(val, err)
		callDone(done)
	}, done)
}
