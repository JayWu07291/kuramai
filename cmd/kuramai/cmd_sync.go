package main

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

func runSync(ctx context.Context, args []string, env *envFlag, d deps) error {
	fs := newSubFlagSet("kuramai sync", env, d)
	resolve := fs.String("resolve", "", "版本分歧解決方式：use-remote 或 force-push")
	if err := parseWithEnv(fs, args, env); err != nil {
		return err
	}
	var choice kuramaisync.Resolution
	hasResolve := *resolve != ""
	switch *resolve {
	case "":
	case "use-remote":
		choice = kuramaisync.ResolveUseRemote
	case "force-push":
		choice = kuramaisync.ResolveForcePushLocal
	default:
		return usageErrorf("--resolve 只接受 use-remote 或 force-push，收到 %q", *resolve)
	}

	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	var pulled bool
	if hasResolve {
		if err := ec.coord.ResolveDivergence(ctx, choice); err != nil {
			if errors.Is(err, kuramaisync.ErrDiverged) || errors.Is(err, kuramaisync.ErrPreconditionFailed) {
				printDivergenceHint(ec, d)
			}
			return err
		}
		pulled = choice == kuramaisync.ResolveUseRemote
	} else {
		pullRes, err := ec.coord.Pull(ctx)
		if err != nil {
			if errors.Is(err, kuramaisync.ErrDiverged) {
				printDivergenceSummary(d, ec.env, pullRes.Divergence)
			}
			return err
		}
		pulled = pullRes.Updated
	}

	filled, err := ledger.FillPendingRates(ctx, ec.store, d.rateFetcher(), d.now())
	if err != nil {
		return err
	}

	pushRes, err := ec.coord.Push(ctx)
	if err != nil {
		if errors.Is(err, kuramaisync.ErrDiverged) || errors.Is(err, kuramaisync.ErrPreconditionFailed) {
			printDivergenceHint(ec, d)
		}
		return err
	}

	_, _ = fmt.Fprintf(d.stdout, "同步完成（%s）：拉取更新=%t，補算外幣=%d，上傳=%t（seq=%d）\n",
		ec.env, pulled, filled, pushRes.Uploaded, pushRes.Seq)
	return nil
}

func printDivergenceHint(ec *envContext, d deps) {
	if st, err := ec.coord.State(); err == nil {
		printDivergenceSummary(d, ec.env, st.Divergence)
	}
}

func printDivergenceSummary(d deps, env string, info *kuramaisync.DivergenceInfo) {
	if info != nil {
		_, _ = fmt.Fprintf(d.stderr, "版本分歧摘要：本機 seq=%d（%d 筆存活交易），雲端 seq=%d（%d 筆存活交易）\n",
			info.LocalSeq, info.LocalTxCount, info.RemoteSeq, info.RemotePreview.TxCount)
		if info.PreviewError != "" {
			_, _ = fmt.Fprintf(d.stderr, "雲端預覽錯誤：%s\n", info.PreviewError)
		}
	}
	_, _ = fmt.Fprintf(d.stderr, "請擇一執行：kuramai sync --env %s --resolve use-remote 或 kuramai sync --env %s --resolve force-push\n", env, env)
}

func runSnapshots(ctx context.Context, args []string, env *envFlag, d deps) error {
	rest, help, err := consumeLeadingEnv(args, env)
	if err != nil {
		return err
	}
	if help {
		_, _ = fmt.Fprintln(d.stdout, "用法：kuramai snapshots [list|restore] --env prod|test [旗標]")
		return nil
	}
	if len(rest) == 0 {
		return runSnapshotsList(ctx, nil, env, d)
	}
	switch rest[0] {
	case "list":
		return runSnapshotsList(ctx, rest[1:], env, d)
	case "restore":
		return runSnapshotsRestore(ctx, rest[1:], env, d)
	default:
		return usageErrorf("snapshots 不認得的子指令 %q（可用：list、restore）", rest[0])
	}
}

func runSnapshotsList(ctx context.Context, args []string, env *envFlag, d deps) error {
	fs := newSubFlagSet("kuramai snapshots list", env, d)
	if err := parseWithEnv(fs, args, env); err != nil {
		return err
	}
	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	snaps, err := ec.coord.ListSnapshots(ctx)
	if err != nil {
		return err
	}
	if len(snaps) == 0 {
		_, _ = fmt.Fprintln(d.stdout, "遠端目前沒有快照。")
		return nil
	}
	for _, s := range snaps {
		_, _ = fmt.Fprintf(d.stdout, "seq=%d\t%s\t%d bytes\t%s\n",
			s.Seq, s.LastModified.UTC().Format("2006-01-02T15:04:05Z"), s.Size, s.ObjectKey)
	}
	return nil
}

func runSnapshotsRestore(ctx context.Context, args []string, env *envFlag, d deps) error {
	fs := newSubFlagSet("kuramai snapshots restore", env, d)
	seq := fs.Uint64("seq", 0, "要還原的快照序號（必填，正整數）")
	recoveryKey := fs.String("recovery-key", "", "還原舊金鑰快照用的復原金鑰（選填）")
	if err := parseWithEnv(fs, args, env); err != nil {
		return err
	}
	if *seq == 0 {
		return usageErrorf("snapshots restore 必須指定正整數 --seq")
	}

	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	if err := ec.coord.RestoreSnapshot(ctx, *seq, strings.TrimSpace(*recoveryKey)); err != nil {
		return err
	}
	st, _ := ec.coord.State()
	_, _ = fmt.Fprintf(d.stdout, "已還原快照 seq=%d，並上傳為最新快照 seq=%d。\n", *seq, st.SyncedSeq)
	return nil
}

func runBackup(ctx context.Context, args []string, env *envFlag, d deps) error {
	fs := newSubFlagSet("kuramai backup", env, d)
	out := fs.String("out", "", "輸出 .db 備份檔路徑（必填）")
	if err := parseWithEnv(fs, args, env); err != nil {
		return err
	}
	if strings.TrimSpace(*out) == "" {
		return usageErrorf("backup 必須指定 --out <path>")
	}

	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	raw, ver, err := ec.store.SnapshotBytes(ctx)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, raw, 0o600); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(d.stdout, "已輸出備份檔 %s（%d bytes，ledger_version=%d）。\n", *out, len(raw), ver)
	return nil
}

func runExport(ctx context.Context, args []string, env *envFlag, d deps) error {
	rest, help, err := consumeLeadingEnv(args, env)
	if err != nil {
		return err
	}
	if help {
		_, _ = fmt.Fprintln(d.stdout, "用法：kuramai export csv --env prod|test --out <path>")
		return nil
	}
	if len(rest) == 0 || rest[0] != "csv" {
		return usageErrorf("export 目前只支援 csv（用法：kuramai export csv --env prod|test --out <path>）")
	}
	fs := newSubFlagSet("kuramai export csv", env, d)
	out := fs.String("out", "", "輸出 CSV 檔案路徑（必填）")
	if err := parseWithEnv(fs, rest[1:], env); err != nil {
		return err
	}
	if strings.TrimSpace(*out) == "" {
		return usageErrorf("export csv 必須指定 --out <path>")
	}

	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	rows, err := ec.store.ExportTransactions(ctx)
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
			exportKindLabel(r.Kind),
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
	_, _ = fmt.Fprintf(d.stdout, "已匯出 %d 筆交易至 %s。\n", len(rows), *out)
	return nil
}

func exportKindLabel(k rules.Kind) string {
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
