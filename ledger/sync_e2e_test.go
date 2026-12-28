package ledger

import (
	"context"
	"crypto/rand"
	"errors"
	"path/filepath"
	gosync "sync"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

type syncDevice struct {
	store *Store
	coord *kuramaisync.Coordinator
}

func syncDeviceFor(t *testing.T, s *Store, creds kuramaisync.Credentials) syncDevice {
	t.Helper()
	coord := kuramaisync.NewCoordinator(kuramaisync.CoordinatorConfig{
		Env: "test", Store: s, Creds: kuramaisync.NewMemoryCredStore(),
		StateFile: filepath.Join(t.TempDir(), "test.sync_state.json"), MaxUserVersion: userVersion,
	})
	if _, err := coord.Pair(bg, creds); err != nil {
		t.Fatal(err)
	}
	return syncDevice{store: s, coord: coord}
}

func syncWorld(t *testing.T) (*r2fake.Server, kuramaisync.Credentials) {
	t.Helper()
	srv := r2fake.New("ledger-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	id, key, err := kuramaisync.NewSnapshotKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return srv, kuramaisync.Credentials{Env: "test", Endpoint: srv.URL, Bucket: srv.Bucket, AccessKeyID: "test-access", SecretAccessKey: "test-secret", KeyID: id, Key: key}
}

func liveCount(t *testing.T, s *Store) int {
	t.Helper()
	n, err := s.LiveTxCount(bg)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTwoRealLedgersSyncThroughEncryptedSnapshots(t *testing.T) {
	t.Parallel()
	_, creds := syncWorld(t)
	pcStore, _ := newStore(t)
	pc := syncDeviceFor(t, pcStore, creds)
	if res, err := pc.coord.Push(bg); err != nil || res.Seq != 1 {
		t.Fatalf("PC 上傳得到 %+v（%v）", res, err)
	}

	defaults := rules.DefaultSettings()
	phone := syncDeviceFor(t, openAt(t, filepath.Join(t.TempDir(), "phone.db"), OpenOptions{Defaults: &defaults}), creds)
	if got, want := liveCount(t, phone.store), liveCount(t, pc.store); got != want {
		t.Fatalf("手機配對後有 %d 筆交易，要 %d 筆", got, want)
	}
	mustCommit(t, phone.store, at(5), rules.Rates{}, spend("lunch", "2026-11-03", "cash", 120*k, at(5)))
	if res, err := phone.coord.Push(bg); err != nil || res.Seq != 2 {
		t.Fatalf("手機上傳得到 %+v（%v）", res, err)
	}
	if res, err := pc.coord.Pull(bg); err != nil || !res.Updated || res.RemoteSeq != 2 {
		t.Fatalf("PC 拉取得到 %+v（%v）", res, err)
	}
	if got, want := liveCount(t, pc.store), liveCount(t, phone.store); got != want {
		t.Errorf("PC 拉取後有 %d 筆交易，要 %d 筆", got, want)
	}
	pv, _ := pc.store.LedgerVersion(bg)
	hv, _ := phone.store.LedgerVersion(bg)
	if pv != hv {
		t.Errorf("PC ledger_version %d，手機 %d", pv, hv)
	}
}

func TestRestoringACorruptOrNewerRealSnapshotLeavesTheLedgerAlone(t *testing.T) {
	t.Parallel()
	srv, creds := syncWorld(t)
	s, _ := newStore(t)
	d := syncDeviceFor(t, s, creds)
	if _, err := d.coord.Push(bg); err != nil {
		t.Fatal(err)
	}
	put := func(seq string, raw []byte) {
		blob, err := kuramaisync.SealSnapshot(raw, creds.KeyID, creds.Key, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		srv.Put("snapshots/"+seq+".enc", r2fake.Object{Body: blob, LastModified: time.Now()})
	}
	put("0000000002", []byte("not a database at all, just text padding to a page"))
	put("0000000003", newerSnapshot(t))
	before := liveCount(t, s)
	if _, err := d.coord.RestoreSnapshot(bg, 2, ""); err == nil {
		t.Error("還原損毀快照沒有錯誤")
	}
	if _, err := d.coord.RestoreSnapshot(bg, 3, ""); !errors.Is(err, kuramaisync.ErrUnsupportedUserVersion) {
		t.Errorf("還原 user_version 2 快照得到 %v，要 ErrUnsupportedUserVersion", err)
	}
	if got := liveCount(t, s); got != before {
		t.Errorf("本機交易從 %d 筆變成 %d 筆", before, got)
	}
	if n := len(srv.Keys()); n != 3 {
		t.Errorf("雲端有 %d 份快照，要 3 份", n)
	}
}

type blockingS3 struct {
	kuramaisync.S3Client
	once        *gosync.Once
	downloading chan struct{}
	proceed     chan struct{}
}

func (b *blockingS3) GetObject(ctx context.Context, key string) ([]byte, error) {
	b.once.Do(func() {
		close(b.downloading)
		<-b.proceed
	})
	return b.S3Client.GetObject(ctx, key)
}

func TestPullDivergesWithoutLosingALocalCommitMadeDuringDownload(t *testing.T) {
	t.Parallel()
	_, creds := syncWorld(t)
	pcStore, _ := newStore(t)
	pc := syncDeviceFor(t, pcStore, creds)
	if _, err := pc.coord.Push(bg); err != nil {
		t.Fatal(err)
	}

	defaults := rules.DefaultSettings()
	phoneStore := openAt(t, filepath.Join(t.TempDir(), "phone.db"), OpenOptions{Defaults: &defaults})
	downloading := make(chan struct{})
	proceed := make(chan struct{})
	var blockOnce gosync.Once
	armBlock := false
	var armMu gosync.Mutex
	phoneCoord := kuramaisync.NewCoordinator(kuramaisync.CoordinatorConfig{
		Env: "test", Store: phoneStore, Creds: kuramaisync.NewMemoryCredStore(),
		StateFile: filepath.Join(t.TempDir(), "phone.sync_state.json"), MaxUserVersion: userVersion,
		S3Factory: func(cfg kuramaisync.S3Config) kuramaisync.S3Client {
			base := kuramaisync.NewS3Client(cfg)
			armMu.Lock()
			armed := armBlock
			armMu.Unlock()
			if !armed {
				return base
			}
			return &blockingS3{S3Client: base, once: &blockOnce, downloading: downloading, proceed: proceed}
		},
	})
	if _, err := phoneCoord.Pair(bg, creds); err != nil {
		t.Fatal(err)
	}

	remoteTx := rules.NewTransaction{TxID: "remote-lunch", CreatedAt: at(5), Entry: rules.Expense{
		Date: "2026-11-03", SubcategoryID: "lunch", PaymentAccountID: "cash", Item: "遠端午餐", Amount: 120 * k, Currency: "TWD",
	}}
	mustCommit(t, pc.store, at(5), rules.Rates{}, remoteTx)
	if _, err := pc.coord.Push(bg); err != nil {
		t.Fatal(err)
	}

	armMu.Lock()
	armBlock = true
	armMu.Unlock()

	type pullOutcome struct {
		res kuramaisync.PullResult
		err error
	}
	done := make(chan pullOutcome, 1)
	go func() {
		res, err := phoneCoord.Pull(bg)
		done <- pullOutcome{res: res, err: err}
	}()

	<-downloading

	stateDone := make(chan kuramaisync.SyncState, 1)
	go func() {
		st, err := phoneCoord.State()
		if err == nil {
			stateDone <- st
		}
	}()
	select {
	case <-stateDone:
	case <-time.After(time.Second):
		t.Fatal("Pull 下載快照途中 State() 被鎖住")
	}

	localTx := rules.NewTransaction{TxID: "local-dinner", CreatedAt: at(6), Entry: rules.Expense{
		Date: "2026-11-03", SubcategoryID: "lunch", PaymentAccountID: "cash", Item: "本機晚餐", Amount: 200 * k, Currency: "TWD",
	}}
	mustCommit(t, phoneStore, at(6), rules.Rates{}, localTx)
	close(proceed)

	out := <-done
	if !errors.Is(out.err, kuramaisync.ErrDiverged) || out.res.Updated {
		t.Fatalf("併發寫入時 Pull 得到 %+v（%v），要 ErrDiverged 且不替換", out.res, out.err)
	}
	if out.res.Divergence == nil || out.res.Divergence.RemoteSeq != 2 || out.res.Divergence.LocalTxCount != liveCount(t, phoneStore) {
		t.Errorf("分歧資訊 %+v，要記錄遠端 seq 2 與本機交易筆數 %d", out.res.Divergence, liveCount(t, phoneStore))
	}
	st, err := phoneCoord.State()
	if err != nil || st.Status != kuramaisync.StatusDiverged || st.Divergence == nil {
		t.Fatalf("分歧狀態 %+v（%v），要 StatusDiverged", st, err)
	}
	rows, err := phoneStore.Search(bg, "本機晚餐", NoLimit)
	if err != nil || len(rows) != 1 {
		t.Fatalf("剛提交的本機交易遺失：rows=%d err=%v", len(rows), err)
	}

	armMu.Lock()
	armBlock = false
	armMu.Unlock()
	if _, err := phoneCoord.ResolveDivergence(bg, kuramaisync.ResolveUseRemote); err != nil {
		t.Fatalf("手動改用雲端失敗：%v", err)
	}
	rows, err = phoneStore.Search(bg, "遠端午餐", NoLimit)
	if err != nil || len(rows) != 1 {
		t.Fatalf("改用雲端後找不到遠端交易：rows=%d err=%v", len(rows), err)
	}
}
