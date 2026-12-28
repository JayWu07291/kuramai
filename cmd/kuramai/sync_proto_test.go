package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

type rateFunc func() (rules.Rate, error)

func (f rateFunc) MarketRate(context.Context, string, string) (rules.Rate, error) { return f() }

func fixedRate() (rules.Rate, error) { return 0.21, nil }

func (h *writeHarness) device(t *testing.T) *writeHarness {
	t.Helper()
	other := newWriteHarness(t)
	other.srv, other.creds = h.srv, h.creds
	return other
}

func (h *cliHarness) commitPendingRate(t *testing.T) {
	t.Helper()
	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	_, err := s.Commit(context.Background(), []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("bank"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "bank", Amount: 50000 * rules.AmountScale}, CreatedAt: h.now},
		rules.NewTransaction{TxID: "fx", Entry: rules.Expense{
			Date: "2026-11-10", Item: "日本網購", SubcategoryID: "electronics",
			PaymentAccountID: "bank", PaymentMethod: rules.MethodCard, Amount: 1000 * rules.AmountScale, Currency: "JPY",
		}, CreatedAt: h.now},
	}, h.now, rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-10"}}})
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
}

func (h *cliHarness) ledgerState(t *testing.T) (version int64, pendingRates int) {
	t.Helper()
	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	version, err := s.LedgerVersion(context.Background())
	pending, perr := s.PendingRateKeys(context.Background())
	if err := errors.Join(err, perr, s.Close()); err != nil {
		t.Fatal(err)
	}
	return version, len(pending)
}

func (h *cliHarness) mustRun(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errOut := h.run(append([]string{"--env", "test"}, args...)...)
	if code != 0 {
		t.Fatalf("run(%v) = %d %q %q", args, code, out, errOut)
	}
	return out
}

func divergedHarness(t *testing.T) *writeHarness {
	t.Helper()
	h := newWriteHarness(t)
	h.pair(t)
	other := h.device(t)
	other.commitPendingRate(t)
	other.mustRun(t, "sync")
	h.cliHarness.commit(t, "test", saveCash())
	h.commitPendingRate(t)
	if code, out, errOut := h.run("sync", "--env", "test"); code != 3 {
		t.Fatalf("分歧 sync = %d %q %q", code, out, errOut)
	}
	return h
}

func (h *cliHarness) wantCommandError(t *testing.T, err error, code cliproto.Code, exit int) *cliproto.ErrorDetails {
	t.Helper()
	var cmdErr *cliproto.Error
	if !errors.As(err, &cmdErr) || cmdErr.Code != code || cmdErr.ExitCode() != exit {
		t.Fatalf("得到 %v，要 %s（exit %d）", err, code, exit)
	}
	return cmdErr.Details
}

func TestClientSyncReportsEachWayToFinish(t *testing.T) {
	ctx := context.Background()
	check := func(t *testing.T, h *writeHarness, resolve cliproto.SyncResolution, want cliproto.SyncRunResult) {
		t.Helper()
		res, err := h.client(t).Sync(ctx, resolve)
		if err != nil {
			t.Fatal(err)
		}
		version, pending := h.ledgerState(t)
		want.Env, want.LedgerVersion = cliproto.EnvTest, version
		if res.Outcome != cliproto.OutcomeOK || res.Data != want || version == 0 || pending != 0 {
			t.Errorf("Sync() = %+v，要 %+v（待補算=%d）", res, want, pending)
		}
		if s := res.Sync; s == nil || s.PullUpdated != want.PullUpdated || s.Uploaded != want.Uploaded || s.Seq != want.Seq || s.Error != nil {
			t.Errorf("sync = %+v", s)
		}
	}

	t.Run("一般同步", func(t *testing.T) {
		h := newWriteHarness(t)
		h.pair(t)
		h.commitPendingRate(t)
		h.rates = rateFunc(fixedRate)
		check(t, h, cliproto.ResolveNone, cliproto.SyncRunResult{FilledRates: 1, Uploaded: true, Seq: 1})
		check(t, h, cliproto.ResolveNone, cliproto.SyncRunResult{Seq: 1})
		check(t, h.device(t), cliproto.ResolveNone, cliproto.SyncRunResult{PullUpdated: true, Seq: 1})
	})
	t.Run("use-remote", func(t *testing.T) {
		h := divergedHarness(t)
		h.rates = rateFunc(fixedRate)
		check(t, h, cliproto.ResolveUseRemote, cliproto.SyncRunResult{PullUpdated: true, FilledRates: 1, Uploaded: true, Seq: 2})
	})
	t.Run("force-push", func(t *testing.T) {
		h := divergedHarness(t)
		h.rates = rateFunc(fixedRate)
		check(t, h, cliproto.ResolveForcePush, cliproto.SyncRunResult{FilledRates: 1, Uploaded: true, Seq: 2})
	})
}

func TestSyncReportsPartialWhenTheUploadFailsAfterLocalChanges(t *testing.T) {
	newDevice := func(t *testing.T) *writeHarness {
		h := newWriteHarness(t)
		h.pair(t)
		h.commitPendingRate(t)
		h.mustRun(t, "sync")
		return h.device(t)
	}
	localOnly := func(t *testing.T) *writeHarness {
		h := newWriteHarness(t)
		h.pair(t)
		h.commitPendingRate(t)
		return h
	}
	network := func(h *writeHarness) {
		h.rates = rateFunc(fixedRate)
		h.hook.putErr = errors.New("connection reset")
	}
	auth := func(h *writeHarness) {
		h.rates = rateFunc(func() (rules.Rate, error) {
			h.srv.SetAccessKeyID("rotated")
			return fixedRate()
		})
	}
	diverge := func(h *writeHarness) {
		h.rates = rateFunc(func() (rules.Rate, error) {
			h.srv.Put("snapshots/0000000001.enc", r2fake.Object{Body: []byte("別台裝置的快照"), LastModified: h.now})
			return fixedRate()
		})
	}
	cases := []struct {
		name    string
		setup   func(*testing.T) *writeHarness
		fail    func(*writeHarness)
		resolve string
		pulled  bool
		seq     uint64
		code    cliproto.Code
	}{
		{"補算後網路錯誤", localOnly, network, "", false, 0, "SYNC_FAILED"},
		{"補算後憑證失效", localOnly, auth, "", false, 0, "SYNC_AUTH_FAILED"},
		{"補算後分歧", localOnly, diverge, "", false, 0, "SYNC_DIVERGED"},
		{"拉取且補算後網路錯誤", newDevice, network, "", true, 1, "SYNC_FAILED"},
		{"use-remote 補算後網路錯誤", divergedHarness, network, "use-remote", true, 1, "SYNC_FAILED"},
		{"force-push 補算後網路錯誤", divergedHarness, network, "force-push", false, 0, "SYNC_FAILED"},
		{"force-push 補算後憑證失效", divergedHarness, auth, "force-push", false, 0, "SYNC_AUTH_FAILED"},
	}
	for _, tc := range cases {
		t.Run(tc.name+" json", func(t *testing.T) {
			h := tc.setup(t)
			tc.fail(h)
			res, err := h.client(t).Sync(context.Background(), cliproto.SyncResolution(tc.resolve))
			if err != nil {
				t.Fatal(err)
			}
			version, pending := h.ledgerState(t)
			want := cliproto.SyncRunResult{Env: cliproto.EnvTest, LedgerVersion: version, PullUpdated: tc.pulled, FilledRates: 1, Seq: tc.seq}
			if res.Outcome != cliproto.OutcomePartial || res.Data != want || pending != 0 {
				t.Errorf("Sync() = %+v，要 %+v（待補算=%d）", res, want, pending)
			}
			if res.Error == nil || res.Error.Code != cliproto.CodeSyncIncomplete || strings.Contains(res.Error.Message, "不得重複送出") {
				t.Errorf("error = %+v", res.Error)
			}
			if s := res.Sync; s == nil || s.PullUpdated != tc.pulled || s.Uploaded || s.Error == nil || s.Error.Code != tc.code {
				t.Fatalf("sync = %+v", s)
			}
			if tc.code == cliproto.CodeSyncDiverged && (res.Sync.Error.Details == nil || res.Sync.Error.Details.Divergence == nil) {
				t.Errorf("分歧缺少 details.divergence：%+v", res.Sync.Error)
			}
		})
		t.Run(tc.name+" 文字", func(t *testing.T) {
			h := tc.setup(t)
			tc.fail(h)
			code, out, errOut := h.run("sync", "--env", "test", "--resolve", tc.resolve)
			if want := fmt.Sprintf("同步未完成（test）：拉取更新=%t，補算外幣=1，上傳=false（seq=%d）\n", tc.pulled, tc.seq); code != 5 || out != want {
				t.Errorf("= %d %q，要 5 %q", code, out, want)
			}
			for _, want := range []string{"✗", "本機帳本已經變更", "請執行 kuramai sync --env test 補傳"} {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr 缺少 %q：%q", want, errOut)
				}
			}
			if strings.Contains(errOut, "不得重複送出") {
				t.Errorf("stderr 不得阻止使用者重跑 sync：%q", errOut)
			}
		})
	}
}

func TestSyncPartialCanBeFinishedByRunningSyncAgain(t *testing.T) {
	h := newWriteHarness(t)
	h.pair(t)
	h.commitPendingRate(t)
	h.rates = rateFunc(fixedRate)
	h.hook.putErr = errors.New("connection reset")
	if code, _, _ := h.run("sync", "--env", "test"); code != 5 {
		t.Fatalf("第一次 sync = %d，要 5", code)
	}
	h.hook.putErr = nil
	if out := h.mustRun(t, "sync"); out != "同步完成（test）：拉取更新=false，補算外幣=0，上傳=true（seq=1）\n" {
		t.Errorf("補傳 = %q", out)
	}
}

func TestSyncInterruptedAfterPullStillReportsTheLocalLedgerVersion(t *testing.T) {
	first := newWriteHarness(t)
	first.pair(t)
	first.commitPendingRate(t)
	first.mustRun(t, "sync")
	h := first.device(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.rates = rateFunc(func() (rules.Rate, error) {
		cancel()
		return 0, context.Canceled
	})
	res, err := h.client(t).Sync(ctx, cliproto.ResolveNone)
	if err != nil {
		t.Fatal(err)
	}
	version, _ := h.ledgerState(t)
	if res.Outcome != cliproto.OutcomePartial || !res.Data.PullUpdated || res.Data.FilledRates != 0 || res.Data.LedgerVersion != version || res.Sync.Error == nil {
		t.Errorf("Sync() = %+v，要 partial 與版本 %d", res, version)
	}
}

func TestSyncKeepsErrorOutcomeWhenNothingChangedLocally(t *testing.T) {
	ctx := context.Background()
	t.Run("未配對", func(t *testing.T) {
		h := newWriteHarness(t)
		_, err := h.client(t).Sync(ctx, cliproto.ResolveNone)
		h.wantCommandError(t, err, "SYNC_NOT_PAIRED", 1)
	})
	t.Run("上傳失敗但沒有拉取或補算", func(t *testing.T) {
		h := newWriteHarness(t)
		h.pair(t)
		h.cliHarness.commit(t, "test", saveCash())
		h.hook.putErr = errors.New("connection reset")
		_, err := h.client(t).Sync(ctx, cliproto.ResolveNone)
		h.wantCommandError(t, err, "SYNC_FAILED", 1)
	})
	t.Run("不認得的解決方式", func(t *testing.T) {
		h := newWriteHarness(t)
		_, err := h.client(t).Sync(ctx, "merge")
		h.wantCommandError(t, err, "USAGE_ERROR", 2)
	})
	t.Run("沒有分歧時 force-push", func(t *testing.T) {
		h := newWriteHarness(t)
		h.pair(t)
		h.commitPendingRate(t)
		h.rates = rateFunc(fixedRate)
		_, err := h.client(t).Sync(ctx, cliproto.ResolveForcePush)
		h.wantCommandError(t, err, "SYNC_FAILED", 1)
		if _, pending := h.ledgerState(t); pending != 1 {
			t.Error("沒有分歧時不得補算外幣")
		}
	})
	t.Run("拉取時分歧", func(t *testing.T) {
		h := divergedHarness(t)
		_, err := h.client(t).Sync(ctx, cliproto.ResolveNone)
		details := h.wantCommandError(t, err, "SYNC_DIVERGED", 3)
		if details == nil || details.Divergence == nil || details.Divergence.RemoteSeq != 1 || details.Divergence.RemoteTxCount != 2 || details.Divergence.LocalTxCount != 2 {
			t.Errorf("details = %+v", details)
		}
	})
	for _, resolve := range []cliproto.SyncResolution{cliproto.ResolveUseRemote, cliproto.ResolveForcePush} {
		t.Run("解決分歧時憑證失效 "+string(resolve), func(t *testing.T) {
			h := divergedHarness(t)
			h.srv.SetAccessKeyID("rotated")
			_, err := h.client(t).Sync(ctx, resolve)
			h.wantCommandError(t, err, "SYNC_AUTH_FAILED", 4)
		})
	}
	t.Run("拉取時憑證失效", func(t *testing.T) {
		h := newWriteHarness(t)
		h.pair(t)
		h.srv.SetAccessKeyID("rotated")
		_, err := h.client(t).Sync(ctx, cliproto.ResolveNone)
		h.wantCommandError(t, err, "SYNC_AUTH_FAILED", 4)
	})
}

func TestSnapshotsListThroughTheClient(t *testing.T) {
	ctx := context.Background()
	h := newWriteHarness(t)
	_, err := h.client(t).SnapshotsList(ctx)
	h.wantCommandError(t, err, "SYNC_NOT_PAIRED", 1)

	h.pair(t)
	code, out, errOut := h.run("snapshots", "--env", "test", "--json")
	if env := mustEnvelope(t, code, out, errOut); string(env.Data) != `{"snapshots":[]}` || env.Sync != nil {
		t.Errorf("沒有快照 = %s", out)
	}
	if out := h.mustRun(t, "snapshots"); out != "遠端目前沒有快照。\n" {
		t.Errorf("沒有快照的文字輸出 = %q", out)
	}

	modified := time.Date(2026, 11, 12, 20, 30, 0, 0, time.FixedZone("Asia/Taipei", 8*60*60))
	h.srv.Put("snapshots/0000000001.enc", r2fake.Object{Body: []byte("abc"), LastModified: modified})
	h.srv.Put("snapshots/0000000002.enc", r2fake.Object{Body: []byte("abcde"), LastModified: modified.Add(time.Hour)})
	const want = `{"snapshots":[` +
		`{"seq":2,"last_modified":"2026-11-12T13:30:00Z","size_bytes":5,"object_key":"snapshots/0000000002.enc"},` +
		`{"seq":1,"last_modified":"2026-11-12T12:30:00Z","size_bytes":3,"object_key":"snapshots/0000000001.enc"}]}`
	for _, args := range [][]string{{"snapshots", "--json"}, {"snapshots", "list", "--json"}, {"--json", "snapshots", "list"}} {
		code, out, errOut := h.run(append([]string{"--env", "test"}, args...)...)
		if env := mustEnvelope(t, code, out, errOut); string(env.Data) != want {
			t.Errorf("run(%v) = %s，要 %s", args, env.Data, want)
		}
	}
	res, err := h.client(t).SnapshotsList(ctx)
	if err != nil || len(res.Data.Snapshots) != 2 || res.Data.Snapshots[0].Seq != 2 || !res.Data.Snapshots[1].LastModified.Equal(modified) {
		t.Errorf("SnapshotsList() = %+v（%v）", res, err)
	}
	wantText := "seq=2\t2026-11-12T13:30:00Z\t5 bytes\tsnapshots/0000000002.enc\nseq=1\t2026-11-12T12:30:00Z\t3 bytes\tsnapshots/0000000001.enc\n"
	if out := h.mustRun(t, "snapshots", "list"); out != wantText {
		t.Errorf("文字輸出 = %q", out)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "test.db")); !os.IsNotExist(err) {
		t.Errorf("snapshots list 不得建立本機帳本：%v", err)
	}

	h.hook.listErr = errors.New("dial tcp: no route")
	_, err = h.client(t).SnapshotsList(ctx)
	h.wantCommandError(t, err, "SYNC_FAILED", 1)
	h.hook.listErr = nil
	h.srv.SetAccessKeyID("rotated")
	_, err = h.client(t).SnapshotsList(ctx)
	h.wantCommandError(t, err, "SYNC_AUTH_FAILED", 4)
}

func TestSnapshotsRestoreThroughTheClient(t *testing.T) {
	ctx := context.Background()
	h := newWriteHarness(t)
	h.pair(t)
	old, err := h.creds.Load("test")
	if err != nil {
		t.Fatal(err)
	}
	h.cliHarness.commit(t, "test", saveCash())
	h.mustRun(t, "sync")
	oldKey, err := kuramaisync.EncodeRecoveryKey(old.KeyID, old.Key)
	if err != nil {
		t.Fatal(err)
	}

	res, err := h.client(t).SnapshotsRestore(ctx, cliproto.SnapshotsRestoreRequest{Seq: 1})
	version, _ := h.ledgerState(t)
	if want := (cliproto.SnapshotsRestoreResult{RestoredSeq: 1, Seq: 2, LedgerVersion: version}); err != nil || res.Outcome != cliproto.OutcomeOK || res.Data != want {
		t.Fatalf("SnapshotsRestore() = %+v（%v），要 %+v", res, err, want)
	}
	if out := h.mustRun(t, "snapshots", "restore", "--seq", "1"); out != "已還原快照 seq=1，並上傳為最新快照 seq=3。\n" {
		t.Errorf("文字輸出 = %q", out)
	}

	h.mustRun(t, "rotate-key")
	_, err = h.client(t).SnapshotsRestore(ctx, cliproto.SnapshotsRestoreRequest{Seq: 1})
	if details := h.wantCommandError(t, err, "RECOVERY_KEY_REQUIRED", 1); details == nil || details.KeyID != old.KeyID {
		t.Errorf("details = %+v，要 key_id %s", details, old.KeyID)
	}
	_, err = h.client(t).SnapshotsRestore(ctx, cliproto.SnapshotsRestoreRequest{Seq: 1, RecoveryKey: "-bad"})
	h.wantCommandError(t, err, "CORRUPT_RECOVERY_KEY", 2)
	_, err = h.client(t).SnapshotsRestore(ctx, cliproto.SnapshotsRestoreRequest{})
	h.wantCommandError(t, err, "USAGE_ERROR", 2)
	_, err = h.client(t).SnapshotsRestore(ctx, cliproto.SnapshotsRestoreRequest{Seq: 99})
	h.wantCommandError(t, err, "SNAPSHOT_NOT_FOUND", 1)
	res, err = h.client(t).SnapshotsRestore(ctx, cliproto.SnapshotsRestoreRequest{Seq: 1, RecoveryKey: oldKey})
	if err != nil || res.Data.RestoredSeq != 1 || res.Data.Seq != 5 {
		t.Errorf("帶復原金鑰 = %+v（%v）", res, err)
	}

	h.hook.listErr = errors.New("dial tcp: no route")
	_, err = h.client(t).SnapshotsRestore(ctx, cliproto.SnapshotsRestoreRequest{Seq: 4})
	h.wantCommandError(t, err, "SYNC_FAILED", 1)
	h.hook.listErr = nil
	h.srv.SetAccessKeyID("rotated")
	_, err = h.client(t).SnapshotsRestore(ctx, cliproto.SnapshotsRestoreRequest{Seq: 4})
	h.wantCommandError(t, err, "SYNC_AUTH_FAILED", 4)
}

func TestSnapshotsRestoreConflictKeepsTextOutputWithoutResolveAdvice(t *testing.T) {
	h := newWriteHarness(t)
	h.pair(t)
	h.cliHarness.commit(t, "test", saveCash())
	h.mustRun(t, "sync")
	h.hook.putErr = fmt.Errorf("上傳：%w", kuramaisync.ErrPreconditionFailed)
	code, out, errOut := h.run("snapshots", "restore", "--env", "test", "--seq", "1")
	if code != 3 || out != "" || errOut != "✗ 上傳："+kuramaisync.ErrPreconditionFailed.Error()+"\n" {
		t.Errorf("= %d %q %q", code, out, errOut)
	}
	_, err := h.client(t).SnapshotsRestore(context.Background(), cliproto.SnapshotsRestoreRequest{Seq: 1})
	h.wantCommandError(t, err, "SYNC_DIVERGED", 3)
}

func TestBackupThroughTheClient(t *testing.T) {
	ctx := context.Background()
	h := newWriteHarness(t)
	h.cliHarness.commit(t, "test", saveCash())
	version, _ := h.ledgerState(t)
	path := filepath.Join(t.TempDir(), "備份 1.db")

	res, err := h.client(t).Backup(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := (cliproto.BackupResult{Path: path, SizeBytes: info.Size(), LedgerVersion: version}); res.Outcome != cliproto.OutcomeOK || res.Data != want || res.Sync != nil {
		t.Errorf("Backup() = %+v，要 %+v", res, want)
	}
	if out, want := h.mustRun(t, "backup", "--out", path), fmt.Sprintf("已輸出備份檔 %s（%d bytes，ledger_version=%d）。\n", path, info.Size(), version); out != want {
		t.Errorf("文字輸出 = %q，要 %q", out, want)
	}

	_, err = h.client(t).Backup(ctx, " ")
	h.wantCommandError(t, err, "USAGE_ERROR", 2)
	_, err = h.client(t).Backup(ctx, filepath.Join(path, "missing", "x.db"))
	h.wantCommandError(t, err, "INTERNAL_ERROR", 1)
}

func TestExportCSVThroughTheClient(t *testing.T) {
	ctx := context.Background()
	h := newWriteHarness(t)
	h.commitPendingRate(t)
	version, _ := h.ledgerState(t)
	path := filepath.Join(t.TempDir(), "交易.csv")

	res, err := h.client(t).ExportCSV(ctx, path)
	if want := (cliproto.ExportCSVResult{Path: path, Count: 2, LedgerVersion: version}); err != nil || res.Outcome != cliproto.OutcomeOK || res.Data != want || res.Sync != nil {
		t.Errorf("ExportCSV() = %+v（%v），要 %+v", res, err, want)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll(); err != nil || len(rows) != 3 {
		t.Errorf("CSV 有 %d 列（%v），要 3", len(rows), err)
	}
	if out, want := h.mustRun(t, "export", "csv", "--out", path), fmt.Sprintf("已匯出 2 筆交易至 %s。\n", path); out != want {
		t.Errorf("文字輸出 = %q，要 %q", out, want)
	}

	_, err = h.client(t).ExportCSV(ctx, "")
	h.wantCommandError(t, err, "USAGE_ERROR", 2)
	_, err = h.client(t).ExportCSV(ctx, filepath.Join(path, "missing", "x.csv"))
	h.wantCommandError(t, err, "INTERNAL_ERROR", 1)
}

func TestSyncCommandDataUsesStableFieldNames(t *testing.T) {
	h := newWriteHarness(t)
	h.pair(t)
	h.cliHarness.commit(t, "test", saveCash())
	path := filepath.Join(t.TempDir(), "out")
	for _, tc := range []struct {
		args []string
		keys []string
	}{
		{[]string{"sync"}, []string{"env", "filled_rates", "ledger_version", "pull_updated", "seq", "uploaded"}},
		{[]string{"snapshots", "restore", "--seq", "1"}, []string{"ledger_version", "restored_seq", "seq"}},
		{[]string{"backup", "--out", path}, []string{"ledger_version", "path", "size_bytes"}},
		{[]string{"export", "csv", "--out", path}, []string{"count", "ledger_version", "path"}},
	} {
		code, out, errOut := h.run(append([]string{"--env", "test", "--json"}, tc.args...)...)
		env := mustEnvelope(t, code, out, errOut)
		var data map[string]json.RawMessage
		if err := json.Unmarshal(env.Data, &data); err != nil {
			t.Fatalf("run(%v) = %s（%v）", tc.args, out, err)
		}
		var keys []string
		for key := range data {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, tc.keys) {
			t.Errorf("run(%v) 欄位 = %v，要 %v", tc.args, keys, tc.keys)
		}
	}
}
