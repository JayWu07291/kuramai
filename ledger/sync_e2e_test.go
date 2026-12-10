package ledger

import (
	"crypto/rand"
	"errors"
	"path/filepath"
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
	if err := d.coord.RestoreSnapshot(bg, 2, ""); err == nil {
		t.Error("還原損毀快照沒有錯誤")
	}
	if err := d.coord.RestoreSnapshot(bg, 3, ""); !errors.Is(err, kuramaisync.ErrUnsupportedUserVersion) {
		t.Errorf("還原 user_version 2 快照得到 %v，要 ErrUnsupportedUserVersion", err)
	}
	if got := liveCount(t, s); got != before {
		t.Errorf("本機交易從 %d 筆變成 %d 筆", before, got)
	}
	if n := len(srv.Keys()); n != 3 {
		t.Errorf("雲端有 %d 份快照，要 3 份", n)
	}
}
