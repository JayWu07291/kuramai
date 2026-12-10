package main

import (
	"context"
	"errors"
	"log"
	"net"
	"time"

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

func (a *app) start() {
	a.state.OpenEntry(a.today())
	online, month, today, now := a.online, a.state.Month, a.today(), a.clock()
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
		r = a.back.read(ctx, month)
	}, func() {
		if openErr != nil {
			a.state.Home.Error = "帳本打不開：" + openErr.Error()
		} else {
			r.apply(&a.state)
			a.syncFailed(syncErr)
		}
		a.bump()
	})
}

func (a *app) syncNow() {
	online, month, today, now := a.online, a.state.Month, a.today(), a.clock()
	var r reading
	var err error
	a.io(func(ctx context.Context, b *backend) {
		err = b.syncPipeline(ctx, online, today, now)
		r = b.read(ctx, month)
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
	month := a.state.Month
	var r reading
	a.io(func(ctx context.Context, b *backend) { r = b.read(ctx, month) }, func() { r.apply(&a.state) })
}

func (a *app) reread() {
	a.reload()
	a.bump()
}

func (a *app) write(sub screen.Submission, saved string, done func(error)) {
	if a.run == nil {
		done(errNoLedger)
		return
	}
	month, now := a.state.Month, a.clock()
	err := errNoLedger
	var r reading
	a.writing++
	a.run.do(func(ctx context.Context) {
		if a.back == nil {
			return
		}
		if err = a.back.commit(ctx, sub.Changes, now); err == nil {
			r = a.back.read(ctx, month)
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
	month := a.state.Month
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
		r = a.back.read(ctx, month)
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
