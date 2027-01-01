package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/internal/dpapi"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/reconcile"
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
	localSealer func() (dpapi.Sealer, error)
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
		credStore:   defaultCredStore,
		localSealer: defaultLocalSealer,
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
		c.unparsed = unparsedArgs{args: args[1:]}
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
			v, err := jsonFlagValue(a)
			c.json = v
			if err != nil {
				return nil, false, usageErrorf("%v", err)
			}
			args = args[1:]
		case strings.HasPrefix(a, "-"):
			c.unparsed.ambiguous = true
			return nil, false, usageErrorf("子指令前不認得的旗標：%s", a)
		default:
			return args, false, nil
		}
	}
	c.unparsed = unparsedArgs{}
	return args, false, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)
	d := defaultDeps()
	d.stdin = interruptibleReader(ctx, d.stdin)
	code := execute(ctx, os.Args[1:], d)
	stop()
	os.Exit(code)
}

func execute(ctx context.Context, args []string, d deps) int {
	c := newCLI(d)
	return c.finish(c.run(ctx, args))
}

func (c *cli) run(ctx context.Context, args []string) error {
	if err := rejectInlineSecrets(args); err != nil {
		c.unparsed = unparsedArgs{args: args}
		return err
	}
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
		_, _ = fmt.Fprintf(c.d.stderr, "提示：%s 環境尚未配對憑證，請先執行 kuramai init --env %s，或執行 kuramai pair join --env %s --pair-string - 匯入配對字串。\n", env, env, env)
	case errors.Is(err, kuramaisync.ErrAuthFailed):
		_, _ = fmt.Fprintf(c.d.stderr, "提示：R2 憑證驗證失敗（403），本機帳本已保留。請執行 kuramai rotate-key --env %s --access-key <ID> --secret-key <SECRET> 更新憑證。\n", env)
	}
	if !errors.Is(err, reconcile.ErrUnmappedCounterparty) {
		return
	}
	var revealed *revealedNamesError
	if errors.As(err, &revealed) {
		printUnmapped(c.d.stderr, revealed.names)
	}
	_, _ = fmt.Fprintf(c.d.stderr, "提示：請先執行 kuramai reconcile nickname set --env %s --input <path|-> 設定對象暱稱。reconcile start 加 --show-unmapped 會列出這些對象的真實姓名。\n", env)
}

func (c *cli) dispatch(ctx context.Context, subcmd string, args []string) error {
	switch subcmd {
	case "help":
		printRootHelp(c.d.stdout)
		return flag.ErrHelp
	case "version":
		return c.runVersion(args)
	case "meta":
		return c.runMeta(args)
	case "init":
		return c.runInit(ctx, args)
	case "pair":
		return c.runResource(ctx, "pair", args,
			action{"show", c.runPairShow}, action{"join", c.runPairJoin}, action{"remove", c.runPairRemove})
	case "rotate-key":
		return c.runRotateKey(ctx, args)
	case "sync":
		return c.runSync(ctx, args)
	case "snapshot":
		return c.runResource(ctx, "snapshot", args,
			action{"list", c.runSnapshotList}, action{"inspect", c.runSnapshotInspect}, action{"restore", c.runSnapshotRestore})
	case "backup":
		return c.runBackupCommand(ctx, args)
	case "reconcile":
		return c.runReconcile(ctx, args)
	case "export":
		return c.runExport(ctx, args)
	case "import":
		return c.runImport(ctx, args)
	case "tx":
		return c.runTx(ctx, args)
	case "account":
		return c.runAccount(ctx, args)
	case "category":
		return c.runCategory(ctx, args)
	case "subcategory":
		return c.runSubcategory(ctx, args)
	case "merchant":
		return c.runMerchant(ctx, args)
	case "tag":
		return c.runTag(ctx, args)
	case "budget":
		return c.runBudget(ctx, args)
	case "recurring":
		return c.runRecurring(ctx, args)
	case "batch":
		return c.runResource(ctx, "batch", args, action{"apply", c.runBatchApply})
	case "rate":
		return c.runResource(ctx, "rate", args, action{"get", c.runRateGet}, action{"fill", c.runRateFill})
	case "view":
		return c.runView(ctx, args)
	case "status":
		return c.runStatus(ctx, args)
	default:
		return usageErrorf("不認得的子指令 %q（執行 kuramai help 查看可用指令）", subcmd)
	}
}

type action struct {
	name string
	run  func(context.Context, []string) error
}

func (c *cli) runResource(ctx context.Context, resource string, args []string, actions ...action) error {
	rest, help, err := c.consumeLeadingGlobals(args)
	if err != nil {
		return err
	}
	names := make([]string, len(actions))
	for i, a := range actions {
		names[i] = a.name
	}
	usage := fmt.Sprintf("用法：kuramai %s <%s> --env prod|test [旗標]", resource, strings.Join(names, "|"))
	if help {
		_, _ = fmt.Fprintln(c.d.stdout, usage)
		return flag.ErrHelp
	}
	if len(rest) == 0 {
		return usageErrorf("%s 需要子指令（%s）", resource, usage)
	}
	for _, a := range actions {
		if a.name == rest[0] {
			return a.run(ctx, rest[1:])
		}
	}
	return usageErrorf("%s 沒有這個子指令（%s）", resource, usage)
}

func (c *cli) newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Var(&c.env, "env", "目標環境：prod 或 test（必填，不讀環境變數）")
	fs.BoolFunc("json", "標準輸出只印出單一 JSON 封套", func(raw string) error {
		v, err := strconv.ParseBool(raw)
		if err == nil {
			c.json = v
		}
		return err
	})
	return fs
}

func (c *cli) newEnvFreeFlagSet(name string) *flag.FlagSet {
	fs := c.newFlagSet(name)
	fs.Lookup("env").Usage = "目標環境：prod 或 test（此指令免指定）"
	return fs
}

func (c *cli) parseWithEnv(fs *flag.FlagSet, args []string) error {
	if err := c.parseFlags(fs, args); err != nil {
		return err
	}
	if c.env.val == "" {
		return usageErrorf("必須顯式指定 --env prod 或 --env test")
	}
	return nil
}

type envContext struct {
	env       string
	dbPath    string
	stateFile string
	creds     kuramaisync.CredStore
	store     *ledger.Store
	coord     *kuramaisync.Coordinator
}

func (c *cli) newCoordinator(dir string, credStore kuramaisync.CredStore, store kuramaisync.SnapshotStore) *kuramaisync.Coordinator {
	return kuramaisync.NewCoordinator(kuramaisync.CoordinatorConfig{
		Env:            c.env.val,
		Store:          store,
		Creds:          credStore,
		S3Factory:      c.d.s3Factory,
		StateFile:      c.syncStateFile(dir),
		MaxUserVersion: ledger.CurrentUserVersion,
		Now:            c.d.now,
		Rand:           c.d.rand,
	})
}

func (c *cli) syncStateFile(dir string) string {
	return filepath.Join(dir, c.env.val+".sync_state.json")
}

func (c *cli) ledgerFile(dir string) string {
	return filepath.Join(dir, c.env.val+".db")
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
	dbPath := c.ledgerFile(dir)
	if err := c.dropOrphanedSyncState(dir, dbPath); err != nil {
		return nil, err
	}
	before, stateErr := c.newCoordinator(dir, credStore, nil).State()
	defaults := rules.DefaultSettings()
	store, err := ledger.Open(ctx, dbPath, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		return nil, err
	}
	if stateErr == nil {
		if err := c.dropSyncStateOfEmptyLedger(ctx, dir, store, before); err != nil {
			return nil, errors.Join(err, store.Close())
		}
	}
	return &envContext{
		env:       c.env.val,
		dbPath:    dbPath,
		stateFile: c.syncStateFile(dir),
		creds:     credStore,
		store:     store,
		coord:     c.newCoordinator(dir, credStore, store),
	}, nil
}

func (c *cli) dropOrphanedSyncState(dir, dbPath string) error {
	if _, err := os.Stat(dbPath); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return removeSyncState(c.syncStateFile(dir))
}

func (c *cli) dropSyncStateOfEmptyLedger(ctx context.Context, dir string, store *ledger.Store, before kuramaisync.SyncState) error {
	version, err := store.LedgerVersion(ctx)
	if err != nil || version != 0 || before.SyncedLedgerVersion <= 0 {
		return err
	}
	return removeSyncState(c.syncStateFile(dir))
}

func removeSyncState(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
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
  meta                                    輸出幣別、圖示、帳戶種類等規則常數

須顯式指定 --env prod|test 指令：
  init                                    產生快照金鑰、儲存 R2 憑證並印出復原金鑰
  pair show                               於終端機顯示配對 QR code 與配對字串
  pair join --pair-string -               從標準輸入匯入配對字串並拉取雲端帳本（可改用 --input <path|->；
                                          直接把字串寫在指令裡會留在 shell 歷史）
  pair remove                             解除配對，保留本機帳本
  rotate-key                              輪換快照加密金鑰（可選填新 R2 token）
  sync [--resolve use-remote|force-push]  拉取、產生定期交易、補算外幣並上傳快照
  snapshot list                           列出遠端快照
  snapshot inspect --seq N                檢查指定序號快照的內容，不更動本機帳本
  snapshot restore --seq N                還原指定序號快照
                                          （舊金鑰的快照另帶 --recovery-key -，從標準輸入讀取復原金鑰）
  backup --out <path>                     輸出完整本機 .db 備份檔（加 --include-local <path> --passphrase-stdin
                                          一併輸出加密的本機對帳備份檔）
  backup restore-local --in <path> --passphrase-stdin [--replace]  還原本機對帳備份檔，不更動帳本
  export csv --out <path>                 輸出 UTF-8 無 BOM 之 12 欄交易 CSV
  import simple-accounting --file <csv> --map <json> [--preview | --sync]  預覽或原子匯入簡單記帳 CSV
  import prepared --file <json> [--preview | --sync]                       預覽或原子匯入前處理富欄位 JSON
  status [--sync]                         顯示同步與帳本狀態
  view home --month YYYY-MM [--today YYYY-MM-DD]      一次讀取首頁：月收支、每日交易、預算與連續記帳天數
  view overview --month YYYY-MM [--today YYYY-MM-DD]  一次讀取啟動畫面：設定、使用次數、首頁、付款帳戶與同步狀態
  view calendar --month YYYY-MM           顯示每天的收支淨額
  view stats --tab expense|income|balance --period month|six_month|year|custom [--anchor YYYY-MM|YYYY]
                                          顯示統計（custom 改用 --start 與 --end；另有 --budget-month 與 --today）
  view stats-drill --tab <分頁> --period <期間> [--anchor YYYY-MM|YYYY | --start YYYY-MM-DD --end YYYY-MM-DD]
                                          列出統計底下的交易，另可用 --category、--subcategory、--merchant 與 --bucket 篩選
  view prefill [--subcategory <id>]       一次讀取記帳頁：設定、使用次數與常用品項
  tx get --id <id>                        顯示 1 筆交易
  tx list [--month YYYY-MM] [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--kind <種類>] [--limit N] [--offset N]
                                          列出交易，另可用 --account、--category、--subcategory、--merchant、--tag、
                                          --pending-fill、--is-estimate 與 --include-opening 篩選
  tx search --query <文字> [--limit N]    搜尋交易
  tx add|edit --input <path|->            新增或修改支出、收入、轉帳、兌換與賣出（edit 另帶 --id）
  tx delete --id <id>                     刪除交易
  tx cash-count add|edit|delete           新增、修改或刪除盤點
  tx opening-balance set                  設定付款帳戶的期初餘額與開帳日
  account list                            列出付款帳戶與餘額
  account detail --id <id>                顯示付款帳戶與每月交易
  account balance --id <id> --date <YYYY-MM-DD> --mode count|cost  查詢某一天的帳上餘額
  account add|edit|archive|unarchive      新增、修改、封存或取消封存付款帳戶
  category list|add|edit|archive|unarchive     管理主類別（list 一併列出子類別）
  subcategory list|add|edit|archive|unarchive  管理子類別
  merchant list|add|edit                  管理店家
  tag list|add|edit                       管理標籤
  budget get --month YYYY-MM              顯示預算使用狀況
  budget set --input <path|->             設定每月預算
  budget clear                            清除預算
  recurring list|add|edit|stop|resume     管理定期交易
  recurring generate [--today YYYY-MM-DD] [--sync]  產生到期的定期交易，預設只寫本機
  batch apply --input <path|->            把多筆操作當成 1 次寫入提交，任何 1 筆失敗就全部不寫入
  rate get --currency <幣別> --date <YYYY-MM-DD>  查詢市場匯率（可改用 --input <path|-> 批次查詢）
  rate fill [--sync]                      補算待補算交易，預設只寫本機
  reconcile start --account <id> --file <path> [--format json|csv|pdf] [--profile <id>] [--show-unmapped] [--sync]
                                          匯入對帳單並開始對帳；有密碼的 PDF 另帶 --password-stdin 或 --use-saved-password
  reconcile show|abort --account <id>     顯示或放棄進行中的對帳
  reconcile resolve --account <id> --input <path|->  決定待確認的明細：match、adjust_amount、settle_fx、backfill、ignore
  reconcile refresh --account <id> [--sync]  帳本改變後重新比對，保留仍然適用的決定
  reconcile commit --account <id> [--expected-session <id>] [--expected-revision <id>] [--allow-balance-mismatch] [--sync]
                                          餘額斷言相符時，把全部決定當成 1 次寫入提交
  reconcile nickname list|set|delete|test  管理對象暱稱與本人姓名
  reconcile profile list|set|delete|test   管理對帳單設定檔
  reconcile password list|set|delete       管理保存在 Windows DPAPI 的 PDF 密碼

查詢指令加 --sync 會先拉取。寫入指令預設只寫本機，加 --sync 會先拉取、寫入後上傳；
加 --expected-version N 時，帳本版本不符就不寫入。會動到外幣交易的指令另有
--offline 與可重複的 --rate <幣別>:<YYYY-MM-DD>=<匯率>。`)
}
