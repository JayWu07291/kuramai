package ledger

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/egoist/mygo/plugins/sqlite"
)

const checkpointAttempts = 3

func (s *Store) SnapshotBytes(ctx context.Context) ([]byte, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	db, err := s.conn()
	if err != nil {
		return nil, 0, err
	}
	if err := checkpoint(ctx, db); err != nil {
		return nil, 0, err
	}
	v, err := scalar(ctx, db, "SELECT ledger_version FROM ledger_meta WHERE id = 1")
	if err != nil {
		return nil, 0, err
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return nil, 0, err
	}
	return raw, integer(v), nil
}

func checkpoint(ctx context.Context, db *sqlite.DB) error {
	for attempt := 1; ; attempt++ {
		rows, err := db.Query(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
		if err != nil {
			return err
		}
		if len(rows.Values) != 1 || len(rows.Values[0]) != 3 {
			return fmt.Errorf("wal_checkpoint 回傳 %v", rows.Values)
		}
		busy, log, done := integer(rows.Values[0][0]), integer(rows.Values[0][1]), integer(rows.Values[0][2])
		if busy == 0 && log == done {
			return nil
		}
		if attempt == checkpointAttempts {
			return fmt.Errorf("wal_checkpoint 沒有寫完：busy=%d、log=%d、checkpointed=%d", busy, log, done)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *Store) InspectBytes(ctx context.Context, rawDB []byte, maxUserVersion int) (int, int, error) {
	tmp, err := writeTemp(filepath.Dir(s.path), "inspect-*.db", rawDB)
	if err != nil {
		return 0, 0, err
	}
	defer removeDB(tmp)
	return inspectFile(ctx, tmp, maxUserVersion)
}

func writeTemp(dir, pattern string, raw []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	_, werr := f.Write(raw)
	if err := errors.Join(werr, f.Close()); err != nil {
		removeDB(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func removeDB(path string) {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Remove(p)
	}
}

func inspectFile(ctx context.Context, path string, maxUserVersion int) (userVersion int, txCount int, err error) {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true})
	if err != nil {
		return 0, 0, fmt.Errorf("開啟快照：%w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	check, err := scalar(ctx, db, "PRAGMA integrity_check")
	if err != nil {
		return 0, 0, fmt.Errorf("快照完整性檢查：%w", err)
	}
	if text(check) != "ok" {
		return 0, 0, fmt.Errorf("快照完整性檢查沒有通過：%v", check)
	}
	uv, err := scalar(ctx, db, "PRAGMA user_version")
	if err != nil {
		return 0, 0, err
	}
	userVersion = int(integer(uv))
	if userVersion > maxUserVersion {
		return userVersion, 0, fmt.Errorf("快照的 user_version 是 %d，最多只認得 %d：%w", userVersion, maxUserVersion, view.ErrUnsupportedUserVersion)
	}
	if userVersion < 1 {
		return userVersion, 0, fmt.Errorf("快照的 user_version 是 %d，不是 Kuramai 帳本", userVersion)
	}
	n, err := scalar(ctx, db, "SELECT COUNT(*) FROM transactions WHERE deleted_at IS NULL")
	if err != nil {
		return userVersion, 0, err
	}
	return userVersion, int(integer(n)), nil
}

func (s *Store) VerifyAndSwap(ctx context.Context, rawDB []byte, maxUserVersion int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	db, err := s.conn()
	if err != nil {
		return "", err
	}
	tmp, err := writeTemp(filepath.Dir(s.path), "swap-*.db", rawDB)
	if err != nil {
		return "", err
	}
	defer removeDB(tmp)
	if _, _, err := inspectFile(ctx, tmp, maxUserVersion); err != nil {
		return "", err
	}
	_ = os.Remove(tmp + "-wal")
	_ = os.Remove(tmp + "-shm")
	if err := checkpoint(ctx, db); err != nil {
		return "", err
	}
	if err := db.Close(); err != nil {
		return "", err
	}
	s.db = nil
	for _, p := range []string{s.path + "-wal", s.path + "-shm"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", s.reopen(ctx, err)
		}
	}
	backup := fmt.Sprintf("%s.%s.bak", s.path, time.Now().UTC().Format("20060102T150405.000000000Z"))
	old, err := os.ReadFile(s.path)
	if err != nil {
		return "", s.reopen(ctx, err)
	}
	if err := os.WriteFile(backup, old, 0o600); err != nil {
		return "", s.reopen(ctx, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return "", s.reopen(ctx, err)
	}
	if err := s.reopen(ctx, nil); err != nil {
		return backup, err
	}
	return backup, nil
}

func (s *Store) reopen(ctx context.Context, cause error) error {
	db, err := openConn(ctx, s.path)
	if err != nil {
		return errors.Join(cause, err)
	}
	s.db = db
	return cause
}
