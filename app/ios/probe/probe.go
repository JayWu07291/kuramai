package probe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
	"github.com/egoist/mygo"
)

type Result struct {
	OK     bool
	Detail string
}

func pass(format string, args ...any) Result {
	return Result{OK: true, Detail: fmt.Sprintf(format, args...)}
}

func fail(step string, err error) Result { return Result{Detail: step + "：" + err.Error()} }

func closeWith(store *ledger.Store, r Result) Result {
	if err := store.Close(); err != nil {
		r.Detail += "；關閉：" + err.Error()
	}
	return r
}

func SQLite(ctx context.Context, dir string) Result {
	path := filepath.Join(dir, "probe.db")
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fail("清掉上次的檔案", err)
		}
	}
	d := seed.DefaultSettings()
	defaults := rules.Settings{Categories: d.Categories, Subcategories: d.Subcategories, Tags: d.Tags}
	store, err := ledger.Open(ctx, path, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		return fail("建庫", err)
	}
	settings, err := store.Settings(ctx)
	if err != nil {
		return closeWith(store, fail("讀取", err))
	}
	_, version, err := store.SnapshotBytes(ctx)
	if err != nil {
		return closeWith(store, fail("WAL checkpoint", err))
	}
	if info, err := os.Stat(path + "-wal"); err == nil && info.Size() != 0 {
		return closeWith(store, Result{Detail: fmt.Sprintf("WAL checkpoint：-wal 還有 %d bytes", info.Size())})
	}
	if err := store.Close(); err != nil {
		return fail("關閉", err)
	}
	store, err = ledger.Open(ctx, path, ledger.OpenOptions{})
	if err != nil {
		return fail("重開", err)
	}
	again, err := store.LedgerVersion(ctx)
	if err != nil {
		return closeWith(store, fail("重開後讀取", err))
	}
	if again != version {
		return closeWith(store, Result{Detail: fmt.Sprintf("重開後 ledger_version 是 %d，關閉前是 %d", again, version)})
	}
	if err := store.Close(); err != nil {
		return fail("關閉", err)
	}
	return pass("%d 個子類別，ledger_version %d", len(settings.Subcategories), version)
}

type SecretStore interface {
	Set(key string, value []byte) error
	Get(key string) ([]byte, error)
	Delete(key string) error
}

const secretKey = "probe"

func Secrets(store SecretStore) Result {
	want := []byte("kuramai-probe")
	err := store.Set(secretKey, want)
	if errors.Is(err, errors.ErrUnsupported) {
		return Result{Detail: "回傳 ErrUnsupported：需要在 iosnative 補 Swift Keychain wrapper，不得退回明文"}
	}
	if err != nil {
		return fail("寫入", err)
	}
	got, err := store.Get(secretKey)
	if err != nil {
		return fail("讀取", err)
	}
	if string(got) != string(want) {
		return Result{Detail: fmt.Sprintf("讀回 %q，寫入的是 %q", got, want)}
	}
	if err := store.Delete(secretKey); err != nil {
		return fail("刪除", err)
	}
	if _, err := store.Get(secretKey); !errors.Is(err, mygo.ErrSecretNotFound) {
		return Result{Detail: fmt.Sprintf("刪除後讀取應回傳 ErrSecretNotFound，收到 %v", err)}
	}
	return pass("寫入、讀回、刪除都正常")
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
		return Result{Detail: fmt.Sprintf("寫入後讀回 %q，寫入的是 %q", got, want)}
	}
	cb.Clear()
	if got := cb.ReadText(); got != "" {
		return Result{Detail: fmt.Sprintf("Clear 後還讀得到 %q", got)}
	}
	return pass("寫入、讀回、清空都正常")
}
