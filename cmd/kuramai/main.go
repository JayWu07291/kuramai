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

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

var version = "dev"

const (
	exitOK         = cliproto.ExitOK
	exitErr        = cliproto.ExitError
	exitUsage      = cliproto.ExitUsage
	exitDiverged   = cliproto.ExitDiverged
	exitAuthFailed = cliproto.ExitAuthFailed
	exitPartial    = cliproto.ExitPartial
)

type deps struct {
	stdin       io.Reader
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
		stdin:       os.Stdin,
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

type usageError struct {
	msg      string
	rootHelp bool
}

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

func (c *cli) consumeLeadingGlobals(args []string) ([]string, bool, error) {
	for len(args) > 0 {
		a := args[0]
		switch {
		case a == "-h" || a == "--help":
			return nil, true, nil
		case a == "--env" || a == "-env":
			if len(args) < 2 {
				return nil, false, usageErrorf("--env 缺少值（必須是 prod 或 test）")
			}
			if err := c.env.Set(args[1]); err != nil {
				return nil, false, usageErrorf("%v", err)
			}
			args = args[2:]
		case strings.HasPrefix(a, "--env="):
			if err := c.env.Set(strings.TrimPrefix(a, "--env=")); err != nil {
				return nil, false, usageErrorf("%v", err)
			}
			args = args[1:]
		case strings.HasPrefix(a, "-env="):
			if err := c.env.Set(strings.TrimPrefix(a, "-env=")); err != nil {
				return nil, false, usageErrorf("%v", err)
			}
			args = args[1:]
		case isJSONFlag(a):
			if _, err := jsonFlagValue(a); err != nil {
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
	return executeWith(ctx, args, d, (*cli).run)
}

func executeWith(ctx context.Context, args []string, d deps, run func(*cli, context.Context, []string) error) int {
	c := newCLI(args, d)
	return c.finish(run(c, ctx, args))
}

func (c *cli) run(ctx context.Context, args []string) error {
	rest, help, err := c.consumeLeadingGlobals(args)
	if err != nil {
		return err
	}
	if help {
		printRootHelp(c.d.stdout)
		return flag.ErrHelp
	}
	if len(rest) == 0 {
		return usageError{msg: "必須指定子指令（執行 kuramai help 查看可用指令）", rootHelp: true}
	}
	return c.dispatch(ctx, rest[0], rest[1:])
}

func (c *cli) printErrorHint(err error) {
	env := c.env.val
	if env == "" {
		env = "<prod|test>"
	}
	switch {
	case errors.Is(err, kuramaisync.ErrNotPaired):
		_, _ = fmt.Fprintf(c.d.stderr, "提示：%s 環境尚未配對憑證，請先執行 kuramai init --env %s。\n", env, env)
	case errors.Is(err, kuramaisync.ErrAuthFailed):
		_, _ = fmt.Fprintf(c.d.stderr, "提示：R2 憑證驗證失敗（403），本機帳本已保留。請執行 kuramai rotate-key --env %s --access-key <ID> --secret-key <SECRET> 更新憑證。\n", env)
	}
}

func (c *cli) dispatch(ctx context.Context, subcmd string, args []string) error {
	switch subcmd {
	case "help":
		printRootHelp(c.d.stdout)
		return flag.ErrHelp
	case "version":
		return c.runVersion(args)
	case "init":
		return c.runInit(ctx, args)
	case "pair":
		return c.runPair(ctx, args)
	case "rotate-key":
		return c.runRotateKey(ctx, args)
	case "sync":
		return c.runSync(ctx, args)
	case "snapshots":
		return c.runSnapshots(ctx, args)
	case "backup":
		return c.runBackup(ctx, args)
	case "export":
		return c.runExport(ctx, args)
	case "import":
		return c.runImport(ctx, args)
	case "list":
		return c.runList(ctx, args)
	case "status":
		return c.runStatus(ctx, args)
	case "categories", "category":
		return c.runCategories(ctx, args)
	default:
		return usageErrorf("不認得的子指令 %q（執行 kuramai help 查看可用指令）", subcmd)
	}
}

func (c *cli) newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.d.stderr)
	fs.Var(&c.env, "env", "目標環境：prod 或 test（必填，不讀環境變數）")
	fs.Bool("json", false, "標準輸出只印出單一 JSON 封套")
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return usageErrorf("%v", err)
	}
	if fs.NArg() > 0 {
		return usageErrorf("不接受多餘參數：%v", fs.Args())
	}
	return nil
}

func (c *cli) parseWithEnv(fs *flag.FlagSet, args []string) error {
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if c.env.val == "" {
		return usageErrorf("必須顯式指定 --env prod 或 --env test")
	}
	if c.json && !c.jsonReady {
		return usageErrorf("%s 尚未支援 --json", fs.Name())
	}
	return nil
}

type envContext struct {
	env    string
	dbPath string
	creds  kuramaisync.CredStore
	store  *ledger.Store
	coord  *kuramaisync.Coordinator
}

func (c *cli) newCoordinator(dir string, credStore kuramaisync.CredStore, store kuramaisync.SnapshotStore) *kuramaisync.Coordinator {
	return kuramaisync.NewCoordinator(kuramaisync.CoordinatorConfig{
		Env:            c.env.val,
		Store:          store,
		Creds:          credStore,
		S3Factory:      c.d.s3Factory,
		StateFile:      filepath.Join(dir, c.env.val+".sync_state.json"),
		MaxUserVersion: ledger.CurrentUserVersion,
		Now:            c.d.now,
		Rand:           c.d.rand,
	})
}

func (c *cli) openEnv(ctx context.Context) (*envContext, error) {
	dir, err := c.d.dataDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	credStore, err := c.d.credStore(dir)
	if err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, c.env.val+".db")
	defaults := rules.DefaultSettings()
	store, err := ledger.Open(ctx, dbPath, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		return nil, err
	}
	return &envContext{
		env:    c.env.val,
		dbPath: dbPath,
		creds:  credStore,
		store:  store,
		coord:  c.newCoordinator(dir, credStore, store),
	}, nil
}

func (e *envContext) close() {
	if e != nil && e.store != nil {
		_ = e.store.Close()
	}
}

func printRootHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, `用法：kuramai [--env prod|test] [--json] <子指令> [旗標]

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
  import simple-accounting --file <csv> --map <json> [--preview | --sync]  預覽或原子匯入簡單記帳 CSV
  import prepared --file <json> [--preview | --sync]                       預覽或原子匯入前處理富欄位 JSON
  list [--sync] [--month YYYY-MM] [--limit N]  列出交易
  status [--sync]                         顯示同步與帳本狀態
  categories list [--sync]                列出主類別與子類別（別名：category list）
  categories add ... [--sync]             新增子類別，預設只寫本機（別名：category add）`)
}
