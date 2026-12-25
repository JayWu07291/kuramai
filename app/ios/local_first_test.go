package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	gosync "sync"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

func liveMainLoop(t *testing.T) (post func(func()), waitUntil func(timeout time.Duration, label string, cond func() bool)) {
	t.Helper()
	ch := make(chan func(), 64)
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
	return post, waitUntil
}

func waitSignal(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("等待 %s 逾時", label)
	}
}

func closeStore(t *testing.T, a *app) {
	t.Helper()
	t.Cleanup(func() {
		if a.back != nil {
			_ = a.back.store.Close()
		}
	})
}

func blockingRateServer(t *testing.T) (srv *httptest.Server, started <-chan struct{}, release func()) {
	t.Helper()
	entered := make(chan struct{})
	gate := make(chan struct{})
	var enterOnce gosync.Once
	var relOnce gosync.Once
	release = func() { relOnce.Do(func() { close(gate) }) }
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enterOnce.Do(func() { close(entered) })
		<-gate
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"date":"2026-11-12","jpy":{"twd":0.21}}`))
	}))
	t.Cleanup(func() {
		release()
		srv.Close()
	})
	return srv, entered, release
}

func TestColdStartRendersLocalHomeBeforeBlockedNetworkResponds(t *testing.T) {
	dir := t.TempDir()
	s := entrySettings()
	dbPath := filepath.Join(dir, "test.db")
	st, err := ledger.Open(bg, dbPath, ledger.OpenOptions{Defaults: &s})
	if err != nil {
		t.Fatal(err)
	}
	breakfast := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "本機早餐", Amount: 85_000, Currency: "TWD",
	}}
	if _, err := st.Commit(bg, []rules.Change{breakfast}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	srv, creds := cloud(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var enterOnce gosync.Once
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enterOnce.Do(func() { close(entered) })
		<-release
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	creds.Endpoint = proxy.URL

	post, waitUntil := liveMainLoop(t)
	lr := newLiveRunner(post)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		lr.close()
		proxy.Close()
	})

	a := newApp(t, dir)
	a.defaults = &s
	a.run = lr
	if err := a.creds.Save(creds); err != nil {
		t.Fatal(err)
	}
	closeStore(t, a)

	tt := tester(a)
	a.start()
	tt.Frame()
	wantTexts(t, tt, "載入中")

	waitUntil(3*time.Second, "本機首頁渲染", func() bool {
		tt.Frame()
		return tt.HasText("本機早餐")
	})
	noTexts(t, tt, "載入中")

	waitSignal(t, entered, "R2 連線開始")
	close(release)
	waitUntil(3*time.Second, "背景同步完成並上傳", func() bool {
		st, err := a.back.coord.State()
		return err == nil && st.SyncedSeq == 1
	})
	tt.Frame()
	wantTexts(t, tt, "本機早餐")
}

func TestLocalWriteSearchAndCashCountDoNotBlockWhileNetworkHangs(t *testing.T) {
	srv, creds := cloud(t)
	var blockMu gosync.Mutex
	blockPut := false
	putStarted := make(chan struct{})
	putRelease := make(chan struct{})
	var putOnce gosync.Once
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		blockMu.Lock()
		shouldBlock := blockPut && r.Method == http.MethodPut
		blockMu.Unlock()
		if shouldBlock {
			putOnce.Do(func() { close(putStarted) })
			<-putRelease
		}
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	creds.Endpoint = proxy.URL

	rateSrv, rateStarted, releaseRate := blockingRateServer(t)

	post, waitUntil := liveMainLoop(t)
	lr := newLiveRunner(post)
	t.Cleanup(func() {
		select {
		case <-putRelease:
		default:
			close(putRelease)
		}
		releaseRate()
		lr.close()
		proxy.Close()
	})

	a := newApp(t, t.TempDir())
	s := entrySettings()
	a.defaults = &s
	a.rates = rates.New(rates.Config{Now: noon, URLs: []string{rateSrv.URL + "/{tag}/{code}"}})
	a.run = lr
	if err := a.creds.Save(creds); err != nil {
		t.Fatal(err)
	}
	closeStore(t, a)

	tt := tester(a)
	a.start()
	waitUntil(3*time.Second, "本機啟動完成", func() bool {
		tt.Frame()
		return !tt.HasText("載入中")
	})

	first := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "第一筆", Amount: 100_000, Currency: "TWD",
	}}
	if _, err := a.back.store.Commit(bg, []rules.Change{first}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	blockMu.Lock()
	blockPut = true
	blockMu.Unlock()
	a.pushNow()
	a.readTodayRate("JPY")

	waitSignal(t, putStarted, "背景上傳開始")
	waitSignal(t, rateStarted, "匯率抓取開始")

	tap(t, tt, "記一筆", "晚餐", "1", "2", "0", "OK")
	waitUntil(3*time.Second, "本機記帳落盤", func() bool {
		tt.Frame()
		return tt.HasText("已儲存") && tt.HasText("晚餐")
	})

	click(t, tt, "搜尋")
	tt.Advance(settleTime)
	tt.Type("晚餐")
	waitUntil(3*time.Second, "本機搜尋回傳", func() bool {
		tt.Frame()
		return tt.HasText("1 筆") && tt.HasText("晚餐")
	})

	click(t, tt, "返回")
	tt.Advance(time.Second)
	tap(t, tt, "帳戶", "現金", "盤點")
	waitUntil(3*time.Second, "本機盤點試算回傳", func() bool {
		tt.Frame()
		return tt.HasText("$-220")
	})

	close(putRelease)
	releaseRate()
	lr.close()
}

func TestSyncPipelineSkipsReloadWhenNothingChangedAndOnlyUpdatesSyncOnDivergence(t *testing.T) {
	_, creds := cloud(t)
	pcPushesLunch(t, creds)

	a := offlineApp(t)
	s := entrySettings()
	a.defaults = &s
	_ = a.creds.Save(creds)
	tt := tester(a)
	a.start()
	jobs(a).drain()
	closeStore(t, a)
	tt.Frame()
	wantTexts(t, tt, "午餐")

	a.syncNow()
	jobs(a).drainNet()
	if n := jobs(a).dbQueued(); n != 0 {
		t.Errorf("雲端與本機都沒有變動時，syncPipeline 後還派送了 %d 個 dbWorker 任務", n)
	}

	pcPushesSnack(t, creds)
	a.syncNow()

	tap(t, tt, "記一筆", "晚餐", "2", "0", "0", "OK")
	jobs(a).drainDB()
	tt.Frame()
	wantTexts(t, tt, "晚餐")

	jobs(a).drainNet()
	if n := jobs(a).dbQueued(); n != 1 {
		t.Fatalf("分歧後只應派送 1 個 SyncState 讀取，實際 %d 個", n)
	}
	jobs(a).drainDB()
	tt.Frame()
	wantTexts(t, tt, "晚餐")
	st, err := a.back.coord.State()
	if err != nil || st.Status != ksync.StatusDiverged {
		t.Errorf("分歧後同步狀態是 %+v（%v），要 %q", st, err, ksync.StatusDiverged)
	}
}

func pcPushesSnack(t *testing.T, creds ksync.Credentials) {
	t.Helper()
	s := entrySettings()
	pc, err := ledger.Open(context.Background(), filepath.Join(t.TempDir(), "pc2.db"), ledger.OpenOptions{Defaults: &s})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	pcSync := ksync.NewCoordinator(ksync.CoordinatorConfig{
		Env: "test", Store: pc, Creds: ksync.NewMemoryCredStore(),
		StateFile: filepath.Join(t.TempDir(), "pc2.json"), MaxUserVersion: ledger.CurrentUserVersion,
	})
	if _, err := pcSync.Pair(context.Background(), creds); err != nil {
		t.Fatal(err)
	}
	snack := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "遠端點心", Amount: 90_000, Currency: "TWD",
	}}
	if _, err := pc.Commit(context.Background(), []rules.Change{snack}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	if _, err := pcSync.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPushNowOnlyReadsSyncState(t *testing.T) {
	_, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) {
		_ = a.creds.Save(creds)
		setOffline(a)
	})
	recordLunch(t, a, tt)
	wantTexts(t, tt, "沒有網路・1 筆待上傳")

	outOfBand := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "外部寫入", Amount: 150_000, Currency: "TWD",
	}}
	if _, err := a.back.store.Commit(bg, []rules.Change{outOfBand}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	a.platform.(*fakePlatform).offline = false
	a.state.CameOnline(true)
	a.pushNow()
	jobs(a).drain()
	tt.Frame()

	st, err := a.back.coord.State()
	if err != nil || st.SyncedSeq != 1 {
		t.Fatalf("pushNow 後同步狀態 %+v（%v），要 SyncedSeq=1", st, err)
	}
	noTexts(t, tt, "待上傳", "外部寫入")
	tap(t, tt, "帳戶")
	tt.Frame()
	wantTexts(t, tt, "$-120")
	noTexts(t, tt, "$-270")
}

func TestShowMonthOnlyReadsCurrentMonth(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	octTx := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: "2026-10-15", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "十月拉麵", Amount: 250_000, Currency: "TWD",
	}}
	novTx := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "十一月早餐", Amount: 80_000, Currency: "TWD",
	}}
	if _, err := a.back.store.Commit(bg, []rules.Change{octTx, novTx}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	got := countReads(a)
	pickMonth(t, tt, "10 月")
	jobs(a).drain()
	tt.Frame()

	wantTexts(t, tt, "十月拉麵")
	access(t, tt, "連續記帳天數還沒讀到")
	if *got != (readCounts{month: 1}) {
		t.Errorf("切月份讀取次數 %+v，要只讀當月", *got)
	}
	tap(t, tt, "帳戶")
	jobs(a).drain()
	tt.Frame()
	access(t, tt, "現金，$-330")
	if *got != (readCounts{month: 1, overview: 1}) {
		t.Errorf("切到帳戶後讀取次數 %+v，要多一次完整刷新", *got)
	}
}

func TestOpenAccountOnlyReadsSingleAccount(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	cashTx := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "現金咖啡", Amount: 150_000, Currency: "TWD",
	}}
	esunTx := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard,
		Item: "玉山電費", Amount: 500_000, Currency: "TWD",
	}}
	if _, err := a.back.store.Commit(bg, []rules.Change{cashTx, esunTx}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	reloaded(a, tt)

	got := countReads(a)
	tap(t, tt, "帳戶", "現金")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月", "$-150", "現金咖啡")
	click(t, tt, "返回")
	jobs(a).drain()
	if *got != (readCounts{account: 1}) {
		t.Errorf("開啟付款帳戶讀取次數 %+v，要只讀這個帳戶", *got)
	}
}

func assertFlushedBackgroundWrite(t *testing.T, a *app, tt *appTester, srv *r2fake.Server, before int, action string) {
	t.Helper()
	a.flush()
	p := a.platform.(*fakePlatform)
	if len(p.tasks) != 1 || p.tasksEnded != 0 {
		t.Fatalf("%s動畫中切背景，背景任務 %q，結束 %d 個", action, p.tasks, p.tasksEnded)
	}
	if jobs(a).dbQueued() == 0 {
		t.Fatalf("切背景後沒有立刻送出本機%s寫入", action)
	}
	tt.Advance(2 * time.Second)
	jobs(a).drain()
	tt.Frame()
	if n := len(snapshots(srv)); n != before+1 {
		t.Errorf("切背景%s後有 %d 個快照，要 %d 個", action, n, before+1)
	}
	if p.tasksEnded != 1 {
		t.Errorf("上傳完成後結束 %d 個背景任務，要 1 個", p.tasksEnded)
	}
	if w := jobs(a).waiting(); len(w) > 0 {
		t.Errorf("在背景還排了防抖計時器 %v", w)
	}
}

func TestFlushingDuringDeleteAnimationCommitsAndUploadsInBackgroundTask(t *testing.T) {
	for _, tc := range []struct {
		name    string
		advance time.Duration
	}{
		{name: "dialog-delay", advance: 0},
		{name: "row-collapse", advance: motion("dialog-into-control").duration + 50*time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
			recordLunch(t, a, tt)
			jobs(a).fire()
			jobs(a).drain()
			before := len(snapshots(srv))

			swipeLeft(t, tt, "午餐")
			click(t, tt, "刪除午餐")
			click(t, tt, "刪除")
			if tc.advance > 0 {
				tt.Advance(tc.advance)
			}
			if n := liveCount(t, a); n != 1 {
				t.Fatalf("退背景前不應提前刪除，帳本有 %d 筆", n)
			}

			assertFlushedBackgroundWrite(t, a, tt, srv, before, "刪除")
			if n := liveCount(t, a); n != 0 {
				t.Fatalf("切背景後交易沒有落盤刪除，仍剩 %d 筆", n)
			}
		})
	}
}

func TestFlushingDuringArchiveAccountAnimationCommitsAndUploadsInBackgroundTask(t *testing.T) {
	for _, tc := range []struct {
		name    string
		advance time.Duration
	}{
		{name: "dialog-delay", advance: 0},
		{name: "row-collapse", advance: motion("dialog-into-control").duration + motion("slide-out").duration + 50*time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
			before := len(snapshots(srv))

			tap(t, tt, "帳戶", "玉山", "帳戶設定", "封存這個帳戶")
			tt.Frame()
			click(t, tt, "封存")
			if tc.advance > 0 {
				tt.Advance(tc.advance)
			}

			assertFlushedBackgroundWrite(t, a, tt, srv, before, "封存")
			set, err := a.back.store.Settings(bg)
			if err != nil {
				t.Fatal(err)
			}
			archived := false
			for _, acc := range set.PaymentAccounts {
				if acc.ID == "esun" {
					archived = acc.Archived
				}
			}
			if !archived {
				t.Fatal("切背景後玉山帳戶沒有寫入封存狀態")
			}
			noTexts(t, tt, "帳戶設定", "盤點")
			wantTexts(t, tt, "現金和銀行")
		})
	}
}

func TestForeignWriteMissingRateCommitsImmediatelyAndFillsInBackground(t *testing.T) {
	rateSrv, rateStarted, releaseRate := blockingRateServer(t)

	post, waitUntil := liveMainLoop(t)
	lr := newLiveRunner(post)
	t.Cleanup(func() {
		releaseRate()
		lr.close()
	})

	a := newApp(t, t.TempDir())
	s := entrySettings()
	a.defaults = &s
	a.rates = rates.New(rates.Config{Now: noon, URLs: []string{rateSrv.URL + "/{tag}/{code}"}})
	a.run = lr
	closeStore(t, a)

	tt := tester(a)
	a.start()
	waitUntil(3*time.Second, "本機啟動完成", func() bool {
		tt.Frame()
		return !tt.HasText("載入中")
	})

	localTx := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
		Item: "本機咖啡", Amount: 100_000, Currency: "TWD",
	}}
	if _, err := a.back.store.Commit(bg, []rules.Change{localTx}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}

	jpySub := screen.Submission{
		ID: screen.NewID(),
		Changes: []rules.Change{rules.NewTransaction{
			TxID: screen.NewID(), CreatedAt: noon(),
			Entry: rules.Expense{
				Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", PaymentMethod: rules.MethodCash,
				Item: "東京拉麵", Amount: 1_000_000, Currency: "JPY",
			},
		}},
	}
	a.write(jpySub, "已儲存", func(error) {})
	waitUntil(3*time.Second, "外幣交易立即以待補算寫入本機", func() bool {
		tt.Frame()
		return liveCount(t, a) == 2 && tt.HasText("東京拉麵")
	})
	waitSignal(t, rateStarted, "背景補算開始抓匯率")

	click(t, tt, "搜尋")
	tt.Advance(settleTime)
	tt.Type("本機咖啡")
	waitUntil(3*time.Second, "背景補匯率期間本機搜尋不被阻塞", func() bool {
		tt.Frame()
		return tt.HasText("1 筆") && tt.HasText("本機咖啡")
	})

	releaseRate()
	waitUntil(3*time.Second, "背景補算完成", func() bool {
		keys, err := a.back.store.PendingRateKeys(bg)
		return err == nil && len(keys) == 0
	})
}

func TestFlushingDuringColdStartProtectsSubsequentSyncNow(t *testing.T) {
	_, creds := cloud(t)
	a := offlineApp(t)
	s := entrySettings()
	a.defaults = &s
	_ = a.creds.Save(creds)
	closeStore(t, a)
	a.start()
	a.flush()
	jobs(a).drainDB()
	p := a.platform.(*fakePlatform)
	if len(p.tasks) != 1 || p.tasksEnded != 0 {
		t.Fatalf("冷啟動途中退背景後啟動 syncNow，背景任務 %q，結束 %d 個", p.tasks, p.tasksEnded)
	}
	jobs(a).drain()
	if p.tasksEnded != 1 {
		t.Errorf("syncNow 完成後結束 %d 個背景任務，要 1 個", p.tasksEnded)
	}
}

func TestForeignWriteUsesCachedRateWithoutPendingFill(t *testing.T) {
	rateSrv, _, releaseRate := blockingRateServer(t)
	releaseRate()

	a, tt := startedApp(t, func(a *app) {
		a.rates = rates.New(rates.Config{Now: noon, URLs: []string{rateSrv.URL + "/{tag}/{code}"}})
	})
	if _, err := a.rates.MarketRate(bg, "JPY", today); err != nil {
		t.Fatal(err)
	}

	jpySub := screen.Submission{
		ID: screen.NewID(),
		Changes: []rules.Change{rules.NewTransaction{
			TxID: screen.NewID(), CreatedAt: noon(),
			Entry: rules.Expense{
				Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash-jpy", PaymentMethod: rules.MethodCash,
				Item: "大阪章魚燒", Amount: 1_000_000, Currency: "JPY",
			},
		}},
	}
	var writeErr error
	a.write(jpySub, "已儲存", func(err error) { writeErr = err })
	jobs(a).drainDB()
	tt.Frame()
	if writeErr != nil {
		t.Fatalf("已快取匯率的外幣寫入失敗：%v", writeErr)
	}
	if keys, err := a.back.store.PendingRateKeys(bg); err != nil || len(keys) != 0 {
		t.Fatalf("已快取匯率不該寫成待補算：keys=%v err=%v", keys, err)
	}
	wantTexts(t, tt, "大阪章魚燒", "$-210")
}

func TestStaleMonthReadingErrorDoesNotOverwriteNewMonth(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	reading{readFor: readFor{month: "2026-10"}, err: errors.New("stale read error")}.apply(a)
	tt.Frame()
	noTexts(t, tt, "讀不到這個月的帳")
}

func TestFlushingDuringSyncNowHoldsBackgroundTaskUntilSyncEnds(t *testing.T) {
	_, creds := cloud(t)
	a, _ := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	a.syncNow()
	a.flush()
	p := a.platform.(*fakePlatform)
	if len(p.tasks) != 1 || p.tasksEnded != 0 {
		t.Fatalf("syncNow 進行中切背景，背景任務 %q，結束 %d 個", p.tasks, p.tasksEnded)
	}
	jobs(a).drain()
	if p.tasksEnded != 1 {
		t.Errorf("syncNow 完成後結束 %d 個背景任務，要 1 個", p.tasksEnded)
	}
}

func TestOpeningAnotherAccountDuringArchiveAnimationKeepsTheNewAccountOpen(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	tap(t, tt, "帳戶", "玉山", "帳戶設定", "封存這個帳戶")
	tt.Frame()
	click(t, tt, "封存")
	tt.Advance(motion("dialog-into-control").duration + 20*time.Millisecond)
	tt.Frame()
	tap(t, tt, "現金")
	tt.Frame()
	wantTexts(t, tt, "帳戶設定", "盤點")

	tt.Advance(2 * time.Second)
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "帳戶設定", "盤點")
}
