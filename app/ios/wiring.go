package main

import (
	"context"
	"errors"
	"log"
	"net"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
)

func (a *app) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

var errNoLedger = errors.New("帳本沒有打開")

func (a *app) io(work func(ctx context.Context, b *backend), then func()) {
	if a.run == nil {
		return
	}
	opened := false
	a.run.do(func(ctx context.Context) {
		if a.back != nil {
			opened = true
			work(ctx, a.back)
		}
	}, func() {
		if opened {
			then()
		}
		a.bump()
	})
}

func (a *app) readFor() readFor {
	return readFor{month: a.state.Month, today: a.today(), query: a.state.SearchQuery, account: a.state.AccountPageID()}
}

func (a *app) search(text string) {
	q, ok := a.state.SearchFor(text)
	a.bump()
	if !ok {
		return
	}
	var found screen.SearchResults
	var err error
	a.io(func(ctx context.Context, b *backend) {
		var rows []view.TransactionView
		var set rules.Settings
		if rows, err = b.store.Search(ctx, q, ledger.NoLimit); err != nil {
			return
		}
		if set, err = b.store.Settings(ctx); err == nil {
			found = screen.BuildSearch(q, rows, set)
		}
	}, func() {
		if err != nil {
			a.state.SearchFailed(q, err)
			return
		}
		a.state.ShowSearch(found)
	})
}

func (a *app) start() {
	online, f, today, now := a.online, a.readFor(), a.today(), a.clock()
	var r reading
	var openErr, syncErr error
	a.run.do(func(ctx context.Context) {
		a.back, openErr = openBackend(ctx, backendConfig{
			env: a.about.channel, dir: a.dataDir, creds: a.creds, rates: a.rates, platform: a.platform, now: a.now, defaults: a.defaults,
		})
		if openErr != nil {
			return
		}
		syncErr = a.back.syncPipeline(ctx, online, today, now)
		r = a.back.read(ctx, f)
	}, func() {
		a.openFailed = openErr != nil
		a.retryDone()
		if openErr != nil {
			a.state.Home.Error = "帳本打不開：" + openErr.Error()
			a.state.AccountsFailed(errors.New(a.state.Home.Error))
		} else {
			r.apply(&a.state)
			a.syncFailed(syncErr)
		}
		a.bump()
	})
}

func (a *app) syncNow() {
	online, f, today, now := a.online, a.readFor(), a.today(), a.clock()
	var r reading
	var err error
	a.io(func(ctx context.Context, b *backend) {
		err = b.syncPipeline(ctx, online, today, now)
		r = b.read(ctx, f)
	}, func() {
		r.apply(&a.state)
		a.syncFailed(err)
	})
}

func (a *app) syncFailed(err error) {
	var network net.Error
	switch {
	case err == nil, errors.Is(err, ksync.ErrAuthFailed), errors.Is(err, ksync.ErrDiverged),
		errors.Is(err, ksync.ErrNotPaired), errors.As(err, &network):
		return
	}
	log.Print(err)
	a.showError("同步沒有完成：" + err.Error())
}

func (a *app) reload() {
	f := a.readFor()
	var r reading
	a.io(func(ctx context.Context, b *backend) { r = b.read(ctx, f) }, func() { r.apply(&a.state) })
}

func (a *app) retryDone() {
	if a.retrying != nil {
		a.retrying.Set(false)
	}
}

func (a *app) retry() {
	if a.run == nil || a.retrying.Peek() {
		return
	}
	a.retrying.Set(true)
	if a.openFailed {
		a.start()
		return
	}
	f := a.readFor()
	var r reading
	read := false
	a.run.do(func(ctx context.Context) {
		if a.back != nil {
			r, read = a.back.read(ctx, f), true
		}
	}, func() {
		if read {
			r.apply(&a.state)
		}
		a.retryDone()
		a.bump()
	})
}

func (a *app) write(sub screen.Submission, saved string, done func(error)) {
	if a.run == nil {
		done(errNoLedger)
		return
	}
	f, now := a.readFor(), a.clock()
	err := errNoLedger
	var r reading
	a.writing++
	a.run.do(func(ctx context.Context) {
		if a.back == nil {
			return
		}
		if err = a.back.commit(ctx, sub.Changes, now); err == nil {
			r = a.back.read(ctx, f)
		}
	}, func() {
		a.writing--
		done(err)
		if err != nil {
			a.platform.Haptic(HapticError)
			a.showError("沒有存成：" + err.Error())
		} else {
			r.apply(&a.state)
			if saved != "" {
				a.showToast(saved)
			}
			a.wrote()
		}
		a.settle()
		a.bump()
	})
}

func (a *app) wrote() {
	if !a.state.Sync.Paired || a.run == nil {
		return
	}
	a.stopPush()
	if a.background {
		a.pushNow()
		return
	}
	a.cancelPush = a.run.after(pushDelay, func() {
		a.cancelPush = nil
		a.pushNow()
	})
}

func (a *app) stopPush() {
	if a.cancelPush != nil {
		a.cancelPush()
		a.cancelPush = nil
	}
}

func (a *app) pushNow() {
	f := a.readFor()
	var r reading
	var err error
	opened := false
	a.pushing++
	a.run.do(func(ctx context.Context) {
		if a.back == nil {
			return
		}
		opened = true
		err = a.back.push(ctx)
		r = a.back.read(ctx, f)
	}, func() {
		a.pushing--
		if opened {
			r.apply(&a.state)
			a.syncFailed(err)
		}
		a.settle()
		a.bump()
	})
}

func (a *app) flush() {
	a.background = true
	waiting := a.cancelPush != nil
	if !waiting && a.pushing == 0 && a.writing == 0 {
		return
	}
	a.stopPush()
	if a.bgTask == nil {
		a.bgTask = a.platform.BeginBackgroundTask("kuramai-sync")
	}
	if waiting {
		a.pushNow()
	}
}

func (a *app) settle() {
	if a.bgTask == nil || a.writing > 0 || a.pushing > 0 || a.cancelPush != nil {
		return
	}
	if err := a.bgTask.Close(); err != nil {
		log.Print(err)
	}
	a.bgTask = nil
}

func (a *app) tryCashCount(t screen.CashCountTrial) {
	var res screen.CashCountResult
	var err error
	a.io(func(ctx context.Context, b *backend) { res, err = b.cashCount(ctx, t) }, func() {
		a.state.CashCountTried(t, res, err)
	})
}

func (a *app) readSaleCost(t screen.SaleTrial) {
	var cost int64
	var err error
	a.io(func(ctx context.Context, b *backend) {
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
	a.run.do(func(ctx context.Context) {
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
		a.bump()
	})
}

func (a *app) networkChanged(online bool) {
	was := a.online
	a.online = online
	a.state.CameOnline(online)
	if online && !was {
		a.syncNow()
	}
	a.bump()
}

type toastNote struct {
	text   string
	failed bool
}

func (a *app) showToast(text string) {
	a.initSignals()
	a.toast.Set(toastNote{text: text})
}

func (a *app) showError(text string) {
	a.initSignals()
	a.toast.Set(toastNote{text: text, failed: true})
}
