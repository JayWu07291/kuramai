package main

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

var bg = context.Background()

func jobs(a *app) *testRunner { return a.run.(*testRunner) }

func cloud(t *testing.T) (*r2fake.Server, ksync.Credentials) {
	t.Helper()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	id, key, err := ksync.NewSnapshotKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return srv, ksync.Credentials{Env: "test", Endpoint: srv.URL, Bucket: srv.Bucket, AccessKeyID: "test-access", SecretAccessKey: "test-secret", KeyID: id, Key: key}
}

func snapshots(srv *r2fake.Server) []string {
	return slices.DeleteFunc(srv.Keys(), func(k string) bool { return filepath.Dir(k) != "snapshots" })
}

func startedApp(t *testing.T, setup func(a *app)) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	s := entrySettings()
	a.defaults = &s
	setup(a)
	tt := tester(a)
	a.start()
	jobs(a).drain()
	t.Cleanup(func() {
		if a.back != nil {
			_ = a.back.store.Close()
		}
	})
	tt.Frame()
	return a, tt
}

func liveCount(t *testing.T, a *app) int {
	t.Helper()
	n, err := a.back.store.LiveTxCount(bg)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func recordLunch(t *testing.T, a *app, tt *appTester) {
	t.Helper()
	tap(t, tt, "記一筆", "午餐", "1", "2", "0", "OK")
	tt.Frame()
	if _, ok := tt.Find("OK"); !ok {
		t.Fatalf("寫入完成前記帳頁就關了：texts %q", tt.Texts())
	}
	jobs(a).drain()
	tt.Frame()
	if _, ok := tt.Find("OK"); ok {
		t.Fatalf("寫入完成後記帳頁沒有關：texts %q", tt.Texts())
	}
}

func TestTheAppOpensOnTheHomePageWithoutSigningIn(t *testing.T) {
	a := offlineApp(t)
	tt := tester(a)
	a.start()
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月", "載入中")
	noButtons(t, tt, "儲存")
	jobs(a).drain()
	t.Cleanup(func() { _ = a.back.store.Close() })
	tt.Frame()
	tap(t, tt, "記一筆")
	wantTexts(t, tt, "早餐", "午餐")
	if p := a.platform.(*fakePlatform); !slices.Equal(p.excluded, []string{a.dataDir}) {
		t.Errorf("帳本資料夾沒有排除 iCloud 備份：%q，要 %q", p.excluded, a.dataDir)
	}
}

func TestRetryOpensALedgerThatFailedToOpen(t *testing.T) {
	a := offlineApp(t)
	s := entrySettings()
	a.defaults = &s
	good := a.dataDir
	a.dataDir = filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(a.dataDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	a.state.Open(screen.TabAccounts)
	tt := tester(a)
	a.start()
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "讀不到帳戶", "重試")
	a.dataDir = good
	click(t, tt, "重試")
	jobs(a).drain()
	t.Cleanup(func() {
		if a.back != nil {
			_ = a.back.store.Close()
		}
	})
	tt.Frame()
	noTexts(t, tt, "讀不到帳戶")
}

func TestASavedEntryIsWrittenToTheLocalLedger(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	recordLunch(t, a, tt)
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("帳本有 %d 筆交易，要 1 筆", n)
	}
	wantTexts(t, tt, "已儲存", "午餐")
}

func TestAnUnpairedAppGeneratesDueRecurringTransactionsAsItStarts(t *testing.T) {
	a, tt := startedApp(t, func(a *app) {
		a.defaults.RecurringRules = []rules.RecurringRule{{
			ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
			Item: "房租", Amount: 1_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{1},
			StartDate: "2026-11-01", EndKind: rules.EndNever,
		}}
	})
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("啟動後帳本有 %d 筆交易，要產生 11/1 的 1 筆定期交易", n)
	}
	wantTexts(t, tt, "已記上 1 筆定期交易")
}

func setOffline(a *app) {
	a.platform.(*fakePlatform).offline = true
	a.state.CameOnline(false)
}

func TestOfflineDisablesNothingAndAStandaloneAppShowsNoBanner(t *testing.T) {
	a, tt := startedApp(t, setOffline)
	recordLunch(t, a, tt)
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("離線記帳後帳本有 %d 筆交易，要 1 筆", n)
	}
	click(t, tt, "帳戶")
	if access(t, tt, "新增付款帳戶").Disabled {
		t.Error("離線時「新增付款帳戶」不能按")
	}
	noTexts(t, tt, "沒有網路", "離線中：修改需要連線")
}

func TestAPairedAppOfflineSaysSoWithTheUploadsWaiting(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) {
		_ = a.creds.Save(creds)
		setOffline(a)
	})
	recordLunch(t, a, tt)
	wantTexts(t, tt, "沒有網路・1 筆待上傳")
	if got := srv.Requests(); len(got) > 0 {
		t.Errorf("離線時還是連了 R2：%q", got)
	}
}

func TestAWriteUploadsThreeSecondsLater(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	before := len(snapshots(srv))
	recordLunch(t, a, tt)
	if got := jobs(a).waiting(); !slices.Equal(got, []time.Duration{3 * time.Second}) {
		t.Fatalf("寫入後的計時器 %v，要 3 秒", got)
	}
	if n := len(snapshots(srv)); n != before {
		t.Fatalf("3 秒到之前就上傳了：%d 個快照", n)
	}
	jobs(a).fire()
	jobs(a).drain()
	if n := len(snapshots(srv)); n != before+1 {
		t.Fatalf("3 秒後有 %d 個快照，要 %d 個", n, before+1)
	}
	openSyncPage(t, a, tt)
	wantTexts(t, tt, "已同步", "#000001")
	noTexts(t, tt, "待上傳變更")
	tap(t, tt, "立即同步")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "已完成同步", "#000001")
	if n := len(snapshots(srv)); n != before+1 {
		t.Errorf("沒有新修改時再同步，雲端有 %d 個快照，要維持 %d 個", n, before+1)
	}
}

func TestAPairedInitialLedgerUploadsNothing(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := pairedApp(t, creds)
	openSyncPage(t, a, tt)
	tap(t, tt, "立即同步")
	jobs(a).drain()
	tt.Frame()
	if got := snapshots(srv); len(got) != 0 {
		t.Errorf("初始帳本同步後雲端有快照 %q，要沒有快照", got)
	}
	if _, err := os.Stat(stateFileOf(a)); !os.IsNotExist(err) {
		t.Errorf("初始帳本同步後狀態檔的 Stat 得到 %v，要沒有這個檔案", err)
	}
	wantTexts(t, tt, "已完成同步", "還沒有上傳", "尚未同步")
}

func TestTheFirstWriteOfAnyKindUploadsTheFirstSnapshotOnce(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change rules.Change
	}{
		{"交易", spend("lunch-1", today, "lunch", "", 120_000)},
		{"付款帳戶", rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "wallet", Name: "皮夾", Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet", SortOrder: 9}}},
		{"主類別", rules.SaveCategory{Category: rules.Category{ID: "living", Kind: rules.KindExpense, Name: "生活", Icon: "house", SortOrder: 9}}},
		{"子類別", rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "bento", CategoryID: "food", Kind: rules.KindExpense, Name: "便當", Icon: "utensils", Swatch: 1, SortOrder: 9}}},
		{"預算", rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000}}},
		{"定期交易", rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rent", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
			Item: "房租", Amount: 1_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{1},
			StartDate: "2026-12-01", EndKind: rules.EndNever,
		}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, creds := cloud(t)
			a, tt := pairedApp(t, creds)
			commitReadingChanges(t, a, tc.change)
			openSyncPage(t, a, tt)
			for range 2 {
				tap(t, tt, "立即同步")
				jobs(a).drain()
				tt.Frame()
				if got := snapshots(srv); !slices.Equal(got, []string{"snapshots/0000000001.enc"}) {
					t.Fatalf("同步後雲端快照 = %q，要只有 seq 1", got)
				}
			}
		})
	}
}

func TestLeavingTheFrontUploadsAtOnceInABackgroundTask(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	before := len(snapshots(srv))
	recordLunch(t, a, tt)
	a.flush()
	p := a.platform.(*fakePlatform)
	if !slices.Equal(p.tasks, []string{"kuramai-sync"}) || p.tasksEnded != 0 {
		t.Fatalf("背景任務 %q，結束 %d 個", p.tasks, p.tasksEnded)
	}
	jobs(a).drain()
	if n := len(snapshots(srv)); n != before+1 {
		t.Fatalf("切到背景後有 %d 個快照，要 %d 個", n, before+1)
	}
	if p.tasksEnded != 1 {
		t.Errorf("上傳後結束了 %d 個背景任務，要 1 個", p.tasksEnded)
	}
	if w := jobs(a).waiting(); len(w) > 0 {
		t.Errorf("3 秒的計時器沒有取消：%v", w)
	}
}

func TestLeavingTheFrontWithNothingToUploadStartsNoTask(t *testing.T) {
	_, creds := cloud(t)
	a, _ := startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
	a.flush()
	if p := a.platform.(*fakePlatform); len(p.tasks) > 0 {
		t.Errorf("沒有要上傳的東西，還是開了背景任務 %q", p.tasks)
	}
}

func TestAReinstalledAppRestoresTheCloudLedgerWithoutDiverging(t *testing.T) {
	_, creds := cloud(t)
	pcPushesLunch(t, creds)

	a, _ := startedApp(t, func(a *app) {
		_ = a.creds.Save(creds)
		stale := []byte(`{"synced_seq": 5, "synced_ledger_version": 9, "status": "none"}`)
		if err := os.WriteFile(filepath.Join(a.dataDir, "test.sync_state.json"), stale, 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if n := liveCount(t, a); n != 1 {
		t.Fatalf("重裝後帳本有 %d 筆交易，要從雲端還原 1 筆", n)
	}
	if st, err := a.back.coord.State(); err != nil || st.Status != ksync.StatusNone || st.SyncedSeq != 1 {
		t.Errorf("重裝後同步狀態 %+v，要沒有分歧且同步到 1 號快照", st)
	}
}

func pcPushesLunch(t *testing.T, creds ksync.Credentials) {
	t.Helper()
	s := entrySettings()
	pc, err := ledger.Open(bg, filepath.Join(t.TempDir(), "pc.db"), ledger.OpenOptions{Defaults: &s})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	lunch := rules.NewTransaction{TxID: screen.NewID(), CreatedAt: noon(), Entry: rules.Expense{
		Date: today, SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 120_000, Currency: "TWD",
	}}
	if _, err := pc.Commit(bg, []rules.Change{lunch}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	pcSync := ksync.NewCoordinator(ksync.CoordinatorConfig{
		Env: "test", Store: pc, Creds: ksync.NewMemoryCredStore(), StateFile: filepath.Join(t.TempDir(), "pc.json"), MaxUserVersion: ledger.CurrentUserVersion,
	})
	if _, err := pcSync.Pair(bg, creds); err != nil {
		t.Fatal(err)
	}
	if _, err := pcSync.Push(bg); err != nil {
		t.Fatal(err)
	}
}
