package sync

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/sync/r2fake"
)

type fakeLedger struct {
	UserVersion int    `json:"user_version"`
	Version     int64  `json:"version"`
	TxCount     int    `json:"tx_count"`
	Device      string `json:"device"`
}

type fakeStore struct {
	mu      gosync.Mutex
	ledger  fakeLedger
	backups []fakeLedger
}

func newFakeStore(device string) *fakeStore {
	return &fakeStore{ledger: fakeLedger{UserVersion: 1, Device: device}}
}

func (f *fakeStore) commit() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ledger.Version++
	f.ledger.TxCount++
}

func (f *fakeStore) current() fakeLedger {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ledger
}

func (f *fakeStore) LedgerVersion(context.Context) (int64, error) { return f.current().Version, nil }

func (f *fakeStore) LiveTxCount(context.Context) (int, error) { return f.current().TxCount, nil }

func (f *fakeStore) SnapshotBytes(context.Context) ([]byte, int64, error) {
	l := f.current()
	raw, err := json.Marshal(l)
	return raw, l.Version, err
}

func decodeFake(rawDB []byte, maxUserVersion int) (fakeLedger, error) {
	var l fakeLedger
	if err := json.Unmarshal(rawDB, &l); err != nil {
		return l, fmt.Errorf("integrity_check 沒有通過：%w", err)
	}
	if l.UserVersion > maxUserVersion {
		return l, ErrUnsupportedUserVersion
	}
	return l, nil
}

func (f *fakeStore) InspectBytes(_ context.Context, rawDB []byte, maxUserVersion int) (int, int, error) {
	l, err := decodeFake(rawDB, maxUserVersion)
	if err != nil {
		return l.UserVersion, 0, err
	}
	return l.UserVersion, l.TxCount, nil
}

func (f *fakeStore) VerifyAndSwap(_ context.Context, rawDB []byte, maxUserVersion int, expectedVersion *int64) (string, int64, error) {
	l, err := decodeFake(rawDB, maxUserVersion)
	if err != nil {
		return "", 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if expectedVersion != nil && f.ledger.Version != *expectedVersion {
		return "", 0, ErrVersionConflict
	}
	f.backups = append(f.backups, f.ledger)
	f.ledger = l
	return fmt.Sprintf("backup-%d", len(f.backups)), f.ledger.Version, nil
}

type device struct {
	store *fakeStore
	creds *MemoryCredStore
	coord *Coordinator
	state string
}

type world struct {
	t   *testing.T
	srv *r2fake.Server
	now time.Time
	cfg Credentials
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, now: t0}
	w.srv = r2fake.New("ledger-test", "test-access", func() time.Time { return w.now })
	t.Cleanup(w.srv.Close)
	id, key, err := NewSnapshotKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w.cfg = Credentials{Env: "test", Endpoint: w.srv.URL, Bucket: "ledger-test", AccessKeyID: "test-access", SecretAccessKey: "test-secret", KeyID: id, Key: key}
	return w
}

func (w *world) device(name string) *device {
	d := &device{store: newFakeStore(name), creds: NewMemoryCredStore(), state: filepath.Join(w.t.TempDir(), "test.sync_state.json")}
	d.coord = NewCoordinator(CoordinatorConfig{Env: "test", Store: d.store, Creds: d.creds, StateFile: d.state, MaxUserVersion: 1, Now: func() time.Time { return w.now }})
	return d
}

func (w *world) paired(name string) *device {
	w.t.Helper()
	d := w.device(name)
	if _, err := d.coord.Pair(bg, w.cfg); err != nil {
		w.t.Fatalf("%s 配對：%v", name, err)
	}
	return d
}

func (w *world) remote(seq uint64) fakeLedger {
	w.t.Helper()
	obj, ok := w.srv.Get(snapshotKey(seq))
	if !ok {
		w.t.Fatalf("雲端沒有快照 %d，現有 %v", seq, w.srv.Keys())
	}
	raw, _, err := OpenSnapshot(obj.Body, map[string][]byte{w.cfg.KeyID: w.cfg.Key})
	if err != nil {
		w.t.Fatalf("解開快照 %d：%v", seq, err)
	}
	l, err := decodeFake(raw, 99)
	if err != nil {
		w.t.Fatal(err)
	}
	return l
}

func (w *world) seed(seq uint64, l fakeLedger, mod time.Time) {
	w.t.Helper()
	raw, _ := json.Marshal(l)
	blob, err := SealSnapshot(raw, w.cfg.KeyID, w.cfg.Key, rand.Reader)
	if err != nil {
		w.t.Fatal(err)
	}
	w.srv.Put(snapshotKey(seq), r2fake.Object{Body: blob, LastModified: mod})
}

func mustPush(t *testing.T, d *device) PushResult {
	t.Helper()
	res, err := d.coord.Push(bg)
	if err != nil {
		t.Fatalf("Push：%v", err)
	}
	return res
}

func state(t *testing.T, d *device) SyncState {
	t.Helper()
	st, err := d.coord.State()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestPushingUploadsTheNextSequenceOnlyWhenTheLedgerChanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	if res := mustPush(t, a); !res.Uploaded || res.Seq != 1 {
		t.Fatalf("第 1 次上傳得到 %+v，要上傳序號 1", res)
	}
	if res := mustPush(t, a); res.Uploaded || res.Seq != 1 {
		t.Errorf("沒有修改再上傳得到 %+v，要不上傳", res)
	}
	a.store.commit()
	if res := mustPush(t, a); !res.Uploaded || res.Seq != 2 {
		t.Errorf("再修改後上傳得到 %+v，要序號 2", res)
	}
	if got := w.remote(2); got.Version != 2 || got.Device != "a" {
		t.Errorf("雲端序號 2 是 %+v", got)
	}
	if st := state(t, a); st.SyncedSeq != 2 || st.SyncedLedgerVersion != 2 || st.Status != StatusNone || st.LastSyncAt == "" {
		t.Errorf("同步狀態 %+v", st)
	}
}

func wantNoStateFile(t *testing.T, d *device) {
	t.Helper()
	if _, err := os.Stat(d.state); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("同步狀態檔的 Stat 得到 %v，要沒有這個檔案", err)
	}
}

func TestAnInitialLedgerIsNotUploadedUntilItsFirstWrite(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	for range 2 {
		if res := mustPush(t, a); res != (PushResult{}) {
			t.Fatalf("初始帳本上傳得到 %+v，要不上傳且序號 0", res)
		}
	}
	for _, req := range w.srv.Requests() {
		if strings.HasPrefix(req, "PUT ") {
			t.Errorf("初始帳本送出了 %s", req)
		}
	}
	wantNoStateFile(t, a)

	a.store.commit()
	if res := mustPush(t, a); !res.Uploaded || res.Seq != 1 {
		t.Fatalf("首次寫入後上傳得到 %+v，要上傳序號 1", res)
	}
	if got := w.remote(1); got.Version != 1 || got.Device != "a" {
		t.Errorf("雲端序號 1 是 %+v，要 a 的版本 1", got)
	}
	if res := mustPush(t, a); res.Uploaded || res.Seq != 1 {
		t.Errorf("沒有修改再上傳得到 %+v，要不上傳且序號 1", res)
	}
}

func TestAnInitialLedgerReportsWhatBlocksItsUpload(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, d *device)
		want  error
	}{
		{"沒有配對", func(t *testing.T, d *device) {
			if err := d.creds.Delete("test"); err != nil {
				t.Fatal(err)
			}
		}, ErrNotPaired},
		{"狀態檔損壞", func(t *testing.T, d *device) { writeRaw(t, d.state, "{") }, ErrStateUnknown},
		{"版本分歧", func(t *testing.T, d *device) { writeRaw(t, d.state, stateJSON(t, SyncState{Status: StatusDiverged})) }, ErrDiverged},
		{"憑證失效", func(t *testing.T, d *device) {
			writeRaw(t, d.state, stateJSON(t, SyncState{Status: StatusAuthFailed403}))
		}, ErrAuthFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			d := w.paired("a")
			tc.setup(t, d)
			before := len(w.srv.Requests())
			if res, err := d.coord.Push(bg); !errors.Is(err, tc.want) || res.Uploaded {
				t.Errorf("上傳得到 %+v（%v），要 %v", res, err, tc.want)
			}
			if n := len(w.srv.Requests()); n != before {
				t.Errorf("受阻擋的上傳連了雲端 %d 次", n-before)
			}
		})
	}
}

func TestAnInitialLedgerPullsTheCloudLedgerWithoutDiverging(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.paired("a")
	if res := mustPush(t, d); res.Uploaded {
		t.Fatalf("初始帳本上傳得到 %+v，要不上傳", res)
	}
	w.seed(4, fakeLedger{UserVersion: 1, Version: 7, TxCount: 7, Device: "cloud"}, t0)
	if res, err := d.coord.Pull(bg); err != nil || !res.Updated || res.RemoteSeq != 4 {
		t.Fatalf("拉取得到 %+v（%v），要採用序號 4", res, err)
	}
	if got := d.store.current(); got.Device != "cloud" || got.Version != 7 {
		t.Errorf("帳本是 %+v，要雲端的版本 7", got)
	}
	if st := state(t, d); st.Status != StatusNone || st.SyncedSeq != 4 || st.SyncedLedgerVersion != 7 {
		t.Errorf("同步狀態 %+v，要同步到序號 4 的版本 7", st)
	}
}

func TestRotatingTheKeyOfAnInitialLedgerUploadsTheFirstSnapshot(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.paired("a")
	rotation, err := d.coord.RotateKey(bg, "", "")
	if err != nil {
		t.Fatal(err)
	}
	id, key, err := DecodeRecoveryKey(rotation.RecoveryKey)
	if err != nil {
		t.Fatal(err)
	}
	obj, ok := w.srv.Get("snapshots/0000000001.enc")
	if !ok {
		t.Fatalf("雲端沒有序號 1：%v", w.srv.Keys())
	}
	if _, _, err := OpenSnapshot(obj.Body, map[string][]byte{id: key}); err != nil {
		t.Errorf("新金鑰解不開序號 1：%v", err)
	}
	if res := mustPush(t, d); res.Uploaded || res.Seq != 1 {
		t.Errorf("輪換後沒有修改再上傳得到 %+v，要不上傳且序號 1", res)
	}
}

func TestPairingAFreshDeviceAdoptsTheLatestSnapshot(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	a.store.commit()
	mustPush(t, a)
	b := w.device("b")
	res, err := b.coord.Pair(bg, w.cfg)
	if err != nil || !res.Updated || res.RemoteSeq != 1 {
		t.Fatalf("配對得到 %+v（%v），要拉下序號 1", res, err)
	}
	if got := b.store.current(); got.Device != "a" || got.Version != 2 {
		t.Errorf("b 的帳本是 %+v，要 a 的版本 2", got)
	}
	if res, err := b.coord.Pull(bg); err != nil || res.Updated {
		t.Errorf("再拉取得到 %+v（%v），要沒有更新", res, err)
	}
}

func TestPairingRejectsCredentialsFromTheOtherEnv(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	creds := w.cfg
	creds.Env = "prod"
	if _, err := w.device("a").coord.Pair(bg, creds); !errors.Is(err, ErrEnvMismatch) {
		t.Errorf("得到 %v，要 ErrEnvMismatch", err)
	}
}

func TestPullingWithUnsyncedLocalChangesAndANewerRemoteRecordsTheDivergence(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	mustPush(t, a)
	b := w.paired("b")
	b.store.commit()
	a.store.commit()
	mustPush(t, a)

	res, err := b.coord.Pull(bg)
	if !errors.Is(err, ErrDiverged) || res.Divergence == nil {
		t.Fatalf("拉取得到 %+v（%v），要 ErrDiverged", res, err)
	}
	want := DivergenceInfo{LocalSeq: 1, RemoteSeq: 2, LocalTxCount: 2, RemotePreview: SnapshotPreview{
		SnapshotSummary: SnapshotSummary{Seq: 2, ObjectKey: "snapshots/0000000002.enc", LastModified: t0, Size: res.Divergence.RemotePreview.Size},
		KeyID:           w.cfg.KeyID, UserVersion: 1, TxCount: 2,
	}}
	if !reflect.DeepEqual(*res.Divergence, want) {
		t.Errorf("分歧摘要 %+v，要 %+v", *res.Divergence, want)
	}
	if got := b.store.current(); got.Device != "a" || got.Version != 2 || len(b.store.backups) != 1 {
		t.Errorf("b 的帳本被改成 %+v", got)
	}
	reopened := NewCoordinator(CoordinatorConfig{Env: "test", Store: b.store, Creds: b.creds, StateFile: b.state, MaxUserVersion: 1})
	st, err := reopened.State()
	if err != nil || st.Status != StatusDiverged || st.Divergence == nil || st.Divergence.RemoteSeq != 2 {
		t.Errorf("重開後狀態 %+v（%v），要持久的 diverged", st, err)
	}
	if _, err := b.coord.Push(bg); !errors.Is(err, ErrDiverged) {
		t.Errorf("分歧中上傳得到 %v，要 ErrDiverged", err)
	}
	if _, err := b.coord.Pull(bg); !errors.Is(err, ErrDiverged) {
		t.Errorf("分歧中拉取得到 %v，要 ErrDiverged", err)
	}
}

func TestFirstPairingWithDataOnBothSidesDiverges(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	mustPush(t, a)
	b := w.device("b")
	b.store.commit()
	if _, err := b.coord.Pair(bg, w.cfg); !errors.Is(err, ErrDiverged) {
		t.Fatalf("雙邊都有資料的首次配對得到 %v，要 ErrDiverged", err)
	}
	if got := b.store.current(); got.Device != "b" {
		t.Errorf("b 的帳本被改成 %+v", got)
	}
}

func TestAnUploadConflictOn412Or409RecordsTheDivergence(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusPreconditionFailed, http.StatusConflict} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			w := newWorld(t)
			w.srv.SetConflictStatus(status)
			a := w.paired("a")
			a.store.commit()
			mustPush(t, a)
			b := w.paired("b")
			a.store.commit()
			mustPush(t, a)
			b.store.commit()
			b.store.commit()
			res, err := b.coord.Push(bg)
			if !errors.Is(err, ErrDiverged) {
				t.Fatalf("上傳衝突得到 %v，要 ErrDiverged", err)
			}
			st := state(t, b)
			if res.Uploaded || !reflect.DeepEqual(res.Divergence, st.Divergence) {
				t.Errorf("上傳結果 %+v，要帶 %+v", res, st.Divergence)
			}
			if again, err := b.coord.Push(bg); !errors.Is(err, ErrDiverged) || !reflect.DeepEqual(again.Divergence, st.Divergence) {
				t.Errorf("分歧中再上傳得到 %+v（%v），要帶 %+v", again, err, st.Divergence)
			}
			if st.Status != StatusDiverged || st.Divergence == nil || st.Divergence.RemoteSeq != 2 || st.Divergence.LocalTxCount != 3 {
				t.Errorf("狀態 %+v", st)
			}
			if got := w.remote(2); got.Device != "a" {
				t.Errorf("雲端序號 2 被覆寫成 %+v", got)
			}
		})
	}
}

func divergedPair(t *testing.T) (*world, *device) {
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	mustPush(t, a)
	b := w.paired("b")
	a.store.commit()
	mustPush(t, a)
	b.store.commit()
	b.store.commit()
	if _, err := b.coord.Push(bg); !errors.Is(err, ErrDiverged) {
		t.Fatalf("上傳衝突得到 %v，要 ErrDiverged", err)
	}
	return w, b
}

func TestResolvingWithTheRemoteBacksUpAndReplacesTheLocalLedger(t *testing.T) {
	t.Parallel()
	_, b := divergedPair(t)
	if _, err := b.coord.ResolveDivergence(bg, ResolveUseRemote); err != nil {
		t.Fatal(err)
	}
	if got := b.store.current(); got.Device != "a" || got.Version != 2 {
		t.Errorf("b 的帳本是 %+v，要 a 的版本 2", got)
	}
	if last := b.store.backups[len(b.store.backups)-1]; last.Device != "a" || last.Version != 3 {
		t.Errorf("備份是 %+v，要 b 改過的版本 3", last)
	}
	if st := state(t, b); st.Status != StatusNone || st.SyncedSeq != 2 || st.Divergence != nil {
		t.Errorf("狀態 %+v", st)
	}
}

func TestResolvingByForcePushUploadsTheLocalLedgerAsTheNextSequence(t *testing.T) {
	t.Parallel()
	w, b := divergedPair(t)
	if _, err := b.coord.ResolveDivergence(bg, ResolveForcePushLocal); err != nil {
		t.Fatal(err)
	}
	if got := w.remote(3); got.Version != 3 || got.TxCount != 3 {
		t.Errorf("雲端序號 3 是 %+v，要 b 的版本 3", got)
	}
	if st := state(t, b); st.Status != StatusNone || st.SyncedSeq != 3 || st.SyncedLedgerVersion != 3 {
		t.Errorf("狀態 %+v", st)
	}
}

func TestA403StopsRetriesUntilThePairingIsRenewed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	w.srv.SetAccessKeyID("rotated-access")
	a.store.commit()
	if _, err := a.coord.Push(bg); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("token 撤銷後上傳得到 %v，要 ErrAuthFailed", err)
	}
	if st := state(t, a); st.Status != StatusAuthFailed403 {
		t.Errorf("狀態 %s，要 auth_failed_403", st.Status)
	}
	before := len(w.srv.Requests())
	if _, err := a.coord.Push(bg); !errors.Is(err, ErrAuthFailed) {
		t.Errorf("再上傳得到 %v，要 ErrAuthFailed", err)
	}
	if _, err := a.coord.Pull(bg); !errors.Is(err, ErrAuthFailed) {
		t.Errorf("拉取得到 %v，要 ErrAuthFailed", err)
	}
	if after := len(w.srv.Requests()); after != before {
		t.Errorf("憑證失效後又發出 %d 次請求", after-before)
	}
	renewed := w.cfg
	renewed.AccessKeyID = "rotated-access"
	if _, err := a.coord.Pair(bg, renewed); err != nil {
		t.Fatal(err)
	}
	if res := mustPush(t, a); !res.Uploaded {
		t.Errorf("重新配對後上傳得到 %+v", res)
	}
}

func seedHistory(w *world, n int, age time.Duration) {
	for i := 1; i <= n; i++ {
		w.seed(uint64(i), fakeLedger{UserVersion: 1, Version: int64(i), TxCount: i, Device: "a"}, w.now.Add(-age))
	}
}

func assertSnapshotRange(t *testing.T, keys []string, first, last uint64) {
	t.Helper()
	wantLen := int(last - first + 1)
	if len(keys) != wantLen {
		t.Errorf("剩下 %d 份（%v），要 %d 份（序號 %d..%d）", len(keys), keys, wantLen, first, last)
		return
	}
	if keys[0] != snapshotKey(first) || keys[len(keys)-1] != snapshotKey(last) {
		t.Errorf("剩下 %d 份（%s..%s），要序號 %d..%d", len(keys), keys[0], keys[len(keys)-1], first, last)
	}
}

func TestCleanupDeletesOnlySnapshotsPastTheLockAndBeyondTheLatest30(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 40*24*time.Hour)
	d := w.paired("a")
	d.store.commit()
	if res := mustPush(t, d); res.Seq != 35 {
		t.Fatalf("上傳序號 %d，要 35", res.Seq)
	}
	assertSnapshotRange(t, w.srv.Keys(), 6, 35)
}

func TestCleanupKeepsSnapshotsInsideThe31DayBuffer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 31*24*time.Hour-time.Hour)
	d := w.paired("a")
	d.store.commit()
	mustPush(t, d)
	if n := len(w.srv.Keys()); n != 35 {
		t.Errorf("剩下 %d 份，要全部 35 份", n)
	}
}

func TestALockedDeleteDoesNotFailThePushOrMarkAuthFailed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 40*24*time.Hour)
	w.srv.SetDenyDelete(true)
	d := w.paired("a")
	d.store.commit()
	if res := mustPush(t, d); !res.Uploaded || res.Seq != 35 {
		t.Errorf("上傳得到 %+v", res)
	}
	if st := state(t, d); st.Status != StatusNone {
		t.Errorf("狀態 %s，要 none", st.Status)
	}
	if n := len(w.srv.Keys()); n != 35 {
		t.Errorf("剩下 %d 份，要 35 份", n)
	}
}

func TestCleanupThrottlesWithin24HoursAndRunsAgainAfter24Hours(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 40*24*time.Hour)
	d := w.paired("a")
	d.store.commit()
	if res := mustPush(t, d); res.Seq != 35 {
		t.Fatalf("第一次上傳序號 %d，要 35", res.Seq)
	}
	firstCleanupAt := w.now.UTC().Format(time.RFC3339)
	if got := state(t, d).LastCleanupAt; got != firstCleanupAt {
		t.Fatalf("第一次清理後 LastCleanupAt = %q，要 %q", got, firstCleanupAt)
	}

	w.now = w.now.Add(23*time.Hour + 59*time.Minute)
	d.store.commit()
	before := len(w.srv.Requests())
	if res := mustPush(t, d); !res.Uploaded || res.Seq != 36 {
		t.Fatalf("第二次上傳得到 %+v", res)
	}
	for _, r := range w.srv.Requests()[before:] {
		if r[:4] != "PUT " {
			t.Errorf("24 小時節流內第二次 Push 不該發出清理請求：%s", r)
		}
	}
	if n := len(w.srv.Keys()); n != 31 {
		t.Errorf("24 小時節流內剩下 %d 份，要 31 份", n)
	}
	if got := state(t, d).LastCleanupAt; got != firstCleanupAt {
		t.Errorf("節流跳過清理後 LastCleanupAt 被改寫為 %q，要維持 %q", got, firstCleanupAt)
	}

	w.now = w.now.Add(2 * time.Minute)
	d.store.commit()
	if res := mustPush(t, d); !res.Uploaded || res.Seq != 37 {
		t.Fatalf("第三次上傳得到 %+v", res)
	}
	assertSnapshotRange(t, w.srv.Keys(), 8, 37)
	wantSecond := w.now.UTC().Format(time.RFC3339)
	if got := state(t, d).LastCleanupAt; got != wantSecond {
		t.Errorf("滿 24 小時清理後 LastCleanupAt = %q，要 %q", got, wantSecond)
	}
}

func TestPushWithSkipCleanupUploadsWithoutListingOrDeleting(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 40*24*time.Hour)
	d := w.paired("a")
	d.store.commit()
	before := len(w.srv.Requests())
	res, err := d.coord.PushWithOptions(bg, PushOptions{SkipCleanup: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Uploaded || res.Seq != 35 {
		t.Fatalf("跳過清理上傳得到 %+v", res)
	}
	reqs := w.srv.Requests()[before:]
	if len(reqs) != 1 || reqs[0][:4] != "PUT " {
		t.Errorf("跳過清理上傳發出請求 %v，只應有 1 筆 PUT", reqs)
	}
	if n := len(w.srv.Keys()); n != 35 {
		t.Errorf("跳過清理後剩下 %d 份，要 35 份", n)
	}
	if st := state(t, d); st.LastCleanupAt != "" || !st.CleanupPending {
		t.Errorf("跳過清理後狀態 LastCleanupAt=%q CleanupPending=%v，要空字串與 true", st.LastCleanupAt, st.CleanupPending)
	}

	d.store.commit()
	if res := mustPush(t, d); !res.Uploaded || res.Seq != 36 {
		t.Fatalf("後續一般上傳得到 %+v", res)
	}
	assertSnapshotRange(t, w.srv.Keys(), 7, 36)
	if st := state(t, d); st.CleanupPending {
		t.Error("一般上傳完成清理後 CleanupPending 應清除為 false")
	}
}

func TestCleanupIfDueRunsDeferredCleanupOnlyOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 40*24*time.Hour)
	d := w.paired("a")
	d.store.commit()
	if _, err := d.coord.PushWithOptions(bg, PushOptions{SkipCleanup: true}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.srv.Keys()); n != 35 {
		t.Fatalf("跳過清理後剩下 %d 份，要 35 份", n)
	}

	d.coord.CleanupIfDue(bg)
	assertSnapshotRange(t, w.srv.Keys(), 6, 35)
	if st := state(t, d); st.CleanupPending {
		t.Error("補做清理後 CleanupPending 應清除為 false")
	}

	before := len(w.srv.Requests())
	d.coord.CleanupIfDue(bg)
	if after := len(w.srv.Requests()); after != before {
		t.Errorf("清除待清理旗標後再次 CleanupIfDue 發出 %d 次請求", after-before)
	}
}

func TestCleanupIfDueThrottlesEvenWhenPendingWithin24Hours(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 40*24*time.Hour)
	d := w.paired("a")
	d.store.commit()
	mustPush(t, d)
	assertSnapshotRange(t, w.srv.Keys(), 6, 35)

	st := state(t, d)
	st.CleanupPending = true
	if err := d.coord.saveState(st); err != nil {
		t.Fatal(err)
	}

	w.now = w.now.Add(23 * time.Hour)
	before := len(w.srv.Requests())
	d.coord.CleanupIfDue(bg)
	if after := len(w.srv.Requests()); after != before {
		t.Errorf("24 小時節流內即使 CleanupPending=true 仍發出 %d 次請求", after-before)
	}
	if !state(t, d).CleanupPending {
		t.Error("節流跳過時不應清除 CleanupPending")
	}

	w.now = w.now.Add(2 * time.Hour)
	d.store.commit()
	if _, err := d.coord.PushWithOptions(bg, PushOptions{SkipCleanup: true}); err != nil {
		t.Fatal(err)
	}
	d.coord.CleanupIfDue(bg)
	assertSnapshotRange(t, w.srv.Keys(), 7, 36)
	if state(t, d).CleanupPending {
		t.Error("滿 24 小時補做清理後應清除 CleanupPending")
	}
}

func TestCleanupIfDueDoesNothingWithoutDeferredBackgroundUpload(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 40*24*time.Hour)
	d := w.paired("a")
	before := len(w.srv.Requests())
	d.coord.CleanupIfDue(bg)
	if after := len(w.srv.Requests()); after != before {
		t.Errorf("沒有延後清理時 CleanupIfDue 發出 %d 次請求", after-before)
	}
	if n := len(w.srv.Keys()); n != 34 {
		t.Errorf("僅拉取未上傳不應刪除快照，剩下 %d 份，要 34 份", n)
	}
}

func TestListSnapshotsSkipsStrayObjectsAndSortsNewestFirst(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 3, time.Hour)
	w.srv.Put("snapshots/latest.enc", r2fake.Object{Body: []byte("x"), LastModified: t0})
	w.srv.Put("snapshots/12.enc", r2fake.Object{Body: []byte("x"), LastModified: t0})
	d := w.device("a")
	if err := d.creds.Save(w.cfg); err != nil {
		t.Fatal(err)
	}
	got, err := d.coord.ListSnapshots(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Seq != 3 || got[2].Seq != 1 {
		t.Errorf("列出 %+v，要序號 3、2、1", got)
	}
	for _, r := range w.srv.Requests() {
		if r[:4] != "GET " {
			t.Errorf("列出快照發出 %s", r)
		}
	}
}

func TestRestoringAnOldKeySnapshotUsesTheRecoveryKeyOnceAndUploadsItAsTheNextSequence(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	mustPush(t, a)
	oldRecovery, err := EncodeRecoveryKey(w.cfg.KeyID, w.cfg.Key)
	if err != nil {
		t.Fatal(err)
	}
	a.store.commit()
	if _, err := a.coord.RotateKey(bg, "", ""); err != nil {
		t.Fatal(err)
	}
	current, err := a.creds.Load("test")
	if err != nil {
		t.Fatal(err)
	}

	_, err = a.coord.InspectSnapshot(bg, 1, "")
	var need ErrRecoveryKeyRequired
	if !errors.As(err, &need) || need.KeyID != w.cfg.KeyID {
		t.Fatalf("預覽舊快照得到 %v，要 ErrRecoveryKeyRequired{%s}", err, w.cfg.KeyID)
	}
	if _, err := a.coord.InspectSnapshot(bg, 1, "kuramai-key:v1:example"); !errors.Is(err, ErrCorruptRecoveryKey) {
		t.Errorf("壞的復原金鑰得到 %v，要 ErrCorruptRecoveryKey", err)
	}
	p, err := a.coord.InspectSnapshot(bg, 1, oldRecovery)
	if err != nil || p.Seq != 1 || p.KeyID != w.cfg.KeyID || p.UserVersion != 1 || p.TxCount != 1 {
		t.Fatalf("預覽得到 %+v（%v）", p, err)
	}

	if _, err := a.coord.RestoreSnapshot(bg, 1, oldRecovery); err != nil {
		t.Fatal(err)
	}
	obj, _ := w.srv.Get(snapshotKey(3))
	if id, _ := PeekKeyID(obj.Body); id != current.KeyID {
		t.Errorf("還原上傳的序號 3 用 key_id %s，要現行 %s", id, current.KeyID)
	}
	if got := a.store.current(); got.Version != 1 {
		t.Errorf("還原後帳本是 %+v，要版本 1", got)
	}
	if after, _ := a.creds.Load("test"); after.KeyID != current.KeyID {
		t.Errorf("還原後現行金鑰變成 %s", after.KeyID)
	}
	if st := state(t, a); st.SyncedSeq != 3 || st.SyncedLedgerVersion != 1 {
		t.Errorf("狀態 %+v", st)
	}
}

func TestRestoreRejectsANewerUserVersionWithoutTouchingAnything(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.seed(1, fakeLedger{UserVersion: 2, Version: 9, TxCount: 9, Device: "newer"}, t0)
	d := w.device("a")
	if err := d.creds.Save(w.cfg); err != nil {
		t.Fatal(err)
	}
	p, err := d.coord.InspectSnapshot(bg, 1, "")
	if !errors.Is(err, ErrUnsupportedUserVersion) || p.UserVersion != 2 {
		t.Errorf("預覽得到 %+v（%v），要 user_version 2 和 ErrUnsupportedUserVersion", p, err)
	}
	if _, err := d.coord.RestoreSnapshot(bg, 1, ""); !errors.Is(err, ErrUnsupportedUserVersion) {
		t.Errorf("還原得到 %v，要 ErrUnsupportedUserVersion", err)
	}
	if n := len(w.srv.Keys()); n != 1 {
		t.Errorf("雲端有 %d 份，要 1 份", n)
	}
	if got := d.store.current(); got.Device != "a" || len(d.store.backups) != 0 {
		t.Errorf("本機帳本被改成 %+v", got)
	}
}

func TestRestoreKeepsTheLocalLedgerWhenTheUploadFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 2, time.Hour)
	d := w.paired("a")
	w.srv.SetAccessKeyID("rotated-access")
	before := d.store.current()
	if _, err := d.coord.RestoreSnapshot(bg, 1, ""); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("還原得到 %v，要 ErrAuthFailed", err)
	}
	if got := d.store.current(); got != before {
		t.Errorf("上傳失敗後本機帳本變成 %+v", got)
	}
}

func TestRotatingWithANewTokenWorksAfterTheOldTokenIsRevoked(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	phone := w.paired("phone")
	pc := w.paired("pc")
	phone.store.commit()
	mustPush(t, phone)
	w.srv.SetAccessKeyID("new-access")

	rotation, err := pc.coord.RotateKey(bg, "new-access", "new-secret")
	if err != nil {
		t.Fatal(err)
	}
	id, key, err := DecodeRecoveryKey(rotation.RecoveryKey)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := pc.creds.Load("test")
	if err != nil || creds.AccessKeyID != "new-access" || creds.SecretAccessKey != "new-secret" || creds.KeyID != id || !reflect.DeepEqual(creds.Key, key) || id == w.cfg.KeyID {
		t.Fatalf("輪換後憑證 %+v（%v）", creds, err)
	}
	obj, ok := w.srv.Get(snapshotKey(2))
	if !ok {
		t.Fatalf("雲端沒有序號 2：%v", w.srv.Keys())
	}
	raw, _, err := OpenSnapshot(obj.Body, map[string][]byte{id: key})
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := decodeFake(raw, 1); l.Device != "phone" || l.Version != 1 {
		t.Errorf("序號 2 的內容是 %+v，要手機的版本 1", l)
	}
	if got := pc.store.current(); got.Device != "phone" {
		t.Errorf("PC 帳本是 %+v，要改用手機的版本", got)
	}
	if st := state(t, pc); st.SyncedSeq != 2 || st.Status != StatusNone {
		t.Errorf("狀態 %+v", st)
	}
}

func TestRotatingRequiresBothTokenPartsOrNeither(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.paired("a")
	if _, err := d.coord.RotateKey(bg, "only-access", ""); err == nil {
		t.Error("只給 access key 沒有錯誤")
	}
	if creds, _ := d.creds.Load("test"); creds.KeyID != w.cfg.KeyID {
		t.Error("失敗的輪換改了金鑰")
	}
}

func TestUnpairingClearsCredentialsAndCursorButKeepsTheLedger(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.paired("a")
	d.store.commit()
	mustPush(t, d)
	if err := d.coord.Unpair(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.creds.Load("test"); !errors.Is(err, ErrNotPaired) {
		t.Errorf("解除配對後憑證得到 %v", err)
	}
	if _, err := os.Stat(d.state); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("同步狀態檔還在：%v", err)
	}
	if got := d.store.current(); got.Version != 1 || got.Device != "a" {
		t.Errorf("帳本變成 %+v", got)
	}
	if _, err := d.coord.Push(bg); !errors.Is(err, ErrNotPaired) {
		t.Errorf("解除配對後上傳得到 %v，要 ErrNotPaired", err)
	}
}

func TestADivergenceKeepsWhyTheRemotePreviewFailed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	mustPush(t, a)
	b := w.paired("b")
	b.store.commit()
	w.seed(2, fakeLedger{UserVersion: 2, Version: 7, TxCount: 7, Device: "newer"}, t0)
	_, err := b.coord.Pull(bg)
	if !errors.Is(err, ErrDiverged) || !errors.Is(err, ErrUnsupportedUserVersion) {
		t.Fatalf("拉取得到 %v，要 ErrDiverged 加 ErrUnsupportedUserVersion", err)
	}
	st := state(t, b)
	if st.Status != StatusDiverged || st.Divergence == nil || st.Divergence.PreviewError == "" || st.Divergence.RemotePreview.UserVersion != 2 {
		t.Errorf("分歧狀態 %+v，要記下 user_version 2 與預覽錯誤", st.Divergence)
	}
	if got := b.store.current(); got.Version != 2 || got.Device != "a" {
		t.Errorf("b 的帳本被改成 %+v", got)
	}
}

func TestAConflictReportsDivergedWithoutAuthFailure(t *testing.T) {
	t.Parallel()
	_, b := divergedPair(t)
	if _, err := b.coord.Push(bg); errors.Is(err, ErrAuthFailed) {
		t.Errorf("分歧中上傳得到 %v，不得帶 ErrAuthFailed", err)
	}
}

func TestRestoreStopsWithoutRequestsAfterA403(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 2, time.Hour)
	d := w.paired("a")
	w.srv.SetAccessKeyID("rotated-access")
	if _, err := d.coord.Pull(bg); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("拉取得到 %v，要 ErrAuthFailed", err)
	}
	before := len(w.srv.Requests())
	if _, err := d.coord.RestoreSnapshot(bg, 1, ""); !errors.Is(err, ErrAuthFailed) {
		t.Errorf("還原得到 %v，要 ErrAuthFailed", err)
	}
	if after := len(w.srv.Requests()); after != before {
		t.Errorf("憑證失效後還原又發出 %d 次請求", after-before)
	}
}

type hookS3 struct {
	S3Client
	onGet func()
	onPut func()
}

func (h *hookS3) GetObject(ctx context.Context, key string) ([]byte, error) {
	if h.onGet != nil {
		h.onGet()
	}
	return h.S3Client.GetObject(ctx, key)
}

func (h *hookS3) PutObjectIfNoneMatch(ctx context.Context, key string, body []byte) error {
	err := h.S3Client.PutObjectIfNoneMatch(ctx, key, body)
	if h.onPut != nil {
		h.onPut()
	}
	return err
}

func TestPushReChecksSkipCleanupAfterPutCompletes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seedHistory(w, 34, 40*24*time.Hour)
	store := newFakeStore("a")
	creds := NewMemoryCredStore()
	stateFile := filepath.Join(t.TempDir(), "a.json")
	inBackground := false
	coord := NewCoordinator(CoordinatorConfig{
		Env: "test", Store: store, Creds: creds, StateFile: stateFile, MaxUserVersion: 1, Now: func() time.Time { return w.now },
		S3Factory: func(cfg S3Config) S3Client {
			return &hookS3{
				S3Client: NewS3Client(cfg),
				onPut:    func() { inBackground = true },
			}
		},
	})
	if _, err := coord.Pair(bg, w.cfg); err != nil {
		t.Fatal(err)
	}
	store.commit()
	before := len(w.srv.Requests())
	res, err := coord.PushWithOptions(bg, PushOptions{SkipCleanupFunc: func() bool { return inBackground }})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Uploaded || res.Seq != 35 {
		t.Fatalf("上傳結果 %+v，要 Uploaded=true Seq=35", res)
	}
	reqs := w.srv.Requests()[before:]
	if len(reqs) != 1 || reqs[0][:4] != "PUT " {
		t.Errorf("PUT 途中退背景發出請求 %v，只應有 1 筆 PUT 不執行清理", reqs)
	}
	if n := len(w.srv.Keys()); n != 35 {
		t.Errorf("PUT 途中退背景應跳過清理，剩下 %d 份，要 35 份", n)
	}
	st, err := coord.State()
	if err != nil || st.LastCleanupAt != "" || !st.CleanupPending {
		t.Errorf("PUT 途中退背景後狀態 %+v（%v），要 LastCleanupAt 為空且 CleanupPending=true", st, err)
	}
}

func TestPullEntersDivergedWhenLocalCommitsDuringSnapshotFetch(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	mustPush(t, a)

	bStore := newFakeStore("b")
	bCreds := NewMemoryCredStore()
	bState := filepath.Join(t.TempDir(), "b.json")
	var hookOnce gosync.Once
	commitOnGet := false
	getCalls := 0
	bCoord := NewCoordinator(CoordinatorConfig{
		Env: "test", Store: bStore, Creds: bCreds, StateFile: bState, MaxUserVersion: 1, Now: func() time.Time { return w.now },
		S3Factory: func(cfg S3Config) S3Client {
			base := NewS3Client(cfg)
			if !commitOnGet {
				return base
			}
			return &hookS3{S3Client: base, onGet: func() {
				getCalls++
				hookOnce.Do(func() { bStore.commit() })
			}}
		},
	})
	if _, err := bCoord.Pair(bg, w.cfg); err != nil {
		t.Fatal(err)
	}

	a.store.commit()
	mustPush(t, a)

	commitOnGet = true
	res, err := bCoord.Pull(bg)
	if !errors.Is(err, ErrDiverged) || res.Updated {
		t.Fatalf("下載途中本機提交後拉取得到 %+v（%v），要 ErrDiverged 且不覆寫", res, err)
	}
	if getCalls != 1 {
		t.Errorf("衝突時下載快照 %d 次，應沿用已下載快照只呼叫 1 次", getCalls)
	}
	if res.Divergence == nil || res.Divergence.LocalSeq != 1 || res.Divergence.RemoteSeq != 2 || res.Divergence.LocalTxCount != 2 {
		t.Errorf("分歧資訊 %+v，要記錄 LocalSeq=1、RemoteSeq=2、LocalTxCount=2", res.Divergence)
	}
	if got := bStore.current(); got.Version != 2 || got.TxCount != 2 {
		t.Errorf("本機帳本被覆寫成 %+v，要保留本機新提交", got)
	}
	st, err := bCoord.State()
	if err != nil || st.Status != StatusDiverged || st.Divergence == nil {
		t.Fatalf("同步狀態 %+v（%v），要 StatusDiverged", st, err)
	}

	commitOnGet = false
	if _, err := bCoord.ResolveDivergence(bg, ResolveUseRemote); err != nil {
		t.Fatalf("ResolveUseRemote 應無條件替換：%v", err)
	}
	st, err = bCoord.State()
	if err != nil || st.Status != StatusNone || st.SyncedSeq != 2 || st.SyncedLedgerVersion != 2 {
		t.Errorf("解決分歧後同步狀態 %+v（%v），要 StatusNone 且同步到 seq 2、v2", st, err)
	}
}

func TestRotateKeyEntersDivergedWhenLocalCommitsDuringRemoteAdopt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	mustPush(t, a)

	bStore := newFakeStore("b")
	bCreds := NewMemoryCredStore()
	bState := filepath.Join(t.TempDir(), "b.json")
	var hookOnce gosync.Once
	commitOnPut := false
	bCoord := NewCoordinator(CoordinatorConfig{
		Env: "test", Store: bStore, Creds: bCreds, StateFile: bState, MaxUserVersion: 1, Now: func() time.Time { return w.now },
		S3Factory: func(cfg S3Config) S3Client {
			base := NewS3Client(cfg)
			if !commitOnPut {
				return base
			}
			return &hookS3{S3Client: base, onPut: func() {
				hookOnce.Do(func() { bStore.commit() })
			}}
		},
	})
	if _, err := bCoord.Pair(bg, w.cfg); err != nil {
		t.Fatal(err)
	}

	a.store.commit()
	a.store.commit()
	mustPush(t, a)

	commitOnPut = true
	rotation, err := bCoord.RotateKey(bg, "", "")
	if !errors.Is(err, ErrDiverged) {
		t.Fatalf("RotateKey 上傳途中本機提交得到 rotation=%+v（%v），要 ErrDiverged 且不覆寫本機交易", rotation, err)
	}
	if rotation.KeyID == "" || rotation.RecoveryKey == "" || rotation.Seq != 3 {
		t.Fatalf("RotateKey 已上傳 seq=3 仍應回傳新金鑰與序號，得到 %+v", rotation)
	}
	if rotation.Divergence == nil || rotation.Divergence.LocalSeq != 1 || rotation.Divergence.RemoteSeq != 3 || rotation.Divergence.LocalTxCount != 2 {
		t.Errorf("分歧資訊 %+v，要 LocalSeq=1、RemoteSeq=3、LocalTxCount=2", rotation.Divergence)
	}
	if rotation.Divergence != nil {
		p := rotation.Divergence.RemotePreview
		if p.Seq != 3 || p.ObjectKey != snapshotKey(3) || p.KeyID != rotation.KeyID || p.UserVersion != 1 || p.TxCount != 3 || rotation.Divergence.PreviewError != "" {
			t.Errorf("遠端預覽 %+v（PreviewError=%q），要 seq=3、新金鑰 %s、tx=3", p, rotation.Divergence.PreviewError, rotation.KeyID)
		}
	}
	if got := bStore.current(); got.Version != 2 || got.TxCount != 2 {
		t.Errorf("本機帳本被靜默覆寫成 %+v，要保留本機新提交 v2（tx=2）", got)
	}
	savedCreds, err := bCreds.Load("test")
	if err != nil || savedCreds.KeyID != rotation.KeyID {
		t.Fatalf("輪換後憑證 %+v（%v），要已保存新金鑰 %s", savedCreds, err, rotation.KeyID)
	}
	st, err := bCoord.State()
	if err != nil || st.Status != StatusDiverged || st.SyncedSeq != 1 || st.SyncedLedgerVersion != 1 || st.Divergence == nil {
		t.Fatalf("同步狀態 %+v（%v），要 StatusDiverged 且保留舊游標 seq=1、v1", st, err)
	}

	commitOnPut = false
	res, err := bCoord.ResolveDivergence(bg, ResolveForcePushLocal)
	if err != nil || !res.Uploaded || res.Seq != 4 {
		t.Fatalf("以本機為主解決分歧得到 %+v（%v），要上傳 seq=4", res, err)
	}
	obj, ok := w.srv.Get(snapshotKey(4))
	if !ok {
		t.Fatalf("雲端沒有序號 4：%v", w.srv.Keys())
	}
	raw, _, err := OpenSnapshot(obj.Body, map[string][]byte{savedCreds.KeyID: savedCreds.Key})
	if err != nil {
		t.Fatalf("新金鑰解不開 seq=4：%v", err)
	}
	if got, err := decodeFake(raw, 1); err != nil || got.Version != 2 || got.TxCount != 2 {
		t.Errorf("seq=4 內容是 %+v（%v），要保留本機交易 v2（tx=2）", got, err)
	}
	st, err = bCoord.State()
	if err != nil || st.Status != StatusNone || st.SyncedSeq != 4 || st.SyncedLedgerVersion != 2 {
		t.Errorf("解決分歧後同步狀態 %+v（%v），要 StatusNone 且同步到 seq=4、v2", st, err)
	}
}

func TestRotateKeyWithNewTokenFrom403EntersDivergedOnConcurrentCommit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.paired("a")
	a.store.commit()
	mustPush(t, a)

	bStore := newFakeStore("b")
	bCreds := NewMemoryCredStore()
	bState := filepath.Join(t.TempDir(), "b.json")
	var hookOnce gosync.Once
	commitOnPut := false
	bCoord := NewCoordinator(CoordinatorConfig{
		Env: "test", Store: bStore, Creds: bCreds, StateFile: bState, MaxUserVersion: 1, Now: func() time.Time { return w.now },
		S3Factory: func(cfg S3Config) S3Client {
			base := NewS3Client(cfg)
			if !commitOnPut {
				return base
			}
			return &hookS3{S3Client: base, onPut: func() {
				hookOnce.Do(func() { bStore.commit() })
			}}
		},
	})
	if _, err := bCoord.Pair(bg, w.cfg); err != nil {
		t.Fatal(err)
	}

	a.store.commit()
	a.store.commit()
	mustPush(t, a)

	w.srv.SetAccessKeyID("new-access")
	if _, err := bCoord.Pull(bg); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("token 撤銷後 Pull 得到 %v，要 ErrAuthFailed", err)
	}

	commitOnPut = true
	rotation, err := bCoord.RotateKey(bg, "new-access", "new-secret")
	if !errors.Is(err, ErrDiverged) {
		t.Fatalf("帶新 token 輪換途中本機提交得到 rotation=%+v（%v），要 ErrDiverged", rotation, err)
	}
	if got := bStore.current(); got.Version != 2 || got.TxCount != 2 {
		t.Errorf("本機帳本被覆寫成 %+v，要保留 v2（tx=2）", got)
	}
	savedCreds, err := bCreds.Load("test")
	if err != nil || savedCreds.AccessKeyID != "new-access" || savedCreds.KeyID != rotation.KeyID {
		t.Fatalf("憑證 %+v（%v），要已保存新 token 與新金鑰", savedCreds, err)
	}
	st, err := bCoord.State()
	if err != nil || st.Status != StatusDiverged || st.Divergence == nil || st.Divergence.RemoteSeq != 3 {
		t.Fatalf("狀態 %+v（%v），要從 auth_failed_403 轉為 StatusDiverged（RemoteSeq=3）", st, err)
	}

	commitOnPut = false
	res, err := bCoord.ResolveDivergence(bg, ResolveUseRemote)
	if err != nil || !res.Swapped || res.Seq != 3 {
		t.Fatalf("以雲端為主解決分歧得到 %+v（%v），要採用 seq=3", res, err)
	}
	if got := bStore.current(); got.Version != 3 || got.TxCount != 3 {
		t.Errorf("改用雲端後本機帳本 %+v，要 v3（tx=3）", got)
	}
}

func TestPullUsesStartAfterAndKeepsCleanupAndListFullPrefix(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.srv.PageSize = 10
	seedHistory(w, 35, 40*24*time.Hour)
	a := w.device("a")
	if err := a.creds.Save(w.cfg); err != nil {
		t.Fatal(err)
	}

	before := len(w.srv.Requests())
	res, err := a.coord.Pull(bg)
	if err != nil || !res.Updated || res.RemoteSeq != 35 {
		t.Fatalf("首次 Pull 得到 %+v（%v），要 Updated=true RemoteSeq=35", res, err)
	}
	for _, req := range w.srv.Requests()[before:] {
		if strings.Contains(req, "start-after=") {
			t.Errorf("SyncedSeq=0 的首次 Pull 不應帶 start-after：%s", req)
		}
	}

	before = len(w.srv.Requests())
	res, err = a.coord.Pull(bg)
	if err != nil || res.Updated || res.RemoteSeq != 35 {
		t.Fatalf("無新快照 Pull 得到 %+v（%v），要 Updated=false RemoteSeq=35", res, err)
	}
	reqs := w.srv.Requests()[before:]
	if len(reqs) != 1 || !strings.Contains(reqs[0], "start-after=snapshots%2F0000000035.enc") {
		t.Fatalf("SyncedSeq=35 無新快照 Pull 發出 %v，要 1 筆帶 start-after 的列舉請求", reqs)
	}

	w.seed(36, fakeLedger{UserVersion: 1, Version: 36, TxCount: 36, Device: "a"}, w.now)
	w.seed(37, fakeLedger{UserVersion: 1, Version: 37, TxCount: 37, Device: "a"}, w.now)
	before = len(w.srv.Requests())
	res, err = a.coord.Pull(bg)
	if err != nil || !res.Updated || res.RemoteSeq != 37 {
		t.Fatalf("有新快照 Pull 得到 %+v（%v），要 Updated=true RemoteSeq=37", res, err)
	}
	reqs = w.srv.Requests()[before:]
	if len(reqs) != 2 || !strings.Contains(reqs[0], "start-after=snapshots%2F0000000035.enc") || reqs[1] != "GET /ledger-test/snapshots/0000000037.enc" {
		t.Fatalf("有新快照 Pull 發出 %v，要 1 筆 start-after 列舉與 1 筆下載 seq=37", reqs)
	}

	before = len(w.srv.Requests())
	all, err := a.coord.ListSnapshots(bg)
	if err != nil || len(all) != 37 {
		t.Fatalf("ListSnapshots 得到 %d 筆（%v），要 37 筆", len(all), err)
	}
	for _, req := range w.srv.Requests()[before:] {
		if strings.Contains(req, "start-after=") {
			t.Errorf("ListSnapshots 應維持全前綴列舉，不應帶 start-after：%s", req)
		}
	}

	a.store.commit()
	before = len(w.srv.Requests())
	if _, err := a.coord.Push(bg); err != nil {
		t.Fatal(err)
	}
	reqs = w.srv.Requests()[before:]
	listCount := 0
	for _, req := range reqs {
		if strings.Contains(req, "list-type=2") {
			listCount++
			if strings.Contains(req, "start-after=") {
				t.Errorf("清理列舉應維持全前綴列舉，不應帶 start-after：%s", req)
			}
		}
	}
	if listCount != 4 {
		t.Errorf("清理發出 %d 頁列舉（%v），要 4 頁全前綴列舉", listCount, reqs)
	}
	assertSnapshotRange(t, w.srv.Keys(), 9, 38)
}
