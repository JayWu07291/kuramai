package main

import (
	"context"
	"time"
)

type runner interface {
	do(work func(ctx context.Context), then func())
	after(d time.Duration, fn func()) (cancel func())
}

const jobTimeout = 60 * time.Second

type liveRunner struct {
	jobs chan func()
	post func(func())
}

func newLiveRunner(post func(func())) *liveRunner {
	r := &liveRunner{jobs: make(chan func(), 64), post: post}
	go func() {
		for job := range r.jobs {
			job()
		}
	}()
	return r
}

func (r *liveRunner) do(work func(ctx context.Context), then func()) {
	r.jobs <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
		defer cancel()
		work(ctx)
		r.post(then)
	}
}

func (r *liveRunner) after(d time.Duration, fn func()) func() {
	t := time.AfterFunc(d, func() { r.post(fn) })
	return func() { t.Stop() }
}
