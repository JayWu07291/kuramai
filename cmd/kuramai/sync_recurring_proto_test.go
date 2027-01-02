package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

func monthlyFee(currency string) []rules.Change {
	return []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "fee", Kind: rules.KindExpense, SubcategoryID: "subscriptions", AccountID: "bank", PaymentMethod: rules.MethodCard,
			Item: "月費", Amount: 100 * rules.AmountScale, Currency: currency, Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5},
			StartDate: "2026-11-01", EndKind: rules.EndNever,
		}},
	}
}

func (h *writeHarness) sync(t *testing.T, resolve cliproto.SyncResolution) cliproto.Result[cliproto.SyncRunResult] {
	t.Helper()
	res, err := h.client(t).Sync(context.Background(), resolve)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func divergedWithFee(t *testing.T, currency string) *writeHarness {
	t.Helper()
	h := newWriteHarness(t)
	h.pair(t)
	other := h.device(t)
	other.now = time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	other.commit(t, "test", monthlyFee(currency)...)
	other.mustRun(t, "sync")
	h.commit(t, "test", monthlyFee(currency)...)
	if code, out, errOut := h.run("sync", "--env", "test"); code != 3 {
		t.Fatalf("分歧 sync = %d %q %q", code, out, errOut)
	}
	return h
}

func TestSyncGeneratesDueRecurringAfterPullOnce(t *testing.T) {
	t.Parallel()
	first := newWriteHarness(t)
	first.pair(t)
	first.now = time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	first.commit(t, "test", monthlyFee("JPY")...)
	if res := first.sync(t, cliproto.ResolveNone); res.Data.GeneratedRecurring != 0 || !res.Data.Uploaded {
		t.Fatalf("排定日之前 = %+v", res.Data)
	}

	h := first.device(t)
	h.rates = rateFunc(fixedRate)
	want := cliproto.SyncRunResult{Env: cliproto.EnvTest, LedgerVersion: 3, PullUpdated: true, GeneratedRecurring: 1, FilledRates: 1, Uploaded: true, Seq: 2}
	if res := h.sync(t, cliproto.ResolveNone); res.Outcome != cliproto.OutcomeOK || res.Data != want {
		t.Errorf("拉取後產生並補算 = %+v，要 %+v", res.Data, want)
	}
	if out := h.mustRun(t, "sync"); out != "同步完成（test）：拉取更新=false，定期交易=0，補算外幣=0，上傳=false（seq=2）\n" {
		t.Errorf("再次同步 = %q", out)
	}
}

func TestSyncUsesTheTaiwanDateForDueRecurring(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		now  time.Time
		want int
	}{
		{time.Date(2026, 11, 4, 15, 59, 0, 0, time.UTC), 0},
		{time.Date(2026, 11, 4, 16, 0, 0, 0, time.UTC), 1},
	} {
		h := newWriteHarness(t)
		h.now = tc.now
		h.pair(t)
		h.commit(t, "test", monthlyFee("TWD")...)
		if got := h.sync(t, cliproto.ResolveNone).Data.GeneratedRecurring; got != tc.want {
			t.Errorf("%s 產生 %d 筆，要 %d", tc.now, got, tc.want)
		}
	}
}

func TestResolvingADivergenceAlsoGeneratesDueRecurring(t *testing.T) {
	t.Parallel()
	for resolve, want := range map[cliproto.SyncResolution]cliproto.SyncRunResult{
		cliproto.ResolveUseRemote: {PullUpdated: true, GeneratedRecurring: 1, Uploaded: true, Seq: 2},
		cliproto.ResolveForcePush: {GeneratedRecurring: 1, Uploaded: true, Seq: 2},
	} {
		t.Run(string(resolve), func(t *testing.T) {
			h := divergedWithFee(t, "TWD")
			res := h.sync(t, resolve)
			want.Env, want.LedgerVersion = cliproto.EnvTest, h.storedVersion(t)
			if res.Outcome != cliproto.OutcomeOK || res.Data != want || len(h.srv.Keys()) != 2 {
				t.Errorf("= %+v，要 %+v（雲端 %v）", res.Data, want, h.srv.Keys())
			}
		})
	}
}

func TestSyncIsPartialWhenOnlyRecurringWasGeneratedBeforeAFailedPush(t *testing.T) {
	t.Parallel()
	for _, resolve := range []cliproto.SyncResolution{cliproto.ResolveNone, cliproto.ResolveForcePush} {
		t.Run(string(resolve), func(t *testing.T) {
			var h *writeHarness
			if resolve == cliproto.ResolveNone {
				h = newWriteHarness(t)
				h.pair(t)
				h.commit(t, "test", monthlyFee("TWD")...)
			} else {
				h = divergedWithFee(t, "TWD")
			}
			h.hook.putErr = errors.New("connection reset")
			res := h.sync(t, resolve)
			if res.Outcome != cliproto.OutcomePartial || res.Data.GeneratedRecurring != 1 || res.Data.FilledRates != 0 || res.Data.PullUpdated || res.Sync.Error.Code != cliproto.CodeSyncFailed {
				t.Errorf("= %+v", res)
			}
			if version := h.storedVersion(t); version != 2 || res.Data.LedgerVersion != version {
				t.Errorf("ledger_version = %d，帳本 = %d，要 2", res.Data.LedgerVersion, version)
			}
		})
	}
}

func pendingCountWithDueFee(t *testing.T) *writeHarness {
	t.Helper()
	h := newWriteHarness(t)
	h.pair(t)
	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	_, err := s.Commit(context.Background(), []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "yen", Name: "日圓", Kind: rules.AccountBank, Currency: "JPY", Icon: "landmark"}},
		rules.NewTransaction{TxID: "count", CreatedAt: h.now, Entry: rules.CashCount{Date: countDay.Date, PaymentAccountID: "yen", ActualAmount: 5000 * rules.AmountScale}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "fee", Kind: rules.KindExpense, SubcategoryID: "subscriptions", AccountID: "yen", PaymentMethod: rules.MethodCard,
			Item: "月費", Amount: 100 * rules.AmountScale, Currency: "JPY", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5},
			StartDate: "2026-11-01", EndKind: rules.EndNever,
		}},
	}, h.now, rules.Rates{Unavailable: []rules.RateDay{countDay}})
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSyncFillsThePendingCashCountThatBlocksDueRecurring(t *testing.T) {
	t.Parallel()
	both := map[rules.RateDay]rules.Rate{spendDay: 0.21, countDay: 0.22}
	t.Run("補算、產生、再補算後上傳", func(t *testing.T) {
		h := pendingCountWithDueFee(t)
		h.rates = &fakeFetcher{rates: both}
		want := cliproto.SyncRunResult{Env: cliproto.EnvTest, LedgerVersion: 4, GeneratedRecurring: 1, FilledRates: 2, Uploaded: true, Seq: 1}
		if res := h.sync(t, cliproto.ResolveNone); res.Outcome != cliproto.OutcomeOK || res.Data != want {
			t.Errorf("= %+v，要 %+v", res, want)
		}
		if _, pending := h.ledgerState(t); pending != 0 {
			t.Errorf("同步後還有 %d 個待補算匯率", pending)
		}
	})
	t.Run("後續上傳失敗時保留累計筆數", func(t *testing.T) {
		h := pendingCountWithDueFee(t)
		h.rates = &fakeFetcher{rates: both}
		h.hook.putErr = errors.New("connection reset")
		if res := h.sync(t, cliproto.ResolveNone); res.Outcome != cliproto.OutcomePartial || res.Data.GeneratedRecurring != 1 || res.Data.FilledRates != 2 {
			t.Errorf("= %+v", res)
		}
	})
	t.Run("取不到必要匯率時不重試也不上傳", func(t *testing.T) {
		h := pendingCountWithDueFee(t)
		fetch := &fakeFetcher{}
		h.rates = fetch
		_, err := h.client(t).Sync(context.Background(), cliproto.ResolveNone)
		h.wantCommandError(t, err, "MISSING_DATA", 1)
		if len(fetch.asked) != 1 || len(h.srv.Keys()) != 0 {
			t.Errorf("查詢 = %v，雲端 = %v", fetch.asked, h.srv.Keys())
		}
	})
}

type cleanupBlockedS3 struct{ kuramaisync.S3Client }

func (s cleanupBlockedS3) ListObjectsV2(ctx context.Context, prefix, startAfter string) ([]kuramaisync.ObjectMeta, error) {
	if startAfter == "" {
		return nil, errors.New("清理時連不上")
	}
	return s.S3Client.ListObjectsV2(ctx, prefix, startAfter)
}

func (h *writeHarness) editState(t *testing.T, edit func(*kuramaisync.SyncState)) kuramaisync.SyncState {
	t.Helper()
	raw, err := os.ReadFile(h.statePath())
	if err != nil {
		t.Fatal(err)
	}
	var st kuramaisync.SyncState
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if edit == nil {
		return st
	}
	edit(&st)
	if raw, err = json.Marshal(st); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.statePath(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSyncWithNothingToUploadRunsTheOwedCleanup(t *testing.T) {
	t.Parallel()
	const stale = "2026-11-01T00:00:00Z"
	setup := func(t *testing.T) *writeHarness {
		h := newWriteHarness(t)
		h.pair(t)
		h.commit(t, "test", saveCash())
		h.mustRun(t, "sync")
		h.editState(t, func(st *kuramaisync.SyncState) { st.CleanupPending, st.LastCleanupAt = true, stale })
		return h
	}
	t.Run("清理成功", func(t *testing.T) {
		h := setup(t)
		if res := h.sync(t, cliproto.ResolveNone); res.Data.Uploaded {
			t.Fatalf("= %+v", res.Data)
		}
		if st := h.editState(t, nil); st.CleanupPending || st.LastCleanupAt != h.now.UTC().Format(time.RFC3339) {
			t.Errorf("狀態 = %+v，要記下清理時間", st)
		}
	})
	t.Run("改用雲端版本且沒有上傳", func(t *testing.T) {
		h := divergedHarness(t)
		h.editState(t, func(st *kuramaisync.SyncState) { st.CleanupPending, st.LastCleanupAt = true, stale })
		if res := h.sync(t, cliproto.ResolveUseRemote); res.Data.Uploaded || !res.Data.PullUpdated {
			t.Fatalf("= %+v", res.Data)
		}
		if st := h.editState(t, nil); st.CleanupPending || st.LastCleanupAt != h.now.UTC().Format(time.RFC3339) {
			t.Errorf("狀態 = %+v，要記下清理時間", st)
		}
	})
	t.Run("清理失敗不影響同步結果", func(t *testing.T) {
		h := setup(t)
		normal := h.s3Factory
		h.s3Factory = func(cfg kuramaisync.S3Config) kuramaisync.S3Client { return cleanupBlockedS3{normal(cfg)} }
		if res := h.sync(t, cliproto.ResolveNone); res.Outcome != cliproto.OutcomeOK {
			t.Errorf("= %+v", res)
		}
		if st := h.editState(t, nil); !st.CleanupPending || st.LastCleanupAt != stale {
			t.Errorf("狀態 = %+v，要留到下次再清理", st)
		}
	})
}
