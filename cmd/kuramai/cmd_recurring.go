package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
)

func (c *cli) runRecurring(ctx context.Context, args []string) error {
	return c.runResource(ctx, "recurring", args,
		action{"list", c.runRecurringList}, action{"add", c.runRecurringAdd}, action{"edit", c.runRecurringEdit},
		action{"stop", c.runRecurringStop}, action{"resume", c.runRecurringResume}, action{"generate", c.runRecurringGenerate})
}

func protoRecurring(r rules.RecurringRule) cliproto.RecurringItem {
	return cliproto.RecurringItem{
		ID: r.ID, Kind: string(r.Kind), SubcategoryID: optionalRef(r.SubcategoryID), AccountID: r.AccountID, ToAccountID: optionalRef(r.ToAccountID),
		PaymentMethod: optionalRef(string(r.PaymentMethod)), MerchantID: optionalRef(r.MerchantID), Item: r.Item, Note: optionalRef(r.Note),
		AmountMilli: r.Amount, Currency: r.Currency, TagIDs: append([]string{}, r.TagIDs...),
		Freq: string(r.Freq), Interval: r.Interval, Weekdays: append([]int{}, r.Weekdays...), MonthDays: append([]int{}, r.MonthDays...),
		YearMonth: optionalRef(r.YearMonth), YearDay: optionalRef(r.YearDay), StartDate: r.StartDate,
		EndKind: string(r.EndKind), EndDate: optionalRef(r.EndDate), EndCount: optionalRef(r.EndCount),
		Stopped: r.Stopped, ResumedFrom: optionalRef(r.ResumedFrom), LastGenerated: optionalRef(r.LastGenerated), GeneratedCount: r.GeneratedCount,
	}
}

func protoRecurringList(list []rules.RecurringRule) []cliproto.RecurringItem {
	out := make([]cliproto.RecurringItem, len(list))
	for i, r := range list {
		out[i] = protoRecurring(r)
	}
	return out
}

func (c *cli) runRecurringList(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai recurring list")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.RecurringListResult {
		return cliproto.RecurringListResult{LedgerVersion: version}
	}, func(ec *envContext) (cliproto.RecurringListResult, error) {
		list, stamp, err := ec.store.ReadRecurring(ctx)
		return cliproto.RecurringListResult{LedgerVersion: stamp.Version, Recurring: protoRecurringList(list)}, err
	}, func(w io.Writer, data cliproto.RecurringListResult) {
		if len(data.Recurring) == 0 {
			_, _ = fmt.Fprintln(w, "還沒有定期交易。")
		}
		for _, r := range data.Recurring {
			suffix := ""
			if r.Stopped {
				suffix = " [已停止]"
			}
			_, _ = fmt.Fprintf(w, "%s (%s)\t%s\t%s %s\t%s/%d\t已產生 %d 次%s\n", r.Item, r.ID, kindLabel(rules.Kind(r.Kind)),
				formatMilli(r.AmountMilli), r.Currency, r.Freq, r.Interval, r.GeneratedCount, suffix)
		}
	})
}

func (c *cli) writeRecurring(ctx context.Context, w *writeFlags, verb string, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.RecurringWriteResult {
		return cliproto.RecurringWriteResult{LedgerVersion: version}
	}, func(_ context.Context, _ *ledger.Store, done committed, drafted draftedOperation) (cliproto.RecurringWriteResult, error) {
		r, _ := recurringSettings.find(done.set, drafted.id)
		n := len(drafted.backfilled)
		if n > 0 {
			r.LastGenerated, r.GeneratedCount = drafted.backfilled[n-1], n
		}
		item := protoRecurring(r)
		return cliproto.RecurringWriteResult{LedgerVersion: done.version, Recurring: &item, BackfilledCount: n}, nil
	}, func(w io.Writer, data cliproto.RecurringWriteResult, sync *cliproto.SyncResult) {
		_, _ = fmt.Fprintf(w, "已%s定期交易 %s（id=%s，補上 %d 筆交易），%s。\n", verb, data.Recurring.Item, data.Recurring.ID, data.BackfilledCount, uploadStatus(sync))
	})
}

func (c *cli) runRecurringAdd(ctx context.Context, args []string) error {
	var req cliproto.RecurringAddRequest
	w := c.newWriteFlags("kuramai recurring add").withRates()
	if err := w.parse(args, &req); err != nil {
		return err
	}
	return c.writeRecurring(ctx, w, "新增", req)
}

func (c *cli) runRecurringEdit(ctx context.Context, args []string) error {
	var req cliproto.RecurringEditRequest
	w := c.newWriteFlags("kuramai recurring edit").withTarget(recurringSettings.label)
	if err := w.parseEdit(args, &req, &req.ID); err != nil {
		return err
	}
	return c.writeRecurring(ctx, w, "修改", req)
}

func (c *cli) runRecurringStop(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai recurring stop").withTarget(recurringSettings.label)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.writeRecurring(ctx, w, "停止", cliproto.RecurringStopRequest{ID: w.target})
}

func (c *cli) runRecurringResume(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai recurring resume").withRates().withTarget(recurringSettings.label)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.writeRecurring(ctx, w, "重新開始", cliproto.RecurringResumeRequest{ID: w.target})
}

func (c *cli) runRecurringGenerate(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai recurring generate")
	today := fs.String("today", rates.TodayAt(c.d.now()), "產生排定日在這天以前的交易 YYYY-MM-DD，預設台灣今天")
	doSync := fs.Bool("sync", false, "產生前先從 R2 拉取，產生後上傳（不補算外幣）")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if err := checkDateFlag("today", *today); err != nil {
		return err
	}
	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	data := cliproto.RecurringGenerateResult{Today: *today}
	var sync *cliproto.SyncResult
	if *doSync {
		sync = &cliproto.SyncResult{}
	}
	err = c.generateRecurring(ctx, ec, &data, sync)
	return c.settleRecurringGenerate(ctx, ec, data, sync, err)
}

func (c *cli) generateRecurring(ctx context.Context, ec *envContext, data *cliproto.RecurringGenerateResult, sync *cliproto.SyncResult) error {
	if sync != nil {
		pulled, err := pull(ctx, ec)
		sync.PullUpdated, sync.Seq = pulled.Updated, pulled.RemoteSeq
		if err != nil {
			return err
		}
	}
	generated, err := ec.store.GenerateDueRecurring(ctx, data.Today, c.d.now())
	data.GeneratedCount = generated
	if err != nil || sync == nil {
		return err
	}
	return push(ctx, ec, &sync.Uploaded, &sync.Seq)
}

func (c *cli) settleRecurringGenerate(ctx context.Context, ec *envContext, data cliproto.RecurringGenerateResult, sync *cliproto.SyncResult, err error) error {
	version, verr := ec.store.LedgerVersion(context.WithoutCancel(ctx))
	if verr != nil {
		err = errors.Join(err, verr)
	}
	changed := data.GeneratedCount > 0 || (sync != nil && (sync.PullUpdated || sync.Uploaded))
	if err != nil && !changed {
		return err
	}
	data.LedgerVersion = version
	res := result{data: data, sync: sync, text: func(w io.Writer) { printRecurringGenerate(w, data, sync) }}
	if err == nil {
		c.emit(res)
		return nil
	}
	notice := fmt.Sprintf("本機已經產生 %d 筆定期交易，但後續步驟沒有完成。請執行 kuramai status --env %s 檢查帳本。", data.GeneratedCount, ec.env)
	if sync != nil {
		sync.Error = protoError(err)
		notice = syncIncompleteNotice(ec.env, sync)
	}
	return &partialError{result: res, err: err, notice: notice}
}

func printRecurringGenerate(w io.Writer, data cliproto.RecurringGenerateResult, sync *cliproto.SyncResult) {
	status := "帳本沒有變更"
	switch {
	case data.GeneratedCount > 0 || (sync != nil && sync.Uploaded):
		status = uploadStatus(sync)
	case sync != nil && sync.PullUpdated:
		status = fmt.Sprintf("帳本已經拉取更新到 seq=%d", sync.Seq)
	}
	_, _ = fmt.Fprintf(w, "已產生 %d 筆定期交易（排定日到 %s 為止），%s。\n", data.GeneratedCount, data.Today, status)
}
