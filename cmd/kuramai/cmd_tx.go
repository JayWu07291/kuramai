package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

const defaultListLimit = 50

func (c *cli) runTx(ctx context.Context, args []string) error {
	return c.runResource(ctx, "tx", args,
		action{"get", c.runTxGet}, action{"list", c.runTxList}, action{"search", c.runTxSearch},
		action{"add", c.runTxAdd}, action{"edit", c.runTxEdit}, action{"delete", c.runTxDelete},
		action{"cash-count", c.runCashCount}, action{"opening-balance", c.runOpeningBalance})
}

func (c *cli) runCashCount(ctx context.Context, args []string) error {
	return c.runResource(ctx, "tx cash-count", args,
		action{"add", c.runCashCountAdd}, action{"edit", c.runCashCountEdit}, action{"delete", c.runCashCountDelete})
}

func (c *cli) runOpeningBalance(ctx context.Context, args []string) error {
	return c.runResource(ctx, "tx opening-balance", args, action{"set", c.runOpeningBalanceSet})
}

func addReadSyncFlag(fs *flag.FlagSet) *bool {
	return fs.Bool("sync", false, "查詢前先從 R2 拉取（不補算、不上傳）")
}

func runRead[T any](ctx context.Context, c *cli, doSync bool, unread func(version int64) T, read func(*envContext) (T, error), text func(io.Writer, T)) error {
	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()
	sync, err := pullFirst(ctx, ec, doSync)
	if err != nil {
		return stoppedAfterPull(ctx, ec, sync, err, unread)
	}
	data, err := read(ec)
	if err != nil {
		return stoppedAfterPull(ctx, ec, sync, err, unread)
	}
	c.emit(result{data: data, text: func(w io.Writer) { text(w, data) }})
	return nil
}

func checkMonthFlag(name, month string) error {
	if _, err := time.Parse("2006-01", month); err != nil {
		return usageErrorf("--%s 必須是 YYYY-MM，收到 %q", name, month)
	}
	return nil
}

func checkDateFlag(name, date string) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return usageErrorf("--%s 必須是 YYYY-MM-DD 格式的日期，收到 %q", name, date)
	}
	return nil
}

func (c *cli) runTxGet(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai tx get")
	id := fs.String("id", "", "交易 ID（必填）")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" {
		return usageErrorf("tx get 必須指定 --id")
	}
	var tv view.TransactionView
	return runRead(ctx, c, *doSync, func(version int64) cliproto.TxGetResult {
		return cliproto.TxGetResult{LedgerVersion: version}
	}, func(ec *envContext) (cliproto.TxGetResult, error) {
		var stamp view.ReadStamp
		var err error
		if tv, stamp, err = ec.store.ReadTransaction(ctx, *id); err != nil {
			return cliproto.TxGetResult{}, err
		}
		tx := protoTransaction(tv)
		return cliproto.TxGetResult{LedgerVersion: stamp.Version, Transaction: &tx}, nil
	}, func(w io.Writer, _ cliproto.TxGetResult) { printTransactions(w, []view.TransactionView{tv}) })
}

func addBoolFilter(fs *flag.FlagSet, dst **bool, name, usage string) {
	fs.Func(name, usage, func(raw string) error {
		if raw != "true" && raw != "false" {
			return errors.New("必須是 true 或 false")
		}
		v := raw == "true"
		*dst = &v
		return nil
	})
}

func (c *cli) runTxList(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai tx list")
	doSync := addReadSyncFlag(fs)
	var f view.TxFilter
	fs.StringVar(&f.Month, "month", "", "只列指定月份（YYYY-MM）")
	fs.StringVar(&f.DateFrom, "from", "", "只列這個交易日以後（YYYY-MM-DD，含當天）")
	fs.StringVar(&f.DateTo, "to", "", "只列這個交易日以前（YYYY-MM-DD，含當天）")
	fs.StringVar((*string)(&f.Kind), "kind", "", "交易種類：expense、income、transfer、cash_count 或 opening_balance")
	fs.StringVar(&f.AccountID, "account", "", "付款帳戶 ID（轉帳比對轉出和轉入）")
	fs.StringVar(&f.CategoryID, "category", "", "主類別 ID")
	fs.StringVar(&f.SubcategoryID, "subcategory", "", "子類別 ID")
	fs.StringVar(&f.MerchantID, "merchant", "", "店家 ID")
	fs.StringVar(&f.TagID, "tag", "", "標籤 ID")
	addBoolFilter(fs, &f.PendingFill, "pending-fill", "是否待補算：true 或 false")
	addBoolFilter(fs, &f.IsEstimate, "is-estimate", "是否為估算金額：true 或 false")
	fs.BoolVar(&f.IncludeOpening, "include-opening", false, "一併列出期初餘額")
	fs.IntVar(&f.Limit, "limit", defaultListLimit, "最多顯示筆數")
	fs.IntVar(&f.Offset, "offset", 0, "略過前幾筆")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if err := checkFilter(&f); err != nil {
		return err
	}
	var txs []view.TransactionView
	return runRead(ctx, c, *doSync, func(version int64) cliproto.TxListResult {
		return cliproto.TxListResult{LedgerVersion: version}
	}, func(ec *envContext) (cliproto.TxListResult, error) {
		var stamp view.ReadStamp
		var err error
		txs, stamp, err = ec.store.ReadFilteredTransactions(ctx, f)
		return cliproto.TxListResult{LedgerVersion: stamp.Version, Transactions: protoTransactions(txs)}, err
	}, func(w io.Writer, _ cliproto.TxListResult) { printTransactions(w, txs) })
}

func checkFilter(f *view.TxFilter) error {
	if f.Month != "" {
		if err := checkMonthFlag("month", f.Month); err != nil {
			return err
		}
	}
	for _, bound := range []struct{ name, date string }{{"from", f.DateFrom}, {"to", f.DateTo}} {
		if bound.date == "" {
			continue
		}
		if err := checkDateFlag(bound.name, bound.date); err != nil {
			return err
		}
	}
	switch {
	case f.DateFrom != "" && f.DateTo != "" && f.DateFrom > f.DateTo:
		return usageErrorf("--from %s 不得晚於 --to %s", f.DateFrom, f.DateTo)
	case f.Kind != "" && !slices.Contains(metaTxKinds, f.Kind):
		return usageErrorf("--kind 只接受 expense、income、transfer、cash_count 或 opening_balance，收到 %q", f.Kind)
	case f.Limit <= 0:
		return usageErrorf("--limit 必須是正整數，收到 %d", f.Limit)
	case f.Offset < 0:
		return usageErrorf("--offset 不得是負數，收到 %d", f.Offset)
	}
	f.IncludeOpening = f.IncludeOpening || f.Kind == rules.KindOpeningBalance
	return nil
}

func protoTransactions(txs []view.TransactionView) []cliproto.Transaction {
	out := make([]cliproto.Transaction, len(txs))
	for i, tv := range txs {
		out[i] = protoTransaction(tv)
	}
	return out
}

func (c *cli) runTxSearch(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai tx search")
	doSync := addReadSyncFlag(fs)
	query := fs.String("query", "", "要找的文字，比對品項、備註、店家、子類別、付款帳戶和標籤（必填）")
	limit := fs.Int("limit", defaultListLimit, "最多顯示筆數")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*query) == "" {
		return usageErrorf("tx search 必須指定 --query")
	}
	if *limit <= 0 {
		return usageErrorf("--limit 必須是正整數，收到 %d", *limit)
	}
	var found view.SearchResult
	return runRead(ctx, c, *doSync, func(version int64) cliproto.TxSearchResult {
		return cliproto.TxSearchResult{LedgerVersion: version, Query: *query}
	}, func(ec *envContext) (cliproto.TxSearchResult, error) {
		var err error
		found, err = ec.store.ReadSearch(ctx, view.SearchRequest{Query: *query, Limit: *limit})
		return cliproto.TxSearchResult{LedgerVersion: found.Stamp.Version, Query: *query, Transactions: protoTransactions(found.Rows)}, err
	}, func(w io.Writer, _ cliproto.TxSearchResult) { printTransactions(w, found.Rows) })
}

func writtenTransaction(ctx context.Context, store *ledger.Store, done committed, drafted draftedOperation) (cliproto.TxWriteResult, error) {
	data := cliproto.TxWriteResult{
		LedgerVersion: done.version, ID: drafted.id, IdempotentReplay: drafted.replay != nil, ChangedTransactionIDs: done.txIDs,
	}
	if drafted.replay == nil {
		written, err := readTransactionAt(ctx, store, drafted.id, done.version)
		if errors.Is(err, view.ErrNotFound) {
			current, versionErr := store.LedgerVersion(ctx)
			if versionErr != nil {
				return data, versionErr
			}
			if current != done.version {
				return data, versionConflict(current, done.version)
			}
		}
		if err != nil {
			return data, err
		}
		drafted.replay = &written
	}
	tx := protoTransaction(*drafted.replay)
	data.Transaction = &tx
	return data, nil
}

func (c *cli) writeTransaction(ctx context.Context, w *writeFlags, verb string, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.TxWriteResult {
		return cliproto.TxWriteResult{LedgerVersion: version, ChangedTransactionIDs: []string{}}
	}, writtenTransaction, func(w io.Writer, data cliproto.TxWriteResult, sync *cliproto.SyncResult) {
		if data.IdempotentReplay {
			_, _ = fmt.Fprintf(w, "交易 %s 已經存在且內容相同，沒有重複寫入。\n", data.ID)
			return
		}
		item := ""
		if data.Transaction != nil {
			item = data.Transaction.Item
		}
		_, _ = io.WriteString(w, settingText(verb, transactionLabel, cliproto.NamedRef{ID: data.ID, Name: item}, sync))
	})
}

func (c *cli) removeTransaction(ctx context.Context, w *writeFlags, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.TxDeleteResult {
		return cliproto.TxDeleteResult{LedgerVersion: version, ChangedTransactionIDs: []string{}}
	}, func(_ context.Context, _ *ledger.Store, done committed, drafted draftedOperation) (cliproto.TxDeleteResult, error) {
		return cliproto.TxDeleteResult{LedgerVersion: done.version, ID: drafted.id, ChangedTransactionIDs: done.txIDs}, nil
	}, func(w io.Writer, data cliproto.TxDeleteResult, sync *cliproto.SyncResult) {
		_, _ = fmt.Fprintf(w, "已刪除交易 %s，%s。\n", data.ID, uploadStatus(sync))
	})
}

func (c *cli) runTxAdd(ctx context.Context, args []string) error {
	var req cliproto.TxAddRequest
	w := c.newWriteFlags("kuramai tx add").withRates()
	if err := w.parse(args, &req); err != nil {
		return err
	}
	return c.writeTransaction(ctx, w, "新增", req)
}

func (c *cli) runTxEdit(ctx context.Context, args []string) error {
	var req cliproto.TxEditRequest
	w := c.newWriteFlags("kuramai tx edit").withRates().withTarget(transactionLabel)
	if err := w.parseEdit(args, &req, &req.ID); err != nil {
		return err
	}
	return c.writeTransaction(ctx, w, "修改", req)
}

func (c *cli) runTxDelete(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai tx delete").withRates().withTarget(transactionLabel)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.removeTransaction(ctx, w, cliproto.TxDeleteRequest{ID: w.target})
}

func (c *cli) runCashCountAdd(ctx context.Context, args []string) error {
	var req cliproto.CashCountAddRequest
	w := c.newWriteFlags("kuramai tx cash-count add").withRates()
	w.optional(&req.ID, "id", "呼叫端指定的交易 ID，重送時不會重複寫入（選填）")
	w.text(&req.AccountID, "account", "付款帳戶 ID（必填）")
	w.text(&req.Date, "date", "盤點日 YYYY-MM-DD（必填）")
	w.optionalMilli(&req.ActualAmountMilli, "actual-amount-milli", "實際金額，千分之一單位的整數（必填）")
	if err := w.parse(args, &req); err != nil {
		return err
	}
	return c.writeTransaction(ctx, w, "新增", req)
}

func (c *cli) runCashCountEdit(ctx context.Context, args []string) error {
	var req cliproto.CashCountEditRequest
	w := c.newWriteFlags("kuramai tx cash-count edit").withRates().withTarget(transactionLabel)
	w.optional(&req.AccountID, "account", "付款帳戶 ID（盤點不能換帳戶）")
	w.optional(&req.Date, "date", "盤點日 YYYY-MM-DD")
	w.optionalMilli(&req.ActualAmountMilli, "actual-amount-milli", "實際金額，千分之一單位的整數")
	if err := w.parseEdit(args, &req, &req.ID); err != nil {
		return err
	}
	return c.writeTransaction(ctx, w, "修改", req)
}

func (c *cli) runCashCountDelete(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai tx cash-count delete").withRates().withTarget("盤點")
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.removeTransaction(ctx, w, cliproto.CashCountDeleteRequest{ID: w.target})
}

func (c *cli) runOpeningBalanceSet(ctx context.Context, args []string) error {
	var req cliproto.OpeningBalanceSetRequest
	w := c.newWriteFlags("kuramai tx opening-balance set").withRates()
	w.text(&req.AccountID, "account", "付款帳戶 ID（必填）")
	w.text(&req.Date, "date", "開帳日 YYYY-MM-DD（必填）")
	w.optionalMilli(&req.AmountMilli, "amount-milli", "期初餘額，千分之一單位的整數（必填）")
	if err := w.parse(args, &req); err != nil {
		return err
	}
	return c.writeTransaction(ctx, w, "設定", req)
}
