package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
	_ "time/tzdata"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

const (
	exitOK         = 0
	exitErr        = 1
	exitUsage      = 2
	exitDiverged   = 3
	exitAuthFailed = 4
)

type deps struct {
	stdout    io.Writer
	stderr    io.Writer
	dataDir   func() (string, error)
	credStore func(dir string) (kuramaisync.CredStore, error)
	s3Factory func(kuramaisync.S3Config) kuramaisync.S3Client
	now       func() time.Time
	rand      io.Reader
}

func defaultDeps() deps {
	return deps{
		stdout:    os.Stdout,
		stderr:    os.Stderr,
		dataDir:   defaultDataDir,
		credStore: kuramaisync.NewDPAPICredStore,
		s3Factory: kuramaisync.NewS3Client,
		now:       time.Now,
		rand:      rand.Reader,
	}
}

func defaultDataDir() (string, error) {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return filepath.Join(base, "kuramai"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "kuramai"), nil
}

func main() {
	os.Exit(execute(context.Background(), os.Args[1:], defaultDeps()))
}

func execute(ctx context.Context, args []string, d deps) int {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.SetOutput(d.stderr)
	env := fs.String("env", "", "目標環境：只接受 local 或 test（硬性拒絕 prod）")
	out := fs.String("out", "", "寫入的 SQLite 資料庫路徑（預設為資料目錄下的 test.db）")
	today := fs.String("today", "", "最後一天（YYYY-MM-DD），空字串表示今天")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(d.stderr, "✗ 不接受多餘參數：%v\n", fs.Args())
		return exitUsage
	}
	switch *env {
	case "local", "test":
	case "prod":
		_, _ = fmt.Fprintln(d.stderr, "✗ 種子工具拒絕 --env prod，只接受 local 或 test")
		return exitUsage
	default:
		_, _ = fmt.Fprintf(d.stderr, "✗ 必須指定 --env local 或 --env test，收到 %q\n", *env)
		return exitUsage
	}

	taipei, err := time.LoadLocation("Asia/Taipei")
	if err != nil {
		_, _ = fmt.Fprintln(d.stderr, "✗", err)
		return exitErr
	}
	now := d.now().In(taipei)
	if *today != "" {
		day, err := time.ParseInLocation(time.DateOnly, *today, taipei)
		if err != nil {
			_, _ = fmt.Fprintf(d.stderr, "✗ --today 必須是 YYYY-MM-DD：%v\n", err)
			return exitUsage
		}
		now = day.Add(12 * time.Hour)
	}

	if err := run(ctx, *env, *out, now, d); err != nil {
		_, _ = fmt.Fprintln(d.stderr, "✗", err)
		switch {
		case errors.Is(err, kuramaisync.ErrNotPaired):
			_, _ = fmt.Fprintln(d.stderr, "提示：請先執行 kuramai init --env test 設定測試環境 R2 憑證。")
			return exitErr
		case errors.Is(err, kuramaisync.ErrAuthFailed):
			_, _ = fmt.Fprintln(d.stderr, "提示：測試環境 R2 憑證失效（403），請執行 kuramai rotate-key --env test --access-key <ID> --secret-key <SECRET> 更新憑證。")
			return exitAuthFailed
		case errors.Is(err, kuramaisync.ErrDiverged), errors.Is(err, kuramaisync.ErrPreconditionFailed):
			return exitDiverged
		default:
			return exitErr
		}
	}
	return exitOK
}

func run(ctx context.Context, env, out string, now time.Time, d deps) error {
	dir, err := d.dataDir()
	if err != nil {
		return err
	}
	if out == "" {
		out = filepath.Join(dir, "test.db")
	}

	var credStore kuramaisync.CredStore
	var creds kuramaisync.Credentials
	if env == "test" {
		credStore, err = d.credStore(dir)
		if err != nil {
			return err
		}
		creds, err = credStore.Load("test")
		if err != nil {
			return fmt.Errorf("讀取測試環境 R2 憑證：%w", err)
		}
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return err
	}
	for _, p := range []string{out, out + "-wal", out + "-shm"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	defaults := rules.DefaultSettings()
	store, err := ledger.Open(ctx, out, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	sum, err := seed.Populate(ctx, store, now)
	if err != nil {
		return err
	}

	if env == "local" {
		_, _ = fmt.Fprintf(d.stdout, "種子資料（local）：%s，%d 次送出，%d 筆存活交易（ledger_version=%d）\n",
			out, sum.Commits, sum.Transactions, sum.LedgerVersion)
		return nil
	}

	s3Client := d.s3Factory(kuramaisync.S3Config{
		Endpoint:        creds.Endpoint,
		Bucket:          creds.Bucket,
		AccessKeyID:     creds.AccessKeyID,
		SecretAccessKey: creds.SecretAccessKey,
		Now:             d.now,
	})
	existing, err := s3Client.ListObjectsV2(ctx, "snapshots/")
	if err != nil {
		return fmt.Errorf("列出測試 R2 舊快照：%w", err)
	}
	var maxSeq uint64
	for _, obj := range existing {
		if seq, ok := parseSnapshotSeq(obj.Key); ok && seq > maxSeq {
			maxSeq = seq
		}
		if err := s3Client.DeleteObject(ctx, obj.Key); err != nil {
			return fmt.Errorf("清空測試 R2 舊快照 %s：%w", obj.Key, err)
		}
	}

	stateFile := filepath.Join(dir, "test.sync_state.json")
	if err := resetSyncState(stateFile, maxSeq); err != nil {
		return err
	}
	coord := kuramaisync.NewCoordinator(kuramaisync.CoordinatorConfig{
		Env:            "test",
		Store:          store,
		Creds:          credStore,
		S3Factory:      d.s3Factory,
		StateFile:      stateFile,
		MaxUserVersion: ledger.CurrentUserVersion,
		Now:            d.now,
		Rand:           d.rand,
	})
	pushRes, err := coord.Push(ctx)
	if err != nil {
		return fmt.Errorf("上傳測試 R2 種子快照：%w", err)
	}
	_, _ = fmt.Fprintf(d.stdout, "種子資料（test）：%s，%d 次送出，%d 筆存活交易（ledger_version=%d），已清空 %d 份舊快照並上傳 seq=%d\n",
		out, sum.Commits, sum.Transactions, sum.LedgerVersion, len(existing), pushRes.Seq)
	return nil
}

var reSnapshotKey = regexp.MustCompile(`^snapshots/(\d{10})\.enc$`)

func parseSnapshotSeq(key string) (uint64, bool) {
	m := reSnapshotKey.FindStringSubmatch(key)
	if m == nil {
		return 0, false
	}
	seq, err := strconv.ParseUint(m[1], 10, 64)
	return seq, err == nil && seq > 0
}

func resetSyncState(stateFile string, baseSeq uint64) error {
	if baseSeq == 0 {
		if err := os.Remove(stateFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.Marshal(kuramaisync.SyncState{
		SyncedSeq: baseSeq,
		Status:    kuramaisync.StatusNone,
	})
	if err != nil {
		return err
	}
	return os.WriteFile(stateFile, raw, 0o600)
}
