package probe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sqlite"
)

type Status int

const (
	Idle Status = iota
	Running
	Passed
	Failed
	Look
)

type Result struct {
	Status Status
	Detail string
}

func (r Result) Text() string {
	switch r.Status {
	case Running:
		return "執行中"
	case Passed:
		return "通過：" + r.Detail
	case Failed:
		return "失敗：" + r.Detail
	case Look:
		return "請目視確認：" + r.Detail
	}
	return r.Detail
}

func Pass(format string, args ...any) Result {
	return Result{Status: Passed, Detail: fmt.Sprintf(format, args...)}
}

func Fail(format string, args ...any) Result {
	return Result{Status: Failed, Detail: fmt.Sprintf(format, args...)}
}

func Failure(step string, err error) Result { return Fail("%s：%v", step, err) }

func Ask(format string, args ...any) Result {
	return Result{Status: Look, Detail: fmt.Sprintf(format, args...)}
}

func SQLite(ctx context.Context, dir string) Result {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Failure("建立資料目錄", err)
	}
	tmp, err := os.MkdirTemp(dir, "probe-sqlite-*")
	if err != nil {
		return Failure("建立測試目錄", err)
	}
	r := sqliteSteps(ctx, filepath.Join(tmp, "probe.db"))
	if err := os.RemoveAll(tmp); err != nil && r.Status == Passed {
		return Failure("刪除測試目錄", err)
	}
	return r
}

func sqliteSteps(ctx context.Context, path string) Result {
	d := seed.DefaultSettings()
	defaults := rules.Settings{Categories: d.Categories, Subcategories: d.Subcategories, Tags: d.Tags}
	store, err := ledger.Open(ctx, path, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		return Failure("建庫", err)
	}
	settings, err := store.Settings(ctx)
	if err != nil {
		return closeWith(store.Close, Failure("讀取", err))
	}
	if err := store.Close(); err != nil {
		return Failure("關閉", err)
	}
	const want = "kuramai-probe"
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		return Failure("開啟寫入連線", err)
	}
	if _, err := db.Execute(ctx, "CREATE TABLE probe_rows (value TEXT NOT NULL)"); err != nil {
		return closeWith(db.Close, Failure("建表", err))
	}
	if _, err := db.Execute(ctx, "INSERT INTO probe_rows VALUES (?)", want); err != nil {
		return closeWith(db.Close, Failure("寫入", err))
	}
	if size := walSize(path); size == 0 {
		return closeWith(db.Close, Fail("寫入後 -wal 是空的，沒有走 WAL"))
	}
	store, err = ledger.Open(ctx, path, ledger.OpenOptions{})
	if err != nil {
		return closeWith(db.Close, Failure("開啟第二個連線", err))
	}
	_, version, err := store.SnapshotBytes(ctx)
	if err != nil {
		return closeWith(db.Close, closeWith(store.Close, Failure("WAL checkpoint", err)))
	}
	if size := walSize(path); size != 0 {
		return closeWith(db.Close, closeWith(store.Close, Fail("WAL checkpoint 後 -wal 還有 %d bytes", size)))
	}
	if err := store.Close(); err != nil {
		return closeWith(db.Close, Failure("關閉", err))
	}
	if err := db.Close(); err != nil {
		return Failure("關閉寫入連線", err)
	}
	db, err = sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true})
	if err != nil {
		return Failure("重開讀取", err)
	}
	rows, err := db.Query(ctx, "SELECT value FROM probe_rows")
	if err != nil {
		return closeWith(db.Close, Failure("重開後讀取", err))
	}
	if err := db.Close(); err != nil {
		return Failure("關閉讀取連線", err)
	}
	if len(rows.Values) != 1 || rows.Values[0][0] != want {
		return Fail("重開後讀到 %v，寫入的是 %q", rows.Values, want)
	}
	return Pass("%d 個子類別，ledger_version %d，重開後讀回寫入的資料", len(settings.Subcategories), version)
}

func walSize(path string) int64 {
	info, err := os.Stat(path + "-wal")
	if err != nil {
		return 0
	}
	return info.Size()
}

func closeWith(close func() error, r Result) Result {
	if err := close(); err != nil {
		r.Detail += "；關閉：" + err.Error()
	}
	return r
}

type SecretStore interface {
	Set(key string, value []byte) error
	Get(key string) ([]byte, error)
	Delete(key string) error
}

func Secrets(store SecretStore) Result {
	secretKey := fmt.Sprintf("probe-%d", time.Now().UnixNano())
	want := []byte("kuramai-probe")
	err := store.Set(secretKey, want)
	if errors.Is(err, errors.ErrUnsupported) {
		return Fail("回傳 ErrUnsupported：需要在 iosnative 補 Swift Keychain wrapper，不得退回明文")
	}
	if err != nil {
		return Failure("寫入", err)
	}
	deleted := false
	defer func() {
		if !deleted {
			_ = store.Delete(secretKey)
		}
	}()
	got, err := store.Get(secretKey)
	if err != nil {
		return Failure("讀取", err)
	}
	if string(got) != string(want) {
		return Fail("讀回 %q，寫入的是 %q", got, want)
	}
	if err := store.Delete(secretKey); err != nil {
		return Failure("刪除", err)
	}
	deleted = true
	if _, err := store.Get(secretKey); !errors.Is(err, mygo.ErrSecretNotFound) {
		return Fail("刪除後讀取應回傳 ErrSecretNotFound，收到 %v", err)
	}
	return Pass("寫入、讀回、刪除都正常")
}

type TextClipboard interface {
	WriteText(text string)
	ReadText() string
	Clear()
}

func Clipboard(cb TextClipboard) Result {
	const want = "kuramai-probe"
	cb.WriteText(want)
	if got := cb.ReadText(); got != want {
		return Fail("寫入後讀回 %q，寫入的是 %q", got, want)
	}
	cb.Clear()
	if got := cb.ReadText(); got != "" {
		return Fail("Clear 後還讀得到 %q", got)
	}
	return Pass("寫入、讀回、清空都正常")
}

type BackupFlag interface {
	ExcludeFromBackup(path string) error
	IsExcludedFromBackup(path string) (bool, error)
}

func Backup(flag BackupFlag, dir string) Result {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Failure("建立資料目錄", err)
	}
	f, err := os.CreateTemp(dir, "probe-backup-*")
	if err != nil {
		return Failure("建立測試檔", err)
	}
	path := f.Name()
	defer func() { _ = os.Remove(path) }()
	if err := f.Close(); err != nil {
		return Failure("關閉測試檔", err)
	}
	if excluded, err := flag.IsExcludedFromBackup(path); err != nil {
		return Failure("設定前讀取", err)
	} else if excluded {
		return Fail("新檔案在設定前就已排除備份，無法確認設定有效")
	}
	if err := flag.ExcludeFromBackup(path); err != nil {
		return Failure("ExcludeFromBackup", err)
	}
	excluded, err := flag.IsExcludedFromBackup(path)
	if err != nil {
		return Failure("設定後讀取", err)
	}
	if !excluded {
		return Fail("ExcludeFromBackup 沒有回傳錯誤，但讀回 isExcludedFromBackup 是 false")
	}
	return Pass("設定後讀回 isExcludedFromBackup 是 true")
}
