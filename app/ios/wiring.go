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

func (a *app) io(work func(ctx context.Context, b *backend), then func()) {
	if a.run == nil {
		return
	}
	a.run.do(func(ctx context.Context) {
		if a.back != nil {
			work(ctx, a.back)
		}
	}, func() {
		then()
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
	a.showToast("同步沒有完成：" + err.Error())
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
	month, now := a.state.Month, a.clock()
	err := errors.New("帳本沒有打開")
	var r reading
	a.io(func(ctx context.Context, b *backend) {
		if err = b.commit(ctx, sub.Changes, now); err == nil {
			r = b.read(ctx, month)
		}
	}, func() {
		done(err)
		if err != nil {
			a.showToast("沒有存成：" + err.Error())
			return
		}
		r.apply(&a.state)
		if saved != "" {
			a.showToast(saved)
		}
		a.wrote()
	})
	if a.run == nil {
		done(err)
	}
}

func (a *app) wrote() {
	if !a.state.Sync.Paired || a.run == nil {
		return
	}
	if a.cancelPush != nil {
		a.cancelPush()
	}
	a.cancelPush = a.run.after(pushDelay, func() {
		a.cancelPush = nil
		a.pushNow(func() {})
	})
}

func (a *app) pushNow(finished func()) {
	month := a.state.Month
	var r reading
	var err error
	a.io(func(ctx context.Context, b *backend) {
		err = b.push(ctx)
		r = b.read(ctx, month)
	}, func() {
		r.apply(&a.state)
		a.syncFailed(err)
		finished()
	})
}

func (a *app) flush() {
	if a.cancelPush == nil {
		return
	}
	a.cancelPush()
	a.cancelPush = nil
	task := a.platform.BeginBackgroundTask("kuramai-sync")
	a.pushNow(func() {
		if err := task.Close(); err != nil {
			log.Print(err)
		}
	})
}

func (a *app) tryCashCount(t screen.CashCountTrial) {
	var res screen.CashCountResult
	var err error
	a.io(func(ctx context.Context, b *backend) { res, err = b.cashCount(ctx, t) }, func() {
		a.state.CashCountTried(t, res, err)
	})
}

func (a *app) networkChanged(online bool) {
	a.online = online
	if a.state.CameOnline(online) {
		a.syncNow()
	}
	a.bump()
}

func (a *app) showToast(text string) {
	a.initSignals()
	a.toast.Set(text)
}
