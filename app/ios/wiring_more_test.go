package main

import (
	"strings"
	"testing"
)

func puts(srv interface{ Requests() []string }) int {
	n := 0
	for _, r := range srv.Requests() {
		if strings.HasPrefix(r, "PUT") {
			n++
		}
	}
	return n
}

func TestLeavingTheFrontDuringAnUploadHoldsABackgroundTaskUntilItEnds(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	before := len(snapshots(srv))
	recordLunch(t, a, tt)
	jobs(a).fire()
	a.flush()
	p := a.platform.(*fakePlatform)
	if len(p.tasks) != 1 || p.tasksEnded != 0 {
		t.Fatalf("上傳進行中切到背景，背景任務 %q，結束 %d 個", p.tasks, p.tasksEnded)
	}
	jobs(a).drain()
	if p.tasksEnded != 1 || len(snapshots(srv)) != before+1 {
		t.Errorf("上傳完成後結束 %d 個背景任務、%d 個快照", p.tasksEnded, len(snapshots(srv)))
	}
}

func TestAnUploadTimerThatFiresAfterTheFlushDoesNotUploadAgain(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	recordLunch(t, a, tt)
	before := puts(srv)
	a.flush()
	jobs(a).fireCancelled()
	jobs(a).drain()
	if n := puts(srv) - before; n != 1 {
		t.Errorf("切到背景後上傳了 %d 次，要 1 次", n)
	}
}

func TestAReinstallStartedOfflineRestoresOnceOnlineWithNoWritesInBetween(t *testing.T) {
	_, creds := cloud(t)
	pcPushesLunch(t, creds)
	a, _ := startedApp(t, func(a *app) {
		_ = a.creds.Save(creds)
		a.online = false
	})
	if n := liveCount(t, a); n != 0 {
		t.Fatalf("離線啟動就有 %d 筆交易", n)
	}
	a.networkChanged(true)
	jobs(a).drain()
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("恢復連線後帳本有 %d 筆交易，要還原 1 筆", n)
	}
}

func TestWithoutALedgerTheScreenKeepsItsDataAndASaveSaysWhy(t *testing.T) {
	a, tt := entryApp(t)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "午餐", "晚餐")
	tap(t, tt, "午餐", "1", "2", "0", "OK")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "沒有存成：帳本沒有打開")
	if p := a.platform.(*fakePlatform); len(p.haptics) == 0 || p.haptics[len(p.haptics)-1] != HapticError {
		t.Errorf("存不成時的觸覺回饋是 %v，要 HapticError", p.haptics)
	}
}
