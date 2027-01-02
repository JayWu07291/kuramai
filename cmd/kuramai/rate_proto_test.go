package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

func TestRateGetReturnsRatesInTheOrderAsked(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	fetch := &fakeFetcher{rates: map[rules.RateDay]rules.Rate{countDay: 0.2134, {Currency: "USD", Date: "2026-11-05"}: 32.5}}
	h.rates = fetch

	code, out, errOut := h.run("rate", "get", "--env", "test", "--currency", "JPY", "--date", "2026-11-10", "--json")
	if env := mustEnvelope(t, code, out, errOut); code != 0 || env.Sync != nil || string(env.Data) != `{"rates":[{"currency":"JPY","date":"2026-11-10","rate":0.2134,"error":null}]}` {
		t.Errorf("單筆 = %d %s", code, out)
	}
	if out := h.mustRun(t, "rate", "get", "--currency=JPY", "--date=2026-11-10"); out != "JPY 2026-11-10：0.2134\n" {
		t.Errorf("單筆文字 = %q", out)
	}

	queries := []cliproto.RateQuery{{Currency: "USD", Date: "2026-11-05"}, {Currency: "EUR", Date: "2026-11-05"}, {Currency: "JPY", Date: "2026-11-10"}}
	res, err := h.client(t).RateGet(context.Background(), cliproto.RateGetRequest{Queries: queries})
	if err != nil || res.Outcome != cliproto.OutcomeOK || len(res.Data.Rates) != 3 {
		t.Fatalf("批次 = %+v（%v）", res, err)
	}
	for i, item := range res.Data.Rates {
		if item.RateQuery != queries[i] {
			t.Errorf("第 %d 筆 = %+v，要 %+v", i+1, item.RateQuery, queries[i])
		}
		if failed := item.Error != nil && item.Error.Code == cliproto.CodeMarketRateUnavailable; failed != (i == 1) {
			t.Errorf("第 %d 筆 = %+v", i+1, item)
		}
	}
	h.wantNoCloudRequests(t)
	if entries, _ := os.ReadDir(h.dir); len(entries) != 0 {
		t.Errorf("rate get 不得建立檔案：%v", entries)
	}
}

func TestRateGetFailsOnlyWhenEveryQueryFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.rates = &fakeFetcher{}
	for _, queries := range [][]cliproto.RateQuery{
		{{Currency: "JPY", Date: "2026-11-05"}},
		{{Currency: "JPY", Date: "2026-11-05"}, {Currency: "USD", Date: "2026-11-05"}},
	} {
		_, err := h.client(t).RateGet(context.Background(), cliproto.RateGetRequest{Queries: queries})
		h.wantCommandError(t, err, "MARKET_RATE_UNAVAILABLE", 2)
		for _, q := range queries {
			if !strings.Contains(err.Error(), q.Currency+" "+q.Date) {
				t.Errorf("錯誤 %v 沒有列出 %+v", err, q)
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.rates = &fakeFetcher{before: func(context.Context) { cancel() }}
	_, err := h.client(t).RateGet(ctx, cliproto.RateGetRequest{Queries: []cliproto.RateQuery{{Currency: "JPY", Date: "2026-11-05"}}})
	h.wantCommandError(t, err, "INTERNAL_ERROR", 1)
}

func TestRateGetValidatesBeforeFetching(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		stdin string
		args  []string
		code  cliproto.Code
	}{
		{"沒有查詢", "", nil, "USAGE_ERROR"},
		{"缺日期", "", []string{"--currency", "JPY"}, "USAGE_ERROR"},
		{"缺幣別", "", []string{"--date", "2026-11-05"}, "USAGE_ERROR"},
		{"空清單", `{"queries":[]}`, []string{"--input", "-"}, "USAGE_ERROR"},
		{"兩種來源併用", `{"queries":[]}`, []string{"--input", "-", "--currency", "JPY"}, "USAGE_ERROR"},
		{"台幣", "", []string{"--currency", "TWD", "--date", "2026-11-05"}, "UNSUPPORTED_CURRENCY"},
		{"不支援的幣別", "", []string{"--currency", "BTC", "--date", "2026-11-05"}, "UNSUPPORTED_CURRENCY"},
		{"壞日期", "", []string{"--currency", "JPY", "--date", "2026/11/05"}, "INVALID_DATE"},
		{"批次中有壞日期", `{"queries":[{"currency":"JPY","date":"2026-11-05"},{"currency":"JPY","date":"2026-11-31"}]}`, []string{"--input", "-"}, "INVALID_DATE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			fetch := &fakeFetcher{}
			h.rates, h.stdin = fetch, strings.NewReader(tc.stdin)
			code, out, errOut := h.run(append([]string{"rate", "get", "--env", "test", "--json"}, tc.args...)...)
			if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != tc.code || len(fetch.asked) != 0 {
				t.Errorf("= %d %s，查詢 %v，要 %s", code, out, fetch.asked, tc.code)
			}
		})
	}
}

func TestRateFillIsLocalByDefault(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	h.commitPendingRate(t)
	h.commit(t, "test", saveCash())

	res, err := h.client(t).RateFill(context.Background(), cliproto.RateFillRequest{})
	version, _ := h.ledgerState(t)
	want := cliproto.RateFillResult{LedgerVersion: &version, RemainingPending: []cliproto.PendingRate{
		{RateQuery: cliproto.RateQuery{Currency: "JPY", Date: "2026-11-10"}, TransactionIDs: []string{"fx"}},
	}}
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Sync != nil || !reflect.DeepEqual(res.Data, want) {
		t.Errorf("取不到匯率 = %+v（%v），要 %+v", res, err, want)
	}
	if out := h.mustRun(t, "rate", "fill"); out != "已補算 0 筆交易，還有 1 筆待補算，帳本沒有變更。\n" {
		t.Errorf("取不到匯率的文字 = %q", out)
	}

	h.rates = rateFunc(fixedRate)
	res, err = h.client(t).RateFill(context.Background(), cliproto.RateFillRequest{})
	next := version + 1
	want = cliproto.RateFillResult{FilledRates: 1, LedgerVersion: &next, RemainingPending: []cliproto.PendingRate{}}
	if err != nil || res.Sync != nil || !reflect.DeepEqual(res.Data, want) {
		t.Errorf("補算 = %+v（%v），要 %+v", res, err, want)
	}
	if after, pending := h.ledgerState(t); after != next || pending != 0 {
		t.Errorf("補算後版本 = %d，待補算 = %d", after, pending)
	}
	h.wantNoCloudRequests(t)
}

func TestRateFillKeepsTheFilledCountWhenALaterLocalStepFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, asJSON := range []bool{true, false} {
		h := newWriteHarness(t)
		h.commitPendingRate(t)
		c := newCLI(deps{
			stdout: &h.stdout, stderr: &h.stderr, now: func() time.Time { return h.now },
			dataDir:     func() (string, error) { return h.dir, nil },
			credStore:   func(string) (kuramaisync.CredStore, error) { return h.creds, nil },
			rateFetcher: func() ledger.RateFetcher { return rateFunc(fixedRate) },
		})
		c.env.val, c.json = "test", asJSON
		ec, err := c.openEnv(ctx)
		if err != nil {
			t.Fatal(err)
		}
		fill := rateFill{}
		if err := c.fillRates(ctx, ec, &fill); err != nil {
			t.Fatal(err)
		}
		ec.close()
		exit := c.finish(c.settleRateFill(ctx, ec, fill, nil))
		if !asJSON {
			if out, errOut := h.stdout.String(), h.stderr.String(); exit != 5 || !strings.HasPrefix(out, "已補算 1 筆交易，待補算筆數不明，已寫入本機") || !strings.Contains(errOut, "kuramai rate fill --env test") {
				t.Errorf("文字 = %d %q %q", exit, out, errOut)
			}
			continue
		}
		client, err := cliproto.NewClient(cliproto.EnvTest, cliproto.RunnerFunc(func(context.Context, cliproto.Request) (cliproto.Response, error) {
			return cliproto.Response{Stdout: h.stdout.Bytes(), ExitCode: exit}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.RateFill(ctx, cliproto.RateFillRequest{})
		if err != nil || exit != 5 || res.Outcome != cliproto.OutcomePartial || res.Data.FilledRates != 1 || res.Data.RemainingPending != nil || res.Data.LedgerVersion != nil || res.Sync != nil || res.Error.Code != cliproto.CodeInternal {
			t.Errorf("= %d %+v（%v）", exit, res, err)
		}
	}
}

func TestRateFillWithSync(t *testing.T) {
	t.Parallel()
	ctx, sync := context.Background(), cliproto.RateFillRequest{Sync: true}
	pending := func(t *testing.T) *writeHarness {
		h := newWriteHarness(t)
		h.pair(t)
		h.commitPendingRate(t)
		return h
	}
	t.Run("拉取、補算並上傳", func(t *testing.T) {
		first := pending(t)
		first.mustRun(t, "sync")
		h := first.device(t)
		h.rates = rateFunc(fixedRate)
		res, err := h.client(t).RateFill(ctx, sync)
		if err != nil || res.Outcome != cliproto.OutcomeOK || res.Data.FilledRates != 1 || !res.Sync.PullUpdated || !res.Sync.Uploaded || res.Sync.Seq != 2 {
			t.Errorf("= %+v（%v）", res, err)
		}
	})
	t.Run("未配對時不補算", func(t *testing.T) {
		h := newWriteHarness(t)
		h.commitPendingRate(t)
		h.rates = failIfCalledRates{t: t}
		_, err := h.client(t).RateFill(ctx, sync)
		h.wantCommandError(t, err, "SYNC_NOT_PAIRED", 1)
	})
	t.Run("補算後上傳失敗是 partial", func(t *testing.T) {
		h := pending(t)
		h.rates = rateFunc(fixedRate)
		h.hook.putErr = errors.New("connection reset")
		env := h.mustPartial(t, "SYNC_FAILED", "rate", "fill", "--sync")
		if !strings.Contains(string(env.Data), `"filled_rates":1`) || env.Sync.Uploaded {
			t.Errorf("data = %s，sync = %+v", env.Data, env.Sync)
		}
		if _, left := h.ledgerState(t); left != 0 {
			t.Error("partial 必須保留本機補算")
		}
	})
	t.Run("沒有補算時上傳失敗是 error", func(t *testing.T) {
		h := pending(t)
		h.hook.putErr = errors.New("connection reset")
		_, err := h.client(t).RateFill(ctx, sync)
		h.wantCommandError(t, err, "SYNC_FAILED", 1)
	})
	t.Run("沒有補算但快照已上傳是 partial", func(t *testing.T) {
		h := pending(t)
		h.hook.afterPut = func() { breakSyncState(t, h.cliHarness) }
		if env := h.mustPartial(t, "SYNC_STATE_UNKNOWN", "rate", "fill", "--sync"); !env.Sync.Uploaded {
			t.Errorf("sync = %+v", env.Sync)
		}
	})
	t.Run("拉取後取消是 partial", func(t *testing.T) {
		first := pending(t)
		first.mustRun(t, "sync")
		h := first.device(t)
		canceled, cancel := context.WithCancel(ctx)
		defer cancel()
		h.rates = rateFunc(func() (rules.Rate, error) {
			cancel()
			return 0, context.Canceled
		})
		res, err := h.client(t).RateFill(canceled, sync)
		if err != nil {
			t.Fatal(err)
		}
		version, _ := h.ledgerState(t)
		if res.Outcome != cliproto.OutcomePartial || !res.Sync.PullUpdated || res.Sync.Uploaded || res.Sync.Seq != 1 || res.Sync.Error == nil || res.Error.Code != cliproto.CodeSyncIncomplete {
			t.Errorf("= %+v", res)
		}
		if res.Data.LedgerVersion == nil || *res.Data.LedgerVersion != version || len(res.Data.RemainingPending) != 1 {
			t.Errorf("data = %+v，帳本版本 = %d", res.Data, version)
		}
	})
	t.Run("拉取後存不了狀態是 partial", func(t *testing.T) {
		first := pending(t)
		first.mustRun(t, "sync")
		h := first.device(t)
		h.rates = failIfCalledRates{t: t}
		h.hook.afterGet = func() { breakSyncState(t, h.cliHarness) }
		env := h.mustPartial(t, "SYNC_STATE_UNKNOWN", "rate", "fill", "--sync")
		if !env.Sync.PullUpdated || env.Sync.Seq != 1 || !strings.Contains(string(env.Data), `"remaining_pending":[{`) {
			t.Errorf("sync = %+v，data = %s", env.Sync, env.Data)
		}
	})
	t.Run("只有拉取更新的文字輸出", func(t *testing.T) {
		first := pending(t)
		first.mustRun(t, "sync")
		h := first.device(t)
		if out := h.mustRun(t, "rate", "fill", "--sync"); out != "已補算 0 筆交易，還有 1 筆待補算，帳本已經拉取更新到 seq=1。\n" {
			t.Errorf("拉取更新 = %q", out)
		}
		if out := h.mustRun(t, "rate", "fill", "--sync"); out != "已補算 0 筆交易，還有 1 筆待補算，帳本沒有變更。\n" {
			t.Errorf("沒有更新 = %q", out)
		}
	})
	t.Run("只有拉取時上傳失敗是 partial", func(t *testing.T) {
		first := pending(t)
		first.mustRun(t, "sync")
		h := first.device(t)
		h.rates = rateFunc(func() (rules.Rate, error) {
			if err := os.Remove(filepath.Join(h.dir, "test.sync_state.json")); err != nil {
				t.Error(err)
			}
			return 0, errors.New("離線")
		})
		h.hook.putErr = errors.New("connection reset")
		env := h.mustPartial(t, "SYNC_FAILED", "rate", "fill", "--sync")
		if !env.Sync.PullUpdated {
			t.Errorf("sync = %+v", env.Sync)
		}
	})
}
