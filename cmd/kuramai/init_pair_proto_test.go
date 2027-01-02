package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/cliproto"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

type hookedCredStore struct {
	kuramaisync.CredStore
	beforeSave func() error
}

func (s hookedCredStore) Save(creds kuramaisync.Credentials) error {
	if err := s.beforeSave(); err != nil {
		return err
	}
	return s.CredStore.Save(creds)
}

func dataKeys(t *testing.T, env cliproto.Envelope) []string {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(env.Data, &fields); err != nil {
		t.Fatalf("data 不是物件：%v", err)
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func decodeRecoveryKey(t *testing.T, recovery, wantID string) []byte {
	t.Helper()
	id, key, err := kuramaisync.DecodeRecoveryKey(recovery)
	if err != nil || id != wantID {
		t.Fatalf("復原金鑰的 key_id = %s（%v），要 %s", id, err, wantID)
	}
	return key
}

func (h *writeHarness) mustOpenSnapshot(t *testing.T, object, keyID, recovery string) {
	t.Helper()
	key := decodeRecoveryKey(t, recovery, keyID)
	obj, ok := h.srv.Get(object)
	if !ok {
		t.Fatalf("雲端沒有 %s：%v", object, h.srv.Keys())
	}
	if _, _, err := kuramaisync.OpenSnapshot(obj.Body, map[string][]byte{keyID: key}); err != nil {
		t.Errorf("復原金鑰解不開 %s：%v", object, err)
	}
}

func (h *writeHarness) storedVersion(t *testing.T) int64 {
	t.Helper()
	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	defer func() { _ = s.Close() }()
	v, err := s.LedgerVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (h *writeHarness) initRequest() cliproto.InitRequest {
	return cliproto.InitRequest{Endpoint: h.srv.URL, Bucket: h.srv.Bucket, AccessKeyID: "test-access", SecretAccessKey: "-test-secret"}
}

func TestClientInitSavesCredentialsAndReturnsTheRecoveryKey(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	res, err := h.client(t).Init(context.Background(), h.initRequest())
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Sync != nil || res.Data.Env != cliproto.EnvTest {
		t.Fatalf("Init() = %+v（%v）", res, err)
	}
	key := decodeRecoveryKey(t, res.Data.RecoveryKey, res.Data.KeyID)
	creds, err := h.creds.Load("test")
	if err != nil || creds.KeyID != res.Data.KeyID || string(creds.Key) != string(key) ||
		creds.Endpoint != h.srv.URL || creds.Bucket != h.srv.Bucket || creds.AccessKeyID != "test-access" || creds.SecretAccessKey != "-test-secret" {
		t.Errorf("儲存的憑證與回應不符：%+v（%v）", creds, err)
	}
	if len(h.srv.Requests()) != 0 {
		t.Errorf("init 不得連 R2：%v", h.srv.Requests())
	}
}

func TestInitJSONFields(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	code, out, errOut := h.run("init", "--env", "test", "--endpoint", h.srv.URL, "--bucket", h.srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret", "--json")
	env := mustEnvelope(t, code, out, errOut)
	if keys := dataKeys(t, env); code != 0 || !slices.Equal(keys, []string{"env", "key_id", "recovery_key"}) {
		t.Errorf("= %d %v", code, keys)
	}
}

func TestClientInitWithMissingFieldsIsAUsageError(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	req := h.initRequest()
	req.Bucket = ""
	_, err := h.client(t).Init(context.Background(), req)
	var perr *cliproto.Error
	if !errors.As(err, &perr) || perr.Code != "USAGE_ERROR" || perr.ExitCode() != 2 || !strings.Contains(perr.Message, "--bucket") {
		t.Errorf("Init() 錯誤 = %v", err)
	}
	if _, err := h.creds.Load("test"); !errors.Is(err, kuramaisync.ErrNotPaired) {
		t.Errorf("用法錯誤仍儲存憑證：%v", err)
	}
}

func TestInitJSONReportsCredentialSaveFailureWithoutData(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.credStore = hookedCredStore{h.creds, func() error { return errors.New("憑證寫入拒絕存取") }}
	_, err := h.client(t).Init(context.Background(), h.initRequest())
	var perr *cliproto.Error
	if !errors.As(err, &perr) || perr.Code != "INTERNAL_ERROR" || !strings.Contains(perr.Message, "憑證寫入拒絕存取") {
		t.Errorf("Init() 錯誤 = %v", err)
	}
}

func TestPairShowJSONReturnsOnlyEnvAndPairString(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	code, out, errOut := h.run("pair", "show", "--env", "test", "--json")
	env := mustEnvelope(t, code, out, errOut)
	if keys := dataKeys(t, env); code != 0 || !slices.Equal(keys, []string{"env", "pair_string"}) {
		t.Errorf("= %d %v", code, keys)
	}
	if strings.ContainsAny(out, "▀▄█") {
		t.Errorf("--json 不得輸出 QR 圖形：%s", out)
	}
	res, err := h.client(t).PairShow(context.Background())
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Data.Env != cliproto.EnvTest {
		t.Fatalf("PairShow() = %+v（%v）", res, err)
	}
	stored, _ := h.creds.Load("test")
	if creds, err := kuramaisync.DecodePair(res.Data.PairString, "test"); err != nil || creds.KeyID != stored.KeyID {
		t.Errorf("配對字串解出 %+v（%v）", creds, err)
	}
}

func TestClientPairShowWithoutCredentialsIsNotPaired(t *testing.T) {
	t.Parallel()
	_, err := newHarness(t).client(t).PairShow(context.Background())
	var perr *cliproto.Error
	if !errors.As(err, &perr) || perr.Code != "SYNC_NOT_PAIRED" || perr.Category != "auth" || perr.ExitCode() != 1 {
		t.Errorf("PairShow() 錯誤 = %v", err)
	}
}

func TestClientRotateKeyReturnsTheNewKeyAndSnapshot(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	old, _ := h.creds.Load("test")
	h.commit(t, "test", saveCash())

	res, err := h.client(t).RotateKey(context.Background(), cliproto.RotateKeyRequest{})
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Sync != nil || res.Data.Env != cliproto.EnvTest || res.Data.Seq != 1 {
		t.Fatalf("RotateKey() = %+v（%v）", res, err)
	}
	h.mustOpenSnapshot(t, "snapshots/0000000001.enc", res.Data.KeyID, res.Data.RecoveryKey)
	if now, _ := h.creds.Load("test"); now.KeyID != res.Data.KeyID || now.KeyID == old.KeyID {
		t.Errorf("輪換後 key_id = %s，回應 %s，舊 %s", now.KeyID, res.Data.KeyID, old.KeyID)
	}
	if v := h.storedVersion(t); res.Data.LedgerVersion == nil || *res.Data.LedgerVersion != v || v == 0 {
		t.Errorf("ledger_version = %v，要 %d", res.Data.LedgerVersion, v)
	}

	h.srv.SetAccessKeyID("new-access")
	res, err = h.client(t).RotateKey(context.Background(), cliproto.RotateKeyRequest{AccessKeyID: "new-access", SecretAccessKey: "-new-secret"})
	if err != nil || res.Data.Seq != 2 {
		t.Fatalf("帶新 token 的 RotateKey() = %+v（%v）", res, err)
	}
	if now, _ := h.creds.Load("test"); now.AccessKeyID != "new-access" || now.SecretAccessKey != "-new-secret" {
		t.Errorf("沒有儲存新 token：%+v", now)
	}
}

func TestRotateKeyReportsPartialWhenLocalSaveFailsAfterUpload(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		beforeSave func(*writeHarness) error
		code       cliproto.Code
		cause      string
	}{
		{"憑證寫入失敗", func(*writeHarness) error { return errors.New("憑證寫入拒絕存取") }, "INTERNAL_ERROR", "憑證寫入拒絕存取"},
		{"同步狀態寫入失敗", func(h *writeHarness) error {
			return h.corruptSyncState()
		}, "SYNC_STATE_UNKNOWN", "同步狀態"},
	}
	for _, tc := range cases {
		setup := func(t *testing.T) *writeHarness {
			h := newWriteHarness(t)
			h.pair(t)
			h.commit(t, "test", saveCash())
			h.credStore = hookedCredStore{h.creds, func() error { return tc.beforeSave(h) }}
			return h
		}
		t.Run(tc.name+" json", func(t *testing.T) {
			h := setup(t)
			code, out, errOut := h.run("rotate-key", "--env", "test", "--json")
			env := mustEnvelope(t, code, out, errOut)
			var data cliproto.RotateKeyResult
			if err := json.Unmarshal(env.Data, &data); err != nil {
				t.Fatal(err)
			}
			if code != 5 || env.Outcome != cliproto.OutcomePartial || env.Sync != nil || env.Error.Code != tc.code || !strings.Contains(env.Error.Message, tc.cause) {
				t.Errorf("= %d %s", code, out)
			}
			if data.Env != cliproto.EnvTest || data.Seq != 1 || data.LedgerVersion == nil || *data.LedgerVersion != h.storedVersion(t) {
				t.Errorf("data = %+v", data)
			}
			h.mustOpenSnapshot(t, "snapshots/0000000001.enc", data.KeyID, data.RecoveryKey)
		})
		t.Run(tc.name+" client", func(t *testing.T) {
			h := setup(t)
			res, err := h.client(t).RotateKey(context.Background(), cliproto.RotateKeyRequest{})
			if err != nil || res.Outcome != cliproto.OutcomePartial || res.Error == nil || res.Error.Code != tc.code {
				t.Fatalf("RotateKey() = %+v（%v）", res, err)
			}
			h.mustOpenSnapshot(t, "snapshots/0000000001.enc", res.Data.KeyID, res.Data.RecoveryKey)
		})
		t.Run(tc.name+" 文字", func(t *testing.T) {
			h := setup(t)
			code, out, errOut := h.run("rotate-key", "--env", "test")
			if code != 5 || !strings.Contains(out, "新快照已上傳至 R2") || !strings.Contains(out, "必須保存") || !strings.Contains(errOut, tc.cause) {
				t.Errorf("= %d %q %q", code, out, errOut)
			}
			if lineWithPrefix(out, "kuramai-key:v1:") == "" {
				t.Errorf("文字模式缺少復原金鑰：%q", out)
			}
		})
	}
}

func TestRotateKeyFailureBeforeUploadIsAnErrorWithoutData(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
		code  cliproto.Code
		exit  int
	}{
		{"未配對", func(*testing.T, *writeHarness) {}, "SYNC_NOT_PAIRED", 1},
		{"舊憑證 403", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.srv.SetAccessKeyID("rotated")
		}, "SYNC_AUTH_FAILED", 4},
		{"版本分歧", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.commitPendingRate(t)
			h.mustRun(t, "sync")
			obj, _ := h.srv.Get("snapshots/0000000001.enc")
			h.srv.Put("snapshots/0000000002.enc", r2fake.Object{Body: obj.Body, LastModified: h.now})
			h.commit(t, "test", saveCash())
			if code, out, errOut := h.run("sync", "--env", "test"); code != 3 {
				t.Fatalf("sync = %d %s %s", code, out, errOut)
			}
		}, "SYNC_DIVERGED", 3},
		{"上傳時網路錯誤", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.hook.putErr = errors.New("connection reset")
		}, "SYNC_FAILED", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			before := h.srv.Keys()
			code, out, errOut := h.run("rotate-key", "--env", "test", "--json")
			env := mustEnvelope(t, code, out, errOut)
			if code != tc.exit || env.Outcome != cliproto.OutcomeError || env.Sync != nil || env.Error.Code != tc.code {
				t.Errorf("= %d %s", code, out)
			}
			if tc.code == cliproto.CodeSyncDiverged {
				if d := env.Error.Details; d == nil || d.Divergence == nil || d.Divergence.RemoteSeq != 2 {
					t.Errorf("分歧缺少 details.divergence：%s", out)
				}
			}
			if code, out, _ := h.run("rotate-key", "--env", "test"); code != tc.exit || out != "" {
				t.Errorf("文字模式 = %d %q", code, out)
			}
			if after := h.srv.Keys(); !slices.Equal(before, after) {
				t.Errorf("失敗的輪換改了雲端：%v → %v", before, after)
			}
		})
	}
}

func TestClientRotateKeyRequiresBothTokenPartsOrNeither(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	_, err := h.client(t).RotateKey(context.Background(), cliproto.RotateKeyRequest{AccessKeyID: "only-one"})
	var perr *cliproto.Error
	if !errors.As(err, &perr) || perr.Code != "USAGE_ERROR" || perr.ExitCode() != 2 {
		t.Errorf("RotateKey() 錯誤 = %v", err)
	}
}
