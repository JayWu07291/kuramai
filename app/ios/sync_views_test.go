package main

import (
	"crypto/rand"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
	"github.com/egoist/mygo/plugins/sqlite"
)

func pairCodeOf(t *testing.T, creds ksync.Credentials) string {
	t.Helper()
	code, err := ksync.EncodePair(creds)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func wantSideStoreOpened(t *testing.T, p *fakePlatform) {
	t.Helper()
	if !slices.Equal(p.openedURLs, []string{"sidestore://"}) {
		t.Errorf("打開外部連結 %q，要 [\"sidestore://\"]", p.openedURLs)
	}
}

func openSyncPage(t *testing.T, a *app, tt *appTester) {
	t.Helper()
	tap(t, tt, "設定")
	tap(t, tt, "同步與備份")
	jobs(a).drain()
	tt.Frame()
}

func TestTheSettingsPageShowsSyncFirstAndTheVersionWithItsTestTag(t *testing.T) {
	_, tt := startedApp(t, func(a *app) { a.about.version, a.about.build = "0.3.0", "41" })
	tap(t, tt, "設定")
	wantTexts(t, tt, "同步與備份", "未配對", "版本", "0.3.0（build 41）", "測試")
}

func TestAProductionBuildShowsNoTestTag(t *testing.T) {
	a := offlineApp(t)
	a.about = about{version: "0.3.0", build: "41", channel: "prod"}
	tt := tester(a)
	tap(t, tt, "設定")
	wantTexts(t, tt, "0.3.0（build 41）")
	noTexts(t, tt, "測試")
}

func TestPastingAPairCodePairsUploadsTheLocalLedgerAndClearsTheClipboard(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := startedApp(t, func(*app) {})
	recordLunch(t, a, tt)
	openSyncPage(t, a, tt)
	wantTexts(t, tt, "尚未配對雲端同步")
	p := a.platform.(*fakePlatform)
	p.clipboard = pairCodeOf(t, creds)
	tap(t, tt, "從剪貼簿貼上配對碼", "配對並清空剪貼簿")
	jobs(a).drain()
	tt.Frame()
	if p.cleared != 1 || p.clipboard != "" {
		t.Errorf("配對後剪貼簿清了 %d 次、還有 %q", p.cleared, p.clipboard)
	}
	if !a.back.paired() {
		t.Fatal("貼上配對碼後沒有配對")
	}
	if n := len(snapshots(srv)); n != 1 {
		t.Errorf("配對後雲端有 %d 份快照，要上傳本機帳本 1 份", n)
	}
	tt.Advance(settleTime)
	wantTexts(t, tt, "立即同步", "歷史快照還原", "解除配對")
	noTexts(t, tt, "配對並清空剪貼簿")
}

func TestAPairCodeForTheOtherEnvironmentIsRefusedAndStillCleared(t *testing.T) {
	_, creds := cloud(t)
	creds.Env = "prod"
	a, tt := startedApp(t, func(*app) {})
	openSyncPage(t, a, tt)
	p := a.platform.(*fakePlatform)
	p.clipboard = pairCodeOf(t, creds)
	tap(t, tt, "從剪貼簿貼上配對碼", "配對並清空剪貼簿")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "環境不符：這是正式環境的配對碼，這支 APP 是測試環境")
	if p.cleared != 1 || a.back.paired() {
		t.Errorf("環境不符時剪貼簿清了 %d 次、配對 %v，要清 1 次且不配對", p.cleared, a.back.paired())
	}
}

func TestOrdinaryClipboardTextIsNeitherUsedNorCleared(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	openSyncPage(t, a, tt)
	p := a.platform.(*fakePlatform)
	p.clipboard = "晚餐吃拉麵"
	tap(t, tt, "從剪貼簿貼上配對碼", "配對並清空剪貼簿")
	tt.Frame()
	wantTexts(t, tt, "剪貼簿裡沒有配對碼")
	if p.cleared != 0 || p.clipboard != "晚餐吃拉麵" {
		t.Errorf("一般文字被清掉了：清了 %d 次、剩 %q", p.cleared, p.clipboard)
	}
}

func TestScanningAPairCodeWithTheCameraPairsWithoutTouchingTheClipboard(t *testing.T) {
	_, creds := cloud(t)
	a, tt := startedApp(t, func(*app) {})
	openSyncPage(t, a, tt)
	p := a.platform.(*fakePlatform)
	p.clipboard = "晚餐吃拉麵"
	tap(t, tt, "掃描 QR code 配對")
	tt.Frame()
	wantTexts(t, tt, "掃描 QR code", "對準電腦終端機上的 QR code")
	if p.scan == nil {
		t.Fatal("沒有打開相機")
	}
	p.scan(pairCodeOf(t, creds))
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	if !a.back.paired() || p.cleared != 0 || p.cameraOff != 1 {
		t.Errorf("掃碼後配對 %v、剪貼簿清了 %d 次、相機關了 %d 次", a.back.paired(), p.cleared, p.cameraOff)
	}
	noTexts(t, tt, "對準電腦終端機上的 QR code")
}

func TestWithoutACameraTheScannerOffersPastingInstead(t *testing.T) {
	a, tt := startedApp(t, func(a *app) { a.platform.(*fakePlatform).cameraErr = errors.ErrUnsupported })
	openSyncPage(t, a, tt)
	tap(t, tt, "掃描 QR code 配對")
	tt.Frame()
	wantTexts(t, tt, "打不開相機")
	tap(t, tt, "改用剪貼簿貼上")
	wantTexts(t, tt, "配對並清空剪貼簿")
}

func pairedApp(t *testing.T, creds ksync.Credentials) (*app, *appTester) {
	t.Helper()
	return startedApp(t, func(a *app) { _ = a.creds.Save(creds) })
}

func TestARevokedTokenShowsTheBannerAndTheDotUntilPairedAgain(t *testing.T) {
	srv, creds := cloud(t)
	srv.SetAccessKeyID("rotated-access")
	a, tt := pairedApp(t, creds)
	tt.Advance(settleTime)
	wantTexts(t, tt, "憑證已失效，請重新配對")
	if _, ok := tt.Find("設定，同步需要處理"); !ok {
		t.Error("設定分頁沒有紅點")
	}
	recordLunch(t, a, tt)
	if n := liveCount(t, a); n != 1 {
		t.Errorf("403 時本機記帳得到 %d 筆，要照常記下 1 筆", n)
	}
	tap(t, tt, "重新配對")
	tt.Frame()
	p := a.platform.(*fakePlatform)
	if p.scan == nil {
		t.Fatal("重新配對沒有打開相機")
	}
	srv.SetAccessKeyID(creds.AccessKeyID)
	p.scan(pairCodeOf(t, creds))
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	noTexts(t, tt, "憑證已失效，請重新配對")
	if _, ok := tt.Find("設定，同步需要處理"); ok {
		t.Error("重新配對後設定分頁還有紅點")
	}
}

func divergedApp(t *testing.T) (*app, *appTester, *r2fake.Server) {
	t.Helper()
	srv, creds := cloud(t)
	pcPushesLunch(t, creds)
	a, tt := startedApp(t, func(*app) {})
	recordLunch(t, a, tt)
	recordLunch(t, a, tt)
	openSyncPage(t, a, tt)
	a.platform.(*fakePlatform).clipboard = pairCodeOf(t, creds)
	tap(t, tt, "從剪貼簿貼上配對碼", "配對並清空剪貼簿")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "版本分歧", "雲端最新版本", "#000001", "這台 iPhone 的版本", "沒有同步過", "2 筆交易，2 筆還沒上傳")
	return a, tt, srv
}

func TestTheFirstPairWithDataOnBothSidesCanAdoptTheCloud(t *testing.T) {
	a, tt, srv := divergedApp(t)
	tap(t, tt, "改用雲端版本")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	if n := liveCount(t, a); n != 1 {
		t.Errorf("改用雲端後有 %d 筆交易，要雲端的 1 筆", n)
	}
	if st, _ := a.back.coord.State(); st.Status != ksync.StatusNone || st.SyncedSeq != 1 {
		t.Errorf("改用雲端後同步狀態 %+v", st)
	}
	if n := len(snapshots(srv)); n != 1 {
		t.Errorf("改用雲端後雲端有 %d 份快照，要維持 1 份", n)
	}
	noTexts(t, tt, "雲端最新版本", "雲端與本機版本分歧")
}

func TestTheFirstPairWithDataOnBothSidesCanForceUploadThisPhone(t *testing.T) {
	a, tt, srv := divergedApp(t)
	tap(t, tt, "以本機版本強制上傳")
	jobs(a).drain()
	tt.Frame()
	if n := liveCount(t, a); n != 2 {
		t.Errorf("強制上傳後有 %d 筆交易，要本機的 2 筆", n)
	}
	if n := len(snapshots(srv)); n != 2 {
		t.Errorf("強制上傳後雲端有 %d 份快照，要 2 份", n)
	}
	if st, _ := a.back.coord.State(); st.Status != ksync.StatusNone || st.SyncedSeq != 2 {
		t.Errorf("強制上傳後同步狀態 %+v", st)
	}
}

func TestLeavingTheDivergencePageKeepsTheBannerUntilResolved(t *testing.T) {
	a, tt, _ := divergedApp(t)
	tap(t, tt, "返回", "返回")
	tt.Advance(settleTime)
	wantTexts(t, tt, "雲端與本機版本分歧")
	tap(t, tt, "處理")
	wantTexts(t, tt, "雲端最新版本")
	_ = a
}

func syncedWithTwoSnapshots(t *testing.T) (*app, *appTester, *r2fake.Server, ksync.Credentials) {
	t.Helper()
	srv, creds := cloud(t)
	pcPushesLunch(t, creds)
	a, tt := pairedApp(t, creds)
	recordLunch(t, a, tt)
	jobs(a).fire()
	jobs(a).drain()
	if n := len(snapshots(srv)); n != 2 {
		t.Fatalf("雲端有 %d 份快照，要 2 份", n)
	}
	return a, tt, srv, creds
}

func TestRestoringAnOlderSnapshotReplacesTheLedgerAndUploadsItAsTheNext(t *testing.T) {
	a, tt, srv, _ := syncedWithTwoSnapshots(t)
	openSyncPage(t, a, tt)
	tap(t, tt, "歷史快照還原")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "#000002", "#000001", "目前版本")
	tap(t, tt, "#000001")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "快照 #000001")
	wantPrefix(t, tt, "1 筆・")
	tap(t, tt, "還原這份快照", "還原")
	jobs(a).drain()
	tt.Frame()
	if n := liveCount(t, a); n != 1 {
		t.Errorf("還原後有 %d 筆交易，要 1 筆", n)
	}
	if n := len(snapshots(srv)); n != 3 {
		t.Errorf("還原後雲端有 %d 份快照，要上傳成第 3 份", n)
	}
	tt.Advance(settleTime)
	noTexts(t, tt, "快照 #000001")
}

func TestAnOldSnapshotOpensWithItsRecoveryKeyWithoutReplacingTheCurrentKey(t *testing.T) {
	srv, creds := cloud(t)
	pcPushesLunch(t, creds)
	a, tt := pairedApp(t, creds)
	if _, err := a.back.coord.RotateKey(bg, "", ""); err != nil {
		t.Fatal(err)
	}
	a.reload()
	jobs(a).drain()
	rotated, _ := a.creds.Load("test")
	openSyncPage(t, a, tt)
	tap(t, tt, "歷史快照還原")
	jobs(a).drain()
	tap(t, tt, "#000001")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantPrefix(t, tt, "這份快照用換鎖前的金鑰 "+creds.KeyID)
	old, err := ksync.EncodeRecoveryKey(creds.KeyID, creds.Key)
	if err != nil {
		t.Fatal(err)
	}
	if err := tt.Focus("復原金鑰"); err != nil {
		t.Fatal(err)
	}
	tt.Type(old)
	tap(t, tt, "驗證金鑰")
	jobs(a).drain()
	tt.Frame()
	wantPrefix(t, tt, "1 筆・")
	tap(t, tt, "還原這份快照", "還原")
	jobs(a).drain()
	if n := len(snapshots(srv)); n != 3 {
		t.Errorf("還原舊快照後雲端有 %d 份快照，要 3 份", n)
	}
	if now, _ := a.creds.Load("test"); now.KeyID != rotated.KeyID {
		t.Errorf("還原舊快照後金鑰變成 %s，要維持 %s", now.KeyID, rotated.KeyID)
	}
}

func newerLedger(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "newer.db")
	db, err := sqlite.Open(bg, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE TABLE x (id INTEGER)", "PRAGMA user_version = 99"} {
		if _, err := db.Execute(bg, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func putNewerLedgerSnapshot(t *testing.T, srv *r2fake.Server, creds ksync.Credentials, key string) {
	t.Helper()
	blob, err := ksync.SealSnapshot(newerLedger(t), creds.KeyID, creds.Key, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srv.Put(key, r2fake.Object{Body: blob, LastModified: time.Now()})
}

func TestASnapshotFromANewerAppIsRefusedAndPointsToSideStore(t *testing.T) {
	srv, creds := cloud(t)
	pcPushesLunch(t, creds)
	a, tt := pairedApp(t, creds)
	putNewerLedgerSnapshot(t, srv, creds, "snapshots/0000000002.enc")
	openSyncPage(t, a, tt)
	tap(t, tt, "歷史快照還原")
	jobs(a).drain()
	tap(t, tt, "#000002")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, creds.KeyID+"・v99")
	wantPrefix(t, tt, "這份快照的資料格式比這版 APP 新")
	noButtons(t, tt, "還原這份快照")
	tap(t, tt, "前往 SideStore 更新")
	wantSideStoreOpened(t, a.platform.(*fakePlatform))
	if n := liveCount(t, a); n != 1 {
		t.Errorf("拒絕還原後本機有 %d 筆，要維持 1 筆", n)
	}
}

func TestUnpairingClearsTheCredentialsAndKeepsTheLocalLedger(t *testing.T) {
	_, creds := cloud(t)
	pcPushesLunch(t, creds)
	a, tt := pairedApp(t, creds)
	openSyncPage(t, a, tt)
	tap(t, tt, "解除配對")
	wantTexts(t, tt, "解除雲端同步配對？")
	wantPrefix(t, tt, "只會清除 Keychain 裡的同步憑證")
	tap(t, tt, "解除配對")
	jobs(a).drain()
	tt.Frame()
	if a.back.paired() {
		t.Error("解除配對後還有憑證")
	}
	if n := liveCount(t, a); n != 1 {
		t.Errorf("解除配對後本機有 %d 筆，要保留 1 筆", n)
	}
	tt.Advance(settleTime)
	wantTexts(t, tt, "尚未配對雲端同步")
}

func TestSyncNowUploadsWaitingChangesAtOnce(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := pairedApp(t, creds)
	recordLunch(t, a, tt)
	openSyncPage(t, a, tt)
	wantTexts(t, tt, "1 筆待上傳")
	tap(t, tt, "立即同步")
	jobs(a).drain()
	tt.Frame()
	if n := len(snapshots(srv)); n != 1 {
		t.Errorf("立即同步後雲端有 %d 份快照，要 1 份", n)
	}
	wantTexts(t, tt, "已完成同步", "已同步", "#000001", creds.KeyID)
}

func TestSyncPagesHaveCleanReactivity(t *testing.T) {
	a, tt, _ := divergedApp(t)
	tap(t, tt, "返回")
	tap(t, tt, "處理版本分歧")
	tap(t, tt, "以本機版本強制上傳")
	jobs(a).drain()
	tt.Frame()
	tap(t, tt, "歷史快照還原")
	jobs(a).drain()
	tap(t, tt, "#000001")
	jobs(a).drain()
	tt.Frame()
	click(t, tt, "關閉")
	click(t, tt, "返回")
	tap(t, tt, "重新配對")
	click(t, tt, "改用剪貼簿貼上")
	click(t, tt, "關閉")
	tap(t, tt, "解除配對")
	click(t, tt, "取消")
	tt.Advance(settleTime)
	assertCleanReactivity(t, tt.Tester)
}

func TestOpeningThePasteSheetTakesThePairCodeOffTheClipboard(t *testing.T) {
	_, creds := cloud(t)
	a, tt := startedApp(t, func(*app) {})
	openSyncPage(t, a, tt)
	p := a.platform.(*fakePlatform)
	p.clipboard = pairCodeOf(t, creds)
	tap(t, tt, "從剪貼簿貼上配對碼")
	if p.cleared != 1 || p.clipboard != "" {
		t.Errorf("打開貼上 Sheet 後剪貼簿清了 %d 次、還有 %q", p.cleared, p.clipboard)
	}
	tap(t, tt, "關閉")
	if a.back.paired() {
		t.Error("沒有按配對就配對了")
	}
}

func TestSyncNowStaysPressableOfflineAndSaysWhy(t *testing.T) {
	_, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) {
		_ = a.creds.Save(creds)
		setOffline(a)
	})
	openSyncPage(t, a, tt)
	tap(t, tt, "立即同步")
	tt.Frame()
	wantTexts(t, tt, "沒有網路，連上網路後再同步")
}

func TestACloudLedgerFromANewerAppPointsToSideStore(t *testing.T) {
	srv, creds := cloud(t)
	putNewerLedgerSnapshot(t, srv, creds, "snapshots/0000000001.enc")
	a, tt := pairedApp(t, creds)
	tt.Advance(settleTime)
	wantTexts(t, tt, "雲端帳本要用新版 APP 開啟")
	tap(t, tt, "更新")
	wantSideStoreOpened(t, a.platform.(*fakePlatform))
}

func TestRetryingTheSnapshotListKeepsItsEmptyState(t *testing.T) {
	srv, creds := cloud(t)
	a, tt := pairedApp(t, creds)
	openSyncPage(t, a, tt)
	srv.Close()
	tap(t, tt, "歷史快照還原")
	jobs(a).drain()
	tt.Advance(settleTime)
	wantTexts(t, tt, "讀不到歷史快照")
	tap(t, tt, "重試")
	tt.Advance(settleTime)
	wantTexts(t, tt, "讀不到歷史快照")
	jobs(a).drain()
}

func TestClosingThePasteSheetStillTakesAPairCodeOffTheClipboard(t *testing.T) {
	_, creds := cloud(t)
	a, tt := startedApp(t, func(*app) {})
	openSyncPage(t, a, tt)
	tap(t, tt, "從剪貼簿貼上配對碼")
	p := a.platform.(*fakePlatform)
	p.clipboard = pairCodeOf(t, creds)
	tap(t, tt, "關閉")
	if p.clipboard != "" {
		t.Errorf("關掉貼上 Sheet 後剪貼簿還有配對碼 %q", p.clipboard)
	}
}

func TestTheDivergencePageOffersAnUpdateWhenTheCloudNeedsANewerApp(t *testing.T) {
	srv, creds := cloud(t)
	putNewerLedgerSnapshot(t, srv, creds, "snapshots/0000000001.enc")
	a, tt := startedApp(t, func(*app) {})
	recordLunch(t, a, tt)
	openSyncPage(t, a, tt)
	a.platform.(*fakePlatform).clipboard = pairCodeOf(t, creds)
	tap(t, tt, "從剪貼簿貼上配對碼", "配對並清空剪貼簿")
	jobs(a).drain()
	tt.Frame()
	tap(t, tt, "改用雲端版本")
	jobs(a).drain()
	tt.Frame()
	tt.Advance(settleTime)
	wantTexts(t, tt, "雲端版本要用新版 APP 開啟，這台 iPhone 不能改用它。")
	tap(t, tt, "前往 SideStore 更新")
	wantSideStoreOpened(t, a.platform.(*fakePlatform))
	if n := liveCount(t, a); n != 1 {
		t.Errorf("拒絕改用雲端後本機有 %d 筆，要保留 1 筆", n)
	}
}

func TestThePairedSyncPageSaysWhenOffline(t *testing.T) {
	_, creds := cloud(t)
	a, tt := startedApp(t, func(a *app) {
		_ = a.creds.Save(creds)
		setOffline(a)
	})
	openSyncPage(t, a, tt)
	wantTexts(t, tt, "沒有網路・新記的帳會在連上網路後自動上傳")
}

func TestTheSyncPageUpdateCopyAndButtonUseTheSideloadOutletForProd(t *testing.T) {
	srv, creds := cloud(t)
	creds.Env = "prod"
	putNewerLedgerSnapshot(t, srv, creds, "snapshots/0000000001.enc")
	a, tt := startedApp(t, func(a *app) {
		a.about.channel = "prod"
		_ = a.creds.Save(creds)
	})
	openSyncPage(t, a, tt)
	wantTexts(t, tt, "雲端帳本要用新版 APP 開啟，請到 SideStore 更新。", "前往 SideStore 更新")
	tap(t, tt, "前往 SideStore 更新")
	wantSideStoreOpened(t, a.platform.(*fakePlatform))
}

func TestUpdateOutletOpenFailureShowsErrorToast(t *testing.T) {
	srv, creds := cloud(t)
	putNewerLedgerSnapshot(t, srv, creds, "snapshots/0000000001.enc")
	_, tt := startedApp(t, func(a *app) {
		a.platform.(*fakePlatform).openErr = errors.New("找不到應用程式")
		_ = a.creds.Save(creds)
	})
	tt.Advance(settleTime)
	tap(t, tt, "更新")
	tt.Frame()
	wantTexts(t, tt, "打不開 SideStore：找不到應用程式")
}

func TestAForcedUploadWithoutAReadableStateDoesNotInventASequence(t *testing.T) {
	srv, creds := cloud(t)
	f, creds := behindFlakyCloud(t, srv, creds)
	pcPushesLunch(t, creds)
	a, tt := startedApp(t, func(*app) {})
	recordLunch(t, a, tt)
	openSyncPage(t, a, tt)
	a.platform.(*fakePlatform).clipboard = pairCodeOf(t, creds)
	tap(t, tt, "從剪貼簿貼上配對碼", "配對並清空剪貼簿")
	jobs(a).drain()
	tt.Frame()
	uploads := f.puts.Load()
	f.answerWith(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && f.puts.Load() > uploads {
			_ = os.WriteFile(stateFileOf(a), []byte(brokenState), 0o600)
		}
		srv.Config.Handler.ServeHTTP(w, r)
	})
	tap(t, tt, "以本機版本強制上傳")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "已把本機版本上傳到雲端")
	noPrefixes(t, tt, "已把本機版本上傳成")
	if n := len(snapshots(srv)); n != 2 {
		t.Errorf("強制上傳後雲端有 %d 份快照，要 2 份", n)
	}
}
