package main

import (
	"context"
	"errors"
	"log"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo/ui"
)

func (a *app) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

var errNoLedger = errors.New("帳本沒有打開")

func (a *app) backend() *backend { return a.backPtr.Load() }

func (a *app) setBackend(b *backend) { a.backPtr.Store(b) }

func callDone(done func()) {
	if done != nil {
		done()
	}
}

func (a *app) ioDB(work func(ctx context.Context, b *backend), then func()) {
	a.ioDBDone(work, then, nil)
}

func (a *app) ioDBDone(work func(ctx context.Context, b *backend), then func(), done func()) {
	if a.run == nil {
		callDone(done)
		return
	}
	opened := false
	a.run.doDB(func(ctx context.Context) {
		if b := a.backend(); b != nil {
			opened = true
			work(ctx, b)
		}
	}, func() {
		if !opened {
			callDone(done)
			return
		}
		then()
	})
}

func (a *app) readFor() readFor {
	return readFor{month: a.state.HomeState.Month.Peek(), today: a.today(), query: a.state.HomeState.SearchQuery.Peek(), account: a.state.AccountPageID(), stats: ui.Untrack(a.statsFor)}
}

func (a *app) search(text string) {
	q, ok := a.state.SearchFor(text)
	if !ok {
		return
	}
	a.home.searchSeq++
	seq := a.home.searchSeq
	scheduleRead(a, func(b *backend) readStep[view.SearchResult] {
		return b.startSearchRead(view.SearchRequest{Query: q, Limit: ledger.NoLimit})
	}, func() bool {
		return seq != a.home.searchSeq || q != a.state.HomeState.SearchQuery.Peek()
	}, func(res view.SearchResult, err error) {
		if err != nil {
			a.state.SearchFailed(q, readError(err))
			return
		}
		a.state.ShowSearch(screen.BuildSearch(q, res.Rows, res.Settings))
	}, nil)
}

func (a *app) start() {
	if a.run == nil {
		return
	}
	seq := a.bg.overviewSeq.Add(1)
	f := a.readFor()
	var b *backend
	var op readStep[view.OverviewResult]
	var r reading
	var retry bool
	var openErr error
	a.run.doDB(func(ctx context.Context) {
		b, openErr = openBackend(ctx, backendConfig{
			env: a.about.channel, dir: a.dataDir, creds: a.creds, rates: a.rates, platform: a.platform, now: a.now, defaults: a.defaults,
		})
		if openErr != nil {
			return
		}
		a.setBackend(b)
		if a.bg.overviewSeq.Load() != seq {
			return
		}
		op = a.startOverviewRead(b, f.request())
		r, retry = b.read(ctx, f, op)
	}, func() {
		a.shell.openFailed = openErr != nil
		if openErr != nil {
			a.retryDone()
			msg := "帳本打不開：" + openErr.Error()
			a.state.SetHomeError(msg)
			a.state.AccountsFailed(errors.New(msg))
			return
		}
		a.back = b
		a.applyOrRetryReading(seq, f, r, op, retry, a.retryDone)
		a.syncNow()
	})
}

func (a *app) runTask(dispatch func(work func(ctx context.Context), then func()), count *int, work func(ctx context.Context, b *backend), then func()) {
	a.runTaskWithSkipHandler(dispatch, count, work, then, nil)
}

func (a *app) runTaskWithSkipHandler(dispatch func(work func(ctx context.Context), then func()), count *int, work func(ctx context.Context, b *backend), then, onSkip func()) {
	opened := false
	*count++
	if a.bg.background.Load() {
		a.ensureBgTask()
	}
	dispatch(func(ctx context.Context) {
		if b := a.backend(); b != nil {
			opened = true
			work(ctx, b)
		}
	}, func() {
		*count--
		if opened {
			then()
		} else if onSkip != nil {
			onSkip()
		}
		a.settle()
	})
}

func (a *app) runNetTask(count *int, work func(ctx context.Context, b *backend), then func()) {
	if a.run == nil {
		return
	}
	a.runTask(a.run.doNet, count, work, then)
}

func (a *app) runDBTask(count *int, work func(ctx context.Context, b *backend), then func()) {
	if a.run == nil {
		return
	}
	a.runTask(a.run.doDB, count, work, then)
}

type syncGate struct {
	inFlight bool
	pending  bool
	waiters  []func(error)
}

func (g *syncGate) begin(done func(error)) ([]func(error), bool) {
	if g.inFlight {
		g.pending = true
		if done != nil {
			g.waiters = append(g.waiters, done)
		}
		return nil, false
	}
	g.inFlight = true
	if done != nil {
		return []func(error){done}, true
	}
	return nil, true
}

func (g *syncGate) finish(canRerun bool) (waiters []func(error), pending bool) {
	waiters = g.waiters
	pending = g.pending
	g.waiters = nil
	g.pending = false
	g.inFlight = pending && canRerun
	return waiters, pending
}

func (a *app) syncNow() { a.syncWith(nil) }

func (a *app) syncWith(done func(error)) {
	if a.run == nil {
		return
	}
	waiters, start := a.bg.sync.begin(done)
	if !start {
		return
	}
	a.syncWithAll(waiters)
}

func (a *app) syncWithAll(done []func(error)) {
	online, today, now := a.state.Online(), a.today(), a.clock()
	hasRecurring := len(ui.Untrack(a.state.LedgerSettings).RecurringRules) > 0
	step := syncStep{online: online, now: now, skipCleanup: a.bg.background.Load}
	var delta syncDelta
	var needRecurring bool
	var err error
	complete := func(syncErr error, allowRerun bool) {
		for _, fn := range done {
			fn(syncErr)
		}
		canRerun := allowRerun || a.backend() != nil
		waiters, pending := a.bg.sync.finish(canRerun)
		if !pending {
			return
		}
		if canRerun {
			a.syncWithAll(waiters)
			return
		}
		for _, fn := range waiters {
			fn(errNoLedger)
		}
	}
	skipped := func() {
		complete(errNoLedger, false)
	}
	finish := func(d syncDelta, syncErr error) {
		if d.ledgerChanged {
			a.reload()
		} else if d.syncChanged {
			a.reloadSync()
		}
		a.syncFailed(syncErr)
		if syncErr == nil {
			a.state.SetNeedsUpdate(false)
		}
		complete(syncErr, true)
	}
	a.runTaskWithSkipHandler(a.run.doNet, &a.bg.syncing, func(ctx context.Context, b *backend) {
		step.before = b.captureSync()
		delta, needRecurring, err = b.pullStep(ctx, step, hasRecurring)
	}, func() {
		if err != nil || !needRecurring {
			finish(delta, err)
			return
		}
		if delta.ledgerChanged {
			a.reload()
			delta.ledgerChanged = false
		}
		var recCount int
		var recErr error
		a.runTaskWithSkipHandler(a.run.doDB, &a.bg.syncing, func(ctx context.Context, b *backend) {
			recCount, recErr = b.store.GenerateDueRecurring(ctx, today, now)
		}, func() {
			if recCount > 0 {
				delta.ledgerChanged = true
				a.showToast("已記上 " + strconv.Itoa(recCount) + " 筆定期交易")
			}
			if recErr != nil {
				finish(delta, recErr)
				return
			}
			var finalErr error
			a.runTaskWithSkipHandler(a.run.doNet, &a.bg.syncing, func(ctx context.Context, b *backend) {
				delta, finalErr = b.finishSyncStep(ctx, step, delta)
			}, func() {
				finish(delta, finalErr)
			}, skipped)
		}, skipped)
	}, skipped)
}

func (a *app) syncFailed(err error) {
	var network net.Error
	if errors.Is(err, ksync.ErrUnsupportedUserVersion) {
		a.state.SetNeedsUpdate(true)
		return
	}
	switch {
	case err == nil, errors.Is(err, ksync.ErrAuthFailed), errors.Is(err, ksync.ErrDiverged),
		errors.Is(err, ksync.ErrNotPaired), errors.As(err, &network):
		return
	}
	log.Print(err)
	a.showError("同步沒有完成：" + err.Error())
}

func (a *app) startOverviewRead(b *backend, req view.OverviewRequest) readStep[view.OverviewResult] {
	if a.overviewOp != nil {
		return a.overviewOp(b.store, req)
	}
	return b.store.StartOverviewRead(req)
}

func (a *app) reload() {
	a.reloadWith(nil)
}

func (a *app) reloadWith(done func()) {
	seq := a.bg.overviewSeq.Add(1)
	f := a.readFor()
	a.stepOverviewAttempt(seq, f, nil, done)
}

func (a *app) stepOverviewAttempt(seq uint64, f readFor, op readStep[view.OverviewResult], done func()) {
	var r reading
	var retry bool
	a.ioDBDone(func(ctx context.Context, b *backend) {
		if a.bg.overviewSeq.Load() != seq {
			return
		}
		if op == nil {
			op = a.startOverviewRead(b, f.request())
		}
		r, retry = b.read(ctx, f, op)
	}, func() {
		a.applyOrRetryReading(seq, f, r, op, retry, done)
	}, done)
}

func (a *app) applyOrRetryReading(seq uint64, f readFor, r reading, op readStep[view.OverviewResult], retry bool, done func()) {
	if a.bg.overviewSeq.Load() != seq {
		callDone(done)
		return
	}
	if retry && op != nil {
		a.stepOverviewAttempt(seq, f, op, done)
		return
	}
	if errors.Is(r.err, context.Canceled) {
		callDone(done)
		return
	}
	r.apply(&a.state)
	callDone(done)
}

func (a *app) reloadSync() {
	var r syncReading
	a.ioDB(func(ctx context.Context, b *backend) { r = b.readSync(ctx) }, func() { r.apply(&a.state) })
}

func (a *app) startMonthRead(b *backend, req view.MonthRequest) readStep[view.MonthResult] {
	if a.monthOp != nil {
		return a.monthOp(b.store, req)
	}
	return b.store.StartMonthRead(req)
}

func (a *app) reloadMonth(month string) {
	seq := a.bg.monthSeq.Add(1)
	today := a.today()
	a.stepMonthAttempt(seq, month, today, nil)
}

func (a *app) stepMonthAttempt(seq uint64, month, today string, op readStep[view.MonthResult]) {
	var r monthReading
	var retry bool
	a.ioDB(func(ctx context.Context, b *backend) {
		if a.bg.monthSeq.Load() != seq {
			return
		}
		if op == nil {
			op = a.startMonthRead(b, view.MonthRequest{Month: month, Today: today})
		}
		r, retry = b.readMonth(ctx, month, today, op)
	}, func() {
		if a.bg.monthSeq.Load() != seq || month != a.state.HomeState.Month.Peek() {
			return
		}
		if retry && op != nil {
			a.stepMonthAttempt(seq, month, today, op)
			return
		}
		if errors.Is(r.err, context.Canceled) {
			return
		}
		r.apply(&a.state)
	})
}

func (a *app) reloadAccount(account string) {
	a.reloadAccountDone(account, nil)
}

func (a *app) reloadAccountDone(account string, done func()) {
	if account == "" {
		callDone(done)
		return
	}
	a.accounts.seq++
	seq := a.accounts.seq
	scheduleRead(a, func(b *backend) readStep[view.AccountResult] {
		return b.startAccountRead(view.AccountRequest{AccountID: account})
	}, func() bool {
		return seq != a.accounts.seq || account != ui.Untrack(a.state.AccountPageID)
	}, func(res view.AccountResult, err error) {
		applyAccountResult(&a.state, account, res, err)
	}, done)
}

func (a *app) retryAccount() {
	id := ui.Untrack(a.state.AccountPageID)
	if id == "" || a.accounts.busy.Peek() {
		return
	}
	a.accounts.busy.Set(true)
	a.reloadAccountDone(id, func() { a.accounts.busy.Set(false) })
}

func (a *app) retryDone() {
	if a.shell.retrying != nil {
		a.shell.retrying.Set(false)
	}
}

func (a *app) retry() {
	if a.run == nil || a.shell.retrying.Peek() {
		return
	}
	a.shell.retrying.Set(true)
	if a.shell.openFailed {
		a.start()
		return
	}
	a.reloadWith(a.retryDone)
}

type writeReq struct {
	sub     screen.Submission
	saved   string
	done    func(error)
	now     time.Time
	rates   rules.Rates
	tried   map[rules.RateDay]bool
	baseVer int64
	retried bool
}

func touchesExistingTx(changes []rules.Change) bool {
	for _, c := range changes {
		switch c.(type) {
		case rules.EditTransaction, rules.DeleteTransaction:
			return true
		}
	}
	return false
}

func (a *app) write(sub screen.Submission, saved string, done func(error)) {
	if a.run == nil {
		done(errNoLedger)
		return
	}
	a.bg.writing++
	a.writeStep(&writeReq{sub: sub, saved: saved, done: done, now: a.clock(), tried: map[rules.RateDay]bool{},
		rates: rules.Rates{Unavailable: slices.Clone(sub.Unavailable)}})
}

func (a *app) writeStep(req *writeReq) {
	seq := a.bg.overviewSeq.Add(1)
	f := a.readFor()
	err := errNoLedger
	var rd reading
	var op readStep[view.OverviewResult]
	var retry bool
	var required []rules.RateDay
	needsFill := len(req.sub.Unavailable) > 0
	a.run.doDB(func(ctx context.Context) {
		b := a.backend()
		if b == nil {
			return
		}
		for {
			if req.retried && touchesExistingTx(req.sub.Changes) {
				_, err = b.store.CommitAtVersion(ctx, req.sub.Changes, req.now, req.rates, req.baseVer)
			} else {
				_, err = b.store.Commit(ctx, req.sub.Changes, req.now, req.rates)
			}
			if err == nil {
				if a.bg.overviewSeq.Load() == seq {
					op = a.startOverviewRead(b, f.request())
					rd, retry = b.read(ctx, f, op)
				}
				return
			}
			optional, reqDays, ok := splitMissingRates(err)
			if !ok {
				return
			}
			uncachedOpt, hitOpt := fillCachedRates(b.rates, optional, &req.rates)
			uncachedReq, hitReq := fillCachedRates(b.rates, reqDays, &req.rates)
			if hitOpt || hitReq {
				continue
			}
			if len(uncachedReq) == 0 && len(uncachedOpt) > 0 {
				req.rates.Unavailable = append(req.rates.Unavailable, uncachedOpt...)
				needsFill = true
				continue
			}
			var toFetch []rules.RateDay
			for _, d := range uncachedReq {
				if !req.tried[d] {
					req.tried[d] = true
					toFetch = append(toFetch, d)
				}
			}
			if len(toFetch) == 0 {
				return
			}
			if !req.retried {
				var verr error
				req.baseVer, verr = b.store.LedgerVersion(ctx)
				if verr != nil {
					err = verr
					return
				}
			}
			required = toFetch
			return
		}
	}, func() {
		if len(required) > 0 {
			var ferr error
			a.run.doNet(func(ctx context.Context) {
				b := a.backend()
				if b == nil || b.rates == nil {
					ferr = err
					return
				}
				ferr = b.rates.FetchBatch(ctx, required, &req.rates)
			}, func() {
				if ferr != nil {
					a.finishWrite(ferr, seq, f, rd, op, retry, req, false)
					return
				}
				req.retried = true
				a.writeStep(req)
			})
			return
		}
		a.finishWrite(err, seq, f, rd, op, retry, req, needsFill)
	})
}

func (a *app) finishWrite(err error, seq uint64, f readFor, r reading, op readStep[view.OverviewResult], retry bool, req *writeReq, needsFill bool) {
	a.bg.writing--
	req.done(err)
	if err != nil {
		a.platform.Haptic(HapticError)
		a.showError("沒有存成：" + err.Error())
	} else {
		a.applyOrRetryReading(seq, f, r, op, retry, nil)
		if req.saved != "" {
			a.showToast(req.saved)
		}
		a.wrote()
		if needsFill && a.state.Online() {
			a.fillPendingRates()
		}
	}
	a.settle()
}

func (a *app) fillPendingRates() {
	if a.run == nil {
		return
	}
	now := a.clock()
	filled := 0
	a.run.doNet(func(ctx context.Context) {
		b := a.backend()
		if b == nil || b.rates == nil {
			return
		}
		if n, err := ledger.FillPendingRates(ctx, b.store, b.rates, now); err == nil {
			filled = n
		}
	}, func() {
		if filled > 0 {
			a.reload()
			a.wrote()
		}
	})
}

func (a *app) wrote() {
	if !a.state.SyncState.Sync.Peek().Paired || a.run == nil {
		return
	}
	a.stopPush()
	if a.bg.background.Load() {
		a.pushNow()
		return
	}
	a.bg.cancelPush = a.run.after(pushDelay, func() {
		a.bg.cancelPush = nil
		a.pushNow()
	})
}

func (a *app) stopPush() {
	if a.bg.cancelPush != nil {
		a.bg.cancelPush()
		a.bg.cancelPush = nil
	}
}

func (a *app) ensureBgTask() {
	if a.bg.task == nil {
		a.bg.task = a.platform.BeginBackgroundTask("kuramai-sync")
	}
}

func (a *app) pushNow() {
	var err error
	changed := false
	a.runNetTask(&a.bg.pushing, func(ctx context.Context, b *backend) {
		before := b.captureSync()
		_, err = b.push(ctx, ksync.PushOptions{SkipCleanupFunc: a.bg.background.Load})
		changed = b.syncChangedSince(before)
	}, func() {
		if changed {
			a.reloadSync()
		}
		a.syncFailed(err)
	})
}

func (a *app) flush() {
	a.bg.background.Store(true)
	if !a.bg.busy() {
		return
	}
	waiting := a.bg.cancelPush != nil
	a.stopPush()
	a.ensureBgTask()
	pending := a.bg.pending
	a.bg.pending = nil
	for _, pw := range pending {
		pw.run()
	}
	if waiting {
		a.pushNow()
	}
	a.settle()
}

func (a *app) settle() {
	if a.bg.task == nil || a.bg.busy() {
		return
	}
	if err := a.bg.task.Close(); err != nil {
		log.Print(err)
	}
	a.bg.task = nil
}

func (a *app) tryCashCount(t screen.CashCountTrial) {
	var book int64
	var err error
	a.ioDB(func(ctx context.Context, b *backend) {
		book, err = b.store.CountBookBalance(ctx, t.AccountID, t.Date, t.TxID)
	}, func() {
		if err != nil {
			a.state.CashCountTried(t, screen.CashCountResult{}, err)
			return
		}
		res := screen.CashCountResult{BookBalance: book}
		a.state.CashCountTried(t, res, nil)
		if t.Currency == "" || t.Currency == rules.HomeCurrency || a.rates == nil || a.run == nil {
			return
		}
		var rate rules.Rate
		var rerr error
		a.run.doNet(func(ctx context.Context) {
			rate, rerr = a.rates.MarketRate(ctx, t.Currency, t.Date)
		}, func() {
			if rerr == nil {
				res.Rate = &rate
				a.state.CashCountTried(t, res, nil)
			}
		})
	})
}

func (a *app) readSaleCost(t screen.SaleTrial) {
	var cost int64
	var err error
	a.ioDB(func(ctx context.Context, b *backend) {
		cost, err = b.store.AccountBalanceAt(ctx, t.AccountID, t.Date, t.TxID)
	}, func() {
		a.state.SellCostRead(t, cost, err)
	})
}

func (a *app) readTodayRate(currency string) {
	if a.run == nil || a.rates == nil {
		return
	}
	today := a.today()
	var rate rules.Rate
	var err error
	a.run.doNet(func(ctx context.Context) {
		rate, err = a.rates.MarketRate(ctx, currency, today)
	}, func() {
		if a.today() != today {
			return
		}
		if err != nil {
			a.state.TodayRateFailed(currency)
		} else {
			a.state.SetTodayRate(currency, rate)
		}
	})
}

func (a *app) networkChanged(online bool) {
	if a.state.CameOnline(online) {
		a.syncNow()
	}
}

type toastNote struct {
	text   string
	failed bool
}

func (a *app) showToast(text string) {
	a.initSignals()
	a.shell.toast.Set(toastNote{text: text})
}

func (a *app) showError(text string) {
	a.initSignals()
	a.shell.toast.Set(toastNote{text: text, failed: true})
}
