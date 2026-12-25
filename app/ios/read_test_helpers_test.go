package main

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type scriptedStep[T any] struct {
	real  readStep[T]
	steps int
	on    func(ctx context.Context, n int, real readStep[T]) (T, bool, error)
}

func (s *scriptedStep[T]) Step(ctx context.Context) (T, bool, error) {
	s.steps++
	return s.on(ctx, s.steps, s.real)
}

func scriptedConflict[T any](real readStep[T], retryCount int, terminalErr error, total *int, onStep func(step int)) readStep[T] {
	return &scriptedStep[T]{
		real: real,
		on: func(ctx context.Context, n int, real readStep[T]) (T, bool, error) {
			var zero T
			if total != nil {
				*total++
			}
			if onStep != nil {
				onStep(n)
			}
			if n <= retryCount {
				return zero, true, view.ErrVersionConflict
			}
			if terminalErr != nil {
				return zero, false, terminalErr
			}
			return real.Step(ctx)
		},
	}
}

func recordConflictStep(events *[]string) func(step int) {
	return func(step int) {
		*events = append(*events, fmt.Sprintf("step-%d", step))
	}
}

func assertQueuedWriteRunsBeforeRetry(t *testing.T, events []string, steps int) {
	t.Helper()
	want := []string{"step-1", "write", "step-2"}
	if !slices.Equal(events, want) {
		t.Fatalf("執行順序 = %v，要 %v", events, want)
	}
	if steps != 2 {
		t.Fatalf("衝突重試後應執行 2 步，實際 %d 步", steps)
	}
}

func errorStep[T any](err error, total *int) readStep[T] {
	return &scriptedStep[T]{
		on: func(_ context.Context, _ int, _ readStep[T]) (T, bool, error) {
			var zero T
			if total != nil {
				*total++
			}
			return zero, false, err
		},
	}
}

type ctxDBRunner struct {
	*testRunner
	ctx func() context.Context
}

func (r *ctxDBRunner) doDB(work func(ctx context.Context), then func()) {
	r.jobs = append(r.jobs, testJob{net: false, run: func() {
		work(r.ctx())
		then()
	}})
}

func enqueueDBCommit(t *testing.T, a *app, events *[]string, label string, changes ...rules.Change) {
	t.Helper()
	a.ioDB(func(ctx context.Context, b *backend) {
		if events != nil {
			*events = append(*events, label)
		}
		if _, err := b.store.Commit(ctx, changes, noon(), rules.Rates{}); err != nil {
			t.Errorf("寫入失敗：%v", err)
		}
	}, func() {})
}
