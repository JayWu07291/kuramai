package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	ksync "github.com/JayWu07291/kuramai/sync"
)

const unknownBanner = "讀不到同步狀態"

var retryPlaces = []struct {
	name string
	open func(t *testing.T, a *app, tt *appTester)
}{
	{"橫幅", func(*testing.T, *app, *appTester) {}},
	{"同步頁", openSyncPage},
}

func retrySync(t *testing.T, a *app, tt *appTester) {
	t.Helper()
	tap(t, tt, "重試")
	jobs(a).drain()
	tt.Frame()
}

func stateBytes(t *testing.T, a *app) []byte {
	t.Helper()
	raw, err := os.ReadFile(stateFileOf(a))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func wantSettingsDot(t *testing.T, tt *appTester, want bool) {
	t.Helper()
	if _, ok := tt.Find("設定，同步需要處理"); ok != want {
		t.Errorf("設定分頁紅點 %v，要 %v", ok, want)
	}
}

func syncedLunchApp(t *testing.T, creds ksync.Credentials) (*app, *appTester, *lockableCreds, []byte) {
	t.Helper()
	a, tt, keys := lockablePairedApp(t, creds, func(*app) {})
	recordLunch(t, a, tt)
	jobs(a).fire()
	jobs(a).drain()
	return a, tt, keys, stateBytes(t, a)
}

func TestRetryingKeepsThePromptUntilTheStateIsReadThenSyncs(t *testing.T) {
	for _, place := range retryPlaces {
		for _, c := range unknownCauses {
			t.Run(place.name+"："+c.name, func(t *testing.T) {
				srv, creds := cloud(t)
				a, tt, keys, healthy := syncedLunchApp(t, creds)
				c.breakIt(t, a, keys)
				reloaded(a, tt)
				wantTexts(t, tt, unknownBanner)
				wantSettingsDot(t, tt, true)
				recordLunch(t, a, tt)
				place.open(t, a, tt)
				requests := len(srv.Requests())

				for range 2 {
					retrySync(t, a, tt)
					wantTexts(t, tt, unknownBanner, "重試", "讀不到同步狀態，暫時無法同步")
				}
				if n := len(srv.Requests()); n != requests {
					t.Errorf("狀態讀不到時重試連了雲端 %d 次", n-requests)
				}
				if got := stateBytes(t, a); c.name == "狀態檔損壞" && string(got) != brokenState {
					t.Errorf("重試後損壞的狀態檔變成 %q", got)
				}
				assertCleanReactivity(t, tt.Tester)

				c.recover(t, a, keys, healthy)
				retrySync(t, a, tt)
				wantTexts(t, tt, "已完成同步")
				tt.Advance(settleTime)
				noExactTexts(t, tt, unknownBanner, "狀態不明", "重試")
				wantSettingsDot(t, tt, false)
				if n, stored := liveCount(t, a), len(snapshots(srv)); n != 2 || stored != 2 {
					t.Errorf("恢復後帳本 %d 筆、雲端 %d 份快照，要 2 筆與 2 份", n, stored)
				}
				assertCleanReactivity(t, tt.Tester)
			})
		}
	}
}

func TestTheStateCanBeRecoveredOfflineAndUploadsOnceTheNetworkIsBack(t *testing.T) {
	for _, place := range retryPlaces {
		for _, c := range unknownCauses {
			t.Run(place.name+"："+c.name, func(t *testing.T) {
				srv, creds := cloud(t)
				a, tt, keys, healthy := syncedLunchApp(t, creds)
				c.breakIt(t, a, keys)
				setOffline(a)
				recordLunch(t, a, tt)
				place.open(t, a, tt)
				requests := len(srv.Requests())
				retrySync(t, a, tt)
				wantTexts(t, tt, unknownBanner)

				c.recover(t, a, keys, healthy)
				retrySync(t, a, tt)
				noExactTexts(t, tt, "已完成同步", "沒有網路，連上網路後再同步")
				wantTexts(t, tt, "已讀到同步狀態")
				tt.Advance(settleTime)
				noExactTexts(t, tt, unknownBanner, "狀態不明", "重試")
				if place.name == "橫幅" {
					wantTexts(t, tt, "沒有網路・1 筆待上傳")
				} else {
					wantTexts(t, tt, "離線", "1 筆", "#000001・金鑰 "+creds.KeyID)
				}
				if n := len(srv.Requests()); n != requests || liveCount(t, a) != 2 {
					t.Errorf("離線重試連了雲端 %d 次、帳本 %d 筆，要 0 次與 2 筆", n-requests, liveCount(t, a))
				}

				a.networkChanged(true)
				jobs(a).drain()
				tt.Frame()
				if n, stored := liveCount(t, a), len(snapshots(srv)); n != 2 || stored != 2 {
					t.Errorf("連網後帳本 %d 筆、雲端 %d 份快照，要 2 筆與 2 份", n, stored)
				}
				assertCleanReactivity(t, tt.Tester)
			})
		}
	}
}

func commitRentRule(t *testing.T, a *app) {
	t.Helper()
	if _, err := a.back.store.Commit(bg, []rules.Change{rules.SaveRecurringRule{Rule: rentRule()[0]}}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
}

func TestChangesOnBothSidesAskForADecisionAfterTheStateRecovers(t *testing.T) {
	for _, place := range retryPlaces {
		for _, c := range unknownCauses {
			t.Run(place.name+"："+c.name, func(t *testing.T) {
				srv, creds := cloud(t)
				a, tt, keys, healthy := syncedLunchApp(t, creds)
				c.breakIt(t, a, keys)
				commitRentRule(t, a)
				recordLunch(t, a, tt)
				pcPushesSnack(t, creds)
				stored := snapshots(srv)
				place.open(t, a, tt)

				c.recover(t, a, keys, healthy)
				retrySync(t, a, tt)
				tt.Advance(settleTime)
				wantTexts(t, tt, "雲端最新版本", "#000002", "改用雲端版本", "以本機版本強制上傳")
				if got := snapshots(srv); !slices.Equal(got, stored) {
					t.Errorf("使用者還沒選，雲端快照從 %q 變成 %q", stored, got)
				}
				if n := liveCount(t, a); n != 2 {
					t.Errorf("使用者還沒選，帳本有 %d 筆交易，要維持 2 筆且沒有定期交易", n)
				}
				tap(t, tt, "返回", "返回")
				tt.Advance(settleTime)
				wantTexts(t, tt, "雲端與本機版本分歧")
				assertCleanReactivity(t, tt.Tester)
			})
		}
	}
}

func TestRecurringTransactionsWaitForASuccessfulPullAfterRecovery(t *testing.T) {
	srv, creds := cloud(t)
	down := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down {
			panic(http.ErrAbortHandler)
		}
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	creds.Endpoint = proxy.URL
	a, tt, _, healthy := syncedLunchApp(t, creds)
	breakStateFile(t, a)
	commitRentRule(t, a)
	reloaded(a, tt)
	retrySync(t, a, tt)
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("狀態不明時重試後帳本有 %d 筆交易，要 1 筆", n)
	}

	if err := os.WriteFile(stateFileOf(a), healthy, 0o600); err != nil {
		t.Fatal(err)
	}
	down = true
	retrySync(t, a, tt)
	wantTexts(t, tt, "連不上雲端，請確認網路後再試")
	noExactTexts(t, tt, unknownBanner)
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("拉取失敗後帳本有 %d 筆交易，還不能產生定期交易", n)
	}

	down = false
	openSyncPage(t, a, tt)
	for range 2 {
		tap(t, tt, "立即同步")
		jobs(a).drain()
		tt.Frame()
	}
	if n, stored := liveCount(t, a), len(snapshots(srv)); n != 2 || stored != 2 {
		t.Errorf("拉取成功後帳本 %d 筆、雲端 %d 份快照，要 2 筆與 2 份", n, stored)
	}
}

func TestTappingRetryAgainWhileItRunsDoesNothing(t *testing.T) {
	for _, place := range retryPlaces {
		t.Run(place.name, func(t *testing.T) {
			_, creds := cloud(t)
			a, tt, _, healthy := syncedLunchApp(t, creds)
			breakStateFile(t, a)
			reloaded(a, tt)
			place.open(t, a, tt)
			tap(t, tt, "重試")
			queued := len(jobs(a).jobs)
			tap(t, tt, "重試")
			if n := len(jobs(a).jobs); queued == 0 || n != queued {
				t.Errorf("重試中再點一次後排了 %d 件工作，要維持 %d 件", n, queued)
			}
			jobs(a).drain()
			tt.Frame()
			wantTexts(t, tt, unknownBanner)

			if err := os.WriteFile(stateFileOf(a), healthy, 0o600); err != nil {
				t.Fatal(err)
			}
			retrySync(t, a, tt)
			wantTexts(t, tt, "已完成同步")
		})
	}
}

func TestThePromptLeavesBeforeASlowSyncFinishes(t *testing.T) {
	_, creds := cloud(t)
	a, tt, _, healthy := syncedLunchApp(t, creds)
	breakStateFile(t, a)
	reloaded(a, tt)
	openSyncPage(t, a, tt)
	if err := os.WriteFile(stateFileOf(a), healthy, 0o600); err != nil {
		t.Fatal(err)
	}
	tap(t, tt, "重試")
	jobs(a).drainDB()
	tt.Frame()
	tt.Advance(settleTime)
	noExactTexts(t, tt, unknownBanner, "狀態不明", "重試")
	wantTexts(t, tt, "同步中…", "#000001・金鑰 "+creds.KeyID)
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "已同步")
}

func TestARecoveryFoundByAnyReadResumesTheSyncOnce(t *testing.T) {
	srv, creds := cloud(t)
	a, tt, _, healthy := syncedLunchApp(t, creds)
	breakStateFile(t, a)
	recordLunch(t, a, tt)
	wantTexts(t, tt, unknownBanner)
	if err := os.WriteFile(stateFileOf(a), healthy, 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded(a, tt)
	jobs(a).drain()
	tt.Frame()
	noExactTexts(t, tt, unknownBanner)
	if n := len(snapshots(srv)); n != 2 {
		t.Errorf("讀到狀態後雲端有 %d 份快照，要補傳成 2 份", n)
	}
	requests := len(srv.Requests())
	reloaded(a, tt)
	jobs(a).drain()
	if n := len(srv.Requests()); n != requests {
		t.Errorf("恢復後一般讀取又連了雲端 %d 次", n-requests)
	}
}
