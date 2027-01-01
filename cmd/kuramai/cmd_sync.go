package main

import (
	"cmp"
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/reconcile"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

const maxRecurringRetries = 2

func (c *cli) runSync(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai sync")
	resolve := fs.String("resolve", "", "版本分歧解決方式：use-remote 或 force-push")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	var run func(context.Context, *envContext, *cliproto.SyncRunResult) error
	switch cliproto.SyncResolution(*resolve) {
	case cliproto.ResolveNone:
		run = c.syncNormal
	case cliproto.ResolveUseRemote:
		run = c.syncUseRemote
	case cliproto.ResolveForcePush:
		run = c.syncForcePush
	default:
		return usageErrorf("--resolve 只接受 use-remote 或 force-push，收到 %q", *resolve)
	}

	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	data := cliproto.SyncRunResult{Env: cliproto.Env(ec.env)}
	if err = run(ctx, ec, &data); err == nil && !data.Uploaded {
		ec.coord.CleanupIfDue(ctx)
	}
	return c.finishSync(ctx, ec, data, err)
}

func (c *cli) syncNormal(ctx context.Context, ec *envContext, data *cliproto.SyncRunResult) error {
	pulled, err := pull(ctx, ec)
	data.PullUpdated, data.Seq = pulled.Updated, pulled.RemoteSeq
	if err != nil {
		return err
	}
	if err := c.catchUp(ctx, ec, data); err != nil {
		return err
	}
	return push(ctx, ec, &data.Uploaded, &data.Seq)
}

func (c *cli) syncForcePush(ctx context.Context, ec *envContext, data *cliproto.SyncRunResult) error {
	if err := ec.ensureSyncStateMatchesLedger(ctx); err != nil {
		return err
	}
	st, err := ec.coord.State()
	if err != nil {
		return err
	}
	data.Seq = st.SyncedSeq
	if st.Status == kuramaisync.StatusDiverged {
		if err := c.catchUp(ctx, ec, data); err != nil {
			return err
		}
	}
	pushed, err := ec.coord.ResolveDivergence(ctx, kuramaisync.ResolveForcePushLocal)
	data.Uploaded = pushed.Uploaded
	if pushed.Uploaded {
		data.Seq = pushed.Seq
	}
	if err != nil {
		return newSyncFailure(ctx, ec, err, pushed.Divergence)
	}
	return nil
}

func (c *cli) syncUseRemote(ctx context.Context, ec *envContext, data *cliproto.SyncRunResult) error {
	if err := ec.ensureSyncStateMatchesLedger(ctx); err != nil {
		return err
	}
	adopted, err := ec.coord.ResolveDivergence(ctx, kuramaisync.ResolveUseRemote)
	data.PullUpdated, data.Seq = adopted.Swapped, adopted.Seq
	if err != nil {
		return newSyncFailure(ctx, ec, err, nil)
	}
	if err := c.catchUp(ctx, ec, data); err != nil || data.GeneratedRecurring+data.FilledRates == 0 {
		return err
	}
	return push(ctx, ec, &data.Uploaded, &data.Seq)
}

func (c *cli) catchUp(ctx context.Context, ec *envContext, data *cliproto.SyncRunResult) error {
	now := c.d.now()
	fill := func() (int, error) {
		filled, err := ledger.FillPendingRates(ctx, ec.store, c.d.rateFetcher(), now)
		data.FilledRates += filled
		return filled, err
	}
	for retries := 0; ; retries++ {
		generated, err := ec.store.GenerateDueRecurring(ctx, rates.TodayAt(now), now)
		data.GeneratedRecurring += generated
		if err == nil {
			break
		}
		if _, required, _ := splitMissingRates(err); len(required) == 0 || retries == maxRecurringRetries {
			return err
		}
		if filled, ferr := fill(); ferr != nil || filled == 0 {
			return cmp.Or(ferr, err)
		}
	}
	_, err := fill()
	return err
}

func (c *cli) finishSync(ctx context.Context, ec *envContext, data cliproto.SyncRunResult, err error) error {
	version, verr := ec.store.LedgerVersion(context.WithoutCancel(ctx))
	if verr != nil {
		err = errors.Join(err, verr)
	}
	if changed := data.PullUpdated || data.GeneratedRecurring > 0 || data.FilledRates > 0 || data.Uploaded; err != nil && !changed {
		return err
	}
	data.LedgerVersion = version
	res := result{
		data: data,
		sync: &cliproto.SyncResult{PullUpdated: data.PullUpdated, Uploaded: data.Uploaded, Seq: data.Seq},
		text: func(w io.Writer) {
			status := "同步完成"
			if err != nil {
				status = "同步未完成"
			}
			_, _ = fmt.Fprintf(w, "%s（%s）：拉取更新=%t，定期交易=%d，補算外幣=%d，上傳=%t（seq=%d）\n",
				status, data.Env, data.PullUpdated, data.GeneratedRecurring, data.FilledRates, data.Uploaded, data.Seq)
		},
	}
	if err != nil {
		res.sync.Error = protoError(err)
		return &partialError{result: res, err: err, notice: syncIncompleteNotice(ec.env, res.sync)}
	}
	c.emit(res)
	return nil
}

func syncIncompleteNotice(env string, sync *cliproto.SyncResult) string {
	if sync.Uploaded {
		return fmt.Sprintf("快照 seq=%d 已經上傳，但後續步驟沒有完成。請執行 kuramai status --env %s 檢查同步狀態。", sync.Seq, env)
	}
	return fmt.Sprintf("本機帳本已經變更，但雲端同步沒有完成。請執行 kuramai sync --env %s 補傳。", env)
}

type snapshotInspector struct {
	kuramaisync.SnapshotStore
	dir string
}

func (s snapshotInspector) InspectBytes(ctx context.Context, rawDB []byte, maxUserVersion int) (userVersion int, txCount int, err error) {
	dir, err := os.MkdirTemp(s.dir, "inspect-*")
	if err != nil {
		return 0, 0, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	scratch, err := ledger.Open(ctx, filepath.Join(dir, "scratch.db"), ledger.OpenOptions{})
	if err != nil {
		return 0, 0, err
	}
	defer func() { err = errors.Join(err, scratch.Close()) }()
	return scratch.InspectBytes(ctx, rawDB, maxUserVersion)
}

func addSeqFlag(fs *flag.FlagSet, usage string) *uint64 {
	var seq uint64
	fs.Func("seq", usage, func(raw string) error {
		v, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return errors.New("必須是十進位正整數")
		}
		seq = v
		return nil
	})
	return &seq
}

func addRecoveryKeyFlag(fs *flag.FlagSet, purpose string) *string {
	return fs.String("recovery-key", "", purpose+"舊金鑰快照用的復原金鑰（選填）；建議用 - 從標準輸入讀取，直接寫在指令裡會留在 shell 歷史")
}

func (c *cli) readRecoveryKey(fromFlag string) (string, error) {
	if fromFlag != "-" {
		return strings.TrimSpace(fromFlag), nil
	}
	piped, err := c.readStdinText()
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(piped)
	if key == "" {
		return "", usageErrorf("--recovery-key - 必須從標準輸入提供復原金鑰")
	}
	return key, nil
}

func addTempDirFlag(fs *flag.FlagSet) *string {
	var dir string
	fs.Func("temp-dir", "存放解密後暫存檔的既有目錄，指令不會刪除這個目錄（選填，預設在資料目錄建立並清除）", func(raw string) error {
		info, err := os.Lstat(raw)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return errors.New("目錄不存在")
		case err != nil:
			return err
		case !info.IsDir():
			return errors.New("必須是目錄，不接受檔案或符號連結")
		}
		dir = raw
		return nil
	})
	return &dir
}

func (c *cli) cloudOnlyCoordinator(tempDir string) (*kuramaisync.Coordinator, error) {
	dir, err := c.d.dataDir()
	if err != nil {
		return nil, err
	}
	credStore, err := c.d.credStore(dir)
	if err != nil {
		return nil, err
	}
	return c.newCoordinator(dir, credStore, snapshotInspector{dir: cmp.Or(tempDir, dir)}), nil
}

func (c *cli) runSnapshotList(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai snapshot list")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	coord, err := c.cloudOnlyCoordinator("")
	if err != nil {
		return err
	}

	snaps, err := coord.ListSnapshots(ctx)
	if err != nil {
		return &syncFailure{err: err}
	}
	data := cliproto.SnapshotListResult{Snapshots: make([]cliproto.Snapshot, len(snaps))}
	for i, s := range snaps {
		data.Snapshots[i] = protoSnapshot(s)
	}
	c.emit(result{data: data, text: func(w io.Writer) { printSnapshots(w, data.Snapshots) }})
	return nil
}

func protoSnapshot(s kuramaisync.SnapshotSummary) cliproto.Snapshot {
	return cliproto.Snapshot{Seq: s.Seq, LastModified: s.LastModified.UTC(), SizeBytes: s.Size, ObjectKey: s.ObjectKey}
}

func printSnapshots(w io.Writer, snaps []cliproto.Snapshot) {
	if len(snaps) == 0 {
		_, _ = fmt.Fprintln(w, "遠端目前沒有快照。")
		return
	}
	for _, s := range snaps {
		_, _ = fmt.Fprintf(w, "seq=%d\t%s\t%d bytes\t%s\n",
			s.Seq, s.LastModified.Format("2006-01-02T15:04:05Z"), s.SizeBytes, s.ObjectKey)
	}
}

func (c *cli) runSnapshotInspect(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai snapshot inspect")
	seq := addSeqFlag(fs, "要檢查的快照序號（必填，正整數）")
	recoveryKey := addRecoveryKeyFlag(fs, "檢查")
	tempDir := addTempDirFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if *seq == 0 {
		return usageErrorf("snapshot inspect 必須指定正整數 --seq")
	}
	key, err := c.readRecoveryKey(*recoveryKey)
	if err != nil {
		return err
	}
	coord, err := c.cloudOnlyCoordinator(*tempDir)
	if err != nil {
		return err
	}
	preview, err := coord.InspectSnapshot(ctx, *seq, key)
	if err != nil {
		return &syncFailure{err: err}
	}
	data := cliproto.SnapshotInspectResult{
		Snapshot: protoSnapshot(preview.SnapshotSummary), KeyID: preview.KeyID, UserVersion: preview.UserVersion, TxCount: preview.TxCount,
	}
	c.emit(result{data: data, text: func(w io.Writer) {
		printSnapshots(w, []cliproto.Snapshot{data.Snapshot})
		_, _ = fmt.Fprintf(w, "存活交易：%d 筆\nkey_id：%s\nuser_version：%d\n", data.TxCount, data.KeyID, data.UserVersion)
	}})
	return nil
}

func (c *cli) runSnapshotRestore(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai snapshot restore")
	seq := addSeqFlag(fs, "要還原的快照序號（必填，正整數）")
	recoveryKey := addRecoveryKeyFlag(fs, "還原")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if *seq == 0 {
		return usageErrorf("snapshot restore 必須指定正整數 --seq")
	}
	key, err := c.readRecoveryKey(*recoveryKey)
	if err != nil {
		return err
	}

	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	restored, err := ec.coord.RestoreSnapshot(ctx, *seq, key)
	if err != nil && !restored.Uploaded {
		return newSyncFailure(ctx, ec, err, restored.Divergence)
	}
	if err != nil {
		err = newSyncFailure(ctx, ec, err, nil)
	}
	version, verr := ec.store.LedgerVersion(context.WithoutCancel(ctx))
	data := cliproto.SnapshotRestoreResult{RestoredSeq: *seq, Seq: restored.Seq, LedgerVersion: version}
	text, notice := "已還原快照 seq=%d，並上傳為最新快照 seq=%d。\n",
		fmt.Sprintf("快照已經還原並上傳，但後續步驟沒有完成。不得重複還原，請執行 kuramai status --env %s 檢查同步狀態。", ec.env)
	if !restored.Swapped {
		text, notice = "快照 seq=%d 已上傳為最新快照 seq=%d，但本機還原未完成。\n",
			fmt.Sprintf("雲端已經有還原後的快照，但本機帳本沒有替換。不得重複還原，請執行 kuramai sync --env %s 更新本機帳本。", ec.env)
	}
	res := result{data: data, text: func(w io.Writer) { _, _ = fmt.Fprintf(w, text, data.RestoredSeq, data.Seq) }}
	if err := errors.Join(err, verr); err != nil {
		return &partialError{result: res, err: err, notice: notice}
	}
	c.emit(res)
	return nil
}

func (c *cli) runBackupCommand(ctx context.Context, args []string) error {
	if rest, _, err := c.consumeLeadingGlobals(args); err == nil && len(rest) > 0 && rest[0] == "restore-local" {
		return c.runBackupRestoreLocal(ctx, rest[1:])
	}
	return c.runBackup(ctx, args)
}

func (c *cli) runBackup(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai backup")
	out := fs.String("out", "", "輸出 .db 備份檔路徑（必填）")
	var local string
	fs.Func("include-local", "一併輸出加密的本機對帳備份檔到這個路徑，必須帶 --passphrase-stdin（選填）", func(raw string) error {
		if strings.TrimSpace(raw) == "" {
			return errors.New("必須是檔案路徑")
		}
		local = raw
		return nil
	})
	passphraseStdin := fs.Bool("passphrase-stdin", false, "從標準輸入讀取本機對帳備份檔的密碼")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	switch {
	case strings.TrimSpace(*out) == "":
		return usageErrorf("backup 必須指定 --out <path>")
	case (local != "") != *passphraseStdin:
		return usageErrorf("--include-local 與 --passphrase-stdin 必須一起傳入")
	}
	files, err := c.openBackupTargets(*out, local)
	if err != nil {
		return err
	}
	defer closeBackupFiles(files)
	var passphrase string
	if local != "" {
		if passphrase, err = c.readSecret("--passphrase-stdin", "備份密碼"); err != nil {
			return err
		}
	}

	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	contents, version, err := c.readBackup(ctx, ec.store, passphrase)
	if err != nil {
		return err
	}
	for i, f := range files {
		if err := f.stage(contents[i]); err != nil {
			return err
		}
	}
	data := cliproto.BackupResult{LedgerVersion: version}
	res := func() result { return result{data: data, text: func(w io.Writer) { printBackup(w, data) }} }
	if err := files[0].publish(); err != nil {
		return err
	}
	data.Path, data.SizeBytes = *out, int64(len(contents[0]))
	if local != "" {
		if err := files[1].publish(); err != nil {
			return &partialError{result: res(), err: err, notice: "帳本備份檔已經輸出，但本機對帳備份檔沒有輸出。請排除問題後重新執行同一個備份指令。"}
		}
		data.LocalPath, data.LocalSizeBytes = local, int64(len(contents[1]))
	}
	c.emit(res())
	return nil
}

func (c *cli) readBackup(ctx context.Context, store *ledger.Store, passphrase string) (contents [2][]byte, version int64, err error) {
	if passphrase == "" {
		contents[0], version, err = store.SnapshotBytes(ctx)
		return contents, version, err
	}
	drafts, err := c.openReconcileStore()
	if err != nil {
		return contents, 0, err
	}
	err = drafts.WithLock(func(locked reconcile.LockedStore) error {
		var err error
		if contents[0], version, err = store.SnapshotBytes(ctx); err != nil {
			return err
		}
		contents[1], err = locked.ExportBundle(passphrase)
		return err
	})
	return contents, version, err
}

func printBackup(w io.Writer, data cliproto.BackupResult) {
	_, _ = fmt.Fprintf(w, "已輸出備份檔 %s（%d bytes，ledger_version=%d）。\n", data.Path, data.SizeBytes, data.LedgerVersion)
	if data.LocalPath != "" {
		_, _ = fmt.Fprintf(w, "已輸出加密的本機對帳備份檔 %s（%d bytes），不含進行中的對帳和保存的 PDF 密碼。\n", data.LocalPath, data.LocalSizeBytes)
	}
}

func (c *cli) runBackupRestoreLocal(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai backup restore-local")
	in := fs.String("in", "", "加密的本機對帳備份檔路徑（必填）")
	passphraseStdin := fs.Bool("passphrase-stdin", false, "從標準輸入讀取備份密碼（必填）")
	replace := fs.Bool("replace", false, "這個環境已經有本機對帳資料時，用備份檔取代，並放棄進行中的對帳（保存的 PDF 密碼會留著）")
	if err := c.parseRequired(fs, args, "in"); err != nil {
		return err
	}
	if !*passphraseStdin {
		return usageErrorf("backup restore-local 必須帶 --passphrase-stdin，從標準輸入提供備份密碼")
	}
	passphrase, err := c.readSecret("--passphrase-stdin", "備份密碼")
	if err != nil {
		return err
	}
	raw, err := readBounded(*in, "本機對帳備份檔", reconcile.MaxBundleBytes)
	if err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	if err := store.ImportBundle(raw, passphrase, reconcile.ImportOptions{Replace: *replace}); err != nil {
		switch {
		case errors.Is(err, reconcile.ErrIncorrectPassword):
			return &codedError{cliproto.CodeBundleWrongPassword, errors.New("備份密碼不正確，或備份檔已經損毀")}
		case errors.Is(err, reconcile.ErrStoreNotEmpty):
			return fmt.Errorf("%w，確定要取代時請加 --replace", err)
		}
		return withFallbackCode(cliproto.CodeCorruptBundle, err)
	}
	data := cliproto.BackupRestoreLocalResult{Env: cliproto.Env(c.env.val), Path: *in, SizeBytes: int64(len(raw))}
	c.emit(result{data: data, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "已從 %s 還原 %s 的本機對帳資料，帳本沒有變更。\n", data.Path, data.Env)
	}})
	return nil
}

func (c *cli) runExport(ctx context.Context, args []string) error {
	rest, help, err := c.consumeLeadingGlobals(args)
	if err != nil {
		return err
	}
	if help {
		_, _ = fmt.Fprintln(c.d.stdout, "用法：kuramai export csv --env prod|test --out <path>")
		return flag.ErrHelp
	}
	if len(rest) == 0 || rest[0] != "csv" {
		return usageErrorf("export 目前只支援 csv（用法：kuramai export csv --env prod|test --out <path>）")
	}
	fs := c.newFlagSet("kuramai export csv")
	out := fs.String("out", "", "輸出 CSV 檔案路徑（必填）")
	if err := c.parseWithEnv(fs, rest[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*out) == "" {
		return usageErrorf("export csv 必須指定 --out <path>")
	}

	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	rows, stamp, err := ec.store.ReadExportTransactions(ctx)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	header := []string{"交易日", "類型", "主類別", "子類別", "店家", "品項", "台幣金額", "原幣金額", "幣別", "付款帳戶", "標籤", "備註"}
	if err := w.Write(header); err != nil {
		_ = f.Close()
		return err
	}
	for _, r := range rows {
		rec := []string{
			r.Date,
			kindLabel(r.Kind),
			r.CategoryName,
			r.SubcategoryName,
			r.MerchantName,
			r.Item,
			formatMilli(r.TWDAmount),
			formatMilli(r.OrigAmount),
			r.OrigCurrency,
			r.AccountLabel,
			r.Tags,
			r.Note,
		}
		if err := w.Write(rec); err != nil {
			_ = f.Close()
			return err
		}
	}
	w.Flush()
	if err := errors.Join(w.Error(), f.Close()); err != nil {
		return err
	}
	data := cliproto.ExportCSVResult{Path: *out, Count: len(rows), LedgerVersion: stamp.Version}
	c.emit(result{data: data, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "已匯出 %d 筆交易至 %s。\n", data.Count, data.Path)
	}})
	return nil
}

func kindLabel(k rules.Kind) string {
	switch k {
	case rules.KindExpense:
		return "支出"
	case rules.KindIncome:
		return "收入"
	case rules.KindTransfer:
		return "轉帳"
	case rules.KindCashCount:
		return "盤點"
	case rules.KindOpeningBalance:
		return "期初餘額"
	default:
		return string(k)
	}
}

func formatMilli(v int64) string {
	if v == 0 {
		return "0"
	}
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	whole := v / rules.AmountScale
	frac := v % rules.AmountScale
	if frac == 0 {
		return sign + strconv.FormatInt(whole, 10)
	}
	fracStr := strings.TrimRight(fmt.Sprintf("%03d", frac), "0")
	return sign + strconv.FormatInt(whole, 10) + "." + fracStr
}
