package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func (c *cli) runRateGet(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai rate get")
	var single cliproto.RateQuery
	fs.StringVar(&single.Currency, "currency", "", "外幣幣別，例如 JPY（單筆查詢必填）")
	fs.StringVar(&single.Date, "date", "", "交易日 YYYY-MM-DD（單筆查詢必填）")
	in := c.addInputFlag(fs, "currency", "date")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	var req cliproto.RateGetRequest
	if err := in.read(&req); err != nil {
		return err
	}
	if single != (cliproto.RateQuery{}) {
		if single.Currency == "" || single.Date == "" {
			return usageErrorf("rate get 的 --currency 與 --date 必須同時提供")
		}
		req.Queries = []cliproto.RateQuery{single}
	}
	if len(req.Queries) == 0 {
		return usageErrorf("rate get 必須提供 --currency 與 --date，或用 --input 提供至少 1 筆 queries")
	}
	days := make([]rules.RateDay, len(req.Queries))
	for i, q := range req.Queries {
		days[i] = rules.RateDay{Currency: q.Currency, Date: q.Date}
		if invalid := checkRateDay(days[i]); invalid != nil {
			return fmt.Errorf("第 %d 筆查詢：%w", i+1, invalid)
		}
	}
	fetched, err := fetchRates(ctx, c.d.rateFetcher(), days)
	if err != nil {
		return err
	}
	data := cliproto.RateGetResult{Rates: make([]cliproto.RateItem, len(days))}
	var failures []string
	for i, got := range fetched {
		item := cliproto.RateItem{RateQuery: req.Queries[i]}
		if got.err != nil {
			item.Error = redactError(cliproto.NewError(cliproto.CodeMarketRateUnavailable, got.err.Error()))
			failures = append(failures, got.err.Error())
		} else {
			rate := float64(got.rate)
			item.Rate = &rate
		}
		data.Rates[i] = item
	}
	if len(failures) == len(days) {
		return &rules.InputError{Code: rules.CodeMarketRateUnavailable, Message: strings.Join(failures, "；")}
	}
	c.emit(result{data: data, text: func(w io.Writer) { printRates(w, data.Rates) }})
	return nil
}

func printRates(w io.Writer, items []cliproto.RateItem) {
	for _, it := range items {
		if it.Error != nil {
			_, _ = fmt.Fprintf(w, "%s %s：%s\n", it.Currency, it.Date, redactSecrets(it.Error.Message))
			continue
		}
		_, _ = fmt.Fprintf(w, "%s %s：%v\n", it.Currency, it.Date, *it.Rate)
	}
}

func (c *cli) runRateFill(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai rate fill")
	doSync := fs.Bool("sync", false, "補算前先從 R2 拉取，補算後上傳")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	fill := rateFill{}
	if *doSync {
		fill.sync = &cliproto.SyncResult{}
	}
	err = c.fillRates(ctx, ec, &fill)
	return c.settleRateFill(ctx, ec, fill, err)
}

type rateFill struct {
	data cliproto.RateFillResult
	sync *cliproto.SyncResult
}

func (f rateFill) changed() bool {
	return f.data.FilledRates > 0 || (f.sync != nil && (f.sync.PullUpdated || f.sync.Uploaded))
}

func (c *cli) fillRates(ctx context.Context, ec *envContext, fill *rateFill) error {
	if fill.sync != nil {
		pulled, err := pull(ctx, ec)
		fill.sync.PullUpdated, fill.sync.Seq = pulled.Updated, pulled.RemoteSeq
		if err != nil {
			return err
		}
	}
	var err error
	fill.data.FilledRates, err = ledger.FillPendingRates(ctx, ec.store, c.d.rateFetcher(), c.d.now())
	return err
}

func (c *cli) settleRateFill(ctx context.Context, ec *envContext, fill rateFill, err error) error {
	if err != nil && !fill.changed() {
		return err
	}
	if rerr := readRemainingPending(ctx, ec, &fill.data); rerr != nil {
		err = errors.Join(err, fmt.Errorf("讀取剩餘的待補算交易：%w", rerr))
	}
	if err == nil && fill.sync != nil {
		err = push(ctx, ec, &fill.sync.Uploaded, &fill.sync.Seq)
	}
	if err != nil && !fill.changed() {
		return err
	}
	res := result{data: fill.data, sync: fill.sync, text: func(w io.Writer) { printRateFill(w, fill.data, fill.sync) }}
	if err == nil {
		c.emit(res)
		return nil
	}
	notice := fmt.Sprintf("本機已經補算 %d 筆交易，但後續步驟沒有完成。請執行 kuramai rate fill --env %s 確認剩餘的待補算交易。", fill.data.FilledRates, ec.env)
	if fill.sync != nil {
		fill.sync.Error = protoError(err)
		notice = syncIncompleteNotice(ec.env, fill.sync)
	}
	return &partialError{result: res, err: err, notice: notice}
}

func readRemainingPending(ctx context.Context, ec *envContext, data *cliproto.RateFillResult) error {
	ctx = context.WithoutCancel(ctx)
	pending, stamp, err := ec.store.ReadPendingRateKeys(ctx)
	if err != nil {
		version, verr := ec.store.LedgerVersion(ctx)
		if verr == nil {
			data.LedgerVersion = &version
		}
		return errors.Join(err, verr)
	}
	data.RemainingPending, data.LedgerVersion = protoPendingRates(pending), &stamp.Version
	return nil
}

func protoPendingRates(pending map[view.PendingRateKey][]string) []cliproto.PendingRate {
	out := make([]cliproto.PendingRate, 0, len(pending))
	for key, ids := range pending {
		out = append(out, cliproto.PendingRate{RateQuery: cliproto.RateQuery{Currency: key.Currency, Date: key.Date}, TransactionIDs: ids})
	}
	slices.SortFunc(out, func(a, b cliproto.PendingRate) int {
		return cmp.Or(strings.Compare(a.Date, b.Date), strings.Compare(a.Currency, b.Currency))
	})
	return out
}

func printRateFill(w io.Writer, data cliproto.RateFillResult, sync *cliproto.SyncResult) {
	remaining := "待補算筆數不明"
	if data.RemainingPending != nil {
		count := 0
		for _, p := range data.RemainingPending {
			count += len(p.TransactionIDs)
		}
		remaining = fmt.Sprintf("還有 %d 筆待補算", count)
	}
	var status string
	switch {
	case data.FilledRates > 0 || (sync != nil && sync.Uploaded):
		status = uploadStatus(sync)
	case sync == nil || !sync.PullUpdated:
		status = "帳本沒有變更"
	case sync.Error == nil:
		status = fmt.Sprintf("帳本已經拉取更新到 seq=%d", sync.Seq)
	default:
		status = fmt.Sprintf("帳本已經拉取更新到 seq=%d，但雲端同步沒有完成", sync.Seq)
	}
	_, _ = fmt.Fprintf(w, "已補算 %d 筆交易，%s，%s。\n", data.FilledRates, remaining, status)
}
