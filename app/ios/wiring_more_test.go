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

func TestFlushingUploadsWithoutRunningCleanup(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	recordLunch(t, a, tt)
	before := len(srv.Requests())
	a.flush()
	jobs(a).drain()
	reqs := srv.Requests()[before:]
	if len(reqs) != 1 || !strings.HasPrefix(reqs[0], "PUT ") {
		t.Errorf("退背景 flush 上傳發出請求 %v，只應有 1 筆 PUT 不執行清理", reqs)
	}
	if st, err := a.back.coord.State(); err != nil || st.LastCleanupAt != "" {
		t.Fatalf("退背景上傳不應寫入 LastCleanupAt：state=%+v err=%v", st, err)
	}

	a.activate()
	jobs(a).drain()
	if st, err := a.back.coord.State(); err != nil || st.LastCleanupAt == "" || st.CleanupPending {
		t.Errorf("回到前景同步後應補做清理並記錄 LastCleanupAt：state=%+v err=%v", st, err)
	}
}

func TestFlushingMidForegroundSyncSkipsCleanup(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	recordLunch(t, a, tt)
	a.stopPush()
	before := len(srv.Requests())
	a.syncNow()
	a.flush()
	jobs(a).drain()
	var nonGet []string
	for _, r := range srv.Requests()[before:] {
		if !strings.HasPrefix(r, "GET ") {
			nonGet = append(nonGet, r)
		}
	}
	if len(nonGet) != 1 || !strings.HasPrefix(nonGet[0], "PUT ") {
		t.Errorf("前景同步途中退背景發出非 GET 請求 %v，應只有 1 筆 PUT", nonGet)
	}
	if st, err := a.back.coord.State(); err != nil || st.LastCleanupAt != "" || !st.CleanupPending {
		t.Errorf("前景同步途中退背景應跳過清理並標記待清理：state=%+v err=%v", st, err)
	}
}

func TestAReinstallStartedOfflineRestoresOnceOnlineWithNoWritesInBetween(t *testing.T) {
	_, creds := cloud(t)
	pcPushesLunch(t, creds)
	a, _ := startedApp(t, func(a *app) {
		_ = a.creds.Save(creds)
		setOffline(a)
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

func TestLeavingTheFrontWhileASaveIsWritingUploadsItInTheBackgroundTask(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	before := len(snapshots(srv))
	tap(t, tt, "記一筆", "午餐", "1", "2", "0", "OK")
	a.flush()
	p := a.platform.(*fakePlatform)
	if len(p.tasks) != 1 {
		t.Fatalf("存檔寫入中切到背景，背景任務 %q", p.tasks)
	}
	jobs(a).drain()
	if n := len(snapshots(srv)); n != before+1 {
		t.Errorf("切到背景時寫入的交易有 %d 個快照，要 %d 個", n, before+1)
	}
	if p.tasksEnded != 1 {
		t.Errorf("上傳後結束 %d 個背景任務，要 1 個", p.tasksEnded)
	}
	if w := jobs(a).waiting(); len(w) > 0 {
		t.Errorf("在背景還排了計時器 %v", w)
	}
}

func TestABackgroundSyncFailureDoesNotVibrate(t *testing.T) {
	a := offlineApp(t)
	a.syncFailed(errNoLedger)
	if p := a.platform.(*fakePlatform); len(p.haptics) > 0 {
		t.Errorf("背景同步失敗時有觸覺回饋 %v", p.haptics)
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
