package ledger

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

var bg = context.Background()

func openAt(t *testing.T, path string, opts OpenOptions) *Store {
	t.Helper()
	s, err := Open(bg, path, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestOpeningAnEmptyDatabaseWritesTheDefaultsWithoutABump(t *testing.T) {
	t.Parallel()
	defaults := rules.DefaultSettings()
	s := openAt(t, filepath.Join(t.TempDir(), "test.db"), OpenOptions{Defaults: &defaults})
	got, err := s.Settings(bg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, defaults) {
		t.Errorf("預設設定讀回 %+v，要 %+v", got, defaults)
	}
	if v, err := s.LedgerVersion(bg); err != nil || v != 0 {
		t.Errorf("ledger_version 是 %d（%v），要 0", v, err)
	}
	if v, err := s.UserVersion(bg); err != nil || v != 1 {
		t.Errorf("user_version 是 %d（%v），要 1", v, err)
	}
}

func TestReopeningKeepsTheLedgerAndSkipsTheDefaults(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(bg, path, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	defaults := rules.DefaultSettings()
	got, err := openAt(t, path, OpenOptions{Defaults: &defaults}).Settings(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Categories) != 0 {
		t.Errorf("重開已建好的帳本又寫入了 %d 個預設主類別", len(got.Categories))
	}
}

func TestTheConnectionUsesForeignKeysBusyTimeoutAndWAL(t *testing.T) {
	t.Parallel()
	s := openAt(t, filepath.Join(t.TempDir(), "test.db"), OpenOptions{})
	want := map[string]any{"PRAGMA foreign_keys": int64(1), "PRAGMA busy_timeout": int64(5000), "PRAGMA journal_mode": "wal"}
	for pragma, value := range want {
		got, err := scalar(bg, s.db, pragma)
		if err != nil || got != value {
			t.Errorf("%s 是 %v（%v），要 %v", pragma, got, err, value)
		}
	}
}

func TestANewerUserVersionIsRefused(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sqlite.Open(bg, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(bg, "PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(bg, path, OpenOptions{}); !errors.Is(err, view.ErrUnsupportedUserVersion) {
		t.Fatalf("開啟 user_version 2 的帳本得到 %v，要 ErrUnsupportedUserVersion", err)
	}
}
