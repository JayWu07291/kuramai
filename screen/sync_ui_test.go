package screen_test

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
)

func pairCode(t *testing.T, env string) string {
	t.Helper()
	id, key, err := ksync.NewSnapshotKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	code, err := ksync.EncodePair(ksync.Credentials{Env: env, Endpoint: "https://r2.example", Bucket: "kuramai-" + env,
		AccessKeyID: "test-access", SecretAccessKey: "test-secret", KeyID: id, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestAPastedPairCodeClearsTheClipboardWhetherItWorksOrNot(t *testing.T) {
	a := newApp(screen.Preferences{})
	good := pairCode(t, "test")
	got := a.ReadPairCode(good, good, "test")
	if !got.OK || got.Creds.Env != "test" || !got.ClearClipboard || a.SyncState.PairError.Peek() != "" {
		t.Errorf("貼上測試環境的配對碼得到 %+v、錯誤 %q，要成功並清空剪貼簿", got, a.SyncState.PairError.Peek())
	}
	prod := pairCode(t, "prod")
	got = a.ReadPairCode(prod, prod, "test")
	if got.OK || !got.ClearClipboard {
		t.Errorf("貼上正式環境的配對碼得到 %+v，要失敗並清空剪貼簿", got)
	}
	if want := "環境不符：這是正式環境的配對碼，這支 APP 是測試環境"; a.SyncState.PairError.Peek() != want {
		t.Errorf("環境不符的訊息是 %q，要 %q", a.SyncState.PairError.Peek(), want)
	}
	broken := "kuramai-pair:v1:test-broken"
	if got = a.ReadPairCode(broken, broken, "test"); got.OK || !got.ClearClipboard || a.SyncState.PairError.Peek() == "" {
		t.Errorf("貼上壞掉的配對碼得到 %+v、錯誤 %q，要失敗、清空剪貼簿並說明", got, a.SyncState.PairError.Peek())
	}
}

func TestPastingOrdinaryTextLeavesTheClipboardAlone(t *testing.T) {
	a := newApp(screen.Preferences{})
	got := a.ReadPairCode("午餐 120", "午餐 120", "test")
	if got.OK || got.ClearClipboard {
		t.Errorf("貼上一般文字得到 %+v，要失敗且不清剪貼簿", got)
	}
	if want := "這不是配對碼：配對碼以 kuramai-pair:v1: 開頭"; a.SyncState.PairError.Peek() != want {
		t.Errorf("訊息是 %q，要 %q", a.SyncState.PairError.Peek(), want)
	}
	if got = a.ReadPairCode("", "", "test"); got.OK || a.SyncState.PairError.Peek() != "剪貼簿裡沒有配對碼" {
		t.Errorf("空白得到 %+v、錯誤 %q", got, a.SyncState.PairError.Peek())
	}
}

func TestTheSyncSummaryNamesTheStateThatNeedsAttentionFirst(t *testing.T) {
	a := newApp(screen.Preferences{})
	if got := a.SyncSummary(); got != "未配對" {
		t.Errorf("未配對時的摘要是 %q", got)
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, LastSyncAt: "2026-11-12T07:05:00Z", SyncedLedgerVersion: 4}, 4)
	if got := a.SyncSummary(); got != "今天 15:05" {
		t.Errorf("今天同步過的摘要是 %q，要 今天 15:05", got)
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, LastSyncAt: "2026-11-03T07:05:00Z", SyncedLedgerVersion: 4}, 4)
	if got := a.SyncSummary(); got != "11/3 15:05" {
		t.Errorf("之前同步過的摘要是 %q，要 11/3 15:05", got)
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, SyncedLedgerVersion: 4}, 7)
	if got := a.SyncSummary(); got != "3 筆待上傳" {
		t.Errorf("有待上傳變更的摘要是 %q", got)
	}
	a.SetSyncing(true)
	if got := a.SyncSummary(); got != "同步中…" {
		t.Errorf("同步中的摘要是 %q", got)
	}
	a.SetSyncing(false)
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusAuthFailed403}, 7)
	if got := a.SyncSummary(); got != "憑證已失效" || a.SyncAlert() != screen.AlertAuth {
		t.Errorf("403 的摘要是 %q、警示 %v", got, a.SyncAlert())
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusDiverged}, 7)
	if got := a.SyncSummary(); got != "版本分歧" || a.SyncAlert() != screen.AlertDiverged {
		t.Errorf("分歧的摘要是 %q、警示 %v", got, a.SyncAlert())
	}
}

func TestTheBannerShowsOfflineOnlyWhenPairedAndAlertsEvenOnline(t *testing.T) {
	a := screen.New(false, today, screen.Preferences{}, screen.DefaultThemeStore())
	a.SetSyncState(false, ksync.SyncState{Status: ksync.StatusNone}, 3)
	if b := a.SyncBanner(); b.Text != "" {
		t.Errorf("未配對離線時有橫幅 %+v", b)
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, SyncedLedgerVersion: 1}, 3)
	if b := a.SyncBanner(); b.Text != "沒有網路・2 筆待上傳" || b.Action != "" || b.Alert != screen.AlertNone {
		t.Errorf("已配對離線的橫幅是 %+v", b)
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, SyncedLedgerVersion: 3}, 3)
	if b := a.SyncBanner(); b.Text != "沒有網路" {
		t.Errorf("沒有待上傳變更的離線橫幅是 %+v", b)
	}
	a.CameOnline(true)
	if b := a.SyncBanner(); b.Text != "" {
		t.Errorf("連線後還有橫幅 %+v", b)
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusAuthFailed403}, 3)
	if b := a.SyncBanner(); b.Text != "憑證已失效，請重新配對" || b.Action != "重新配對" {
		t.Errorf("403 的橫幅是 %+v", b)
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusDiverged}, 3)
	if b := a.SyncBanner(); b.Text != "雲端與本機版本分歧" || b.Action != "處理" {
		t.Errorf("分歧的橫幅是 %+v", b)
	}
	a.SetSyncState(false, ksync.SyncState{Status: ksync.StatusDiverged}, 3)
	if b := a.SyncBanner(); b.Text != "" || a.SyncAlert() != screen.AlertNone {
		t.Errorf("解除配對後還有橫幅 %+v", b)
	}
}

func TestSnapshotRowsListNewestFirstAndMarkTheCurrentOne(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, SyncedSeq: 41}, 0)
	at := time.Date(2026, 11, 12, 7, 5, 0, 0, time.UTC)
	a.SetSnapshots([]ksync.SnapshotSummary{
		{Seq: 42, LastModified: at, Size: 1_260_000},
		{Seq: 41, LastModified: at.AddDate(0, 0, -9), Size: 820_000},
	}, false, nil)
	rows := a.SnapshotRows()
	if len(rows) != 2 {
		t.Fatalf("快照列是 %+v", rows)
	}
	if r := rows[0]; r.Title != "#000042" || r.Detail != "今天 15:05・1.2 MB" || r.Current {
		t.Errorf("第 1 列是 %+v", r)
	}
	if r := rows[1]; r.Title != "#000041" || r.Detail != "11/3 15:05・820 KB" || !r.Current {
		t.Errorf("第 2 列是 %+v，要標成目前版本", r)
	}
}

func preview(seq uint64, keyID string, userVersion, txCount int) ksync.SnapshotPreview {
	return ksync.SnapshotPreview{SnapshotSummary: ksync.SnapshotSummary{Seq: seq, LastModified: time.Date(2026, 11, 12, 7, 5, 0, 0, time.UTC), Size: 1_260_000},
		KeyID: keyID, UserVersion: userVersion, TxCount: txCount}
}

func TestASnapshotSheetPreviewsOnDemandAndRestoresWithTheKeyThatOpenedIt(t *testing.T) {
	a := newApp(screen.Preferences{})
	p := preview(42, "0123456789abcdef", 1, 120)
	a.PickSnapshot(p.SnapshotSummary)
	sh := a.SyncState.Snapshot.Peek()
	if sh == nil || sh.Stage.Peek() != screen.SnapshotLoading || sh.Title() != "快照 #000042" {
		t.Fatalf("點快照後的 Sheet 是 %+v", sh)
	}
	sh.Inspected("", p, nil)
	if sh.Stage.Peek() != screen.SnapshotReady || sh.Key() != "" {
		t.Errorf("預覽成功後的階段是 %v", sh.Stage.Peek())
	}
	want := []screen.Fact{{Name: "備份時間", Value: "今天 15:05"}, {Name: "交易筆數／大小", Value: "120 筆・1.2 MB"}, {Name: "加密金鑰／格式", Value: "0123456789abcdef・v1"}}
	if got := sh.Facts(); !slices.Equal(got, want) {
		t.Errorf("快照詳情是 %+v，要 %+v", got, want)
	}
	a.CloseSnapshot()
	if a.SyncState.Snapshot.Peek() != nil {
		t.Error("關掉 Sheet 後還有快照")
	}
}

func TestAnOldSnapshotAsksForItsRecoveryKeyWithoutKeepingABadOne(t *testing.T) {
	a := newApp(screen.Preferences{})
	old, oldKey, err := ksync.NewSnapshotKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := preview(40, old, 0, 0)
	a.PickSnapshot(p.SnapshotSummary)
	sh := a.SyncState.Snapshot.Peek()
	sh.Inspected("", p, ksync.ErrRecoveryKeyRequired{KeyID: old})
	if sh.Stage.Peek() != screen.SnapshotNeedsKey || sh.Error.Peek() != "" {
		t.Fatalf("舊金鑰快照的階段是 %v、錯誤 %q", sh.Stage.Peek(), sh.Error.Peek())
	}
	sh.KeyText.Set("kuramai-key:v1:test-broken")
	if _, ok := sh.KeyToTry(); ok || sh.Error.Peek() == "" {
		t.Errorf("壞掉的復原金鑰被接受了，錯誤 %q", sh.Error.Peek())
	}
	other, otherKey, _ := ksync.NewSnapshotKey(rand.Reader)
	wrong, _ := ksync.EncodeRecoveryKey(other, otherKey)
	sh.KeyText.Set(wrong)
	key, ok := sh.KeyToTry()
	if !ok || key != wrong {
		t.Fatalf("格式正確的復原金鑰沒有拿去試：%q %v", key, ok)
	}
	sh.Inspected(key, p, ksync.ErrRecoveryKeyRequired{KeyID: old})
	if sh.Stage.Peek() != screen.SnapshotNeedsKey || sh.Error.Peek() != "這把復原金鑰不是這份快照的，要金鑰 "+old || sh.Key() != "" {
		t.Errorf("用錯的金鑰後階段 %v、錯誤 %q、金鑰 %q", sh.Stage.Peek(), sh.Error.Peek(), sh.Key())
	}
	right, _ := ksync.EncodeRecoveryKey(old, oldKey)
	sh.KeyText.Set(right)
	key, _ = sh.KeyToTry()
	sh.Inspected(key, preview(40, old, 1, 88), nil)
	if sh.Stage.Peek() != screen.SnapshotReady || sh.Key() != right || sh.Error.Peek() != "" {
		t.Errorf("用對的金鑰後階段 %v、金鑰 %q、錯誤 %q", sh.Stage.Peek(), sh.Key(), sh.Error.Peek())
	}
}

func TestASnapshotFromANewerAppIsRefusedWithItsFormatShown(t *testing.T) {
	a := newApp(screen.Preferences{})
	p := preview(43, "0123456789abcdef", 2, 0)
	a.PickSnapshot(p.SnapshotSummary)
	sh := a.SyncState.Snapshot.Peek()
	sh.Inspected("", p, fmt.Errorf("快照的 user_version 是 2：%w", ksync.ErrUnsupportedUserVersion))
	if sh.Stage.Peek() != screen.SnapshotTooNew {
		t.Fatalf("高版本快照的階段是 %v", sh.Stage.Peek())
	}
	if f := sh.Facts(); f[2].Value != "0123456789abcdef・v2" {
		t.Errorf("高版本快照的格式是 %q", f[2].Value)
	}
	sh.Inspected("", p, errors.New("連不上雲端"))
	if sh.Stage.Peek() != screen.SnapshotFailed || sh.Error.Peek() != "連不上雲端" {
		t.Errorf("讀不到快照時階段 %v、錯誤 %q", sh.Stage.Peek(), sh.Error.Peek())
	}
}

func TestTheDivergencePageComparesTheCloudAndThisPhone(t *testing.T) {
	a := newApp(screen.Preferences{})
	info := &ksync.DivergenceInfo{LocalSeq: 41, RemoteSeq: 42, LocalTxCount: 30, RemotePreview: preview(42, "0123456789abcdef", 1, 28)}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusDiverged, SyncedSeq: 41, SyncedLedgerVersion: 5, Divergence: info}, 7)
	d := a.Divergence()
	want := screen.DivergenceView{Remote: "#000042", RemoteDetail: "28 筆交易・今天 15:05 上傳", Local: "基於 #000041",
		LocalDetail: "30 筆交易，2 筆還沒上傳", Next: "#000043"}
	if d != want {
		t.Errorf("分歧頁是 %+v，要 %+v", d, want)
	}
	info2 := *info
	info2.LocalSeq = 0
	info2.RemotePreview = ksync.SnapshotPreview{}
	info2.PreviewError = "連不上雲端"
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusDiverged, Divergence: &info2}, 7)
	d = a.Divergence()
	if d.Local != "沒有同步過" || !d.First || d.RemoteDetail != "讀不到雲端的摘要：連不上雲端" {
		t.Errorf("首次配對的分歧頁是 %+v", d)
	}
}

func TestACloudLedgerFromANewerAppAsksForAnUpdateUntilASyncSucceeds(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone}, 0)
	a.SetNeedsUpdate(true)
	if b := a.SyncBanner(); b.Text != "雲端帳本要用新版 APP 開啟" || b.Action != "更新" || b.Alert != screen.AlertUpdate {
		t.Errorf("要更新時的橫幅是 %+v", b)
	}
	if a.SyncAlert() != screen.AlertUpdate || a.SyncSummary() != "要更新 APP" {
		t.Errorf("要更新時的警示 %v、摘要 %q", a.SyncAlert(), a.SyncSummary())
	}
	a.SetNeedsUpdate(false)
	if a.SyncAlert() != screen.AlertNone {
		t.Errorf("同步成功後還有警示 %v", a.SyncAlert())
	}
}

func TestRetryingTheSnapshotListKeepsItsErrorUntilTheAnswer(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetSnapshots(nil, false, errors.New("連不上雲端"))
	a.RetrySnapshots()
	if l := a.SyncState.Snapshots.Peek(); !l.Loading || l.Error != "連不上雲端" {
		t.Errorf("重試中的快照列表是 %+v，要保留錯誤並標成讀取中", l)
	}
	a.SetSnapshots([]ksync.SnapshotSummary{{Seq: 1}}, false, nil)
	if l := a.SyncState.Snapshots.Peek(); l.Loading || l.Error != "" || len(l.List) != 1 {
		t.Errorf("讀到後的快照列表是 %+v", l)
	}
}

func TestTheEnvironmentNamesItsChannel(t *testing.T) {
	if screen.EnvName("prod") != "正式" || screen.EnvName("test") != "測試" {
		t.Errorf("環境名稱是 %q、%q", screen.EnvName("prod"), screen.EnvName("test"))
	}
}

func TestSyncErrorsReadInChinese(t *testing.T) {
	cases := map[error]string{
		ksync.ErrAuthFailed: "雲端拒絕這組憑證（403）",
		fmt.Errorf("快照 3：%w", ksync.ErrObjectNotFound):  "雲端找不到這份快照",
		fmt.Errorf("open：%w", ksync.ErrCorruptSnapshot): "快照損壞，或金鑰解不開",
		errors.New("帳本打不開"):                             "帳本打不開",
	}
	for err, want := range cases {
		if got := screen.SyncErrorText(err); got != want {
			t.Errorf("%v 讀成 %q，要 %q", err, got, want)
		}
	}
	a := newApp(screen.Preferences{})
	info := &ksync.DivergenceInfo{RemoteSeq: 2, PreviewError: ksync.ErrCorruptSnapshot.Error()}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusDiverged, Divergence: info}, 0)
	if d := a.Divergence(); d.RemoteDetail != "讀不到雲端的摘要：快照損壞，或金鑰解不開" {
		t.Errorf("讀不到雲端摘要時寫 %q", d.RemoteDetail)
	}
}

func TestOnlyPairingTextCountsAsAPairCode(t *testing.T) {
	if !screen.IsPairCode("  kuramai-pair:v1:test-x") || screen.IsPairCode("午餐") {
		t.Error("配對碼辨識錯了")
	}
}

func TestAnUnknownSyncStateKeepsTheConfirmedPairing(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusDiverged, SyncedSeq: 41, SyncedLedgerVersion: 1}, 4)
	a.SetSyncKey("k1")

	a.SetSyncPairingUnknown()
	st := a.SyncState.Sync.Get()
	if !st.Paired() || !st.Unknown() || st.Pairing != screen.PairingRemembered || a.SyncKey() != "k1" {
		t.Errorf("憑證暫時讀不到時同步資訊 %+v、金鑰 %q，要保留配對並標示不明", st, a.SyncKey())
	}
	if st.State.SyncedSeq != 0 || st.Pending != 0 || a.SyncedSeq() != "未知" || a.SyncSummary() != "同步狀態不明" {
		t.Errorf("狀態不明時序號 %q、待上傳 %d、摘要 %q", a.SyncedSeq(), st.Pending, a.SyncSummary())
	}

	a.SetSyncStateUnknown(true, "k2")
	if st := a.SyncState.Sync.Get(); !st.Paired() || !st.Unknown() || st.Pairing != screen.PairingConfirmed || a.SyncKey() != "k2" {
		t.Errorf("狀態檔讀不到時同步資訊 %+v、金鑰 %q", st, a.SyncKey())
	}

	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, SyncedSeq: 42, SyncedLedgerVersion: 4}, 4)
	if st := a.SyncState.Sync.Get(); st.Unknown() || a.SyncedSeq() != "#000042" {
		t.Errorf("恢復後同步資訊 %+v、序號 %q", st, a.SyncedSeq())
	}
}

func TestAPairingNeverConfirmedIsNotShownAsUnpaired(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetSyncPairingUnknown()
	a.SetSyncPairingUnknown()
	if st := a.SyncState.Sync.Get(); st.Paired() || !st.Unknown() || st.Pairing != screen.PairingUnknown {
		t.Errorf("憑證從未讀到時同步資訊 %+v，不得當成已配對", st)
	}
	if a.SyncUnpaired() || a.SyncSummary() != "同步狀態不明" {
		t.Errorf("憑證從未讀到時未配對 %v、摘要 %q", a.SyncUnpaired(), a.SyncSummary())
	}
	a.SetSyncStateUnknown(false, "")
	if !a.SyncUnpaired() || a.SyncSummary() != "同步狀態不明" {
		t.Errorf("確認沒有憑證但狀態檔讀不到時未配對 %v、摘要 %q", a.SyncUnpaired(), a.SyncSummary())
	}
}

func TestAnUnknownSyncStateAsksForARetryUntilItCanBeRead(t *testing.T) {
	for _, tc := range []struct {
		name    string
		unknown func(a *screen.App)
	}{
		{"狀態檔讀不到", func(a *screen.App) { a.SetSyncStateUnknown(true, "k1") }},
		{"憑證從未讀到", func(a *screen.App) { a.SetSyncPairingUnknown() }},
		{"確認未配對但狀態檔讀不到", func(a *screen.App) { a.SetSyncStateUnknown(false, "") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, online := range []bool{true, false} {
				a := newApp(screen.Preferences{})
				a.CameOnline(online)
				a.SetNeedsUpdate(true)
				a.SetSyncing(true)
				tc.unknown(a)
				if b := a.SyncBanner(); b != (screen.SyncBanner{Text: "讀不到同步狀態", Action: "重試", Alert: screen.AlertUnknown}) {
					t.Errorf("連網 %v 時橫幅是 %+v", online, b)
				}
				if a.SyncAlert() != screen.AlertUnknown || a.SyncSummary() != "同步狀態不明" {
					t.Errorf("連網 %v 時警示 %v、摘要 %q", online, a.SyncAlert(), a.SyncSummary())
				}
				a.SetSyncing(false)
				a.SetNeedsUpdate(false)
				a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, SyncedLedgerVersion: 2}, 3)
				want := screen.SyncBanner{}
				if !online {
					want.Text = "沒有網路・1 筆待上傳"
				}
				if b := a.SyncBanner(); b != want || a.SyncAlert() != screen.AlertNone {
					t.Errorf("連網 %v 恢復後橫幅 %+v、警示 %v，要 %+v", online, b, a.SyncAlert(), want)
				}
			}
		})
	}
}

func TestPendingUploadsReadAsUnknownUntilTheStateCanBeRead(t *testing.T) {
	a := newApp(screen.Preferences{})
	for _, tc := range []struct {
		set  func()
		want string
	}{
		{func() { a.SetSyncState(true, ksync.SyncState{SyncedLedgerVersion: 3}, 3) }, ""},
		{func() { a.SetSyncState(true, ksync.SyncState{SyncedLedgerVersion: 1}, 3) }, "2 筆"},
		{func() { a.SetSyncStateUnknown(true, "k1") }, "未知"},
	} {
		tc.set()
		if got := a.PendingUploads(); got != tc.want {
			t.Errorf("待上傳變更寫 %q，要 %q", got, tc.want)
		}
	}
}

func TestAnOlderSyncReadNeverReplacesANewerOne(t *testing.T) {
	a := newApp(screen.Preferences{})
	older, newer, last := a.BeginSyncRead(), a.BeginSyncRead(), a.BeginSyncRead()
	at := view.NewReadStamp(1, 1, 3)
	accept := func(seq uint64) bool { _, ok := a.AcceptSyncRead(seq, at); return ok }
	if !accept(newer) {
		t.Error("較新的同步讀取沒有套用")
	}
	if accept(older) {
		t.Error("較舊的同步讀取蓋過了較新的")
	}
	if accept(newer) {
		t.Error("同一次同步讀取套用了兩次")
	}
	if !accept(last) {
		t.Error("最新的同步讀取沒有套用")
	}
}

func TestASyncReadFromAReplacedLedgerIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name  string
		shown func(a *screen.App)
	}{
		{"畫面已換到還原後的同版號帳本", func(a *screen.App) { a.SetLedgerStamp(view.NewReadStamp(1, 2, 5)) }},
		{"較新的同步讀取已來自還原後的帳本", func(a *screen.App) { a.AcceptSyncRead(a.BeginSyncRead(), view.NewReadStamp(1, 2, 5)) }},
		{"帳本已被取代", func(a *screen.App) { a.RetireStore(1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			a.SetLedgerStamp(view.NewReadStamp(1, 1, 5))
			tc.shown(a)
			if _, ok := a.AcceptSyncRead(a.BeginSyncRead(), view.NewReadStamp(1, 1, 5)); ok {
				t.Error("已被取代的帳本還是更新了同步狀態")
			}
			if _, ok := a.AcceptSyncRead(a.BeginSyncRead(), view.NewReadStamp(2, 1, 0)); !ok {
				t.Error("新帳本的同步讀取沒有套用")
			}
		})
	}
}

func TestPendingUploadsAreCountedFromTheNewestLedgerVersionSeen(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetLedgerStamp(view.NewReadStamp(1, 1, 5))
	for _, tc := range []struct {
		read view.ReadStamp
		want int64
	}{
		{view.NewReadStamp(1, 1, 4), 5},
		{view.NewReadStamp(1, 1, 7), 7},
		{view.NewReadStamp(1, 1, 6), 7},
		{view.NewReadStamp(1, 2, 3), 3},
	} {
		if got, ok := a.AcceptSyncRead(a.BeginSyncRead(), tc.read); !ok || got != tc.want {
			t.Errorf("讀到 %+v 時用版號 %d（%v）計算待上傳，要 %d", tc.read, got, ok, tc.want)
		}
	}
}

func TestAReadableStateWithoutALedgerVersionSaysThePendingUploadsAreUnknown(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetSyncStateUnknown(true, "k1")
	a.SetSyncPendingUnknown(true, ksync.SyncState{Status: ksync.StatusNone, SyncedSeq: 41, SyncedLedgerVersion: 3})
	if a.SyncAlert() != screen.AlertNone || a.SyncedSeq() != "#000041" || a.PendingUploads() != "未知" {
		t.Errorf("警示 %v、序號 %q、待上傳 %q，要沒有警示、#000041、未知", a.SyncAlert(), a.SyncedSeq(), a.PendingUploads())
	}
	a.SetSyncState(true, ksync.SyncState{Status: ksync.StatusNone, SyncedSeq: 41, SyncedLedgerVersion: 3}, 3)
	if got := a.PendingUploads(); got != "" {
		t.Errorf("讀到版號後待上傳寫 %q，要不顯示", got)
	}
}

func TestEverySyncAlertReadsTheSameOnEachScreen(t *testing.T) {
	for _, tc := range []struct {
		alert                          screen.SyncAlert
		summary, badge, detail, button string
	}{
		{screen.AlertNone, "", "", "", ""},
		{screen.AlertUnknown, "同步狀態不明", "狀態不明", "本機照常可以記帳，暫時無法同步。", "重試"},
		{screen.AlertAuth, "憑證已失效", "憑證已失效", "憑證已失效，請重新配對。本機照常可以記帳。", "重新配對"},
		{screen.AlertDiverged, "版本分歧", "版本分歧", "雲端和本機的版本分歧，請選一邊。", "處理版本分歧"},
		{screen.AlertUpdate, "要更新 APP", "要更新 APP", "", ""},
	} {
		if got := tc.alert.Text(); got.Summary != tc.summary || got.Badge != tc.badge || got.Detail != tc.detail || got.Button != tc.button {
			t.Errorf("警示 %v 的文字是 %+v", tc.alert, got)
		}
	}
}
