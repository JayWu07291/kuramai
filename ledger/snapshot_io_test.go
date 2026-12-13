package ledger

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

func TestASnapshotHoldsEveryCommitWithItsVersion(t *testing.T) {
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{}, spend("a", "2026-11-02", "cash", 100*k, at(1)))
	raw, version, err := s.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	if version != 2 {
		t.Errorf("快照版本 %d，要 2", version)
	}
	uv, n, err := s.InspectBytes(bg, raw, userVersion)
	if err != nil || uv != 1 || n != 5 {
		t.Errorf("檢查快照得到 user_version %d、%d 筆交易（%v），要 1 和 5 筆", uv, n, err)
	}
}

func TestInspectingBrokenBytesLeavesTheLocalLedgerAlone(t *testing.T) {
	s, path := newStore(t)
	before, _ := os.ReadFile(path)
	if _, _, err := s.InspectBytes(bg, []byte("not a database at all, just text padding to a page"), userVersion); err == nil {
		t.Fatal("壞掉的快照沒有錯誤")
	}
	if n, _ := s.LiveTxCount(bg); n != 4 {
		t.Errorf("本機剩 %d 筆交易，要 4 筆", n)
	}
	after, _ := os.ReadFile(path)
	if len(after) != len(before) {
		t.Errorf("本機 .db 從 %d 位元組變成 %d", len(before), len(after))
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "inspect-*")); len(left) != 0 {
		t.Errorf("留下暫存檔 %v", left)
	}
}

func newerSnapshot(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "newer.db")
	db, err := sqlite.Open(bg, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"CREATE TABLE x (id INTEGER)", "PRAGMA user_version = 2"} {
		if _, err := db.Execute(bg, sql); err != nil {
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

func TestANewerSnapshotIsReportedWithItsUserVersion(t *testing.T) {
	s, _ := newStore(t)
	uv, _, err := s.InspectBytes(bg, newerSnapshot(t), userVersion)
	if uv != 2 || !errors.Is(err, view.ErrUnsupportedUserVersion) {
		t.Errorf("檢查 user_version 2 的快照得到 %d、%v，要 2 和 ErrUnsupportedUserVersion", uv, err)
	}
	if _, _, err := s.VerifyAndSwap(bg, newerSnapshot(t), userVersion, nil); !errors.Is(err, view.ErrUnsupportedUserVersion) {
		t.Errorf("換成 user_version 2 的快照得到 %v，要 ErrUnsupportedUserVersion", err)
	}
	if n, _ := s.LiveTxCount(bg); n != 4 {
		t.Errorf("拒絕後本機剩 %d 筆交易，要 4 筆", n)
	}
}

func TestSwappingInASnapshotBacksUpTheOldLedgerAndKeepsWriting(t *testing.T) {
	remote, _ := newStore(t)
	mustCommit(t, remote, at(1), rules.Rates{}, spend("remote", "2026-11-02", "cash", 100*k, at(1)))
	raw, _, err := remote.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	local, _ := newStore(t)
	mustCommit(t, local, at(1), rules.Rates{}, spend("local-1", "2026-11-02", "cash", k, at(1)), spend("local-2", "2026-11-02", "cash", k, at(1)))
	backup, newVersion, err := local.VerifyAndSwap(bg, raw, userVersion, nil)
	if err != nil {
		t.Fatal(err)
	}
	if newVersion != 2 {
		t.Errorf("換過後回傳版本 %d，要 2", newVersion)
	}
	if n, _ := local.LiveTxCount(bg); n != 5 {
		t.Errorf("換過後有 %d 筆交易，要雲端的 5 筆", n)
	}
	old, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if _, n, err := local.InspectBytes(bg, old, userVersion); err != nil || n != 6 {
		t.Errorf("備份有 %d 筆交易（%v），要本機原本的 6 筆", n, err)
	}
	r := mustCommit(t, local, at(2), rules.Rates{}, spend("after", "2026-11-03", "cash", k, at(2)))
	if r.LedgerVersion != 3 {
		t.Errorf("換過後再寫入的版本 %d，要 3", r.LedgerVersion)
	}
}

func TestVerifyAndSwapRejectsMismatchedExpectedVersionAndKeepsLocalCommit(t *testing.T) {
	remote, _ := newStore(t)
	mustCommit(t, remote, at(1), rules.Rates{}, spend("remote", "2026-11-02", "cash", 100*k, at(1)))
	raw, remoteVer, err := remote.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}

	local, path := newStore(t)
	baseVer, err := local.LedgerVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	mustCommit(t, local, at(2), rules.Rates{}, spend("local-new", "2026-11-03", "cash", 50*k, at(2)))

	backup, gotVer, err := local.VerifyAndSwap(bg, raw, userVersion, &baseVer)
	if !errors.Is(err, view.ErrVersionConflict) {
		t.Fatalf("版本不一致時得到 %v，要 ErrVersionConflict", err)
	}
	if backup != "" || gotVer != 0 {
		t.Errorf("版本不一致時不該備份或回傳版本：backup=%q version=%d", backup, gotVer)
	}
	if n, _ := local.LiveTxCount(bg); n != 5 {
		t.Errorf("拒絕替換後本機剩 %d 筆交易，要保留剛寫入的 5 筆", n)
	}
	if baks, _ := filepath.Glob(path + ".*.bak"); len(baks) != 0 {
		t.Errorf("拒絕替換後產生多餘備份：%v", baks)
	}

	curVer, err := local.LedgerVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	backup, newVer, err := local.VerifyAndSwap(bg, raw, userVersion, &curVer)
	if err != nil {
		t.Fatalf("帶正確預期版本替換失敗：%v", err)
	}
	if backup == "" || newVer != remoteVer {
		t.Errorf("替換得到 backup=%q version=%d，要非空與 %d", backup, newVer, remoteVer)
	}
}
