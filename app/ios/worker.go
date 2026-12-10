package main

import (
	"context"
	"sync"
	"time"
)

type runner interface {
	do(work func(ctx context.Context), then func())
	after(d time.Duration, fn func()) (cancel func())
}

const jobTimeout = 60 * time.Second

type liveRunner struct {
	mu   sync.Mutex
	wake *sync.Cond
	jobs []func()
	post func(func())
}

func newLiveRunner(post func(func())) *liveRunner {
	r := &liveRunner{post: post}
	r.wake = sync.NewCond(&r.mu)
	go r.loop()
	return r
}

func (r *liveRunner) loop() {
	for {
		r.mu.Lock()
		for len(r.jobs) == 0 {
			r.wake.Wait()
		}
		job := r.jobs[0]
		r.jobs = r.jobs[1:]
		r.mu.Unlock()
		job()
	}
}

func (r *liveRunner) do(work func(ctx context.Context), then func()) {
	r.mu.Lock()
	r.jobs = append(r.jobs, func() {
		ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
		defer cancel()
		work(ctx)
		r.post(then)
	})
	r.mu.Unlock()
	r.wake.Signal()
}

func (r *liveRunner) after(d time.Duration, fn func()) func() {
	t := time.AfterFunc(d, func() { r.post(fn) })
	return func() { t.Stop() }
}
