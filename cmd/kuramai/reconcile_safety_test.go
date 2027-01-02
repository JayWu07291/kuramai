package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/reconcile"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

const bundlePassphrase = "備份用的長密碼"

func (h *cliHarness) reconcileStore(t *testing.T) *reconcile.Store {
	t.Helper()
	s, err := reconcile.OpenStore(h.dir, reconcile.EnvTest)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (h *writeHarness) decryptedSnapshot(t *testing.T) []byte {
	t.Helper()
	creds, keys := h.loadCreds(t), h.srv.Keys()
	if len(keys) == 0 {
		t.Fatal("雲端沒有快照")
	}
	obj, _ := h.srv.Get(keys[len(keys)-1])
	raw, _, err := kuramaisync.OpenSnapshot(obj.Body, map[string][]byte{creds.KeyID: creds.Key})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestADraftChangedDuringTheRateLookupIsNeverCommitted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		change func(t *testing.T, h *writeHarness, drafts *reconcile.Store, s cliproto.ReconcileSessionResult) error
		code   cliproto.Code
	}{
		"放棄": {func(_ *testing.T, _ *writeHarness, drafts *reconcile.Store, _ cliproto.ReconcileSessionResult) error {
			return drafts.AbortSession("bank")
		}, "NOT_FOUND"},
		"改成忽略": {func(t *testing.T, h *writeHarness, drafts *reconcile.Store, s cliproto.ReconcileSessionResult) error {
			store := openTestStore(t, filepath.Join(h.dir, "test.db"))
			defer func() { _ = store.Close() }()
			l, err := readAccountLedger(ctx, store, "bank")
			if err != nil {
				return err
			}
			_, err = drafts.ResolveItem(l.LedgerState, "line-001", reconcile.ResolutionInput{Action: reconcile.ActionIgnore, ExpectedSessionID: s.SessionID, ExpectedRevisionID: s.RevisionID})
			return err
		}, "SESSION_CONFLICT"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newReconcileHarness(t)
			s := h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-10", Description: "JR", AmountMilli: -430000, OrigCurrency: "JPY", OrigAmountMilli: new(int64(-2000000))}))
			r := backfillLunch("line-001", "")
			r.NewTx.UseOriginalCurrency = true
			s = h.resolve(t, s, r)
			version, count, fetched := h.storedVersion(t), liveTxCount(t, h.cliHarness), 0
			h.rates = rateFunc(func() (rules.Rate, error) {
				fetched++
				if err := tc.change(t, h, h.reconcileStore(t), s); err != nil {
					t.Error(err)
				}
				return fixedRate()
			})
			_, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
			h.wantCommandError(t, err, tc.code, 1)
			if fetched != 1 || h.storedVersion(t) != version || liveTxCount(t, h.cliHarness) != count {
				t.Errorf("查了 %d 次匯率，帳本版本 %d → %d，交易 %d → %d 筆", fetched, version, h.storedVersion(t), count, liveTxCount(t, h.cliHarness))
			}
			if history, err := h.reconcileStore(t).History("bank"); err != nil || len(history.Entries) != 0 {
				t.Errorf("對帳歷史 = %+v（%v）", history, err)
			}
		})
	}
}

func (h *cliHarness) runBackup(stdin func([]byte) (int, error), args ...string) (int, string, string) {
	h.stdin = readerFunc(stdin)
	return h.run(append([]string{"backup", "--env", "test", "--json"}, args...)...)
}

func passphraseAfter(prepare func() error) func([]byte) (int, error) {
	in := strings.NewReader(bundlePassphrase)
	return func(p []byte) (int, error) {
		if prepare != nil {
			if err := prepare(); err != nil {
				return 0, err
			}
			prepare = nil
		}
		return in.Read(p)
	}
}

func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out
}

func TestBackupRefusesUnsafeTargetsBeforeWriting(t *testing.T) {
	t.Parallel()
	h := newReconcileHarness(t)
	h.saveProfile(t, pdfProfile())
	if _, err := h.client(t).ReconcilePasswordSet(context.Background(), cliproto.PasswordSetRequest{ProfileID: "sample-pdf", AccountID: "bank", Password: pdfFixturePassword}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"prod.db", "prod.creds"} {
		if err := os.WriteFile(filepath.Join(h.dir, name), []byte("正式環境"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	managed := func(parts ...string) func(*testing.T, string) (string, string) {
		return func(_ *testing.T, dir string) (string, string) {
			return filepath.Join(dir, "b.db"), filepath.Join(append([]string{h.dir}, parts...)...)
		}
	}
	for name, tc := range map[string]struct {
		targets func(t *testing.T, dir string) (out, local string)
		code    cliproto.Code
	}{
		"--out 是指向另一個輸出檔的連結": {func(t *testing.T, dir string) (string, string) {
			local := filepath.Join(dir, "local.bundle")
			return symlink(t, local, filepath.Join(dir, "b.db")), local
		}, "UNSAFE_PATH"},
		"--include-local 是連結": {func(t *testing.T, dir string) (string, string) {
			return filepath.Join(dir, "b.db"), symlink(t, filepath.Join(h.dir, "prod.db"), filepath.Join(dir, "local.bundle"))
		}, "UNSAFE_PATH"},
		"經過資料夾連結的同一個檔案": {func(t *testing.T, dir string) (string, string) {
			return filepath.Join(dir, "same"), filepath.Join(symlink(t, dir, filepath.Join(t.TempDir(), "alias")), "same")
		}, "USAGE_ERROR"},
		"經過資料夾連結的資料目錄": {func(t *testing.T, dir string) (string, string) {
			return filepath.Join(symlink(t, h.dir, filepath.Join(t.TempDir(), "alias")), "new.db"), filepath.Join(dir, "local.bundle")
		}, "UNSAFE_PATH"},
		"正式環境的帳本":    {managed("prod.db"), "UNSAFE_PATH"},
		"正式環境的憑證":    {managed("prod.creds"), "UNSAFE_PATH"},
		"保存的密碼":      {managed("reconcile", "test", "passwords.sealed"), "UNSAFE_PATH"},
		"資料目錄的新檔案":   {managed("new.bundle"), "UNSAFE_PATH"},
		"--out 是資料夾": {func(_ *testing.T, dir string) (string, string) { return dir, filepath.Join(dir, "local.bundle") }, "UNSAFE_PATH"},
		"--out 的資料夾不存在": {func(_ *testing.T, dir string) (string, string) {
			return filepath.Join(dir, "missing", "b.db"), filepath.Join(dir, "local.bundle")
		}, "INTERNAL_ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			out, local := tc.targets(t, dir)
			outside, managed := namesIn(t, dir), h.localFiles(t)
			code, stdout, stderr := h.runBackup(func([]byte) (int, error) { return 0, errors.New("檢查路徑前讀了密碼") }, "--out", out, "--include-local", local, "--passphrase-stdin")
			if env := mustEnvelope(t, code, stdout, stderr); env.Error == nil || env.Error.Code != tc.code {
				t.Errorf("= %d %s，要 %s", code, stdout, tc.code)
			}
			if got := namesIn(t, dir); !slices.Equal(got, outside) {
				t.Errorf("被拒絕的備份留下 %v，原本是 %v", got, outside)
			}
			if got := h.localFiles(t); !reflect.DeepEqual(got, managed) {
				t.Error("被拒絕的備份改了資料目錄")
			}
		})
	}
	t.Run("只有 --out", func(t *testing.T) {
		_, err := h.client(t).Backup(context.Background(), filepath.Join(h.dir, "prod.db"))
		h.wantCommandError(t, err, "UNSAFE_PATH", 1)
	})
}

func symlink(t *testing.T, target, path string) string {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("這台電腦不能建立連結：%v", err)
	}
	return path
}

func TestBackupNeverFollowsAParentSwappedWhileReadingThePassphrase(t *testing.T) {
	t.Parallel()
	for _, swapped := range []string{"--out", "--include-local"} {
		t.Run(swapped, func(t *testing.T) {
			h := newReconcileHarness(t)
			prod := filepath.Join(h.dir, "prod.db")
			if err := os.WriteFile(prod, []byte("正式環境"), 0o600); err != nil {
				t.Fatal(err)
			}
			ext := t.TempDir()
			symlink(t, ext, filepath.Join(ext, "probe"))
			output, aside := filepath.Join(ext, "output"), filepath.Join(ext, "aside")
			if err := os.Mkdir(output, 0o700); err != nil {
				t.Fatal(err)
			}
			targets := map[string]string{"--out": filepath.Join(ext, "backup.db"), "--include-local": filepath.Join(ext, "local.bundle")}
			targets[swapped] = filepath.Join(output, "prod.db")
			before := h.localFiles(t)
			var refused error
			swap := passphraseAfter(func() error {
				err := os.Rename(output, aside)
				if err != nil && runtime.GOOS == "windows" {
					refused = err
					return nil
				}
				return errors.Join(err, os.Symlink(h.dir, output))
			})
			code, stdout, stderr := h.runBackup(swap, "--out", targets["--out"], "--include-local", targets["--include-local"], "--passphrase-stdin")
			if raw, err := os.ReadFile(prod); err != nil || string(raw) != "正式環境" {
				t.Errorf("prod.db 被改成 %d bytes（%v）", len(raw), err)
			}
			if refused != nil {
				t.Logf("Windows 不讓備份途中的資料夾被換掉：%v", refused)
				if code != exitOK || !slices.Equal(namesIn(t, output), []string{"prod.db"}) {
					t.Errorf("= %d %s，要輸出到原本的資料夾", code, stdout)
				}
				if after := h.localFiles(t); !reflect.DeepEqual(after, before) {
					t.Error("備份改了資料目錄")
				}
				return
			}
			if env := mustEnvelope(t, code, stdout, stderr); code != exitErr || env.Error == nil || env.Error.Code != cliproto.CodeUnsafePath {
				t.Errorf("= %d %s，要 UNSAFE_PATH", code, stdout)
			}
			if after := h.localFiles(t); !reflect.DeepEqual(after, before) {
				t.Error("被擋下的備份改了資料目錄")
			}
			if left := namesIn(t, aside); len(left) != 0 {
				t.Errorf("被移走的資料夾留下 %v", left)
			}
			if left := namesIn(t, ext); !slices.Equal(left, []string{"aside", "output", "probe"}) {
				t.Errorf("被擋下的備份留下 %v", left)
			}
		})
	}
}

func TestAPinnedBackupFolderIsCheckedAgainBeforePublishing(t *testing.T) {
	t.Parallel()
	ext, elsewhere := t.TempDir(), t.TempDir()
	symlink(t, ext, filepath.Join(ext, "probe"))
	output := filepath.Join(ext, "output")
	if err := errors.Join(os.Mkdir(output, 0o700), os.WriteFile(filepath.Join(elsewhere, "b.db"), []byte("原本"), 0o600)); err != nil {
		t.Fatal(err)
	}
	f, err := openBackupFile("--out", filepath.Join(output, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.stage([]byte("備份")); err != nil {
		t.Fatal(err)
	}
	err = os.Rename(output, filepath.Join(ext, "aside"))
	if err != nil && runtime.GOOS == "windows" {
		t.Logf("Windows 不讓備份途中的資料夾被換掉：%v", err)
		err := f.publish()
		closeBackupFiles([]*backupFile{f})
		if err != nil {
			t.Fatal(err)
		}
		for path, want := range map[string]string{filepath.Join(output, "b.db"): "備份", filepath.Join(elsewhere, "b.db"): "原本"} {
			if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
				t.Errorf("%s = %q（%v），要 %q", path, raw, err, want)
			}
		}
		return
	}
	if err := errors.Join(err, os.Symlink(elsewhere, output)); err != nil {
		t.Fatal(err)
	}
	if err := f.publish(); err == nil || protoError(err).Code != cliproto.CodeUnsafePath {
		t.Errorf("publish() = %v，要 UNSAFE_PATH", err)
	}
	closeBackupFiles([]*backupFile{f})
	if left := namesIn(t, filepath.Join(ext, "aside")); len(left) != 0 {
		t.Errorf("被移走的資料夾留下 %v", left)
	}
	if raw, err := os.ReadFile(filepath.Join(elsewhere, "b.db")); err != nil || string(raw) != "原本" {
		t.Errorf("連結指到的檔案 = %q（%v）", raw, err)
	}
}

func TestBackupRejectsDotDotAfterAFolderLink(t *testing.T) {
	h := newReconcileHarness(t)
	sep := string(filepath.Separator)
	for _, flagName := range []string{"--out", "--include-local"} {
		for name, prefix := range map[string]func(t *testing.T, a string) string{
			"絕對路徑": func(_ *testing.T, a string) string { return a + sep },
			"相對路徑": func(t *testing.T, a string) string { t.Chdir(a); return "" },
		} {
			t.Run(flagName+" "+name, func(t *testing.T) {
				a, b := t.TempDir(), t.TempDir()
				if err := errors.Join(os.Mkdir(filepath.Join(b, "leaf"), 0o700), os.WriteFile(filepath.Join(a, "out.db"), []byte("原本"), 0o600)); err != nil {
					t.Fatal(err)
				}
				symlink(t, filepath.Join(b, "leaf"), filepath.Join(a, "via"))
				targets := map[string]string{"--out": filepath.Join(b, "b.db"), "--include-local": filepath.Join(b, "local.bundle")}
				targets[flagName] = prefix(t, a) + "via" + sep + ".." + sep + "out.db"
				code, stdout, stderr := h.runBackup(func([]byte) (int, error) { return 0, errors.New("檢查路徑前讀了密碼") }, "--out", targets["--out"], "--include-local", targets["--include-local"], "--passphrase-stdin")
				if env := mustEnvelope(t, code, stdout, stderr); env.Error == nil || env.Error.Code != cliproto.CodeUnsafePath {
					t.Errorf("= %d %s，要 UNSAFE_PATH", code, stdout)
				}
				if raw, err := os.ReadFile(filepath.Join(a, "out.db")); err != nil || string(raw) != "原本" {
					t.Errorf("out.db = %d bytes（%v），要保持原本內容", len(raw), err)
				}
				if left := namesIn(t, b); !slices.Equal(left, []string{"leaf"}) {
					t.Errorf("被擋下的備份留下 %v", left)
				}
			})
		}
	}
	for flagName, target := range map[string]string{"--out": "out.db", "--include-local": "out.bundle"} {
		t.Run(flagName+" 目前的資料夾是連結", func(t *testing.T) {
			a, b := t.TempDir(), t.TempDir()
			if err := errors.Join(os.Mkdir(filepath.Join(b, "leaf"), 0o700), os.WriteFile(filepath.Join(a, target), []byte("原本"), 0o600), os.WriteFile(filepath.Join(b, target), []byte("原本"), 0o600)); err != nil {
				t.Fatal(err)
			}
			t.Chdir(symlink(t, filepath.Join(b, "leaf"), filepath.Join(a, "via")))
			ext := t.TempDir()
			targets := map[string]string{"--out": filepath.Join(ext, "b.db"), "--include-local": filepath.Join(ext, "local.bundle")}
			targets[flagName] = ".." + sep + target
			code, stdout, stderr := h.runBackup(func([]byte) (int, error) { return 0, errors.New("檢查路徑前讀了密碼") }, "--out", targets["--out"], "--include-local", targets["--include-local"], "--passphrase-stdin")
			if env := mustEnvelope(t, code, stdout, stderr); env.Error == nil || env.Error.Code != cliproto.CodeUnsafePath {
				t.Errorf("= %d %s，要 UNSAFE_PATH", code, stdout)
			}
			for _, dir := range []string{a, b} {
				if raw, err := os.ReadFile(filepath.Join(dir, target)); err != nil || string(raw) != "原本" {
					t.Errorf("%s = %d bytes（%v），要保持原本內容", target, len(raw), err)
				}
			}
			if left := slices.Concat(namesIn(t, a), namesIn(t, b), namesIn(t, ext)); !slices.Equal(left, []string{target, "via", "leaf", target}) {
				t.Errorf("被擋下的備份留下 %v", left)
			}
		})
	}
	t.Run("目前的資料夾是連結但路徑沒有 ..", func(t *testing.T) {
		a, b := t.TempDir(), t.TempDir()
		t.Chdir(symlink(t, b, filepath.Join(a, "via")))
		h.mustRun(t, "backup", "--out", "b.db")
		if left := namesIn(t, b); !slices.Equal(left, []string{"b.db"}) {
			t.Errorf("輸出後有 %v", left)
		}
	})
	t.Run("沒有連結", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		h.mustRun(t, "backup", "--out", dir+sep+"sub"+sep+".."+sep+"b.db")
		if left := namesIn(t, dir); !slices.Equal(left, []string{"b.db", "sub"}) {
			t.Errorf("輸出後有 %v", left)
		}
	})
}

func TestBackupRejectsPathsThatOnlyWorkAfterCleaning(t *testing.T) {
	sep := string(filepath.Separator)
	for _, flagName := range []string{"--out", "--include-local"} {
		for _, suffix := range []string{
			"plain" + sep + ".." + sep + "out.db",
			"missing" + sep + ".." + sep + "out.db",
			"sub" + sep + ".." + sep + "plain" + sep + ".." + sep + "out.db",
			"out.db" + sep,
			"out.db" + sep + ".",
			"out.db" + sep + "..",
			`out.db\`,
			`out.db\.`,
			"sub" + sep + "..",
			".",
			"..",
		} {
			for name, prefix := range map[string]func(t *testing.T, a string) string{
				"絕對路徑": func(_ *testing.T, a string) string { return a + sep },
				"相對路徑": func(t *testing.T, a string) string { t.Chdir(a); return "" },
			} {
				t.Run(flagName+" "+name+" "+suffix, func(t *testing.T) {
					a, ext := t.TempDir(), t.TempDir()
					if err := errors.Join(os.Mkdir(filepath.Join(a, "sub"), 0o700), os.WriteFile(filepath.Join(a, "plain"), []byte("檔案"), 0o600), os.WriteFile(filepath.Join(a, "out.db"), []byte("原本"), 0o600)); err != nil {
						t.Fatal(err)
					}
					h := newHarness(t)
					h.dir = filepath.Join(t.TempDir(), "appdata", "kuramai")
					targets := map[string]string{"--out": filepath.Join(ext, "b.db"), "--include-local": filepath.Join(ext, "local.bundle")}
					targets[flagName] = prefix(t, a) + suffix
					code, stdout, stderr := h.runBackup(func([]byte) (int, error) { return 0, errors.New("檢查路徑前讀了密碼") }, "--out", targets["--out"], "--include-local", targets["--include-local"], "--passphrase-stdin")
					if env := mustEnvelope(t, code, stdout, stderr); env.Error == nil || env.Error.Code != cliproto.CodeUnsafePath {
						t.Errorf("= %d %s，要 UNSAFE_PATH", code, stdout)
					}
					if raw, err := os.ReadFile(filepath.Join(a, "out.db")); err != nil || string(raw) != "原本" {
						t.Errorf("out.db = %d bytes（%v），要保持原本內容", len(raw), err)
					}
					if left := slices.Concat(namesIn(t, a), namesIn(t, ext)); !slices.Equal(left, []string{"out.db", "plain", "sub"}) {
						t.Errorf("被擋下的備份留下 %v", left)
					}
					if _, err := os.Lstat(filepath.Dir(h.dir)); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("被擋下的備份建立了資料目錄（%v）", err)
					}
				})
			}
		}
	}
}

func TestARejectedBackupNeverCreatesTheDataDir(t *testing.T) {
	t.Parallel()
	ext := t.TempDir()
	appData := filepath.Join(t.TempDir(), "appdata")
	for name, tc := range map[string]struct {
		dataDir, out, local string
		code                cliproto.Code
	}{
		"資料夾不存在":          {filepath.Join(appData, "kuramai"), filepath.Join(ext, "missing", "b.db"), "", "INTERNAL_ERROR"},
		"第 2 個輸出檔的資料夾不存在": {filepath.Join(appData, "kuramai"), filepath.Join(ext, "b.db"), filepath.Join(ext, "missing", "local.bundle"), "INTERNAL_ERROR"},
		"佔用還沒建立的資料目錄":     {filepath.Join(ext, "kuramai"), filepath.Join(ext, "kuramai"), "", "UNSAFE_PATH"},
		"佔用還沒建立的資料目錄的上層":  {filepath.Join(ext, "appdata", "kuramai"), filepath.Join(ext, "b.db"), filepath.Join(ext, "appdata"), "UNSAFE_PATH"},
		"在還沒建立的資料目錄裡":     {filepath.Join(ext, "kuramai"), filepath.Join(ext, "kuramai", "test.db"), "", "INTERNAL_ERROR"},
		"2 個輸出檔是同一個檔案":    {filepath.Join(appData, "kuramai"), filepath.Join(ext, "b.db"), filepath.Join(ext, "b.db"), "USAGE_ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.dir = tc.dataDir
			args := []string{"--out", tc.out}
			if tc.local != "" {
				args = append(args, "--include-local", tc.local, "--passphrase-stdin")
			}
			code, stdout, stderr := h.runBackup(func([]byte) (int, error) { return 0, errors.New("檢查路徑前讀了密碼") }, args...)
			if env := mustEnvelope(t, code, stdout, stderr); env.Error == nil || env.Error.Code != tc.code {
				t.Errorf("= %d %s，要 %s", code, stdout, tc.code)
			}
			for _, path := range []string{tc.dataDir, appData} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("被拒絕的備份建立了 %s（%v）", path, err)
				}
			}
			if left := namesIn(t, ext); len(left) != 0 {
				t.Errorf("被拒絕的備份留下 %v", left)
			}
		})
	}
}

func TestBackupIsPartialWhenOnlyTheLedgerWasPublished(t *testing.T) {
	t.Parallel()
	h := newReconcileHarness(t)
	dir := t.TempDir()
	db, local := filepath.Join(dir, "b.db"), filepath.Join(dir, "local.bundle")
	args := []string{"--out", db, "--include-local", local, "--passphrase-stdin"}
	blockBundle := passphraseAfter(func() error { return os.Mkdir(local, 0o700) })
	code, stdout, stderr := h.runBackup(blockBundle, args...)
	env := mustEnvelope(t, code, stdout, stderr)
	var got cliproto.BackupResult
	if err := json.Unmarshal(env.Data, &got); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(db)
	if err != nil {
		t.Fatal(err)
	}
	if want := (cliproto.BackupResult{Path: db, SizeBytes: info.Size(), LedgerVersion: h.storedVersion(t)}); code != exitPartial || env.Outcome != cliproto.OutcomePartial || env.Error.Code != "UNSAFE_PATH" || got != want {
		t.Errorf("= %d %s，要 %+v", code, stdout, want)
	}
	if names := namesIn(t, dir); !slices.Equal(names, []string{"b.db", "local.bundle"}) {
		t.Errorf("部分完成後留下 %v", names)
	}
	if err := os.Remove(local); err != nil {
		t.Fatal(err)
	}
	blockLedger := passphraseAfter(func() error { return errors.Join(os.Remove(db), os.Mkdir(db, 0o700)) })
	code, stdout, stderr = h.runBackup(blockLedger, args...)
	if env := mustEnvelope(t, code, stdout, stderr); code != exitErr || env.Outcome != cliproto.OutcomeError {
		t.Errorf("第 1 個檔案就失敗 = %d %s", code, stdout)
	}
	if names := namesIn(t, dir); !slices.Equal(names, []string{"b.db"}) {
		t.Errorf("第 1 個檔案失敗後留下 %v", names)
	}
	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}
	if code, stdout, _ := h.runBackup(passphraseAfter(nil), args...); code != exitOK {
		t.Errorf("排除問題後 = %d %s", code, stdout)
	}
}

func TestBackupWaitsForACommitToFinishBothHalves(t *testing.T) {
	t.Parallel()
	h := newReconcileHarness(t)
	h.resolve(t, h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-08", Description: "咖啡", AmountMilli: -60000})),
		cliproto.ReconcileResolution{ItemID: "line-001", Action: cliproto.ReconcileActionIgnore})
	version := h.storedVersion(t)
	dir := t.TempDir()
	db, local := filepath.Join(dir, "b.db"), filepath.Join(dir, "local.bundle")
	other := newHarness(t)
	other.dir = h.dir
	type outcome struct {
		res cliproto.Result[cliproto.BackupResult]
		err error
	}
	client, done := other.client(t), make(chan outcome, 1)
	err := h.reconcileStore(t).WithLock(func(l reconcile.LockedStore) error {
		session, err := l.Session("bank")
		if err != nil {
			return err
		}
		go func() {
			res, err := client.BackupWithOptions(context.Background(), cliproto.BackupRequest{Out: db, IncludeLocal: local, Passphrase: bundlePassphrase})
			done <- outcome{res, err}
		}()
		time.Sleep(300 * time.Millisecond)
		h.commit(t, "test", rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}})
		return l.CommitSession(session, h.now)
	})
	got := <-done
	if err := errors.Join(err, got.err); err != nil {
		t.Fatal(err)
	}
	if got.res.Data.LedgerVersion != version+1 {
		t.Errorf("備份的帳本版本 = %d，要 %d", got.res.Data.LedgerVersion, version+1)
	}
	restored := newWriteHarness(t)
	if _, err := restored.client(t).BackupRestoreLocal(context.Background(), cliproto.BackupRestoreLocalRequest{In: local, Passphrase: bundlePassphrase}); err != nil {
		t.Fatal(err)
	}
	if history, err := restored.reconcileStore(t).History("bank"); err != nil || len(history.Entries) != 1 {
		t.Errorf("備份的對帳歷史 = %+v（%v），要和帳本同一個提交點", history, err)
	}
}

func TestInlineSecretsAreRejectedWithoutEchoingThem(t *testing.T) {
	t.Parallel()
	const secret = "不得印出的密碼"
	h := newHarness(t)
	for _, args := range [][]string{
		{"reconcile", "start", "--env", "test", "--account", "bank", "--file", "x", "--password-stdin=" + secret},
		{"reconcile", "password", "set", "--env", "test", "-password-stdin=" + secret},
		{"reconcile", "profile", "test", "--env", "test", "---password-stdin=" + secret},
		{"backup", "--env", "test", "--out", "x", "--include-local", "y", "--passphrase-stdin=" + secret},
		{"backup", "restore-local", "--env", "test", "--in", "x", "-passphrase-stdin=" + secret},
		{"--password-stdin=" + secret, "reconcile", "start"},
		{"reconcile", "--passphrase-stdin=" + secret, "start"},
		{"--env", "--password-stdin=" + secret},
	} {
		code, out, errOut := h.run(args...)
		if code != exitUsage || out != "" || strings.Contains(errOut, secret) || !strings.Contains(errOut, "-stdin 不接受等號附值，請從標準輸入提供密碼") {
			t.Errorf("run(%v) = %d %q %q", args, code, out, errOut)
		}
		code, out, errOut = h.run(append([]string{"--json"}, args...)...)
		if env := mustEnvelope(t, code, out, errOut); code != exitUsage || env.Error == nil || env.Error.Code != cliproto.CodeUsage || strings.Contains(out, secret) {
			t.Errorf("run(--json %v) = %d %s", args, code, out)
		}
	}
	code, out, errOut := h.run("reconcile", "nickname", "test", "--env", "test", "--text="+maskedName)
	if code != exitUsage || strings.Contains(out+errOut, maskedName) || !strings.Contains(errOut, "不認得的旗標：--text") {
		t.Errorf("--text = %d %q %q", code, out, errOut)
	}
}

func TestOversizedFilesAreRejectedBeforeReadingThem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	sized := func(size int64) string {
		t.Helper()
		path := writeTempFile(t, "大檔案", nil)
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		return path
	}
	_, err := h.client(t).ReconcileStart(ctx, cliproto.ReconcileStartRequest{AccountID: "bank", File: sized(reconcile.MaxStatementBytes + 1)})
	h.wantCommandError(t, err, "INPUT_TOO_LARGE", 2)
	if !strings.Contains(err.Error(), "對帳單檔案最多 20 MiB") {
		t.Errorf("對帳單整個讀進來才檢查大小：%v", err)
	}
	_, err = h.client(t).BackupRestoreLocal(ctx, cliproto.BackupRestoreLocalRequest{In: sized(reconcile.MaxBundleBytes + 1), Passphrase: bundlePassphrase})
	h.wantCommandError(t, err, "INPUT_TOO_LARGE", 2)
	if !strings.Contains(err.Error(), "本機對帳備份檔最多 256 MiB") {
		t.Errorf("備份檔整個讀進來才檢查大小：%v", err)
	}
	_, err = h.client(t).ReconcileStart(ctx, cliproto.ReconcileStartRequest{AccountID: "bank", File: sized(reconcile.MaxStatementBytes)})
	h.wantCommandError(t, err, "INVALID_STATEMENT", 2)
	if raw, err := readBounded(writeTempFile(t, "剛好", []byte("1234")), "檔案", 4); err != nil || string(raw) != "1234" {
		t.Errorf("剛好等於上限 = %q（%v）", raw, err)
	}
	if raw, err := readBounded(writeTempFile(t, "超過", []byte("12345")), "檔案", 4); !errors.Is(err, reconcile.ErrInputTooLarge) || raw != nil {
		t.Errorf("超過上限 = %q（%v）", raw, err)
	}
}

func TestAPasswordBoundToAnotherAccountIsListedAsUnusable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	moved := newWriteHarness(t)
	profile := pdfProfile()
	h.saveProfile(t, profile)
	if _, err := h.client(t).ReconcilePasswordSet(ctx, cliproto.PasswordSetRequest{ProfileID: profile.ID, AccountID: "bank", Password: pdfFixturePassword}); err != nil {
		t.Fatal(err)
	}
	profile.AccountID = "cash"
	moved.saveProfile(t, profile)
	dir := t.TempDir()
	local := filepath.Join(dir, "local.bundle")
	if _, err := moved.client(t).BackupWithOptions(ctx, cliproto.BackupRequest{Out: filepath.Join(dir, "b.db"), IncludeLocal: local, Passphrase: bundlePassphrase}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.client(t).BackupRestoreLocal(ctx, cliproto.BackupRestoreLocalRequest{In: local, Passphrase: bundlePassphrase, Replace: true}); err != nil {
		t.Fatal(err)
	}
	list, err := h.client(t).ReconcilePasswordList(ctx)
	if want := []cliproto.SavedPassword{{ProfileID: profile.ID, AccountID: "cash"}}; err != nil || !slices.Equal(list.Data.Passwords, want) {
		t.Errorf("ReconcilePasswordList() = %+v（%v），要 %+v", list.Data, err, want)
	}
	if out := h.mustRun(t, "reconcile", "password", "list"); !strings.Contains(out, "無法使用，要重新保存密碼") {
		t.Errorf("文字輸出 = %q", out)
	}
}

func TestAnUnclosedSessionNamesTheTransactionsAlreadyWritten(t *testing.T) {
	t.Parallel()
	h := readyToCommit(t)
	if err := os.WriteFile(filepath.Join(h.dir, "reconcile", "test", "history"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	shown, err := h.client(t).ReconcileShow(context.Background(), cliproto.ReconcileShowRequest{AccountID: "bank"})
	if err != nil {
		t.Fatal(err)
	}
	code, _, errOut := h.run("reconcile", "commit", "--env", "test", "--account", "bank")
	for _, want := range []string{"abroad", shown.Data.Items[1].Resolution.BackfillTxID, "逐筆檢查待確認的明細", "不得再補記一次"} {
		if code != exitPartial || !strings.Contains(errOut, want) {
			t.Errorf("= %d，提示缺少 %q：%s", code, want, errOut)
		}
	}
	if strings.Contains(errOut, "會配對好") {
		t.Errorf("提示保證會自動配對：%s", errOut)
	}
}
