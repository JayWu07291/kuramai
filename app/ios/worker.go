package main

import (
	"context"
	"sync"
	"time"
)

type runner interface {
	doDB(work func(ctx context.Context), then func())
	doNet(work func(ctx context.Context), then func())
	waitUser(work func(ctx context.Context), then func())
	after(d time.Duration, fn func()) (cancel func())
}

const jobTimeout = 60 * time.Second

func runJob(post func(func()), work func(ctx context.Context), then func()) {
	ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
	defer cancel()
	work(ctx)
	post(then)
}

type dbWorker struct {
	mu     sync.Mutex
	wake   *sync.Cond
	jobs   []func()
	closed bool
	done   chan struct{}
	post   func(func())
}

func newDBWorker(post func(func())) *dbWorker {
	w := &dbWorker{done: make(chan struct{}), post: post}
	w.wake = sync.NewCond(&w.mu)
	go w.loop()
	return w
}

func (w *dbWorker) loop() {
	defer close(w.done)
	for {
		w.mu.Lock()
		for len(w.jobs) == 0 && !w.closed {
			w.wake.Wait()
		}
		if len(w.jobs) == 0 && w.closed {
			w.mu.Unlock()
			return
		}
		job := w.jobs[0]
		w.jobs = w.jobs[1:]
		w.mu.Unlock()
		job()
	}
}

func (w *dbWorker) do(work func(ctx context.Context), then func()) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.jobs = append(w.jobs, func() { runJob(w.post, work, then) })
	w.mu.Unlock()
	w.wake.Signal()
}

func (w *dbWorker) close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.mu.Unlock()
	w.wake.Broadcast()
	<-w.done
}

const maxNetWorkers = 4

type netWorker struct {
	mu     sync.Mutex
	limit  int
	active int
	jobs   []func()
	closed bool
	wg     sync.WaitGroup
	post   func(func())
}

func newNetWorker(post func(func())) *netWorker {
	return &netWorker{limit: maxNetWorkers, post: post}
}

func (w *netWorker) loop() {
	defer w.wg.Done()
	for {
		w.mu.Lock()
		if len(w.jobs) == 0 {
			w.active--
			w.mu.Unlock()
			return
		}
		job := w.jobs[0]
		w.jobs[0] = nil
		w.jobs = w.jobs[1:]
		if len(w.jobs) == 0 {
			w.jobs = nil
		}
		w.mu.Unlock()
		job()
	}
}

func (w *netWorker) do(work func(ctx context.Context), then func()) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.jobs = append(w.jobs, func() { runJob(w.post, work, then) })
	if w.active < w.limit {
		w.active++
		w.wg.Add(1)
		go w.loop()
	}
	w.mu.Unlock()
}

func (w *netWorker) close() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	w.wg.Wait()
}

type liveRunner struct {
	db   *dbWorker
	net  *netWorker
	post func(func())
}

func newLiveRunner(post func(func())) *liveRunner {
	return &liveRunner{
		db:   newDBWorker(post),
		net:  newNetWorker(post),
		post: post,
	}
}

func (r *liveRunner) doDB(work func(ctx context.Context), then func()) {
	r.db.do(work, then)
}

func (r *liveRunner) doNet(work func(ctx context.Context), then func()) {
	r.net.do(work, then)
}

func (r *liveRunner) waitUser(work func(ctx context.Context), then func()) {
	go func() {
		work(context.Background())
		r.post(then)
	}()
}

func (r *liveRunner) after(d time.Duration, fn func()) func() {
	t := time.AfterFunc(d, func() { r.post(fn) })
	return func() { t.Stop() }
}

func (r *liveRunner) close() {
	r.db.close()
	r.net.close()
}
