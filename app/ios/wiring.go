package main

import (
	"context"
	"errors"
	"log"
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

func (a *app) setBackend(b *backend) (replaced bool) {
	if old := a.backend(); old != nil && old.store != nil && (b == nil || b.store == nil || old.store.ID() != b.store.ID()) {
		a.state.RetireStore(old.store.ID())
		replaced = true
	}
	a.backPtr.Store(b)
	return replaced
}

func (a *app) useBackend(b *backend, replaced bool) {
	a.back = b
	if replaced {
		a.state.DropReplacedStore(b.store.ID())
	}
}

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
	return readFor{
		month:   a.state.HomeState.Month.Peek(),
		today:   a.today(),
		query:   a.state.HomeState.SearchQuery.Peek(),
		account: a.state.AccountPageID(),
		seqs:    a.state.OverviewSeqs(),
		stats:   ui.Untrack(a.statsFor),
	}
}

func (a *app) nextReadFor() readFor {
	a.state.Reads.Overview.Next()
	a.state.Reads.Home.Next()
	return a.readFor()
}

func (a *app) startSearchRead(b *backend, req view.SearchRequest) readStep[view.SearchResult] {
	return wrapReadOp(req, b.store.StartSearchRead(req), a.hooks.search)
}

func (a *app) newSearchStep(b *backend, req view.SearchRequest) readStep[searchReading] {
	return &searchReadStep{query: req.Query, op: a.startSearchRead(b, req)}
}

func (a *app) search(text string) {
	q, ok := a.state.SearchFor(text)
	if !ok {
		a.state.Reads.Search.Cancel()
		return
	}
	seq, start := a.state.Reads.Search.Next(), a.state.LedgerStamp()
	scheduleFeatureRead(a, featureRead[searchReading]{
		order:  &a.state.Reads.Search,
		seq:    seq,
		wanted: func() bool { return q == a.state.HomeState.SearchQuery.Peek() },
		start: func(b *backend) readStep[searchReading] {
			return a.newSearchStep(b, view.SearchRequest{Query: q, Limit: ledger.NoLimit})
		},
		failed: func(err error) { a.state.SearchReadFailed(seq, start, q, err) },
		apply: func(r searchReading) screen.ReadOutcome {
			return a.state.ApplySearchRead(seq, r.stamp, r.settings, r.found)
		},
		again: func() { a.search(q) },
	})
}

type overviewAttempt struct {
	seq     screen.ReadSeq
	readFor readFor
	reading reading
	op      readStep[reading]
	retry   bool
}

func (a *app) newOverviewStep(b *backend, f readFor) readStep[reading] {
	return &overviewReadStep{st: &a.state, b: b, f: f, op: a.startOverviewRead(b, f.request())}
}

func (att *overviewAttempt) step(ctx context.Context, a *app, b *backend) {
	att.op = a.newOverviewStep(b, att.readFor)
	att.reading, att.retry, _ = att.op.Step(ctx)
}

func (a *app) start() {
	if a.run == nil {
		return
	}
	opening := a.bg.opening.Next()
	att := overviewAttempt{seq: a.bg.overview.nextRequired(), readFor: a.nextReadFor()}
	superseded := func() bool {
		return !a.bg.opening.IsCurrent(opening) || a.backend() != nil && !a.bg.overview.IsCurrent(att.seq)
	}
	replaced := false
	var installed *backend
	var openErr error
	a.run.doDB(func(ctx context.Context) {
		if superseded() {
			return
		}
		var b *backend
		b, openErr = openBackend(ctx, backendConfig{
			env: a.about.channel, dir: a.dataDir, creds: a.creds, rates: a.rates, platform: a.platform, now: a.now, defaults: a.defaults,
		})
		if openErr != nil {
			return
		}
		if superseded() {
			if err := b.store.Close(); err != nil {
				log.Print(err)
			}
			return
		}
		replaced = a.setBackend(b)
		installed = b
		if !replaced && a.bg.overview.IsCurrent(att.seq) {
			att.step(ctx, a, b)
		}
	}, func() {
		if openErr != nil && !superseded() {
			a.shell.openFailed = true
			a.bg.overview.settle(att.seq)
			a.state.FinishOverview(att.readFor.seqs)
			a.retryDone()
			msg := "帳本打不開：" + openErr.Error()
			if a.state.Reads.Home.IsCurrent(att.readFor.seqs.Home) {
				a.state.SetHomeError(msg)
			}
			a.state.AccountsFailed(errors.New(msg))
			return
		}
		if installed == nil || a.backend() != installed {
			return
		}
		a.shell.openFailed = false
		a.useBackend(installed, replaced)
		if replaced {
			a.readReplacement(att.seq)
			return
		}
		a.applyOrRetryReading(att)
		a.syncNow()
	})
}

func (a *app) readReplacement(seq screen.ReadSeq) {
	if !a.bg.overview.IsCurrent(seq) {
		a.syncNow()
		return
	}
	att := overviewAttempt{seq: seq, readFor: a.nextReadFor()}
	a.ioDB(func(ctx context.Context, b *backend) {
		if a.bg.overview.IsCurrent(seq) {
			att.step(ctx, a, b)
		}
	}, func() {
		a.applyOrRetryReading(att)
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
	var checked syncReading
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
		} else if d.syncChanged || errors.Is(syncErr, ksync.ErrStateUnknown) || a.syncUnknown() {
			a.reloadSync()
		}
		var upload *uploadError
		if errors.As(syncErr, &upload) {
			upload.reported = a.uploadFailed(upload.uploaded, upload.err)
		} else {
			a.syncFailed(syncErr)
		}
		if syncErr == nil {
			a.state.SetNeedsUpdate(false)
		}
		complete(syncErr, true)
	}
	a.runTaskWithSkipHandler(a.run.doNet, &a.bg.syncing, func(ctx context.Context, b *backend) {
		checked = b.readSync(ctx, &a.state)
		step.before = checked.sync
		delta, needRecurring, err = b.pullStep(ctx, step, hasRecurring)
	}, func() {
		if a.syncUnknown() {
			a.showSync(checked)
		}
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

func (a *app) syncUnknown() bool { return a.state.SyncState.Sync.Peek().Unknown() }

func (a *app) raisesSyncAlert(err error) bool {
	if errors.Is(err, ksync.ErrUnsupportedUserVersion) {
		a.state.SetNeedsUpdate(true)
		return true
	}
	return errors.Is(err, ksync.ErrAuthFailed) || errors.Is(err, ksync.ErrDiverged) ||
		errors.Is(err, ksync.ErrNotPaired) || errors.Is(err, ksync.ErrStateUnknown)
}

func (a *app) syncFailed(err error) {
	if err == nil || a.raisesSyncAlert(err) || isNetwork(err) {
		return
	}
	log.Print(err)
	a.showError("同步沒有完成：" + err.Error())
}

func (a *app) uploadFailed(uploaded bool, err error) (reported bool) {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errUploadAlreadyBlocked):
		return true
	case uploaded:
		a.showError("本機已儲存，雲端已上傳，但同步狀態未更新")
	case a.raisesSyncAlert(err):
		return false
	case isUnconfirmed(err):
		a.showError("本機已儲存，雲端上傳結果未確認：" + screen.SyncErrorText(err))
	default:
		a.showError("本機已儲存，雲端沒有上傳：" + screen.SyncErrorText(err))
	}
	log.Print(err)
	return true
}

func (a *app) startOverviewRead(b *backend, req view.OverviewRequest) readStep[view.OverviewResult] {
	return wrapReadOp(req, b.store.StartOverviewRead(req), a.hooks.overview)
}

func (a *app) overviewReadPlan(seq screen.ReadSeq, f readFor) readPlan[reading] {
	stale := orderStale(&a.bg.overview.ReadOrder, seq)
	return readPlan[reading]{
		start: func(b *backend) readStep[reading] {
			return a.newOverviewStep(b, f)
		},
		staleDB:    stale,
		staleUI:    stale,
		staleRetry: orderStale(&a.state.Reads.Home, f.seqs.Home),
		onStaleRetry: func() bool {
			if !a.bg.overview.needsCompletion() && a.state.Reads.Store.IsCurrent(f.seqs.Store) {
				return false
			}
			a.reload()
			return true
		},
		apply: func(r reading, _ error) {
			a.bg.overview.settle(seq)
			r.apply(a)
		},
		done: func() {
			a.state.FinishOverview(f.seqs)
			if !stale() {
				a.retryDone()
			}
		},
	}
}

func (a *app) readBehind() {
	if a.state.ClaimOverviewRefresh() {
		a.reload()
		return
	}
	if query, ok := a.state.ClaimSearchRefresh(); ok {
		a.search(query)
	}
	if id, ok := a.state.ClaimAccountRefresh(); ok {
		a.reloadAccount(id)
	}
	if a.state.ClaimStatsRefresh() {
		a.reloadStats()
	}
}

func (a *app) watchShownView() {
	ui.Watch(a.state.ShownView, func(screen.ShownView, screen.ShownView) {
		if a.state.ClaimOverviewRefreshOnEnter() {
			a.reload()
		}
	})
}

func (a *app) reload() { a.scheduleOverview(a.bg.overview.Next()) }

func (a *app) reloadRequired() { a.scheduleOverview(a.bg.overview.nextRequired()) }

func (a *app) scheduleOverview(seq screen.ReadSeq) {
	scheduleRead(a, a.overviewReadPlan(seq, a.nextReadFor()))
}

func (a *app) applyOrRetryReading(att overviewAttempt) {
	finishReadStep(a, att.op, att.reading, att.retry, att.reading.err, a.overviewReadPlan(att.seq, att.readFor))
}

func (a *app) reloadSync() {
	var r syncReading
	a.ioDB(func(ctx context.Context, b *backend) { r = b.readSync(ctx, &a.state) }, func() { a.applySync(r) })
}

func (a *app) showSync(r syncReading) (accepted bool) {
	if !r.apply(&a.state) {
		return false
	}
	if a.syncUnknown() {
		a.dropPush()
	}
	return true
}

func (a *app) applySync(r syncReading) {
	before := a.state.SyncState.Sync.Peek()
	if !a.showSync(r) {
		return
	}
	foundStandalone := before.Pairing == screen.PairingUnknown && a.state.SyncUnpaired()
	recovered := before.Unknown() && !a.syncUnknown()
	if foundStandalone || recovered || !a.syncUnknown() && a.owesPull() {
		a.syncNow()
	}
}

func (a *app) owesPull() bool {
	b := a.backend()
	return b != nil && b.upload.pullRequired() && !a.bg.sync.inFlight &&
		a.state.Online() && a.state.SyncState.Sync.Peek().Paired()
}

func (a *app) startMonthRead(b *backend, req view.MonthRequest) readStep[view.MonthResult] {
	return wrapReadOp(req, b.store.StartMonthRead(req), a.hooks.month)
}

func (a *app) reloadMonth(month string) {
	seq, start := a.state.Reads.Home.Next(), a.state.LedgerStamp()
	today := a.today()
	scheduleFeatureRead(a, featureRead[view.MonthResult]{
		order:  &a.state.Reads.Home,
		seq:    seq,
		wanted: func() bool { return month == a.state.HomeState.Month.Peek() },
		start: func(b *backend) readStep[view.MonthResult] {
			return a.startMonthRead(b, view.MonthRequest{Month: month, Today: today})
		},
		failed: func(err error) { a.state.MonthReadFailed(seq, start, month, err) },
		apply:  func(res view.MonthResult) screen.ReadOutcome { return a.state.ApplyMonthRead(seq, today, res) },
		again:  func() { a.reloadMonth(month) },
	})
}

func (a *app) startAccountRead(b *backend, req view.AccountRequest) readStep[view.AccountResult] {
	return wrapReadOp(req, b.store.StartAccountRead(req), a.hooks.account)
}

func (a *app) reloadAccount(account string) {
	a.accounts.retries.supersede()
	a.reloadAccountDone(account, nil)
}

func (a *app) reloadAccountDone(account string, done func()) {
	if account == "" {
		a.state.Reads.Account.Cancel()
		callDone(done)
		return
	}
	seq, start := a.state.Reads.Account.Next(), a.state.LedgerStamp()
	scheduleFeatureRead(a, featureRead[view.AccountResult]{
		order:  &a.state.Reads.Account,
		seq:    seq,
		wanted: func() bool { return account == ui.Untrack(a.state.AccountPageID) },
		start: func(b *backend) readStep[view.AccountResult] {
			return a.startAccountRead(b, view.AccountRequest{AccountID: account})
		},
		failed: func(err error) { a.state.AccountReadFailed(seq, start, account, err) },
		apply:  func(res view.AccountResult) screen.ReadOutcome { return a.state.ApplyAccountRead(seq, account, res) },
		again:  func() { a.reloadAccountDone(account, done) },
		done:   done,
	})
}

func (a *app) retryAccount() {
	id := ui.Untrack(a.state.AccountPageID)
	if id == "" || a.accounts.retries.busy.Peek() {
		return
	}
	a.reloadAccountDone(id, a.accounts.retries.begin())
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
	if acc := a.state.AccountsState.Accounts.Peek(); !acc.Ready || acc.Error != "" {
		a.reloadRequired()
		return
	}
	a.reload()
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
	mark := a.bg.overview.Mark()
	monthMark, readMark := a.state.Reads.Home.Mark(), a.state.Reads.Overview.Mark()
	att := overviewAttempt{readFor: a.readFor()}
	err := errNoLedger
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
				if seq, ok := a.bg.overview.claimRequired(mark); ok {
					if mseq, ok := a.state.Reads.Home.Claim(monthMark); ok {
						att.readFor.seqs.Home = mseq
					}
					if rseq, ok := a.state.Reads.Overview.Claim(readMark); ok {
						att.readFor.seqs.Overview = rseq
					}
					att.seq = seq
					att.step(ctx, a, b)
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
					a.finishWrite(ferr, att, req, false)
					return
				}
				req.retried = true
				a.writeStep(req)
			})
			return
		}
		a.finishWrite(err, att, req, needsFill)
	})
}

func (a *app) finishWrite(err error, att overviewAttempt, req *writeReq, needsFill bool) {
	a.bg.writing--
	req.done(err)
	if err != nil {
		a.platform.Haptic(HapticError)
		a.showError("沒有存成：" + err.Error())
	} else {
		if att.op != nil {
			a.applyOrRetryReading(att)
		}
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
	if st := a.state.SyncState.Sync.Peek(); !st.Paired() || st.Unknown() || a.run == nil || a.uploadBlocked() {
		a.dropPush()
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

func (a *app) dropPush() {
	if a.bg.cancelPush != nil {
		a.stopPush()
		a.settle()
	}
}

func (a *app) uploadBlocked() bool {
	b := a.backend()
	return b != nil && b.upload.blocked()
}

func (a *app) ensureBgTask() {
	if a.bg.task == nil {
		a.bg.task = a.platform.BeginBackgroundTask("kuramai-sync")
	}
}

func (a *app) pushNow() {
	if a.uploadBlocked() || !a.state.Online() {
		a.settle()
		return
	}
	var err error
	uploaded, changed := false, false
	a.runNetTask(&a.bg.pushing, func(ctx context.Context, b *backend) {
		before := b.probeSync()
		uploaded, err = b.push(ctx, ksync.PushOptions{SkipCleanupFunc: a.bg.background.Load})
		changed = b.syncChangedSince(before)
	}, func() {
		if changed || errors.Is(err, ksync.ErrStateUnknown) {
			a.reloadSync()
		}
		a.uploadFailed(uploaded, err)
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
	seq    uint64
}

func (a *app) showToast(text string) {
	a.setToast(toastNote{text: text})
}

func (a *app) showError(text string) {
	a.setToast(toastNote{text: text, failed: true})
}

func (a *app) setToast(note toastNote) {
	a.initSignals()
	a.shell.toastSeq++
	note.seq = a.shell.toastSeq
	a.shell.toast.Set(note)
}
