package main

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/ledger"
	ksync "github.com/JayWu07291/kuramai/sync"
)

func TestAStateLostDuringThePullHoldsBackRecurringTransactions(t *testing.T) {
	type lossCase struct {
		name string
		lose func(t *testing.T, a *app, keys *lockableCreds)
		live int
	}
	cases := []lossCase{{"拉取期間短暫讀不到", func(_ *testing.T, a *app, keys *lockableCreds) {
		keys.locked = true
		a.back.probeSync()
		keys.locked = false
	}, 2}}
	for _, c := range unknownCauses {
		cases = append(cases, lossCase{"拉取後仍然" + c.name, c.breakIt, 1})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			f, creds := behindFlakyCloud(t, srv, creds)
			a, tt, keys, _ := syncedLunchApp(t, creds)
			commitRentRule(t, a)
			reloaded(a, tt)
			lost := false
			f.answerWith(func(w http.ResponseWriter, r *http.Request) {
				if !lost {
					lost = true
					tc.lose(t, a, keys)
				}
				srv.Config.Handler.ServeHTTP(w, r)
			})
			step := syncStep{online: true, now: noon(), before: a.back.probeSync()}
			_, needRecurring, err := a.back.pullStep(bg, step, true)
			if needRecurring || !errors.Is(err, ksync.ErrStateUnknown) {
				t.Errorf("拉取期間狀態不明後得到 needRecurring=%v（%v），要停下來並回報狀態不明", needRecurring, err)
			}
			a.syncNow()
			jobs(a).drain()
			if n := liveCount(t, a); n != tc.live {
				t.Errorf("之後的同步讓帳本有 %d 筆交易，要 %d 筆", n, tc.live)
			}
		})
	}
}

type hookedCreds struct {
	ksync.CredStore
	onLoad func()
}

func (c *hookedCreds) Load(env string) (ksync.Credentials, error) {
	if c.onLoad != nil {
		c.onLoad()
	}
	return c.CredStore.Load(env)
}

func restorableApp(t *testing.T) (a *app, tt *appTester, keys *hookedCreds, restore func()) {
	t.Helper()
	_, creds := cloud(t)
	keys = &hookedCreds{CredStore: ksync.NewMemoryCredStore()}
	if err := keys.Save(creds); err != nil {
		t.Fatal(err)
	}
	a, tt = startedApp(t, func(a *app) { a.creds = keys })
	raw, _, err := forkedStore(t, a, spend("restored", today, "lunch", "", 20_000)).SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	return a, tt, keys, func() {
		if _, _, err := a.back.store.VerifyAndSwap(bg, raw, ledger.CurrentUserVersion, nil); err != nil {
			t.Error(err)
		}
	}
}

func TestASyncReadingInterruptedByARestoreReadsTheStateAgain(t *testing.T) {
	a, tt, keys, restore := restorableApp(t)
	loads := 0
	keys.onLoad = func() {
		loads++
		switch loads {
		case 1:
			restore()
		case 2:
			if err := os.WriteFile(stateFileOf(a), []byte(`{"synced_seq": 7, "synced_ledger_version": 1, "status": "none"}`), 0o600); err != nil {
				t.Error(err)
			}
		}
	}
	a.applySync(a.back.readSync(bg, &a.state))
	openSyncPage(t, a, tt)
	wantTexts(t, tt, "已同步", "#000007")
	noTexts(t, tt, "待上傳變更")
}

func TestASyncReadingThatNeverSettlesIsNotAppliedToTheRestoredLedger(t *testing.T) {
	a, tt, keys, restore := restorableApp(t)
	keys.onLoad = restore
	r := a.back.readSync(bg, &a.state)
	keys.onLoad = nil
	reloaded(a, tt)
	openSyncPage(t, a, tt)
	tt.Advance(settleTime)
	before := tt.Texts()
	r.seq = a.state.BeginSyncRead()
	r.sync.state.SyncedSeq = 9
	a.applySync(r)
	tt.Advance(settleTime)
	if got := tt.Texts(); !slices.Equal(got, before) {
		t.Errorf("還原期間的讀取改變了同步頁：%q，要維持 %q", got, before)
	}
}

func TestAnUploadCountsOneStateLossOnce(t *testing.T) {
	_, creds := cloud(t)
	a, _, keys, _ := syncedLunchApp(t, creds)
	keys.locked = true
	before := a.back.upload.stateLosses.Load()
	if _, err := a.back.push(bg, ksync.PushOptions{}); !errors.Is(err, ksync.ErrStateUnknown) {
		t.Fatalf("憑證讀不到時上傳回 %v", err)
	}
	if n := a.back.upload.stateLosses.Load() - before; n != 1 {
		t.Errorf("同一次讀取失敗記了 %d 次，要 1 次", n)
	}
}

func TestARejectedSyncReadingStartsNoSync(t *testing.T) {
	_, creds := cloud(t)
	a, tt, _, _ := syncedLunchApp(t, creds)
	older := a.back.readSync(bg, &a.state)
	reloaded(a, tt)
	a.back.upload.requirePull()
	a.applySync(older)
	if n := len(jobs(a).jobs); n != 0 {
		t.Errorf("過期的同步讀取排了 %d 件工作，要 0 件", n)
	}
	a.applySync(a.back.readSync(bg, &a.state))
	if n := len(jobs(a).jobs); n != 1 {
		t.Errorf("最新的同步讀取排了 %d 件工作，要補 1 次同步", n)
	}
}

func TestAnOrdinaryReadThatConfirmsAStandaloneAppRecordsDueRecurring(t *testing.T) {
	keys := &lockableCreds{CredStore: ksync.NewMemoryCredStore(), locked: true}
	a, tt := startedApp(t, func(a *app) {
		a.creds = keys
		a.defaults.RecurringRules = rentRule()
	})
	breakStateFile(t, a)
	reloaded(a, tt)
	if n := liveCount(t, a); n != 0 {
		t.Fatalf("憑證讀不到時產生了 %d 筆定期交易", n)
	}
	keys.locked = false
	for range 2 {
		reloaded(a, tt)
		jobs(a).drain()
		tt.Frame()
		if n := liveCount(t, a); n != 1 {
			t.Errorf("一般讀取確認未配對後有 %d 筆定期交易，要 1 筆", n)
		}
		wantTexts(t, tt, unknownBanner)
	}
}

func TestQueuedUploadsReportOneUnconfirmedResultOnce(t *testing.T) {
	srv, creds := cloud(t)
	f, creds := behindFlakyCloud(t, srv, creds)
	a, tt := pairedApp(t, creds)
	recordLunch(t, a, tt)
	a.stopPush()
	f.breakPuts(dropConnection)
	a.pushNow()
	a.pushNow()
	var reports int
	for range 2 {
		a.shell.toast.Set(toastNote{})
		if !jobs(a).stepKind(true) {
			t.Fatal("沒有排隊中的上傳")
		}
		if a.shell.toast.Peek().failed {
			reports++
		}
	}
	if n := f.puts.Load(); n != 1 || reports != 1 {
		t.Errorf("兩次排隊的上傳送了 %d 次、回報 %d 次，要各 1 次", n, reports)
	}
}

func TestAnUnconfirmedForcedUploadBlocksUploadsUntilTheCloudIsChecked(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer http.HandlerFunc
	}{
		{"上傳途中斷線", dropConnection},
		{"雲端回報 502", answerStatus(http.StatusBadGateway)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			f, creds := behindFlakyCloud(t, srv, creds)
			a, tt, _, undiverged := syncedLunchApp(t, creds)
			recordLunch(t, a, tt)
			a.stopPush()
			pcPushesSnack(t, creds)
			a.syncNow()
			jobs(a).drain()
			tt.Frame()
			wantTexts(t, tt, "雲端與本機版本分歧")

			f.breakPuts(tc.answer)
			a.resolve(ksync.ResolveForcePushLocal)
			jobs(a).drain()
			f.answerWith(srv.Config.Handler.ServeHTTP)
			if err := os.WriteFile(stateFileOf(a), undiverged, 0o600); err != nil {
				t.Fatal(err)
			}
			reloaded(a, tt)
			puts := f.puts.Load()
			recordLunch(t, a, tt)
			jobs(a).fire()
			a.pushNow()
			jobs(a).drain()
			if n := f.puts.Load(); n != puts {
				t.Errorf("強制上傳結果未確認時又自動上傳了 %d 次", n-puts)
			}
			before := len(srv.Requests())
			a.activate()
			jobs(a).drain()
			if got := srv.Requests()[before:]; len(got) == 0 || !strings.HasPrefix(got[0], "GET ") {
				t.Errorf("回到前景後的請求是 %q，要先查雲端", got)
			}
		})
	}
}

func TestADivergenceFoundAfterLeavingTheSyncPageDoesNotReopenIt(t *testing.T) {
	for _, tc := range []struct {
		name   string
		broken bool
		button string
		leave  func(a *app)
	}{
		{"立即同步後離開", false, "立即同步", func(*app) {}},
		{"重試後離開", true, "重試", func(*app) {}},
		{"重試讀到狀態後離開", true, "重試", func(a *app) { jobs(a).drainDB() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, creds := cloud(t)
			a, tt, _, healthy := syncedLunchApp(t, creds)
			recordLunch(t, a, tt)
			a.stopPush()
			pcPushesSnack(t, creds)
			if tc.broken {
				breakStateFile(t, a)
				reloaded(a, tt)
			}
			openSyncPage(t, a, tt)
			if err := os.WriteFile(stateFileOf(a), healthy, 0o600); err != nil {
				t.Fatal(err)
			}
			tap(t, tt, tc.button)
			tc.leave(a)
			tt.Frame()
			tap(t, tt, "返回")
			jobs(a).drain()
			tt.Frame()
			tt.Advance(settleTime)
			noTexts(t, tt, "處理版本分歧", "雲端最新版本", "改用雲端版本")
			noButtons(t, tt, "返回")
			wantTexts(t, tt, "雲端與本機版本分歧")
		})
	}
}
