package ledger

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

func TestASnapshotHoldsEveryCommitWithItsVersion(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func TestVerifyAndSwapPreparesTheReopenedConnection(t *testing.T) {
	t.Parallel()
	remote, _ := newStore(t)
	if _, err := remote.db.Execute(bg, "PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	raw, _, err := remote.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	local, path := newStore(t)
	backup, gotVer, err := local.VerifyAndSwap(bg, raw, 2, nil)
	if !errors.Is(err, view.ErrUnsupportedUserVersion) {
		t.Fatalf("重開 user_version 2 的快照得到 %v，要 ErrUnsupportedUserVersion", err)
	}
	if backup == "" || gotVer != 0 {
		t.Errorf("重開失敗得到 backup=%q version=%d，要非空與 0", backup, gotVer)
	}
	assertSwapBackupPath(t, path, backup)
	if _, err := local.LedgerVersion(bg); !errors.Is(err, sqlite.ErrClosed) {
		t.Errorf("重開失敗後讀取版本得到 %v，要 sqlite.ErrClosed", err)
	}
}

func remoteSnapshot(t *testing.T) ([]byte, int64) {
	t.Helper()
	remote, _ := newStore(t)
	mustCommit(t, remote, at(1), rules.Rates{}, spend("remote", "2026-11-02", "cash", 100*k, at(1)))
	raw, ver, err := remote.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	return raw, ver
}

func mustSwapSnapshot(t *testing.T, s *Store, raw []byte) (string, int64) {
	t.Helper()
	backup, ver, err := s.VerifyAndSwap(bg, raw, userVersion, nil)
	if err != nil {
		t.Fatal(err)
	}
	return backup, ver
}

func assertSwapBackupPath(t *testing.T, dbPath, backup string) {
	t.Helper()
	if !strings.HasPrefix(backup, dbPath+".swap.") || !strings.HasSuffix(backup, ".bak") {
		t.Fatalf("備份檔名 %q 不符合 %s.swap.<timestamp>.bak", backup, dbPath)
	}
}

func assertSwapBackups(t *testing.T, dbPath string, want []string) {
	t.Helper()
	got, err := filepath.Glob(dbPath + ".swap.*.bak")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	expected := slices.Clone(want)
	slices.Sort(expected)
	if !slices.Equal(got, expected) {
		t.Fatalf("輪轉後留下的 swap 備份是 %v，要 %v", got, expected)
	}
}

func TestSwappingInASnapshotBacksUpTheOldLedgerAndKeepsWriting(t *testing.T) {
	t.Parallel()
	raw, _ := remoteSnapshot(t)
	local, path := newStore(t)
	mustCommit(t, local, at(1), rules.Rates{}, spend("local-1", "2026-11-02", "cash", k, at(1)), spend("local-2", "2026-11-02", "cash", k, at(1)))
	backup, newVersion := mustSwapSnapshot(t, local, raw)
	assertSwapBackupPath(t, path, backup)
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
	t.Parallel()
	raw, remoteVer := remoteSnapshot(t)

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

func TestVerifyAndSwapRotatesSwapBackupsAndPreservesImportBackups(t *testing.T) {
	t.Parallel()
	raw, _ := remoteSnapshot(t)
	local, path := newStore(t)
	dir := filepath.Dir(path)
	nonExactSwap := path + ".swap.20260101T000000Z.bak"
	swapNamedDir := path + ".swap.20260101T000000.000000000Z.bak"
	if err := os.Mkdir(swapNamedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	preserved := map[string]string{
		path + ".import.20260101T000000.000000000Z.bak":                    "import-backup",
		filepath.Join(dir, "other.db.swap.20260101T000000.000000000Z.bak"): "other-db-swap",
		path + ".20260101T000000.000000000Z.bak":                           "legacy-backup",
		nonExactSwap:                                                       "non-exact-swap",
	}
	for p, body := range preserved {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var backups []string
	for range 5 {
		backup, _ := mustSwapSnapshot(t, local, raw)
		assertSwapBackupPath(t, path, backup)
		backups = append(backups, backup)
	}

	assertSwapBackups(t, path, append(slices.Clone(backups[2:]), nonExactSwap, swapNamedDir))
	for _, old := range backups[:2] {
		if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("舊備份 %q 應該已刪除，stat err=%v", old, err)
		}
	}
	if info, err := os.Stat(swapNamedDir); err != nil || !info.IsDir() {
		t.Errorf("同名目錄 %q 不應被輪轉刪除：err=%v", swapNamedDir, err)
	}
	for p, wantBody := range preserved {
		gotBody, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("不應刪除的檔案 %q 讀不到：%v", p, err)
			continue
		}
		if string(gotBody) != wantBody {
			t.Errorf("檔案 %q 內容變成 %q，要 %q", p, gotBody, wantBody)
		}
	}
}

func TestVerifyAndSwapPreservesNewBackupWhenClockRollsBack(t *testing.T) {
	t.Parallel()
	raw, _ := remoteSnapshot(t)
	local, path := newStore(t)
	mustCommit(t, local, at(1), rules.Rates{}, spend("local-only", "2026-11-02", "cash", k, at(1)), spend("local-two", "2026-11-02", "cash", k, at(1)))

	future := []string{
		path + ".swap.20990101T000001.000000000Z.bak",
		path + ".swap.20990101T000002.000000000Z.bak",
		path + ".swap.20990101T000003.000000000Z.bak",
	}
	for _, p := range future {
		if err := os.WriteFile(p, []byte("future"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	backup, _ := mustSwapSnapshot(t, local, raw)
	assertSwapBackupPath(t, path, backup)

	oldBytes, err := os.ReadFile(backup)
	if err != nil {
		t.Fatalf("時間回撥時剛建立的備份 %q 被誤刪：%v", backup, err)
	}
	if _, n, err := local.InspectBytes(bg, oldBytes, userVersion); err != nil || n != 6 {
		t.Errorf("剛建立的備份有 %d 筆交易（%v），要本機原本的 6 筆", n, err)
	}
	if _, err := os.Stat(future[0]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("最舊的既有備份 %q 應該已刪除，stat err=%v", future[0], err)
	}
	assertSwapBackups(t, path, []string{future[1], future[2], backup})
}

func TestVerifyAndSwapSucceedsWhenSwapBackupRemovalFails(t *testing.T) {
	t.Parallel()
	raw, wantVer := remoteSnapshot(t)
	local, _ := newStore(t)
	var backups []string
	for range 3 {
		b, _ := mustSwapSnapshot(t, local, raw)
		backups = append(backups, b)
	}

	locked, err := os.Open(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = locked.Close() })

	for range 2 {
		b, gotVer, err := local.VerifyAndSwap(bg, raw, userVersion, nil)
		if err != nil {
			t.Fatalf("輪轉刪檔失敗時 VerifyAndSwap 不得失敗：%v", err)
		}
		if gotVer != wantVer {
			t.Errorf("換過後回傳版本 %d，要 %d", gotVer, wantVer)
		}
		backups = append(backups, b)
	}

	if _, err := os.Stat(backups[1]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("第 2 舊的備份 %q 應該仍被輪轉刪除，stat err=%v", backups[1], err)
	}
	for _, kept := range backups[2:] {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("最新 3 份備份 %q 應該保留：%v", kept, err)
		}
	}
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(backups[0]); err != nil {
			t.Errorf("Windows 上鎖定的最舊備份 %q 預期刪檔失敗而保留：%v", backups[0], err)
		}
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		roDir := t.TempDir()
		roDB := filepath.Join(roDir, "ro.db")
		for _, stamp := range []string{
			"20260101T000001.000000000Z",
			"20260101T000002.000000000Z",
			"20260101T000003.000000000Z",
			"20260101T000004.000000000Z",
		} {
			if err := os.WriteFile(roDB+".swap."+stamp+".bak", []byte("bak"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chmod(roDir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })
		rotateSwapBackups(roDB)
		if _, err := os.Stat(roDB + ".swap.20260101T000001.000000000Z.bak"); err != nil {
			t.Errorf("唯讀目錄下刪檔失敗預期保留檔案：%v", err)
		}
	}
}
