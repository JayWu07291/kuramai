package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/internal/dpapi"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

type cliHarness struct {
	dir       string
	creds     *kuramaisync.MemoryCredStore
	credStore kuramaisync.CredStore
	sealer    dpapi.Sealer
	s3Factory func(kuramaisync.S3Config) kuramaisync.S3Client
	rates     ledger.RateFetcher
	now       time.Time
	stdin     io.Reader
	stdout    bytes.Buffer
	stderr    bytes.Buffer
}

func newHarness(t *testing.T) *cliHarness {
	t.Helper()
	return &cliHarness{
		dir:   t.TempDir(),
		creds: kuramaisync.NewMemoryCredStore(),
		now:   time.Date(2026, 11, 12, 12, 0, 0, 0, time.FixedZone("Asia/Taipei", 8*60*60)),
	}
}

func (h *cliHarness) run(args ...string) (int, string, string) {
	return h.runCtx(context.Background(), args...)
}

func (h *cliHarness) runCtx(ctx context.Context, args ...string) (int, string, string) {
	code := execute(ctx, args, h.deps())
	return code, h.stdout.String(), h.stderr.String()
}

func (h *cliHarness) deps() deps {
	h.stdout.Reset()
	h.stderr.Reset()
	stdin := h.stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	s3Factory := h.s3Factory
	if s3Factory == nil {
		s3Factory = kuramaisync.NewS3Client
	}
	return deps{
		stdin:   stdin,
		stdout:  &h.stdout,
		stderr:  &h.stderr,
		dataDir: func() (string, error) { return h.dir, nil },
		credStore: func(string) (kuramaisync.CredStore, error) {
			if h.credStore != nil {
				return h.credStore, nil
			}
			return h.creds, nil
		},
		localSealer: func() (dpapi.Sealer, error) {
			if h.sealer == nil {
				return nil, errors.ErrUnsupported
			}
			return h.sealer, nil
		},
		s3Factory: s3Factory,
		rateFetcher: func() ledger.RateFetcher {
			if h.rates != nil {
				return h.rates
			}
			return noopRates{}
		},
		now:  func() time.Time { return h.now },
		rand: rand.Reader,
	}
}

type noopRates struct{}

func (noopRates) MarketRate(context.Context, string, string) (rules.Rate, error) {
	return 0, context.DeadlineExceeded
}

func TestVersionAndHelpNeedNoEnv(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, args := range [][]string{{"version"}, {"meta"}, {"help"}, {"--help"}, {"-h"}} {
		code, out, errOut := h.run(args...)
		if code != exitOK {
			t.Errorf("run(%v) = %d, want 0 (stderr=%s)", args, code, errOut)
		}
		if strings.TrimSpace(out) == "" {
			t.Errorf("run(%v) stdout 為空", args)
		}
	}
	code, out, _ := h.run("version")
	if code != exitOK || !strings.Contains(out, version) {
		t.Errorf("version 輸出 %q 應包含 %q", out, version)
	}
}

func TestEnvFlagHelpSaysWhetherTheCommandNeedsIt(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for cmd, optional := range map[string]bool{"version": true, "meta": true, "status": false, "sync": false} {
		_, _, errOut := h.run(cmd, "-h")
		if strings.Contains(errOut, "目標環境：prod 或 test（此指令免指定）") != optional || strings.Contains(errOut, "必填，不讀環境變數") == optional {
			t.Errorf("%s -h = %q", cmd, errOut)
		}
	}
}

func TestEnvFlagIsMandatoryNeverReadsEnvVarAndWorksBeforeOrAfterSubcommand(t *testing.T) {
	t.Setenv("KURAMAI_ENV", "test")
	t.Setenv("ENV", "test")
	h := newHarness(t)

	badCases := [][]string{
		{},
		{"tx", "list"},
		{"status"},
		{"sync"},
		{"--env", "staging", "tx", "list"},
		{"--env", "test", "--env", "prod", "tx", "list"},
		{"--env", "test", "tx", "list", "--env", "prod"},
		{"--env", "test", "unknown-cmd"},
	}
	for _, args := range badCases {
		code, _, errOut := h.run(args...)
		if code != exitUsage {
			t.Errorf("run(%v) = %d, want %d (stderr=%s)", args, code, exitUsage, errOut)
		}
	}

	if _, _, errOut := h.run("--env", "test", "tx", "list", "--env", "prod"); !strings.Contains(errOut, "--env 重複指定了不同的環境：test 與 prod") {
		t.Errorf("環境衝突的 stderr = %q", errOut)
	}

	goodCases := [][]string{
		{"--env", "test", "status"},
		{"status", "--env", "test"},
		{"--env=test", "status"},
		{"status", "--env=test"},
		{"--env", "prod", "status"},
	}
	for _, args := range goodCases {
		code, _, errOut := h.run(args...)
		if code != exitOK {
			t.Errorf("run(%v) = %d, want 0 (stderr=%s)", args, code, errOut)
		}
	}
}

func lineWithPrefix(out, prefix string) string {
	for line := range strings.SplitSeq(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) {
			return trimmed
		}
	}
	return ""
}

func TestInitPairAndRotateKeyFlow(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "old-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)

	if code, _, _ := h.run("init", "--env", "test", "--endpoint", srv.URL); code != exitUsage {
		t.Fatalf("init 缺參數得到 %d，要 %d", code, exitUsage)
	}

	code, out, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "old-access", "--secret-key", "old-secret")
	if code != exitOK {
		t.Fatalf("init = %d, stderr=%s", code, errOut)
	}
	rec1 := lineWithPrefix(out, "kuramai-key:v1:")
	if rec1 == "" {
		t.Fatalf("init 輸出缺少復原金鑰：%s", out)
	}
	keyID1, key1, err := kuramaisync.DecodeRecoveryKey(rec1)
	if err != nil {
		t.Fatalf("DecodeRecoveryKey 失敗：%v", err)
	}
	if len(srv.Requests()) != 0 {
		t.Errorf("init 不得連 R2，收到請求：%v", srv.Requests())
	}

	beforeEntries, _ := os.ReadDir(h.dir)
	code, pairOut, errOut := h.run("pair", "show", "--env", "test")
	if code != exitOK {
		t.Fatalf("pair show = %d, stderr=%s", code, errOut)
	}
	afterEntries, _ := os.ReadDir(h.dir)
	if len(afterEntries) != len(beforeEntries) {
		t.Errorf("pair 不得寫入磁碟明文檔：前 %d 後 %d", len(beforeEntries), len(afterEntries))
	}
	if !strings.ContainsAny(pairOut, "▀▄█") {
		t.Errorf("pair 輸出缺少 UTF-8 半方塊 QR code：%s", pairOut)
	}
	pairStr := lineWithPrefix(pairOut, "kuramai-pair:v1:")
	if pairStr == "" {
		t.Fatalf("pair 輸出缺少配對字串：%s", pairOut)
	}
	decoded, err := kuramaisync.DecodePair(pairStr, "test")
	if err != nil {
		t.Fatalf("DecodePair(test) 失敗：%v", err)
	}
	if decoded.KeyID != keyID1 || !bytes.Equal(decoded.Key, key1) {
		t.Errorf("配對金鑰與 init 復原金鑰不符")
	}
	if _, err := kuramaisync.DecodePair(pairStr, "prod"); err == nil {
		t.Error("DecodePair(prod) 應拒絕 test 配對字串")
	}

	if code, _, _ := h.run("rotate-key", "--env", "test", "--access-key", "only-one"); code != exitUsage {
		t.Fatalf("rotate-key 只給 access-key 得到 %d，要 %d", code, exitUsage)
	}

	h.commit(t, "test", saveCash())
	if code, _, errOut := h.run("sync", "--env", "test"); code != exitOK {
		t.Fatalf("初始 sync = %d, stderr=%s", code, errOut)
	}

	srv.SetAccessKeyID("new-access")
	if code, _, _ := h.run("rotate-key", "--env", "test"); code != exitAuthFailed {
		t.Fatalf("舊 token 403 下 rotate-key 未帶新 token 得到 %d，要 %d", code, exitAuthFailed)
	}

	code, rotOut, errOut := h.run("rotate-key", "--env", "test",
		"--access-key", "new-access", "--secret-key", "new-secret")
	if code != exitOK {
		t.Fatalf("rotate-key 帶新 token = %d, stderr=%s", code, errOut)
	}
	rec2 := lineWithPrefix(rotOut, "kuramai-key:v1:")
	if rec2 == "" || rec2 == rec1 {
		t.Fatalf("rotate-key 應印出新復原金鑰：%s", rotOut)
	}
	keyID2, _, err := kuramaisync.DecodeRecoveryKey(rec2)
	if err != nil || keyID2 == keyID1 {
		t.Fatalf("新復原金鑰無效或未更換：%v (%s == %s)", err, keyID2, keyID1)
	}
	if keys := srv.Keys(); len(keys) != 2 || keys[1] != "snapshots/0000000002.enc" {
		t.Errorf("rotate-key 後遠端快照 = %v，要 2 份含 seq 2", keys)
	}
}

type failingSaveCredStore struct {
	*kuramaisync.MemoryCredStore
	saveErr error
}

func (f *failingSaveCredStore) Save(creds kuramaisync.Credentials) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	return f.MemoryCredStore.Save(creds)
}

func TestRotateKeyPrintsRecoveryKeyWhenCredSaveFails(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	store := &failingSaveCredStore{MemoryCredStore: h.creds}
	h.credStore = store

	code, initOut, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret")
	if code != exitOK {
		t.Fatalf("init = %d, stderr=%s", code, errOut)
	}
	oldRecKey := lineWithPrefix(initOut, "kuramai-key:v1:")
	oldKeyID, _, err := kuramaisync.DecodeRecoveryKey(oldRecKey)
	if err != nil {
		t.Fatalf("DecodeRecoveryKey(old) 失敗：%v", err)
	}
	h.commit(t, "test", saveCash())
	if code, _, errOut := h.run("sync", "--env", "test"); code != exitOK {
		t.Fatalf("初始 sync = %d, stderr=%s", code, errOut)
	}

	store.saveErr = errors.New("憑證寫入拒絕存取")
	code, out, errOut := h.run("rotate-key", "--env", "test")
	if code != exitPartial {
		t.Fatalf("憑證寫入失敗時 rotate-key = %d，要 %d (stdout=%q stderr=%q)", code, exitPartial, out, errOut)
	}
	if !strings.Contains(out, "新快照已上傳至 R2") {
		t.Errorf("rotate-key 失敗輸出缺少「新快照已上傳至 R2」提示：%q", out)
	}
	if !strings.Contains(out, "必須保存") || !strings.Contains(out, "復原金鑰") {
		t.Errorf("rotate-key 失敗輸出缺少必須保存復原金鑰提示：%q", out)
	}
	if !strings.Contains(errOut, "憑證寫入拒絕存取") {
		t.Errorf("stderr 缺少底層憑證寫入錯誤：%q", errOut)
	}
	newRecKey := lineWithPrefix(out, "kuramai-key:v1:")
	if newRecKey == "" || newRecKey == oldRecKey {
		t.Fatalf("rotate-key 失敗時未輸出完整新復原金鑰：stdout=%q", out)
	}
	newKeyID, newKey, err := kuramaisync.DecodeRecoveryKey(newRecKey)
	if err != nil || newKeyID == oldKeyID {
		t.Fatalf("輸出的新復原金鑰無效或未更換：%v (%s == %s)", err, newKeyID, oldKeyID)
	}
	obj, ok := srv.Get("snapshots/0000000002.enc")
	if !ok {
		t.Fatalf("R2 缺少新快照 snapshots/0000000002.enc，現有=%v", srv.Keys())
	}
	if _, gotKeyID, err := kuramaisync.OpenSnapshot(obj.Body, map[string][]byte{newKeyID: newKey}); err != nil || gotKeyID != newKeyID {
		t.Fatalf("輸出的復原金鑰無法解密 R2 最新快照：%v (keyID=%s want=%s)", err, gotKeyID, newKeyID)
	}
	loaded, err := h.creds.Load("test")
	if err != nil || loaded.KeyID != oldKeyID {
		t.Errorf("Save 失敗後本機憑證不應變更：keyID=%s want=%s err=%v", loaded.KeyID, oldKeyID, err)
	}
}

func openTestStore(t *testing.T, dbPath string) *ledger.Store {
	t.Helper()
	defaults := rules.DefaultSettings()
	s, err := ledger.Open(context.Background(), dbPath, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (h *cliHarness) commit(t *testing.T, env string, changes ...rules.Change) {
	t.Helper()
	s := openTestStore(t, filepath.Join(h.dir, env+".db"))
	_, err := s.Commit(context.Background(), changes, h.now, rules.Rates{})
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
}

func saveCash() rules.Change {
	return rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet"}}
}

func TestSyncPullsGeneratesRecurringFillsRatesPushesAndSeparatesEnvStates(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)

	rateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jpy":{"twd":0.21}}`))
	}))
	t.Cleanup(rateSrv.Close)

	h := newHarness(t)
	h.rates = rates.New(rates.Config{
		URLs: []string{rateSrv.URL + "/{tag}/{code}.json"},
		Now:  func() time.Time { return h.now },
	})

	if code, _, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret"); code != exitOK {
		t.Fatalf("init test = %d, stderr=%s", code, errOut)
	}

	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	ctx := context.Background()
	_, err := s.Commit(ctx, []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("bank"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "bank", Amount: 50000 * rules.AmountScale}, CreatedAt: h.now},
		rules.NewTransaction{TxID: "fx-pending", Entry: rules.Expense{
			Date: "2026-11-10", Item: "日本網購", SubcategoryID: "shopping"[:0] + "electronics",
			PaymentAccountID: "bank", PaymentMethod: rules.MethodCard, Amount: 1000 * rules.AmountScale, Currency: "JPY",
		}, CreatedAt: h.now},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rec-1", Kind: rules.KindExpense, SubcategoryID: "subscriptions",
			AccountID: "bank", PaymentMethod: rules.MethodCard, Item: "月費",
			Amount: 100 * rules.AmountScale, Currency: "TWD",
			Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5}, StartDate: "2026-11-01", EndKind: rules.EndNever,
		}},
	}, h.now, rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-10"}}})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	code, out, errOut := h.run("sync", "--env", "test")
	if code != exitOK {
		t.Fatalf("sync = %d, stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "定期交易=1，補算外幣=1") || !strings.Contains(out, "seq=1") {
		t.Errorf("sync 輸出不符預期：%s", out)
	}

	s = openTestStore(t, filepath.Join(h.dir, "test.db"))
	pending, err := s.PendingRateKeys(ctx)
	if err != nil || len(pending) != 0 {
		t.Errorf("補算後待補算鍵 = %v (%v), want empty", pending, err)
	}
	txs, err := s.RecentTransactions(ctx, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	var scheduled []string
	for _, tx := range txs {
		if tx.Row.RecurringID != nil {
			scheduled = append(scheduled, tx.Row.Date)
		}
	}
	if !slices.Equal(scheduled, []string{"2026-11-05"}) {
		t.Errorf("sync 產生的定期交易在 %v，要 2026-11-05 一筆", scheduled)
	}
	_ = s.Close()

	if _, err := os.Stat(filepath.Join(h.dir, "test.sync_state.json")); err != nil {
		t.Errorf("缺少 test.sync_state.json：%v", err)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "prod.sync_state.json")); !os.IsNotExist(err) {
		t.Errorf("test 同步不得寫入 prod.sync_state.json")
	}

	srvProd := r2fake.New("kuramai-prod", "prod-access", time.Now)
	t.Cleanup(srvProd.Close)
	if code, _, errOut := h.run("init", "--env", "prod",
		"--endpoint", srvProd.URL, "--bucket", srvProd.Bucket,
		"--access-key", "prod-access", "--secret-key", "prod-secret"); code != exitOK {
		t.Fatalf("init prod = %d, stderr=%s", code, errOut)
	}
	h.commit(t, "prod", saveCash())
	if code, _, errOut := h.run("sync", "--env", "prod"); code != exitOK {
		t.Fatalf("sync prod = %d, stderr=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "prod.sync_state.json")); err != nil {
		t.Errorf("缺少 prod.sync_state.json：%v", err)
	}
}

func TestSyncDivergenceResolveAndSnapshotsRestoreWithRecoveryKey(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)

	code, initOut, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret")
	if code != exitOK {
		t.Fatalf("init = %d, stderr=%s", code, errOut)
	}
	oldRecKey := lineWithPrefix(initOut, "kuramai-key:v1:")

	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	ctx := context.Background()
	_, err := s.Commit(ctx, []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("cash"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1000 * rules.AmountScale}, CreatedAt: h.now},
		rules.NewTransaction{TxID: "tx-1", Entry: rules.Expense{Date: "2026-11-02", Item: "早餐", SubcategoryID: "breakfast", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 50 * rules.AmountScale, Currency: "TWD"}, CreatedAt: h.now},
	}, h.now, rules.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	if code, _, errOut := h.run("sync", "--env", "test"); code != exitOK {
		t.Fatalf("sync 1 = %d, stderr=%s", code, errOut)
	}

	if code, _, errOut := h.run("rotate-key", "--env", "test"); code != exitOK {
		t.Fatalf("rotate-key = %d, stderr=%s", code, errOut)
	}

	creds, err := h.creds.Load("test")
	if err != nil {
		t.Fatal(err)
	}
	otherStore := openTestStore(t, filepath.Join(t.TempDir(), "other.db"))
	_, err = otherStore.Commit(ctx, []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("cash"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 2000 * rules.AmountScale}, CreatedAt: h.now},
		rules.NewTransaction{TxID: "remote-tx", Entry: rules.Expense{Date: "2026-11-03", Item: "遠端午餐", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 120 * rules.AmountScale, Currency: "TWD"}, CreatedAt: h.now},
	}, h.now, rules.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	otherRaw, _, err := otherStore.SnapshotBytes(ctx)
	_ = otherStore.Close()
	if err != nil {
		t.Fatal(err)
	}
	otherBlob, err := kuramaisync.SealSnapshot(otherRaw, creds.KeyID, creds.Key, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srv.Put("snapshots/0000000003.enc", r2fake.Object{Body: otherBlob, LastModified: h.now})

	s = openTestStore(t, filepath.Join(h.dir, "test.db"))
	_, err = s.Commit(ctx, []rules.Change{
		rules.NewTransaction{TxID: "local-tx", Entry: rules.Expense{Date: "2026-11-04", Item: "本機晚餐", SubcategoryID: "dinner", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 200 * rules.AmountScale, Currency: "TWD"}, CreatedAt: h.now},
	}, h.now, rules.Rates{})
	_ = s.Close()
	if err != nil {
		t.Fatal(err)
	}

	code, _, errOut = h.run("sync", "--env", "test")
	if code != exitDiverged {
		t.Fatalf("分歧 sync = %d, want %d (stderr=%s)", code, exitDiverged, errOut)
	}
	if !strings.Contains(errOut, "--resolve use-remote") || !strings.Contains(errOut, "--resolve force-push") {
		t.Errorf("分歧 stderr 缺少解衝突提示：%s", errOut)
	}

	if code, _, errOut := h.run("sync", "--env", "test", "--resolve", "force-push"); code != exitOK {
		t.Fatalf("sync --resolve force-push = %d, stderr=%s", code, errOut)
	}
	if keys := srv.Keys(); len(keys) != 4 || keys[3] != "snapshots/0000000004.enc" {
		t.Fatalf("force-push 後遠端快照 = %v，要含 seq 4", keys)
	}

	srv.Put("snapshots/0000000005.enc", r2fake.Object{Body: otherBlob, LastModified: h.now})
	s = openTestStore(t, filepath.Join(h.dir, "test.db"))
	_, err = s.Commit(ctx, []rules.Change{
		rules.NewTransaction{TxID: "local-tx-2", Entry: rules.Expense{Date: "2026-11-05", Item: "本機宵夜", SubcategoryID: "late-night", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 90 * rules.AmountScale, Currency: "TWD"}, CreatedAt: h.now},
	}, h.now, rules.Rates{})
	_ = s.Close()
	if err != nil {
		t.Fatal(err)
	}
	if code, _, _ := h.run("sync", "--env", "test"); code != exitDiverged {
		t.Fatalf("第二次分歧 sync = %d, want %d", code, exitDiverged)
	}
	if code, _, errOut := h.run("sync", "--env", "test", "--resolve", "use-remote"); code != exitOK {
		t.Fatalf("sync --resolve use-remote = %d, stderr=%s", code, errOut)
	}
	s = openTestStore(t, filepath.Join(h.dir, "test.db"))
	txs, _ := s.RecentTransactions(ctx, "", 10)
	_ = s.Close()
	if len(txs) != 1 || txs[0].Row.Item != "遠端午餐" {
		t.Fatalf("use-remote 後交易不符：%+v", txs)
	}

	code, snapOut, errOut := h.run("snapshot", "list", "--env", "test")
	if code != exitOK {
		t.Fatalf("snapshot list = %d, stderr=%s", code, errOut)
	}
	if !strings.Contains(snapOut, "seq=1") || !strings.Contains(snapOut, "seq=3") {
		t.Errorf("snapshot list 輸出不完整：%s", snapOut)
	}

	if code, _, _ := h.run("snapshot", "restore", "--env", "test", "--seq", "1"); code != exitErr {
		t.Errorf("還原舊金鑰快照缺 recovery-key 應回 %d，收到 %d", exitErr, code)
	}
	if code, _, _ := h.run("snapshot", "restore", "--env", "test", "--seq", "1", "--recovery-key", "test-bad-key"); code != exitUsage {
		t.Errorf("還原快照帶壞 recovery-key 應回 %d，收到 %d", exitUsage, code)
	}
	if code, _, errOut := h.run("snapshot", "restore", "--env", "test", "--seq", "1", "--recovery-key", oldRecKey); code != exitOK {
		t.Fatalf("還原舊金鑰快照 = %d, stderr=%s", code, errOut)
	}
	s = openTestStore(t, filepath.Join(h.dir, "test.db"))
	txs, _ = s.RecentTransactions(ctx, "", 10)
	_ = s.Close()
	if len(txs) != 1 || txs[0].Row.Item != "早餐" {
		t.Fatalf("還原 seq=1 後交易不符：%+v", txs)
	}
}

func TestBackupAndExportCSV(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	_, err := s.Commit(ctx, []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet"}},
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "m1", Name: "早餐店"}},
		rules.SaveTag{Tag: rules.Tag{ID: "t1", Name: "必吃"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("cash"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1000 * rules.AmountScale}, CreatedAt: h.now},
		rules.NewTransaction{TxID: rules.OpeningTxID("bank"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "bank", Amount: 5000 * rules.AmountScale}, CreatedAt: h.now.Add(time.Second)},
		rules.NewTransaction{TxID: "e1", Entry: rules.Expense{
			Date: "2026-11-02", Item: "蛋餅", SubcategoryID: "breakfast", MerchantID: "m1",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 45500, Currency: "TWD",
			TagIDs: []string{"non-essential", "t1"}, Note: "加起司",
		}, CreatedAt: h.now.Add(2 * time.Second)},
		rules.NewTransaction{TxID: "tr1", Entry: rules.Transfer{
			Date: "2026-11-03", Item: "提款", FromAccountID: "bank", ToAccountID: "cash", Amount: 500 * rules.AmountScale,
		}, CreatedAt: h.now.Add(3 * time.Second)},
		rules.NewTransaction{TxID: "del1", Entry: rules.Expense{
			Date: "2026-11-04", Item: "已刪飲料", SubcategoryID: "drinks",
			PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 50 * rules.AmountScale, Currency: "TWD",
		}, CreatedAt: h.now.Add(4 * time.Second)},
	}, h.now, rules.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(ctx, []rules.Change{rules.DeleteTransaction{TxID: "del1"}}, h.now.Add(5*time.Second), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	bakPath := filepath.Join(t.TempDir(), "out.db")
	if code, _, errOut := h.run("backup", "--env", "test", "--out", bakPath); code != exitOK {
		t.Fatalf("backup = %d, stderr=%s", code, errOut)
	}
	bakStore := openTestStore(t, bakPath)
	n, err := bakStore.LiveTxCount(ctx)
	_ = bakStore.Close()
	if err != nil || n != 4 {
		t.Fatalf("備份檔 LiveTxCount = %d (%v), want 4", n, err)
	}

	csvPath := filepath.Join(t.TempDir(), "out.csv")
	if code, _, errOut := h.run("export", "csv", "--env", "test", "--out", csvPath); code != exitOK {
		t.Fatalf("export csv = %d, stderr=%s", code, errOut)
	}
	raw, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("export csv 不得含 UTF-8 BOM")
	}
	recs, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	wantHeader := []string{"交易日", "類型", "主類別", "子類別", "店家", "品項", "台幣金額", "原幣金額", "幣別", "付款帳戶", "標籤", "備註"}
	if len(recs) != 5 {
		t.Fatalf("CSV 列數 = %d，要 5（1 表頭 + 4 存活交易）", len(recs))
	}
	if strings.Join(recs[0], ",") != strings.Join(wantHeader, ",") {
		t.Errorf("CSV 表頭 = %v，要 %v", recs[0], wantHeader)
	}
	if recs[3][1] != "支出" || recs[3][6] != "45.5" || recs[3][10] != "非必要, 必吃" || recs[3][11] != "加起司" {
		t.Errorf("支出列不符：%v", recs[3])
	}
	if recs[4][1] != "轉帳" || recs[4][6] != "0" || recs[4][9] != "銀行 -> 現金" {
		t.Errorf("轉帳列不符：%v", recs[4])
	}
}

type failIfCalledRates struct{ t *testing.T }

func (f failIfCalledRates) MarketRate(context.Context, string, string) (rules.Rate, error) {
	f.t.Error("唯讀查詢 --sync 不得呼叫匯率補算")
	return 0, context.DeadlineExceeded
}

func TestReadOnlyQueriesDefaultLocalAndSyncPullsOnlyWithoutFillOrPush(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	h.rates = failIfCalledRates{t: t}

	if code, _, errOut := h.run("tx", "list", "--env", "test"); code != exitOK {
		t.Fatalf("空帳本 list = %d, stderr=%s", code, errOut)
	}
	if code, _, _ := h.run("tx", "list", "--env", "test", "--month", "bad-month"); code != exitUsage {
		t.Errorf("壞 month 應回 %d，收到 %d", exitUsage, code)
	}
	if code, _, _ := h.run("tx", "list", "--env", "test", "--limit", "0"); code != exitUsage {
		t.Errorf("limit 0 應回 %d，收到 %d", exitUsage, code)
	}

	if code, _, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret"); code != exitOK {
		t.Fatalf("init = %d, stderr=%s", code, errOut)
	}
	creds, err := h.creds.Load("test")
	if err != nil {
		t.Fatal(err)
	}

	remoteStore := openTestStore(t, filepath.Join(t.TempDir(), "remote.db"))
	ctx := context.Background()
	_, err = remoteStore.Commit(ctx, []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("bank"), Entry: rules.OpeningBalance{Date: "2026-10-01", PaymentAccountID: "bank", Amount: 10000 * rules.AmountScale}, CreatedAt: h.now},
		rules.NewTransaction{TxID: "oct-tx", Entry: rules.Expense{Date: "2026-10-15", Item: "十月午餐", SubcategoryID: "lunch", PaymentAccountID: "bank", PaymentMethod: rules.MethodCard, Amount: 100 * rules.AmountScale, Currency: "TWD"}, CreatedAt: h.now},
		rules.NewTransaction{TxID: "nov-fx", Entry: rules.Expense{Date: "2026-11-05", Item: "十一月日圓", SubcategoryID: "electronics", PaymentAccountID: "bank", PaymentMethod: rules.MethodCard, Amount: 2000 * rules.AmountScale, Currency: "JPY"}, CreatedAt: h.now.Add(time.Second)},
	}, h.now, rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-05"}}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _, err := remoteStore.SnapshotBytes(ctx)
	_ = remoteStore.Close()
	if err != nil {
		t.Fatal(err)
	}
	blob, err := kuramaisync.SealSnapshot(raw, creds.KeyID, creds.Key, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srv.Put("snapshots/0000000001.enc", r2fake.Object{Body: blob, LastModified: h.now})

	code, out, errOut := h.run("tx", "list", "--env", "test")
	if code != exitOK {
		t.Fatalf("list local = %d, stderr=%s", code, errOut)
	}
	if len(srv.Requests()) != 0 {
		t.Errorf("未帶 --sync 不得連 R2，收到請求：%v", srv.Requests())
	}
	if strings.Contains(out, "十一月日圓") {
		t.Errorf("未拉取前不應看到遠端交易：%s", out)
	}

	code, out, errOut = h.run("tx", "list", "--env", "test", "--sync", "--month", "2026-11")
	if code != exitOK {
		t.Fatalf("list --sync = %d, stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "十一月日圓") || strings.Contains(out, "十月午餐") {
		t.Errorf("list --sync --month 2026-11 輸出不符：%s", out)
	}
	for _, req := range srv.Requests() {
		if strings.HasPrefix(req, "PUT ") {
			t.Errorf("list --sync 不得上傳快照：%s", req)
		}
	}

	code, stOut, errOut := h.run("status", "--env", "test", "--sync")
	if code != exitOK {
		t.Fatalf("status --sync = %d, stderr=%s", code, errOut)
	}
	if !strings.Contains(stOut, "synced_seq：1") || !strings.Contains(stOut, "已配對") {
		t.Errorf("status 輸出不符：%s", stOut)
	}

	code, catOut, errOut := h.run("category", "list", "--env", "test", "--sync")
	if code != exitOK {
		t.Fatalf("category list --sync = %d, stderr=%s", code, errOut)
	}
	if !strings.Contains(catOut, "飲食") || !strings.Contains(catOut, "早餐") {
		t.Errorf("category list 輸出不完整：%s", catOut)
	}
}

func TestSubcategoryAddDisambiguatesValidatesAndPushesOnlyWithSync(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)

	if code, _, _ := h.run("subcategory", "add", "--env", "test", "--sync",
		"--category", "飲食", "--name", "咖啡廳", "--icon", "coffee", "--swatch", "1"); code != exitErr {
		t.Fatalf("未配對 subcategory add --sync 應回 %d，收到 %d", exitErr, code)
	}

	if code, _, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret"); code != exitOK {
		t.Fatalf("init = %d, stderr=%s", code, errOut)
	}

	if code, _, errOut := h.run("subcategory", "add", "--env", "test",
		"--category", "其他", "--name", "獎金", "--icon", "award", "--swatch", "7"); code != exitUsage {
		t.Fatalf("同名「其他」缺 --kind 應回 %d，收到 %d (stderr=%s)", exitUsage, code, errOut)
	}

	if code, _, _ := h.run("subcategory", "add", "--env", "test",
		"--category", "飲食", "--name", "咖啡廳", "--icon", "coffee", "--swatch", "11"); code != exitUsage {
		t.Fatalf("swatch 11 應回 %d，收到 %d", exitUsage, code)
	}

	code, out, errOut := h.run("subcategory", "add", "--env", "test", "--sync",
		"--category", "其他", "--kind", "income", "--name", "獎金", "--icon", "award", "--swatch", "7")
	if code != exitOK {
		t.Fatalf("subcategory add = %d, stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "獎金") {
		t.Errorf("subcategory add 輸出缺少新子類別名稱：%s", out)
	}
	if keys := srv.Keys(); len(keys) != 1 || keys[0] != "snapshots/0000000001.enc" {
		t.Fatalf("subcategory add --sync 後應上傳 1 份快照，遠端為 %v", keys)
	}

	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	set, err := s.Settings(context.Background())
	_ = s.Close()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sub := range set.Subcategories {
		if sub.Name == "獎金" && sub.CategoryID == "other-income" && sub.Kind == rules.KindIncome && sub.Swatch == 7 && sub.SortOrder == 4 {
			found = true
		}
	}
	if !found {
		t.Errorf("找不到新增的收入子類別「獎金」（SortOrder=4, Swatch=7）：%+v", set.Subcategories)
	}

	if code, _, _ := h.run("subcategory", "add", "--env", "test",
		"--category", "other-income", "--name", "獎金", "--icon", "award", "--swatch", "7"); code != exitUsage {
		t.Errorf("重複子類別名稱應回 %d，收到 %d", exitUsage, code)
	}
}

func TestForcePushFillsPendingRatesBeforeSingleUploadAndReportsHints(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)

	rateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jpy":{"twd":0.22}}`))
	}))
	t.Cleanup(rateSrv.Close)

	h := newHarness(t)
	h.rates = rates.New(rates.Config{
		URLs: []string{rateSrv.URL + "/{tag}/{code}.json"},
		Now:  func() time.Time { return h.now },
	})

	code, _, errOut := h.run("sync", "--env", "test")
	if code != exitErr || !strings.Contains(errOut, "kuramai init --env test") {
		t.Errorf("未配對 sync 應回 %d 並提示 init，得到 code=%d stderr=%s", exitErr, code, errOut)
	}

	if code, _, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret"); code != exitOK {
		t.Fatalf("init = %d, stderr=%s", code, errOut)
	}
	h.commit(t, "test", saveCash())
	if code, _, errOut := h.run("sync", "--env", "test"); code != exitOK {
		t.Fatalf("初始 sync = %d, stderr=%s", code, errOut)
	}

	creds, err := h.creds.Load("test")
	if err != nil {
		t.Fatal(err)
	}
	remoteBlob, err := kuramaisync.SealSnapshot([]byte("remote-dummy"), creds.KeyID, creds.Key, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srv.Put("snapshots/0000000002.enc", r2fake.Object{Body: remoteBlob, LastModified: h.now})

	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	ctx := context.Background()
	_, err = s.Commit(ctx, []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("bank"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "bank", Amount: 50000 * rules.AmountScale}, CreatedAt: h.now},
		rules.NewTransaction{TxID: "fx-div", Entry: rules.Expense{
			Date: "2026-11-10", Item: "日圓待補算", SubcategoryID: "electronics",
			PaymentAccountID: "bank", PaymentMethod: rules.MethodCard, Amount: 1000 * rules.AmountScale, Currency: "JPY",
		}, CreatedAt: h.now},
	}, h.now, rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-10"}}})
	_ = s.Close()
	if err != nil {
		t.Fatal(err)
	}

	if code, _, _ := h.run("sync", "--env", "test"); code != exitDiverged {
		t.Fatalf("分歧 sync = %d, want %d", code, exitDiverged)
	}
	code, out, errOut := h.run("sync", "--env", "test", "--resolve", "force-push")
	if code != exitOK {
		t.Fatalf("force-push = %d, stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "補算外幣=1") || !strings.Contains(out, "上傳=true（seq=3）") {
		t.Errorf("force-push 輸出應為單次補算並上傳 seq=3：%s", out)
	}
	if keys := srv.Keys(); len(keys) != 3 || keys[2] != "snapshots/0000000003.enc" {
		t.Errorf("force-push 應只上傳一份 seq=3，遠端為 %v", keys)
	}

	srv.SetAccessKeyID("revoked")
	code, _, errOut = h.run("sync", "--env", "test")
	if code != exitAuthFailed || !strings.Contains(errOut, "rotate-key") || strings.Contains(errOut, "kuramai init") {
		t.Errorf("403 應回 %d 並只提示 rotate-key，得到 code=%d stderr=%s", exitAuthFailed, code, errOut)
	}

	fresh := newHarness(t)
	srv.SetAccessKeyID("test-access")
	if code, _, errOut := fresh.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret"); code != exitOK {
		t.Fatalf("fresh init = %d, stderr=%s", code, errOut)
	}
	if code, _, errOut := fresh.run("snapshot", "list", "--env", "test"); code != exitOK {
		t.Fatalf("fresh snapshot list = %d, stderr=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(fresh.dir, "test.db")); !os.IsNotExist(err) {
		t.Errorf("snapshot list 不得建立本機 .db 檔")
	}
}

func TestSyncTimesOutOnUnresponsiveR2Endpoint(t *testing.T) {
	hung := r2fake.NewUnresponsiveServer()
	t.Cleanup(hung.Close)

	h := newHarness(t)
	h.s3Factory = func(cfg kuramaisync.S3Config) kuramaisync.S3Client {
		if cfg.HTTP != nil || cfg.Timeout != 0 {
			t.Errorf("CLI 應讓 sync.NewS3Client 套用 DefaultHTTPTimeout：HTTP=%v Timeout=%v", cfg.HTTP, cfg.Timeout)
		}
		cfg.Timeout = 50 * time.Millisecond
		return kuramaisync.NewS3Client(cfg)
	}
	if code, _, errOut := h.run("init", "--env", "test",
		"--endpoint", hung.URL, "--bucket", "kuramai-test",
		"--access-key", "test-access", "--secret-key", "test-secret"); code != exitOK {
		t.Fatalf("init = %d, stderr=%s", code, errOut)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	code, _, errOut := h.runCtx(ctx, "sync", "--env", "test")
	if code != exitErr {
		t.Fatalf("無回應端點應回 %d，得到 %d（stderr=%s）", exitErr, code, errOut)
	}
	if ctx.Err() != nil {
		t.Fatalf("應由 R2 HTTP 客戶端逾時結束，不是呼叫端 context：%v", ctx.Err())
	}
	if !strings.Contains(errOut, "deadline exceeded") && !strings.Contains(errOut, "Client.Timeout") {
		t.Errorf("stderr 應包含逾時原因：%q", errOut)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Errorf("無回應端點耗時 %v，應在 1s 內逾時", elapsed)
	}
}

func TestSyncCommandSendsStartAfterOnSubsequentSync(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)

	if code, _, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret"); code != exitOK {
		t.Fatalf("init = %d, stderr=%s", code, errOut)
	}
	h.commit(t, "test", saveCash())
	if code, _, errOut := h.run("sync", "--env", "test"); code != exitOK {
		t.Fatalf("初次 sync = %d, stderr=%s", code, errOut)
	}
	if keys := srv.Keys(); len(keys) != 1 || keys[0] != "snapshots/0000000001.enc" {
		t.Fatalf("初次 sync 後遠端快照 = %v，要 [snapshots/0000000001.enc]", keys)
	}
	for _, req := range srv.Requests() {
		if strings.Contains(req, "start-after=") {
			t.Errorf("初次 sync 不應帶 start-after：%s", req)
		}
	}

	before := len(srv.Requests())
	if code, _, errOut := h.run("sync", "--env", "test"); code != exitOK {
		t.Fatalf("第二次 sync = %d, stderr=%s", code, errOut)
	}
	reqs := srv.Requests()[before:]
	listCount := 0
	for _, req := range reqs {
		if strings.HasPrefix(req, "GET ") && strings.Contains(req, "list-type=2") {
			listCount++
			if !strings.Contains(req, "start-after=snapshots%2F0000000001.enc") {
				t.Errorf("第二次 sync 列舉請求缺少 start-after：%s", req)
			}
		}
	}
	if listCount != 1 {
		t.Fatalf("第二次 sync 列舉請求數為 %d，要 1，全部請求=%v", listCount, reqs)
	}
}

func TestSyncingAnInitialLedgerUploadsNothingAndWritesNoState(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	initPairedTestEnv(t, h, srv)

	for range 2 {
		code, out, errOut := h.run("sync", "--env", "test")
		if code != exitOK || out != "同步完成（test）：拉取更新=false，定期交易=0，補算外幣=0，上傳=false（seq=0）\n" {
			t.Fatalf("初始帳本 sync = %d, stdout=%q, stderr=%q", code, out, errOut)
		}
		if keys := srv.Keys(); len(keys) != 0 {
			t.Errorf("初始帳本 sync 後遠端快照 = %v，要沒有快照", keys)
		}
		if _, err := os.Stat(filepath.Join(h.dir, "test.sync_state.json")); !os.IsNotExist(err) {
			t.Errorf("初始帳本 sync 後同步狀態檔的 Stat 得到 %v，要沒有這個檔案", err)
		}
	}
}

func TestTheFirstWriteOfAnyKindUploadsTheFirstSnapshotOnce(t *testing.T) {
	t.Parallel()
	now := newHarness(t).now
	for _, tc := range []struct {
		name    string
		changes []rules.Change
	}{
		{"交易", []rules.Change{saveCash(), rules.NewTransaction{TxID: "lunch", CreatedAt: now, Entry: rules.Expense{
			Date: "2026-11-10", Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 120 * rules.AmountScale, Currency: "TWD",
		}}}},
		{"付款帳戶", []rules.Change{saveCash()}},
		{"主類別", []rules.Change{rules.SaveCategory{Category: rules.Category{ID: "pets", Kind: rules.KindExpense, Name: "寵物", Icon: "house", SortOrder: 10}}}},
		{"子類別", []rules.Change{rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "bento", CategoryID: "food", Kind: rules.KindExpense, Name: "便當", Icon: "utensils", Swatch: 1, SortOrder: 99}}}},
		{"預算", []rules.Change{rules.SaveBudget{Budget: rules.Budget{Total: 10_000 * rules.AmountScale}}}},
		{"定期交易", []rules.Change{saveCash(), rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rent", Kind: rules.KindExpense, SubcategoryID: "subscriptions", AccountID: "cash", PaymentMethod: rules.MethodCash,
			Item: "月費", Amount: 100 * rules.AmountScale, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5},
			StartDate: "2026-11-01", EndKind: rules.EndNever,
		}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := r2fake.New("kuramai-test", "test-access", time.Now)
			t.Cleanup(srv.Close)
			h := newHarness(t)
			initPairedTestEnv(t, h, srv)
			h.commit(t, "test", tc.changes...)

			for _, want := range []string{"上傳=true（seq=1）", "上傳=false（seq=1）"} {
				if code, out, errOut := h.run("sync", "--env", "test"); code != exitOK || !strings.Contains(out, want) {
					t.Errorf("sync = %d, stdout=%q, stderr=%q，要 %s", code, out, errOut, want)
				}
			}
			if keys := srv.Keys(); len(keys) != 1 || keys[0] != "snapshots/0000000001.enc" {
				t.Errorf("遠端快照 = %v，要只有 seq 1", keys)
			}
		})
	}
}

func TestSyncingAnInitialLedgerAdoptsTheCloudLedger(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	old := newHarness(t)
	initPairedTestEnv(t, old, srv)
	old.commit(t, "test", saveCash())
	if code, _, errOut := old.run("sync", "--env", "test"); code != exitOK {
		t.Fatalf("舊電腦 sync = %d, stderr=%s", code, errOut)
	}

	fresh := newHarness(t)
	fresh.creds = old.creds
	code, out, errOut := fresh.run("sync", "--env", "test")
	if code != exitOK || !strings.Contains(out, "拉取更新=true") || !strings.Contains(out, "上傳=false（seq=1）") {
		t.Fatalf("新電腦 sync = %d, stdout=%q, stderr=%q", code, out, errOut)
	}
	s := openTestStore(t, filepath.Join(fresh.dir, "test.db"))
	set, err := s.Settings(context.Background())
	_ = s.Close()
	if err != nil || len(set.PaymentAccounts) != 1 || set.PaymentAccounts[0].ID != "cash" {
		t.Errorf("新電腦的付款帳戶 = %+v（%v），要雲端的現金帳戶", set.PaymentAccounts, err)
	}
}

func TestRotateKeyOnAnInitialLedgerUploadsTheFirstSnapshot(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	initPairedTestEnv(t, h, srv)

	code, out, errOut := h.run("rotate-key", "--env", "test")
	if code != exitOK {
		t.Fatalf("rotate-key = %d, stderr=%s", code, errOut)
	}
	keyID, key, err := kuramaisync.DecodeRecoveryKey(lineWithPrefix(out, "kuramai-key:v1:"))
	if err != nil {
		t.Fatal(err)
	}
	obj, ok := srv.Get("snapshots/0000000001.enc")
	if !ok {
		t.Fatalf("rotate-key 後遠端快照 = %v，要有 seq 1", srv.Keys())
	}
	if _, _, err := kuramaisync.OpenSnapshot(obj.Body, map[string][]byte{keyID: key}); err != nil {
		t.Errorf("新金鑰解不開 seq 1：%v", err)
	}
}
