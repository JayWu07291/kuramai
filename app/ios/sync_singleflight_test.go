package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

func waitMainEvent(t *testing.T, postCh <-chan func(), ev <-chan int32, label string) int32 {
	t.Helper()
	n, ok := pumpFor(postCh, 3*time.Second, ev)
	if !ok {
		t.Fatalf("等待 %s 逾時", label)
	}
	return n
}

func updateAtomicMax(target *atomic.Int32, cur int32) {
	for {
		prev := target.Load()
		if cur <= prev || target.CompareAndSwap(prev, cur) {
			return
		}
	}
}

func testMainLoop(t *testing.T) (post func(func()), postCh <-chan func(), waitUntil func(timeout time.Duration, label string, cond func() bool)) {
	t.Helper()
	ch := make(chan func(), 128)
	post = func(fn func()) {
		if fn != nil {
			ch <- fn
		}
	}
	waitUntil = func(timeout time.Duration, label string, cond func() bool) {
		t.Helper()
		deadline := time.After(timeout)
		for !cond() {
			select {
			case fn := <-ch:
				fn()
			case <-deadline:
				t.Fatalf("等待 %s 逾時", label)
			}
		}
	}
	return post, ch, waitUntil
}

func pumpFor(postCh <-chan func(), d time.Duration, ev <-chan int32) (int32, bool) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case n := <-ev:
			return n, true
		case fn := <-postCh:
			fn()
		case <-timer.C:
			return 0, false
		}
	}
}

type blockedSyncHarness struct {
	a           *app
	tt          *appTester
	postCh      <-chan func()
	waitUntil   func(timeout time.Duration, label string, cond func() bool)
	block       atomic.Bool
	inFlight    atomic.Int32
	maxInFlight atomic.Int32
	listCount   atomic.Int32
	entered     chan int32
	release     chan struct{}
	exited      chan int32
}

func startBlockedSyncApp(t *testing.T) *blockedSyncHarness {
	t.Helper()
	srv, creds := cloud(t)
	h := &blockedSyncHarness{
		entered: make(chan int32, 8),
		release: make(chan struct{}, 8),
		exited:  make(chan int32, 8),
	}

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isList := r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2"
		if isList && h.block.Load() {
			n := h.listCount.Add(1)
			cur := h.inFlight.Add(1)
			updateAtomicMax(&h.maxInFlight, cur)
			h.entered <- n
			<-h.release
			h.inFlight.Add(-1)
			h.exited <- n
		}
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	creds.Endpoint = proxy.URL

	post, postCh, waitUntil := testMainLoop(t)
	h.postCh = postCh
	h.waitUntil = waitUntil
	lr := newLiveRunner(post)
	t.Cleanup(func() {
		h.block.Store(false)
		close(h.release)
		lr.close()
		proxy.Close()
	})

	a := newApp(t, t.TempDir())
	s := entrySettings()
	a.defaults = &s
	a.run = lr
	if err := a.creds.Save(creds); err != nil {
		t.Fatal(err)
	}
	closeStore(t, a)

	tt := tester(a)
	h.a, h.tt = a, tt
	a.start()
	waitUntil(3*time.Second, "本機啟動完成", func() bool {
		tt.Frame()
		return !tt.HasText("載入中")
	})
	waitUntil(3*time.Second, "初次同步完成", func() bool {
		return a.bg.syncing == 0
	})
	return h
}

func (h *blockedSyncHarness) waitEntered(t *testing.T, label string) {
	t.Helper()
	waitMainEvent(t, h.postCh, h.entered, label)
}

func (h *blockedSyncHarness) releasePull(t *testing.T, label string) {
	t.Helper()
	h.release <- struct{}{}
	waitMainEvent(t, h.postCh, h.exited, label)
}

func (h *blockedSyncHarness) advanceToNextPull(t *testing.T, exitLabel, enterLabel string) {
	t.Helper()
	h.releasePull(t, exitLabel)
	h.waitEntered(t, enterLabel)
}

func (h *blockedSyncHarness) assertSingleFlightPulls(t *testing.T, wantCount int32) {
	t.Helper()
	if got := h.maxInFlight.Load(); got != 1 {
		t.Errorf("同時執行的拉取數最大為 %d，要 1", got)
	}
	if got := h.listCount.Load(); got != wantCount {
		t.Errorf("總拉取次數為 %d，要 %d", got, wantCount)
	}
}

func TestSyncTriggersCoalesceIntoSingleFlightAndOneRerun(t *testing.T) {
	h := startBlockedSyncApp(t)
	h.block.Store(true)
	h.a.syncNow()

	h.waitEntered(t, "第 1 次同步進入 R2")

	h.a.activate()
	h.a.networkChanged(false)
	h.a.networkChanged(true)
	h.a.syncNow()

	if n, got := pumpFor(h.postCh, 100*time.Millisecond, h.entered); got {
		t.Fatalf("同步進行中啟動了第 %d 次並行拉取", n)
	}

	h.advanceToNextPull(t, "第 1 次同步離開 R2", "補跑的第 2 次同步進入 R2")
	h.releasePull(t, "第 2 次同步離開 R2")

	h.waitUntil(3*time.Second, "全部同步結束", func() bool {
		return h.a.bg.syncing == 0
	})

	if n, got := pumpFor(h.postCh, 100*time.Millisecond, h.entered); got {
		t.Fatalf("應該只補跑 1 次，卻啟動了第 %d 次拉取", n)
	}

	h.assertSingleFlightPulls(t, 2)
}

func netQueued(r *testRunner) int {
	n := 0
	for _, j := range r.jobs {
		if j.net {
			n++
		}
	}
	return n
}

func countListRequests(reqs []string) int {
	n := 0
	for _, req := range reqs {
		if strings.HasPrefix(req, "GET ") && strings.Contains(req, "list-type=2") {
			n++
		}
	}
	return n
}

func TestSyncReentryDuringRecurringStageDoesNotInterleave(t *testing.T) {
	srv, creds := cloud(t)
	a, _ := startedApp(t, func(a *app) {
		_ = a.creds.Save(creds)
		a.defaults.RecurringRules = []rules.RecurringRule{{
			ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
			Item: "房租", Amount: 1_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{1},
			StartDate: "2026-11-01", EndKind: rules.EndNever,
		}}
	})
	before := len(srv.Requests())

	a.syncNow()
	if got := netQueued(jobs(a)); got != 1 {
		t.Fatalf("第 1 階段應排 1 個網路工作，實際 %d", got)
	}
	if !jobs(a).stepKind(true) {
		t.Fatal("缺少 pullStep 工作")
	}
	if got := jobs(a).dbQueued(); got != 1 {
		t.Fatalf("第 2 階段應排 1 個資料庫工作，實際 %d", got)
	}

	a.activate()
	a.networkChanged(false)
	a.networkChanged(true)
	a.syncNow()
	jobs(a).drainNet()
	if got := countListRequests(srv.Requests()[before:]); got != 1 {
		t.Fatalf("定期交易階段重入不應交錯啟動第 2 次拉取：pulls=%d reqs=%v", got, srv.Requests()[before:])
	}
	if got := jobs(a).dbQueued(); got != 1 {
		t.Fatalf("定期交易階段重入後應仍等待同 1 個資料庫工作：db=%d", got)
	}

	if !jobs(a).stepDB() {
		t.Fatal("缺少 GenerateDueRecurring 工作")
	}
	if got := netQueued(jobs(a)); got != 1 {
		t.Fatalf("第 3 階段應排 1 個網路工作，實際 %d", got)
	}

	a.syncNow()
	if got := netQueued(jobs(a)); got != 1 {
		t.Fatalf("收尾階段重入不應交錯啟動第 2 個網路工作，實際 %d", got)
	}

	if !jobs(a).stepKind(true) {
		t.Fatal("缺少 finishSyncStep 工作")
	}
	if got := countListRequests(srv.Requests()[before:]); got != 1 {
		t.Fatalf("第 3 階段完成前不應提前補跑拉取：pulls=%d", got)
	}
	if got := netQueued(jobs(a)); got != 1 {
		t.Fatalf("第 3 階段結束後應只補跑 1 次，排入網路工作數=%d", got)
	}

	jobs(a).drain()
	if got := countListRequests(srv.Requests()[before:]); got != 2 {
		t.Errorf("總拉取次數為 %d，要 2（初始 1 次 + 合併補跑 1 次），請求=%v", got, srv.Requests()[before:])
	}
}

func TestManualSyncDuringInFlightSyncWaitsForRerun(t *testing.T) {
	h := startBlockedSyncApp(t)
	h.block.Store(true)
	h.a.syncNow()
	h.waitEntered(t, "第 1 次同步進入 R2")

	h.a.manualSync()
	if n, got := pumpFor(h.postCh, 100*time.Millisecond, h.entered); got {
		t.Fatalf("手動同步不應與進行中的同步並行：第 %d 次拉取", n)
	}

	h.advanceToNextPull(t, "第 1 次同步離開 R2", "手動同步補跑進入 R2")
	h.tt.Frame()
	noTexts(t, h.tt, "已完成同步")

	h.releasePull(t, "第 2 次同步離開 R2")
	h.waitUntil(3*time.Second, "手動同步完成提示", func() bool {
		h.tt.Frame()
		return h.tt.HasText("已完成同步") && h.a.bg.syncing == 0
	})

	h.assertSingleFlightPulls(t, 2)
}

type splitNetRunner struct {
	*testRunner
	pausedThen []func()
	holdFirst  bool
}

func (r *splitNetRunner) doNet(work func(ctx context.Context), then func()) {
	if r.holdFirst {
		r.holdFirst = false
		r.jobs = append(r.jobs, testJob{net: true, run: func() {
			work(context.Background())
			r.pausedThen = append(r.pausedThen, then)
		}})
		return
	}
	r.testRunner.doNet(work, then)
}

func TestSyncTriggeredBeforeLedgerOpensDoesNotDeadlockNextSync(t *testing.T) {
	srv, creds := cloud(t)
	a := offlineApp(t)
	sr := &splitNetRunner{testRunner: jobs(a), holdFirst: true}
	a.run = sr
	s := entrySettings()
	a.defaults = &s
	if err := a.creds.Save(creds); err != nil {
		t.Fatal(err)
	}
	closeStore(t, a)

	a.syncNow()
	if !sr.stepKind(true) {
		t.Fatal("缺少帳本開啟前的 syncNow 工作")
	}
	a.start()
	sr.drainDB()
	for _, fn := range sr.pausedThen {
		fn()
	}
	sr.drain()

	if got := countListRequests(srv.Requests()); got != 1 {
		t.Errorf("帳本開啟後補跑的同步拉取次數為 %d，要 1，請求=%v", got, srv.Requests())
	}
}

func TestNetWorkerCapsConcurrencyAndCompletesAllJobs(t *testing.T) {
	post, postCh, waitUntil := testMainLoop(t)
	lr := newLiveRunner(post)
	t.Cleanup(lr.close)

	const total = maxNetWorkers * 3
	var inFlight atomic.Int32
	var maxObserved atomic.Int32
	var workDone atomic.Int32
	var thenDone int
	entered := make(chan int32, total)
	gate := make(chan struct{})

	for range total {
		lr.doNet(func(ctx context.Context) {
			cur := inFlight.Add(1)
			updateAtomicMax(&maxObserved, cur)
			entered <- cur
			<-gate
			inFlight.Add(-1)
			workDone.Add(1)
		}, func() {
			thenDone++
		})
	}

	for i := range maxNetWorkers {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatalf("等待第 %d 個網路工作啟動逾時", i+1)
		}
	}

	if extra, got := pumpFor(postCh, 100*time.Millisecond, entered); got {
		close(gate)
		t.Fatalf("背景網路工作超過併發上限 %d：同時執行 %d 個", maxNetWorkers, extra)
	}

	close(gate)
	waitUntil(3*time.Second, "全部網路工作回呼完成", func() bool {
		return thenDone == total
	})

	if got := maxObserved.Load(); got != maxNetWorkers {
		t.Errorf("最大同時網路工作數為 %d，要 %d", got, maxNetWorkers)
	}
	if got := workDone.Load(); got != total {
		t.Errorf("完成的網路工作數為 %d，要 %d", got, total)
	}
}
