package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

var version = "dev"

const (
	exitOK         = 0
	exitErr        = 1
	exitUsage      = 2
	exitDiverged   = 3
	exitAuthFailed = 4
)

type deps struct {
	stdout      io.Writer
	stderr      io.Writer
	dataDir     func() (string, error)
	credStore   func(dir string) (kuramaisync.CredStore, error)
	s3Factory   func(kuramaisync.S3Config) kuramaisync.S3Client
	rateFetcher func() ledger.RateFetcher
	now         func() time.Time
	rand        io.Reader
}

func defaultDeps() deps {
	return deps{
		stdout:      os.Stdout,
		stderr:      os.Stderr,
		dataDir:     defaultDataDir,
		credStore:   kuramaisync.NewDPAPICredStore,
		s3Factory:   kuramaisync.NewS3Client,
		rateFetcher: func() ledger.RateFetcher { return rates.New(rates.Config{}) },
		now:         time.Now,
		rand:        rand.Reader,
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

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usageErrorf(format string, args ...any) error {
	return usageError{msg: fmt.Sprintf(format, args...)}
}

type envFlag struct {
	val string
}

func (e *envFlag) String() string { return e.val }

func (e *envFlag) Set(v string) error {
	if v != "prod" && v != "test" {
		return fmt.Errorf("--env 必須是 prod 或 test，收到 %q", v)
	}
	if e.val != "" && e.val != v {
		return fmt.Errorf("--env 重複指定了不同的環境：%s 與 %s", e.val, v)
	}
	e.val = v
	return nil
}

func consumeLeadingEnv(args []string, env *envFlag) ([]string, bool, error) {
	for len(args) > 0 {
		a := args[0]
		switch {
		case a == "-h" || a == "--help":
			return nil, true, nil
		case a == "--env" || a == "-env":
			if len(args) < 2 {
				return nil, false, usageErrorf("--env 缺少值（必須是 prod 或 test）")
			}
			if err := env.Set(args[1]); err != nil {
				return nil, false, usageErrorf("%v", err)
			}
			args = args[2:]
		case strings.HasPrefix(a, "--env="):
			if err := env.Set(strings.TrimPrefix(a, "--env=")); err != nil {
				return nil, false, usageErrorf("%v", err)
			}
			args = args[1:]
		case strings.HasPrefix(a, "-env="):
			if err := env.Set(strings.TrimPrefix(a, "-env=")); err != nil {
				return nil, false, usageErrorf("%v", err)
			}
			args = args[1:]
		case strings.HasPrefix(a, "-"):
			return nil, false, usageErrorf("子指令前不認得的旗標：%s", a)
		default:
			return args, false, nil
		}
	}
	return args, false, nil
}

func main() {
	os.Exit(execute(context.Background(), os.Args[1:], defaultDeps()))
}

func execute(ctx context.Context, args []string, d deps) int {
	var env envFlag
	rest, help, err := consumeLeadingEnv(args, &env)
	if err != nil {
		_, _ = fmt.Fprintln(d.stderr, "✗", err)
		return exitUsage
	}
	if help {
		printRootHelp(d.stdout)
		return exitOK
	}
	if len(rest) == 0 {
		printRootHelp(d.stderr)
		return exitUsage
	}

	subcmd, subargs := rest[0], rest[1:]
	switch subcmd {
	case "help":
		printRootHelp(d.stdout)
		return exitOK
	case "version":
		if len(subargs) > 0 {
			_, _ = fmt.Fprintf(d.stderr, "✗ version 不接受額外參數：%v\n", subargs)
			return exitUsage
		}
		_, _ = fmt.Fprintf(d.stdout, "kuramai %s\n", version)
		return exitOK
	}

	err = dispatchSubcommand(ctx, subcmd, subargs, &env, d)
	if err == nil {
		return exitOK
	}
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	_, _ = fmt.Fprintln(d.stderr, "✗", err)
	return classifyExit(err)
}

func classifyExit(err error) int {
	var ue usageError
	if errors.As(err, &ue) {
		return exitUsage
	}
	var ie *rules.InputError
	if errors.As(err, &ie) {
		return exitUsage
	}
	switch {
	case errors.Is(err, kuramaisync.ErrCorruptRecoveryKey):
		return exitUsage
	case errors.Is(err, kuramaisync.ErrAuthFailed):
		return exitAuthFailed
	case errors.Is(err, kuramaisync.ErrDiverged), errors.Is(err, kuramaisync.ErrPreconditionFailed):
		return exitDiverged
	default:
		return exitErr
	}
}

func dispatchSubcommand(ctx context.Context, subcmd string, args []string, env *envFlag, d deps) error {
	switch subcmd {
	case "init":
		return runInit(ctx, args, env, d)
	case "pair":
		return runPair(ctx, args, env, d)
	case "rotate-key":
		return runRotateKey(ctx, args, env, d)
	case "sync":
		return runSync(ctx, args, env, d)
	case "snapshots":
		return runSnapshots(ctx, args, env, d)
	case "backup":
		return runBackup(ctx, args, env, d)
	case "export":
		return runExport(ctx, args, env, d)
	case "list":
		return runList(ctx, args, env, d)
	case "status":
		return runStatus(ctx, args, env, d)
	case "categories", "category":
		return runCategories(ctx, args, env, d)
	default:
		return usageErrorf("不認得的子指令 %q（執行 kuramai help 查看可用指令）", subcmd)
	}
}

func newSubFlagSet(name string, env *envFlag, d deps) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(d.stderr)
	fs.Var(env, "env", "目標環境：prod 或 test（必填，不讀環境變數）")
	return fs
}

func parseWithEnv(fs *flag.FlagSet, args []string, env *envFlag) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return usageErrorf("%v", err)
	}
	if fs.NArg() > 0 {
		return usageErrorf("不接受多餘參數：%v", fs.Args())
	}
	if env.val == "" {
		return usageErrorf("必須顯式指定 --env prod 或 --env test")
	}
	return nil
}

type envContext struct {
	env       string
	dir       string
	dbPath    string
	stateFile string
	creds     kuramaisync.CredStore
	store     *ledger.Store
	coord     *kuramaisync.Coordinator
}

func openEnv(ctx context.Context, env string, d deps) (*envContext, error) {
	dir, err := d.dataDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	credStore, err := d.credStore(dir)
	if err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, env+".db")
	stateFile := filepath.Join(dir, env+".sync_state.json")
	defaults := rules.DefaultSettings()
	store, err := ledger.Open(ctx, dbPath, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		return nil, err
	}
	coord := kuramaisync.NewCoordinator(kuramaisync.CoordinatorConfig{
		Env:            env,
		Store:          store,
		Creds:          credStore,
		S3Factory:      d.s3Factory,
		StateFile:      stateFile,
		MaxUserVersion: ledger.CurrentUserVersion,
		Now:            d.now,
		Rand:           d.rand,
	})
	return &envContext{
		env:       env,
		dir:       dir,
		dbPath:    dbPath,
		stateFile: stateFile,
		creds:     credStore,
		store:     store,
		coord:     coord,
	}, nil
}

func (e *envContext) close() {
	if e != nil && e.store != nil {
		_ = e.store.Close()
	}
}

func printRootHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, `用法：kuramai [--env prod|test] <子指令> [旗標]

免 --env 指令：
  version                                 顯示版本
  help                                    顯示說明

須顯式指定 --env prod|test 指令：
  init                                    產生快照金鑰、儲存 R2 憑證並印出復原金鑰
  pair                                    於終端機顯示配對 QR code 與配對字串
  rotate-key                              輪換快照加密金鑰（可選填新 R2 token）
  sync [--resolve use-remote|force-push]  拉取、補算外幣並上傳快照
  snapshots [list]                        列出遠端快照
  snapshots restore --seq N               還原指定序號快照（可帶 --recovery-key）
  backup --out <path>                     輸出完整本機 .db 備份檔
  export csv --out <path>                 輸出 UTF-8 無 BOM 之 12 欄交易 CSV
  list [--sync] [--month YYYY-MM] [--limit N]  列出交易
  status [--sync]                         顯示同步與帳本狀態
  categories list [--sync]                列出主類別與子類別（別名：category list）
  categories add ...                      新增子類別並上傳（別名：category add）`)
}
