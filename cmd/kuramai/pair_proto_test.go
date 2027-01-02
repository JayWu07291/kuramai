package main

import (
	"bytes"
	"context"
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
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

func (h *writeHarness) pairString(t *testing.T) string {
	t.Helper()
	res, err := h.client(t).PairShow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res.Data.PairString
}

func (h *writeHarness) unpairedDevice(t *testing.T) *writeHarness {
	t.Helper()
	other := newWriteHarness(t)
	other.srv = h.srv
	return other
}

func pairedCloud(t *testing.T) (*writeHarness, string) {
	t.Helper()
	h := newWriteHarness(t)
	h.pair(t)
	h.commit(t, "test", saveCash())
	h.mustRun(t, "sync")
	return h, h.pairString(t)
}

func (h *writeHarness) statePath() string { return filepath.Join(h.dir, "test.sync_state.json") }

func TestPairJoinReadsThePairStringFromEverySource(t *testing.T) {
	t.Parallel()
	first, pairString := pairedCloud(t)
	body := `{"pair_string":"` + pairString + `"}`
	for _, tc := range []struct {
		name  string
		stdin string
		args  []string
	}{
		{"旗標", "", []string{"--pair-string", pairString}},
		{"標準輸入", pairString + "\r\n", []string{"--pair-string", "-"}},
		{"帶 BOM 的標準輸入", string(utf8BOM) + pairString, []string{"--pair-string", "-"}},
		{"標準輸入 JSON", body, []string{"--input", "-"}},
		{"JSON 檔案", "", []string{"--input", writeTempFile(t, "pair.json", []byte(body))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := first.unpairedDevice(t)
			h.stdin = strings.NewReader(tc.stdin)
			code, out, errOut := h.run(append([]string{"pair", "join", "--env", "test", "--json"}, tc.args...)...)
			env := mustEnvelope(t, code, out, errOut)
			if keys := dataKeys(t, env); code != 0 || !slices.Equal(keys, []string{"env", "key_id", "ledger_version"}) {
				t.Fatalf("= %d %s", code, out)
			}
			if env.Sync == nil || !env.Sync.PullUpdated || env.Sync.Uploaded || env.Sync.Seq != 1 {
				t.Errorf("sync = %+v", env.Sync)
			}
			if strings.Contains(out, pairString) {
				t.Error("pair join 的回應不得帶出配對字串")
			}
			if got := h.pairString(t); got != pairString {
				t.Error("儲存的憑證與配對字串不符")
			}
		})
	}
}

func TestPairJoinRejectsBadInputWithoutTouchingThisDevice(t *testing.T) {
	t.Parallel()
	first, pairString := pairedCloud(t)
	creds, err := first.creds.Load("test")
	if err != nil {
		t.Fatal(err)
	}
	creds.Env = "prod"
	prodString, err := kuramaisync.EncodePair(creds)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		stdin string
		args  []string
		code  cliproto.Code
		exit  int
	}{
		{"沒有配對字串", "", nil, "USAGE_ERROR", 2},
		{"標準輸入空白", " \n", []string{"--pair-string", "-"}, "USAGE_ERROR", 2},
		{"JSON 缺欄位", "{}", []string{"--input", "-"}, "USAGE_ERROR", 2},
		{"兩種來源併用", `{"pair_string":"x"}`, []string{"--input", "-", "--pair-string", pairString}, "USAGE_ERROR", 2},
		{"不是配對字串", "", []string{"--pair-string", "abc"}, "INVALID_PAIRING", 1},
		{"環境不符", "", []string{"--pair-string", prodString}, "ENV_MISMATCH", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := first.unpairedDevice(t)
			before := len(h.srv.Requests())
			h.stdin = strings.NewReader(tc.stdin)
			code, out, errOut := h.run(append([]string{"pair", "join", "--env", "test", "--json"}, tc.args...)...)
			env := mustEnvelope(t, code, out, errOut)
			if code != tc.exit || env.Error.Code != tc.code {
				t.Errorf("= %d %s，要 %d %s", code, out, tc.exit, tc.code)
			}
			for _, name := range []string{"test", "prod"} {
				if _, err := h.creds.Load(name); !errors.Is(err, kuramaisync.ErrNotPaired) {
					t.Errorf("%s 憑證 = %v，要沒有憑證", name, err)
				}
			}
			if entries, _ := os.ReadDir(h.dir); len(entries) != 0 || len(h.srv.Requests()) != before {
				t.Errorf("被拒絕的 pair join 動到檔案 %v 或雲端", entries)
			}
		})
	}
}

func TestPairJoinClearsStaleSyncState(t *testing.T) {
	t.Parallel()
	t.Run("憑證失效後重新配對", func(t *testing.T) {
		h, pairString := pairedCloud(t)
		h.srv.SetAccessKeyID("rotated")
		if code, _, _ := h.run("sync", "--env", "test"); code != 4 {
			t.Fatalf("sync = %d，要 4", code)
		}
		h.srv.SetAccessKeyID("test-access")
		if code, _, _ := h.run("sync", "--env", "test"); code != 4 {
			t.Fatalf("重新配對前 sync = %d，要維持 4", code)
		}
		if out := h.mustRun(t, "pair", "join", "--pair-string", pairString); !strings.HasPrefix(out, "已完成 test 環境配對（key_id=") || !strings.HasSuffix(out, "：拉取更新=false（seq=1）\n") {
			t.Errorf("文字輸出 = %q", out)
		}
		h.mustRun(t, "sync")
	})
	t.Run("帳本檔不見了但狀態檔還在", func(t *testing.T) {
		h, pairString := pairedCloud(t)
		if err := os.Remove(filepath.Join(h.dir, "test.db")); err != nil {
			t.Fatal(err)
		}
		res, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: pairString})
		if err != nil || res.Outcome != cliproto.OutcomeOK || !res.Sync.PullUpdated || res.Data.LedgerVersion != 1 {
			t.Errorf("PairJoin() = %+v（%v），要重新拉取雲端帳本", res, err)
		}
	})
}

func TestPairJoinIsPartialOnceTheCredentialsAreSaved(t *testing.T) {
	t.Parallel()
	first, pairString := pairedCloud(t)
	for _, tc := range []struct {
		name  string
		setup func(*testing.T, *writeHarness)
		code  cliproto.Code
	}{
		{"網路錯誤", func(_ *testing.T, h *writeHarness) { h.hook.listErr = errors.New("dial tcp: no route") }, "SYNC_FAILED"},
		{"版本分歧", func(t *testing.T, h *writeHarness) { h.commitPendingRate(t) }, "SYNC_DIVERGED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := first.unpairedDevice(t)
			tc.setup(t, h)
			env := h.mustPartial(t, tc.code, "pair", "join", "--pair-string", pairString)
			if (tc.code == cliproto.CodeSyncDiverged) != (env.Sync.Error.Details != nil) {
				t.Errorf("details = %+v", env.Sync.Error.Details)
			}
			if got := h.pairString(t); got != pairString {
				t.Error("partial 必須保留已經儲存的憑證")
			}
			h.wantPartialText(t, []string{"pair", "join", "--pair-string", pairString}, "已完成 test 環境配對", "請執行 kuramai sync --env test")
		})
	}
	t.Run("憑證存不了時是 error", func(t *testing.T) {
		h := first.unpairedDevice(t)
		h.credStore = hookedCredStore{h.creds, func() error { return errors.New("憑證寫入拒絕存取") }}
		_, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: pairString})
		h.wantCommandError(t, err, "INTERNAL_ERROR", 1)
	})
	t.Run("狀態不明時不儲存憑證", func(t *testing.T) {
		h, current := pairedCloud(t)
		creds := h.loadCreds(t)
		creds.AccessKeyID = "incoming"
		breakSyncState(t, h.cliHarness)
		_, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: encodePair(t, creds)})
		h.wantCommandError(t, err, "SYNC_STATE_UNKNOWN", 1)
		if h.pairString(t) != current {
			t.Error("狀態不明時必須保留現有憑證")
		}
	})
	t.Run("未配對但留著損毀的同步狀態", func(t *testing.T) {
		h := first.unpairedDevice(t)
		h.commit(t, "test", saveCash())
		breakSyncState(t, h.cliHarness)
		_, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: pairString})
		h.wantCommandError(t, err, "USAGE_ERROR", 2)
		if _, err := h.creds.Load("test"); !errors.Is(err, kuramaisync.ErrNotPaired) {
			t.Errorf("憑證 = %v，要沒有憑證", err)
		}
	})
}

func encodePair(t *testing.T, creds kuramaisync.Credentials) string {
	t.Helper()
	raw, err := kuramaisync.EncodePair(creds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (h *writeHarness) loadCreds(t *testing.T) kuramaisync.Credentials {
	t.Helper()
	creds, err := h.creds.Load("test")
	if err != nil {
		t.Fatal(err)
	}
	return creds
}

func (h *writeHarness) addBentoAndSync(t *testing.T) {
	t.Helper()
	if code, _, errOut := h.run(bentoFlags("--sync")...); code != 0 {
		t.Fatalf("subcategory add --sync = %d %s", code, errOut)
	}
}

func TestPairJoinRefusesToSwitchBuckets(t *testing.T) {
	t.Parallel()
	h, pairString := pairedCloud(t)
	h.addBentoAndSync(t)
	lower, lowerString := pairedCloud(t)
	same, sameString := pairedCloud(t)
	same.addBentoAndSync(t)
	renamed := h.loadCreds(t)
	renamed.Bucket = "another-bucket"
	state, err := os.ReadFile(h.statePath())
	if err != nil {
		t.Fatal(err)
	}
	version := h.storedVersion(t)
	requests := func() int { return len(h.srv.Requests()) + len(lower.srv.Requests()) + len(same.srv.Requests()) }
	before := requests()
	for name, incoming := range map[string]string{"較低序號": lowerString, "相同序號": sameString, "同端點不同 bucket": encodePair(t, renamed)} {
		t.Run(name, func(t *testing.T) {
			_, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: incoming})
			h.wantCommandError(t, err, "USAGE_ERROR", 2)
			if !strings.Contains(err.Error(), "kuramai pair remove --env test") {
				t.Errorf("錯誤 = %v，要說明先解除配對", err)
			}
			after, rerr := os.ReadFile(h.statePath())
			if rerr != nil || string(after) != string(state) || h.pairString(t) != pairString || h.storedVersion(t) != version || requests() != before {
				t.Errorf("被拒絕的 pair join 動到憑證、同步狀態、帳本或雲端（%v）", rerr)
			}
		})
	}
	h.mustRun(t, "pair", "remove")
	if code, _, errOut := h.run("pair", "join", "--env", "test", "--pair-string", lowerString); code != 5 || h.pairString(t) != lowerString {
		t.Errorf("解除配對後改配對 = %d %q，要儲存新憑證並由使用者選版本", code, errOut)
	}
}

func TestPairJoinRefusesSyncStateLeftByAnotherBucket(t *testing.T) {
	t.Parallel()
	const incomingSeq = 3
	h, _ := pairedCloud(t)
	h.syncUpTo(t, 8)
	other, otherString := pairedCloud(t)
	other.syncUpTo(t, incomingSeq)
	if err := h.creds.Delete("test"); err != nil {
		t.Fatal(err)
	}
	state, err := os.ReadFile(h.statePath())
	if err != nil {
		t.Fatal(err)
	}
	version, requests := h.storedVersion(t), len(other.srv.Requests())
	_, err = h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: otherString})
	h.wantCommandError(t, err, "USAGE_ERROR", 2)
	if !strings.Contains(err.Error(), "kuramai pair remove --env test") {
		t.Errorf("錯誤 = %v，要說明先解除配對", err)
	}
	if _, err := h.creds.Load("test"); !errors.Is(err, kuramaisync.ErrNotPaired) {
		t.Errorf("憑證 = %v，要沒有憑證", err)
	}
	if after, err := os.ReadFile(h.statePath()); err != nil || string(after) != string(state) || h.storedVersion(t) != version || len(other.srv.Requests()) != requests {
		t.Errorf("被拒絕的 pair join 動到同步狀態、帳本或雲端（%v）", err)
	}

	h.mustRun(t, "pair", "remove")
	res, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: otherString})
	if err != nil || res.Outcome != cliproto.OutcomePartial || res.Sync.Seq != incomingSeq || res.Sync.Error.Code != cliproto.CodeSyncDiverged {
		t.Fatalf("清除後 PairJoin() = %+v（%v），要看到新 bucket 的 seq=%d", res, err, incomingSeq)
	}
	h.mustRun(t, "sync", "--resolve", "use-remote")
	if after := h.storedVersion(t); after != other.storedVersion(t) || len(other.srv.Keys()) != incomingSeq {
		t.Errorf("帳本版本 = %d，雲端 %v，要拉取新 bucket 的帳本", after, other.srv.Keys())
	}
}

func TestPairJoinReportsAnUnreadableLeftoverFile(t *testing.T) {
	t.Parallel()
	first, pairString := pairedCloud(t)
	h := first.unpairedDevice(t)
	h.commit(t, "test", saveCash())
	if err := os.Symlink(h.statePath(), h.statePath()); err != nil {
		t.Skipf("這台電腦不能建立符號連結：%v", err)
	}
	_, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: pairString})
	h.wantCommandError(t, err, "INTERNAL_ERROR", 1)
	if _, err := h.creds.Load("test"); !errors.Is(err, kuramaisync.ErrNotPaired) {
		t.Errorf("憑證 = %v，要沒有憑證", err)
	}
}

func TestPairJoinUpdatesTheTokenAndKeyOfTheSameBucket(t *testing.T) {
	t.Parallel()
	h, pairString := pairedCloud(t)
	other := h.unpairedDevice(t)
	other.mustRun(t, "pair", "join", "--pair-string", pairString)
	h.srv.SetAccessKeyID("rotated-access")
	other.mustRun(t, "rotate-key", "--access-key", "rotated-access", "--secret-key", "rotated-secret")

	rotated := other.pairString(t)
	res, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: rotated})
	if err != nil || res.Outcome != cliproto.OutcomeOK || !res.Sync.PullUpdated || res.Sync.Seq != 2 {
		t.Fatalf("PairJoin() = %+v（%v）", res, err)
	}
	if creds := h.loadCreds(t); creds.AccessKeyID != "rotated-access" || h.pairString(t) != rotated {
		t.Errorf("憑證 = %s，要換成新 token 與新金鑰", creds.AccessKeyID)
	}
	h.mustRun(t, "sync")
}

func TestPairJoinKeepsCredentialsItCannotRead(t *testing.T) {
	t.Parallel()
	h, pairString := pairedCloud(t)
	creds := h.loadCreds(t)
	creds.AccessKeyID = "incoming"
	h.credStore = lockedCredStore{h.creds}
	_, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: encodePair(t, creds)})
	h.wantCommandError(t, err, "INTERNAL_ERROR", 1)
	h.credStore = nil
	if !strings.Contains(err.Error(), "憑證檔正由其他程序使用") || h.pairString(t) != pairString {
		t.Errorf("錯誤 = %v，現有憑證必須保留", err)
	}
}

func (h *writeHarness) addBank(t *testing.T, i int) {
	t.Helper()
	h.commit(t, "test", rules.SavePaymentAccount{Account: rules.PaymentAccount{
		ID: fmt.Sprintf("bank-%d", i), Name: fmt.Sprintf("銀行 %d", i), Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark",
	}})
}

func (h *writeHarness) syncUpTo(t *testing.T, head int) {
	t.Helper()
	for i := len(h.srv.Keys()); i < head; i++ {
		h.addBank(t, i)
		h.mustRun(t, "sync")
	}
}

func lostLedger(t *testing.T, head int) (*writeHarness, int64) {
	t.Helper()
	h, _ := pairedCloud(t)
	for i := range 4 {
		h.addBank(t, 100+i)
	}
	h.syncUpTo(t, head)
	version := h.storedVersion(t)
	if err := os.Remove(filepath.Join(h.dir, "test.db")); err != nil {
		t.Fatal(err)
	}
	return h, version
}

func TestAnEmptyLedgerNeverReplacesTheCloudLedger(t *testing.T) {
	t.Parallel()
	const head = 8
	recreate := map[string]func(*testing.T, string){
		"版本 0 的帳本": func(t *testing.T, path string) {
			if err := openTestStore(t, path).Close(); err != nil {
				t.Fatal(err)
			}
		},
		"0 byte 的帳本檔": func(t *testing.T, path string) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	commands := map[string]func(*testing.T, *writeHarness) (*cliproto.SyncResult, error){
		"rate fill --sync": func(t *testing.T, h *writeHarness) (*cliproto.SyncResult, error) {
			res, err := h.client(t).RateFill(context.Background(), cliproto.RateFillRequest{Sync: true})
			return res.Sync, err
		},
		"sync": func(t *testing.T, h *writeHarness) (*cliproto.SyncResult, error) {
			res, err := h.client(t).Sync(context.Background(), cliproto.ResolveNone)
			return res.Sync, err
		},
	}
	for ledgerName, create := range recreate {
		for command, run := range commands {
			t.Run(ledgerName+" "+command, func(t *testing.T) {
				h, version := lostLedger(t, head)
				create(t, filepath.Join(h.dir, "test.db"))
				var state kuramaisync.SyncState
				raw, err := os.ReadFile(h.statePath())
				if err := errors.Join(err, json.Unmarshal(raw, &state)); err != nil || state.SyncedSeq != head || state.SyncedLedgerVersion != 12 {
					t.Fatalf("同步狀態 = %+v（%v）", state, err)
				}
				got, err := run(t, h)
				if err != nil || !got.PullUpdated || got.Uploaded || got.Seq != head {
					t.Errorf("sync = %+v（%v），要拉取 seq=%d", got, err, head)
				}
				if after := h.storedVersion(t); after != version || len(h.srv.Keys()) != head {
					t.Errorf("帳本版本 = %d，要 %d，雲端 %v", after, version, h.srv.Keys())
				}
			})
		}
	}
}

func emptyLedgerWithState(t *testing.T, head int) (*writeHarness, int64, []byte) {
	t.Helper()
	h, version := lostLedger(t, head)
	state, err := os.ReadFile(h.statePath())
	if err := errors.Join(err, openTestStore(t, filepath.Join(h.dir, "test.db")).Close()); err != nil {
		t.Fatal(err)
	}
	h.hook.beforePut = func() { t.Error("空帳本不得上傳") }
	return h, version, state
}

func (h *writeHarness) writeState(t *testing.T, raw []byte) {
	t.Helper()
	if err := os.WriteFile(h.statePath(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

type loadHookCredStore struct {
	kuramaisync.CredStore
	onLoad func()
}

func (s loadHookCredStore) Load(env string) (kuramaisync.Credentials, error) {
	s.onLoad()
	return s.CredStore.Load(env)
}

func TestAnEmptyLedgerIsNotUploadedWhenTheFirstStateReadFails(t *testing.T) {
	t.Parallel()
	const head = 8
	ctx := context.Background()
	for name, run := range map[string]func(*cli, *envContext) error{
		"sync": func(c *cli, ec *envContext) error {
			data := cliproto.SyncRunResult{Env: cliproto.EnvTest}
			return c.finishSync(ctx, ec, data, c.syncNormal(ctx, ec, &data))
		},
		"rate fill --sync": func(c *cli, ec *envContext) error {
			fill := rateFill{sync: &cliproto.SyncResult{}}
			err := c.fillRates(ctx, ec, &fill)
			return c.settleRateFill(ctx, ec, fill, err)
		},
	} {
		t.Run(name+" 拉取前恢復", func(t *testing.T) {
			h, version, state := emptyLedgerWithState(t, head)
			breakSyncState(t, h.cliHarness)
			c := newCLI(deps{
				stdout: &h.stdout, stderr: &h.stderr, s3Factory: h.s3Factory, now: func() time.Time { return h.now },
				dataDir:     func() (string, error) { return h.dir, nil },
				credStore:   func(string) (kuramaisync.CredStore, error) { return h.creds, nil },
				rateFetcher: func() ledger.RateFetcher { return noopRates{} },
			})
			c.env.val = "test"
			ec, err := c.openEnv(ctx)
			if err != nil {
				t.Fatal(err)
			}
			h.writeState(t, state)
			err = run(c, ec)
			ec.close()
			if after := h.storedVersion(t); err != nil || after != version || len(h.srv.Keys()) != head {
				t.Errorf("err = %v，帳本版本 = %d，要拉取 seq=%d 的版本 %d，雲端 %v", err, after, head, version, h.srv.Keys())
			}
		})
	}
	for _, args := range [][]string{
		{"sync"}, {"rate", "fill", "--sync"}, {"sync", "--resolve", "use-remote"}, {"sync", "--resolve", "force-push"}, {"rotate-key"},
	} {
		t.Run(strings.Join(args, " ")+" 讀取憑證時恢復", func(t *testing.T) {
			h, version, state := emptyLedgerWithState(t, head)
			breakSyncState(t, h.cliHarness)
			h.credStore = loadHookCredStore{h.creds, func() { h.writeState(t, state) }}
			code, out, errOut := h.run(append([]string{"--env", "test", "--json"}, args...)...)
			env := mustEnvelope(t, code, out, errOut)
			if code != 1 || env.Error == nil || env.Error.Code != cliproto.CodeSyncStateUnknown || len(h.srv.Keys()) != head {
				t.Errorf("= %d %s，雲端 %v", code, out, h.srv.Keys())
			}
			h.credStore = nil
			h.writeState(t, state)
			h.mustRun(t, "sync")
			if after := h.storedVersion(t); after != version || len(h.srv.Keys()) != head {
				t.Errorf("恢復後帳本版本 = %d，要 %d，雲端 %v", after, version, h.srv.Keys())
			}
		})
	}
}

func TestANegativeSyncedVersionIsAnUnknownState(t *testing.T) {
	t.Parallel()
	const head = 2
	for _, raw := range []string{
		`{"synced_ledger_version":-1}`,
		`{"synced_seq":2,"synced_ledger_version":-1}`,
		`{"synced_seq":2,"synced_ledger_version":-1,"status":"diverged"}`,
	} {
		t.Run(raw, func(t *testing.T) {
			h, _, _ := emptyLedgerWithState(t, head)
			h.writeState(t, []byte(raw))
			wantUntouched := func(command string) {
				t.Helper()
				if after, err := os.ReadFile(h.statePath()); err != nil || string(after) != raw || len(h.srv.Keys()) != head {
					t.Errorf("%s 之後狀態檔 = %q（%v），雲端 %v", command, after, err, h.srv.Keys())
				}
			}
			res, err := h.client(t).Status(context.Background(), cliproto.StatusRequest{})
			if err != nil || res.Data.SyncStatus != cliproto.SyncStatusUnknown || res.Data.SyncedSeq != nil || res.Data.PendingChanges != nil || res.Data.SyncError == nil || res.Data.SyncError.Code != cliproto.CodeSyncStateUnknown {
				t.Errorf("Status() = %+v（%v）", res, err)
			}
			wantUntouched("status")
			for _, args := range [][]string{
				{"sync"}, {"rate", "fill", "--sync"}, {"status", "--sync"}, {"sync", "--resolve", "use-remote"}, {"sync", "--resolve", "force-push"}, {"rotate-key"},
			} {
				code, out, errOut := h.run(append([]string{"--env", "test", "--json"}, args...)...)
				env := mustEnvelope(t, code, out, errOut)
				if code != 1 || env.Error == nil || env.Error.Code != cliproto.CodeSyncStateUnknown {
					t.Errorf("%v = %d %s", args, code, out)
				}
				wantUntouched(strings.Join(args, " "))
			}
		})
	}
}

func TestAnEmptyLedgerThatWasRotatedKeepsItsSyncState(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	h.mustRun(t, "rotate-key")
	if code, _, errOut := h.run(bentoFlags()...); code != 0 {
		t.Fatalf("subcategory add = %d %s", code, errOut)
	}
	h.mustRun(t, "sync")
	if keys := h.srv.Keys(); len(keys) != 2 {
		t.Errorf("雲端 %v，要接著上傳 seq=2", keys)
	}
}

func TestAMissingLedgerNeverReplacesTheCloudLedger(t *testing.T) {
	t.Parallel()
	const head = 8
	setup := func(t *testing.T) (*writeHarness, int64) { return lostLedger(t, head) }
	t.Run("rate fill --sync", func(t *testing.T) {
		h, version := setup(t)
		res, err := h.client(t).RateFill(context.Background(), cliproto.RateFillRequest{Sync: true})
		if err != nil || !res.Sync.PullUpdated || res.Sync.Uploaded || res.Sync.Seq != head || res.Data.LedgerVersion == nil || *res.Data.LedgerVersion != version || len(h.srv.Keys()) != head {
			t.Errorf("RateFill() = %+v（%v），雲端 %v", res, err, h.srv.Keys())
		}
	})
	t.Run("status 之後 pair join", func(t *testing.T) {
		h, version := setup(t)
		h.mustRun(t, "status")
		res, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: h.pairString(t)})
		if err != nil || res.Outcome != cliproto.OutcomeOK || !res.Sync.PullUpdated || res.Sync.Seq != head || res.Data.LedgerVersion != version {
			t.Errorf("PairJoin() = %+v（%v）", res, err)
		}
	})
}

func multilineForms(secret string) []string {
	cut := strings.LastIndex(secret, ":") + 1
	prefix, payload := secret[:cut], secret[cut:]
	third := len(payload) / 3
	head, middle, tail := payload[:third], payload[third:2*third], payload[2*third:]
	forms := []string{secret}
	for _, eol := range []string{"\n", "\r\n"} {
		forms = append(forms,
			prefix+eol+payload,
			prefix+head+eol+middle+eol+tail,
			prefix+eol+eol+head+eol+eol+middle+eol+tail+eol,
		)
	}
	return forms
}

func leaksSecret(output, secret string) bool {
	const window = 12
	for line := range strings.FieldsFuncSeq(secret[strings.LastIndex(secret, ":")+1:], func(r rune) bool { return r == '\r' || r == '\n' }) {
		for i := 0; i+window <= len(line); i++ {
			if strings.Contains(output, line[i:i+window]) {
				return true
			}
		}
	}
	return false
}

func TestRedactSecretsStopsAtUnrelatedText(t *testing.T) {
	t.Parallel()
	const prefix = "kuramai-pair:v1:"
	pairString := encodePair(t, kuramaisync.Credentials{
		Env: "test", Endpoint: "https://r2.example.com", Bucket: "kuramai-test", AccessKeyID: "test-access", SecretAccessKey: "test-secret",
		KeyID: strings.Repeat("ab", 8), Key: bytes.Repeat([]byte{7}, 32),
	})
	keyPrefix := kuramaisync.RecoveryKeyPrefix
	recovery := keyPrefix + strings.Repeat("Ab3_", 11)
	if len(recovery) != 59 {
		t.Fatalf("復原金鑰長度 = %d，要 59", len(recovery))
	}
	for in, want := range map[string]string{
		recovery + "\nHTTP 403":                                                   keyPrefix + "［已隱藏］\nHTTP 403",
		pairString + "\r\nERROR:拒絕存取":                                             prefix + "［已隱藏］\r\nERROR:拒絕存取",
		pairString + "\nERROR: denied":                                            prefix + "［已隱藏］\nERROR: denied",
		recovery + "\n" + recovery + "\nHTTP 403":                                 keyPrefix + "［已隱藏］\n" + keyPrefix + "［已隱藏］\nHTTP 403",
		prefix + "abc\ndef\nHTTP 403":                                             prefix + "［已隱藏］\nHTTP 403",
		"open " + prefix + "abc\n" + strings.Repeat("Ab3_", 4) + ": no such file": "open " + prefix + "［已隱藏］: no such file",
		"'" + prefix + "abc\ndef' 無效":                                             "'" + prefix + "［已隱藏］' 無效",
		prefix + "abc\n請重新配對":                                                     prefix + "［已隱藏］\n請重新配對",
		prefix + "\n請重新配對":                                                        prefix + "\n請重新配對",
		prefix + "\r\nabc\r\ndef，請重試":                                             prefix + "［已隱藏］，請重試",
		`收到 "` + prefix + `\nabc\r\ndef"`:                                         `收到 "` + prefix + `［已隱藏］"`,
		prefix + "a.b%c\nd":                                                       prefix + "［已隱藏］",
		"要以 " + prefix + " 開頭":                                                    "要以 " + prefix + " 開頭",
		prefix + "［已隱藏］：HTTP 500":                                                 prefix + "［已隱藏］：HTTP 500",
	} {
		if got := redactSecrets(in); got != want {
			t.Errorf("redactSecrets(%q) = %q，要 %q", in, got, want)
		}
	}
}

func (h *cliHarness) wantRedacted(t *testing.T, exit int, secrets []string, args ...string) {
	t.Helper()
	for _, asJSON := range []bool{true, false} {
		full := append([]string{"--env", "test"}, args...)
		if asJSON {
			full = append([]string{"--json"}, full...)
		}
		code, out, errOut := h.run(full...)
		if code != exit || !strings.Contains(out+errOut, "［已隱藏］") {
			t.Errorf("%s json=%t = %d，要 %d 並顯示已隱藏：%q %q", args[0], asJSON, code, exit, out, errOut)
		}
		for _, secret := range secrets {
			if leaksSecret(out, secret) || leaksSecret(errOut, secret) {
				t.Errorf("%s json=%t 的輸出含有機密內容", args[0], asJSON)
			}
		}
	}
}

func TestDiagnosticsFromOutsideNeverLeakSecrets(t *testing.T) {
	t.Parallel()
	source, pairString := pairedCloud(t)
	creds := source.loadCreds(t)
	recovery, err := kuramaisync.EncodeRecoveryKey(creds.KeyID, creds.Key)
	if err != nil {
		t.Fatal(err)
	}
	secrets := slices.Concat(multilineForms(pairString), multilineForms(recovery))
	cause := errors.New("收到 " + strings.Join(secrets, "，還有 "))
	serverError := kuramaisync.HTTPStatusError{Op: "GetObject", Key: "snapshots/0000000001.enc", Status: 500, Body: cause.Error()}

	t.Run("第一次發現分歧的 sync", func(t *testing.T) {
		for _, asJSON := range []bool{true, false} {
			h := source.device(t)
			h.commit(t, "test", saveCash())
			h.hook.getErr = serverError
			args := []string{"sync", "--env", "test"}
			if asJSON {
				args = append(args, "--json")
			}
			code, out, errOut := h.run(args...)
			if code != 3 || !strings.Contains(out+errOut, "［已隱藏］") {
				t.Errorf("sync json=%t = %d %q %q", asJSON, code, out, errOut)
			}
			for _, secret := range secrets {
				if leaksSecret(out+errOut, secret) {
					t.Errorf("sync json=%t 的輸出含有機密內容", asJSON)
				}
			}
			if asJSON {
				env := mustEnvelope(t, code, out, errOut)
				if d := env.Error.Details; d == nil || d.Divergence == nil || !strings.Contains(d.Divergence.PreviewError, "［已隱藏］") {
					t.Errorf("details = %+v", d)
				}
			}
			h.wantRedacted(t, 3, secrets, "sync")
		}
	})
	t.Run("pair join", func(t *testing.T) {
		h := source.unpairedDevice(t)
		h.commit(t, "test", saveCash())
		h.hook.getErr = serverError
		h.wantRedacted(t, 5, secrets, "pair", "join", "--pair-string", pairString)
	})
	t.Run("rate get", func(t *testing.T) {
		h := newHarness(t)
		body := writeTempFile(t, "rates.json", []byte(`{"queries":[{"currency":"JPY","date":"2026-11-10"},{"currency":"USD","date":"2026-11-10"}]}`))
		h.rates = currencyRates{"JPY": cause}
		h.wantRedacted(t, 0, secrets, "rate", "get", "--input", body)
		h.rates = currencyRates{"JPY": cause, "USD": cause}
		h.wantRedacted(t, 2, secrets, "rate", "get", "--input", body)
	})
	t.Run("status", func(t *testing.T) {
		h := newHarness(t)
		h.credStore = unreadableCredStore{h.creds, cause}
		h.wantRedacted(t, 0, secrets, "status")
		h.wantRedacted(t, 1, secrets, "status", "--sync")
	})
}

type currencyRates map[string]error

func (r currencyRates) MarketRate(_ context.Context, currency, _ string) (rules.Rate, error) {
	if err := r[currency]; err != nil {
		return 0, err
	}
	return fixedRate()
}

type unreadableCredStore struct {
	kuramaisync.CredStore
	err error
}

func (s unreadableCredStore) Load(string) (kuramaisync.Credentials, error) {
	return kuramaisync.Credentials{}, s.err
}

func TestErrorsNeverEchoAPairStringOrRecoveryKey(t *testing.T) {
	t.Parallel()
	h, pairString := pairedCloud(t)
	creds := h.loadCreds(t)
	recovery, err := kuramaisync.EncodeRecoveryKey(creds.KeyID, creds.Key)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range slices.Concat(multilineForms(pairString), multilineForms(recovery)) {
		for _, args := range [][]string{
			{"--env", "test", "pair", "join", secret},
			{"--env", "test", "pair", secret},
			{"--env", "test", "pair", "join", "--input", secret},
			{"--env", "test", "pair", "join", "--" + secret},
			{"--env", "test", "pair", "join", "--input", "-", "--json=" + secret},
			{"--env", "test", secret},
			{"--env", secret, "pair", "join"},
			{"--" + secret, "--env", "test", "pair", "join"},
			{"--env", "test", "snapshot", "restore", "--seq", secret},
			{"--env", "test", "snapshot", "inspect", "--seq", secret},
			{"--env", "test", "snapshot", "inspect", "--seq", "0", "--recovery-key", secret},
			{"--env", "test", "view", "stats", "--tab", secret},
			{"--env", "test", "status", secret},
		} {
			for _, asJSON := range []bool{true, false} {
				full := args
				if asJSON {
					full = append([]string{"--json"}, args...)
				}
				code, out, errOut := h.run(full...)
				shown := strings.ReplaceAll(fmt.Sprintf("%q", full), strings.Trim(fmt.Sprintf("%q", secret), `"`), "<secret>")
				if code != 2 || out+errOut == "" {
					t.Errorf("%s = %d，要 2 並說明原因", shown, code)
				}
				if leaksSecret(out+errOut, secret) {
					t.Errorf("%s 的輸出含有機密內容", shown)
				}
			}
		}
	}
	for _, args := range [][]string{{"pair", pairString}, {"pair", "join", pairString}} {
		if _, _, errOut := h.run(append([]string{"--env", "test"}, args...)...); !strings.Contains(errOut, "join") {
			t.Errorf("stderr = %q，要列出正確用法", errOut)
		}
	}
	if _, _, errOut := h.run("pair", "join", "--env", "test", "--pair-string", "abc"); !strings.Contains(errOut, "要以 kuramai-pair:v1: 開頭") {
		t.Errorf("只有前綴時不必隱藏：%q", errOut)
	}
}

func TestPairRemoveIsPartialOnceTheCredentialsAreDeleted(t *testing.T) {
	t.Parallel()
	blockStateRemoval := func(t *testing.T, h *writeHarness) {
		t.Helper()
		if err := errors.Join(os.Remove(h.statePath()), os.MkdirAll(filepath.Join(h.statePath(), "busy"), 0o700)); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("同步狀態刪不掉", func(t *testing.T) {
		h, _ := pairedCloud(t)
		blockStateRemoval(t, h)
		res, err := h.client(t).PairRemove(context.Background())
		if err != nil || res.Outcome != cliproto.OutcomePartial || res.Data.Env != cliproto.EnvTest || res.Sync != nil || res.Error.Code != cliproto.CodeInternal || !strings.Contains(res.Error.Message, "重新執行 pair remove") {
			t.Fatalf("PairRemove() = %+v（%v）", res, err)
		}
		if _, err := h.creds.Load("test"); !errors.Is(err, kuramaisync.ErrNotPaired) {
			t.Errorf("憑證 = %v，要已經移除", err)
		}
		h.wantPartialText(t, []string{"pair", "remove"}, "已移除 test 環境憑證", "請執行 kuramai pair remove --env test")
		if err := os.RemoveAll(h.statePath()); err != nil {
			t.Fatal(err)
		}
		h.mustRun(t, "pair", "remove")
	})
	t.Run("憑證刪不掉", func(t *testing.T) {
		h, pairString := pairedCloud(t)
		h.credStore = undeletableCredStore{h.creds}
		_, err := h.client(t).PairRemove(context.Background())
		h.wantCommandError(t, err, "INTERNAL_ERROR", 1)
		if _, err := os.Stat(h.statePath()); err != nil || h.pairString(t) != pairString {
			t.Errorf("憑證刪不掉時必須保留同步狀態與憑證：%v", err)
		}
	})
}

type undeletableCredStore struct{ kuramaisync.CredStore }

func (undeletableCredStore) Delete(string) error { return errors.New("憑證刪除拒絕存取") }

func TestPairRemoveKeepsTheLedgerAndIsIdempotent(t *testing.T) {
	t.Parallel()
	h, pairString := pairedCloud(t)
	version, _ := h.ledgerState(t)
	breakSyncState(t, h.cliHarness)
	requests := len(h.srv.Requests())
	for range 2 {
		res, err := h.client(t).PairRemove(context.Background())
		if err != nil || res.Outcome != cliproto.OutcomeOK || res.Data.Env != cliproto.EnvTest || res.Sync != nil {
			t.Fatalf("PairRemove() = %+v（%v）", res, err)
		}
		if _, err := h.creds.Load("test"); !errors.Is(err, kuramaisync.ErrNotPaired) {
			t.Errorf("解除配對後憑證 = %v", err)
		}
		if _, err := os.Stat(h.statePath()); !os.IsNotExist(err) {
			t.Errorf("解除配對後狀態檔 = %v，要沒有這個檔案", err)
		}
	}
	if out := h.mustRun(t, "pair", "remove"); out != "已解除 test 環境配對，本機帳本保留。\n" {
		t.Errorf("文字輸出 = %q", out)
	}
	if after, _ := h.ledgerState(t); after != version || len(h.srv.Requests()) != requests {
		t.Errorf("解除配對後帳本版本 = %d，要 %d，且不得連雲端", after, version)
	}
	_, err := h.client(t).Sync(context.Background(), cliproto.ResolveNone)
	h.wantCommandError(t, err, "SYNC_NOT_PAIRED", 1)

	fresh := newWriteHarness(t)
	fresh.mustRun(t, "pair", "remove")
	if _, err := os.Stat(filepath.Join(fresh.dir, "test.db")); !os.IsNotExist(err) {
		t.Errorf("pair remove 不得建立本機帳本：%v", err)
	}

	res, err := h.client(t).PairJoin(context.Background(), cliproto.PairJoinRequest{PairString: pairString})
	if err != nil || res.Outcome != cliproto.OutcomePartial || res.Sync.Error.Code != cliproto.CodeSyncDiverged {
		t.Errorf("保留本機帳本再配對 = %+v（%v），要由使用者選版本", res, err)
	}
}

func TestPairRemoveOnlyTouchesItsOwnEnv(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	prod := r2fake.New("kuramai-prod", "prod-access", time.Now)
	t.Cleanup(prod.Close)
	if code, _, errOut := h.run("init", "--env", "prod", "--endpoint", prod.URL, "--bucket", prod.Bucket, "--access-key", "a", "--secret-key", "s"); code != 0 {
		t.Fatalf("init prod = %d %s", code, errOut)
	}
	h.mustRun(t, "pair", "remove")
	if _, err := h.creds.Load("prod"); err != nil {
		t.Errorf("解除測試環境後正式環境憑證 = %v", err)
	}
}

func TestPullRejectsANegativeSyncedVersionOnALedgerWithData(t *testing.T) {
	t.Parallel()
	const raw = `{"synced_seq":1,"synced_ledger_version":-1}`
	cloud, _ := pairedCloud(t)
	cloud.addBentoAndSync(t)
	h := cloud.device(t)
	h.commit(t, "test", saveCash())
	version := h.storedVersion(t)
	h.writeState(t, []byte(raw))
	for _, args := range [][]string{
		{"sync"}, {"status", "--sync"}, {"view", "overview", "--month", "2026-11", "--sync"}, {"rate", "fill", "--sync"}, bentoFlags("--sync", "--json"),
		{"sync", "--resolve", "use-remote"}, {"sync", "--resolve", "force-push"},
	} {
		code, out, errOut := h.run(append([]string{"--env", "test", "--json"}, args...)...)
		if env := mustEnvelope(t, code, out, errOut); code != 1 || env.Error == nil || env.Error.Code != cliproto.CodeSyncStateUnknown {
			t.Errorf("%v = %d %s", args, code, out)
		}
		if after, err := os.ReadFile(h.statePath()); err != nil || string(after) != raw || h.storedVersion(t) != version || len(h.srv.Keys()) != 2 {
			t.Errorf("%v 之後狀態檔 = %q（%v），帳本第 %d 版，雲端 %v", args, after, err, h.storedVersion(t), h.srv.Keys())
		}
	}
}

func TestAnUnrecognizedSyncStatusIsAnUnknownState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, _ := pairedCloud(t)
	h.writeState(t, []byte(`{"synced_seq":1,"synced_ledger_version":1,"status":"broken"}`))
	check := func(name string, st cliproto.StatusResult) {
		t.Helper()
		if st.SyncStatus != cliproto.SyncStatusUnknown || st.SyncedSeq != nil || st.PendingChanges != nil || st.SyncError == nil || st.SyncError.Code != cliproto.CodeSyncStateUnknown {
			t.Errorf("%s = %+v", name, st)
		} else if strings.Contains(st.SyncError.Message, "broken") {
			t.Errorf("%s 的錯誤訊息含有原始內容：%s", name, st.SyncError.Message)
		}
	}
	check("status", must[cliproto.StatusResult](t)(h.client(t).Status(ctx, cliproto.StatusRequest{})))
	check("view overview", *must[cliproto.ViewOverviewResult](t)(h.client(t).ViewOverview(ctx, cliproto.ViewOverviewRequest{Month: "2026-11"})).SyncStatus)
	for _, args := range [][]string{{"status"}, {"view", "overview", "--month", "2026-11"}} {
		if out := h.mustRun(t, args...); strings.Contains(out, "broken") || !strings.Contains(out, "狀態：未知") {
			t.Errorf("%v = %q", args, out)
		}
	}
	_, err := h.client(t).Status(ctx, cliproto.StatusRequest{Sync: true})
	h.wantCommandError(t, err, cliproto.CodeSyncStateUnknown, 1)

	for raw, want := range map[string]cliproto.SyncStatus{
		"": cliproto.SyncStatusNone, "none": cliproto.SyncStatusNone, "auth_failed_403": cliproto.SyncStatusAuthFailed,
		"diverged": cliproto.SyncStatusDiverged, "unknown": cliproto.SyncStatusUnknown,
	} {
		h.writeState(t, fmt.Appendf(nil, `{"synced_seq":1,"synced_ledger_version":1,"status":%q}`, raw))
		if st := must[cliproto.StatusResult](t)(h.client(t).Status(ctx, cliproto.StatusRequest{})); st.SyncStatus != want || st.SyncError != nil {
			t.Errorf("status %q = %+v，要 %s", raw, st, want)
		}
	}
}
