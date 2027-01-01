package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

type hookedS3 struct {
	kuramaisync.S3Client
	listErr   error
	getErr    error
	putErr    error
	beforePut func()
	afterPut  func()
	afterGet  func()
}

func (s hookedS3) ListObjectsV2(ctx context.Context, prefix, startAfter string) ([]kuramaisync.ObjectMeta, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.S3Client.ListObjectsV2(ctx, prefix, startAfter)
}

func (s hookedS3) GetObject(ctx context.Context, key string) ([]byte, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	body, err := s.S3Client.GetObject(ctx, key)
	if err == nil && s.afterGet != nil {
		s.afterGet()
	}
	return body, err
}

func (s hookedS3) PutObjectIfNoneMatch(ctx context.Context, key string, body []byte) error {
	if s.putErr != nil {
		return s.putErr
	}
	if s.beforePut != nil {
		s.beforePut()
	}
	err := s.S3Client.PutObjectIfNoneMatch(ctx, key, body)
	if err == nil && s.afterPut != nil {
		s.afterPut()
	}
	return err
}

type writeHarness struct {
	*cliHarness
	srv  *r2fake.Server
	hook hookedS3
}

func newWriteHarness(t *testing.T) *writeHarness {
	t.Helper()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := &writeHarness{cliHarness: newHarness(t), srv: srv}
	h.s3Factory = func(cfg kuramaisync.S3Config) kuramaisync.S3Client {
		hook := h.hook
		hook.S3Client = kuramaisync.NewS3Client(cfg)
		return hook
	}
	return h
}

func (h *writeHarness) pair(t *testing.T) {
	t.Helper()
	if code, _, errOut := h.run("init", "--env", "test", "--endpoint", h.srv.URL, "--bucket", h.srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret"); code != 0 {
		t.Fatalf("init = %d %s", code, errOut)
	}
}

func (h *writeHarness) wantNoCloudRequests(t *testing.T) {
	t.Helper()
	if got := h.srv.Requests(); len(got) != 0 {
		t.Errorf("不得碰雲端：%v", got)
	}
}

func (h *cliHarness) corruptSyncState() error {
	return os.WriteFile(filepath.Join(h.dir, "test.sync_state.json"), []byte("{壞"), 0o600)
}

func breakSyncState(t *testing.T, h *cliHarness) {
	t.Helper()
	if err := h.corruptSyncState(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteIsLocalOnlyByDefault(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
	}{
		{"未配對", func(*testing.T, *writeHarness) {}},
		{"已配對", func(t *testing.T, h *writeHarness) { h.pair(t) }},
		{"離線", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.srv.Close()
		}},
		{"狀態不明", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.mustRun(t, "status")
			breakSyncState(t, h.cliHarness)
		}},
		{"憑證讀不到", func(_ *testing.T, h *writeHarness) { h.credStore = lockedCredStore{h.creds} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			res, err := h.client(t).SubcategoryAdd(context.Background(), bento, cliproto.WriteOptions{})
			if err != nil || res.Outcome != cliproto.OutcomeOK || res.Sync != nil {
				t.Fatalf("SubcategoryAdd() = %+v（%v）", res, err)
			}
			wantAdded(t, h.cliHarness, res.Data, 1)
			h.wantNoCloudRequests(t)
		})
	}

	h := newHarness(t)
	code, out, errOut := h.run(bentoFlags()...)
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "已新增子類別 便當（") || !strings.Contains(out, "已寫入本機，尚未上傳") {
		t.Errorf("文字模式 = %d %q %q", code, out, errOut)
	}
}

func TestWriteWithSyncBuildsOnTheCloudLedgerAndUploads(t *testing.T) {
	ctx := context.Background()
	h := newWriteHarness(t)
	h.rates = failIfCalledRates{t: t}
	h.pair(t)
	h.seedTransactions(t)
	res, err := h.client(t).SubcategoryAdd(ctx, bento, cliproto.WriteOptions{Sync: true})
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Sync == nil || res.Sync.PullUpdated || !res.Sync.Uploaded || res.Sync.Seq != 1 {
		t.Fatalf("SubcategoryAdd(Sync) = %+v（%v）", res, err)
	}
	wantAdded(t, h.cliHarness, res.Data, 2)

	other := h.device(t)
	_, err = other.client(t).SubcategoryAdd(ctx, bento, cliproto.WriteOptions{Sync: true})
	wantCode(t, err, cliproto.CodeDuplicateName)
	if n := len(other.subcategoriesNamed(t, "便當")); n != 1 {
		t.Errorf("拉取後的帳本有 %d 個便當，要 1", n)
	}

	third := h.device(t)
	brunch := bento
	brunch.Name = "早午餐"
	res, err = third.client(t).SubcategoryAdd(ctx, brunch, cliproto.WriteOptions{Sync: true})
	if err != nil || !res.Sync.PullUpdated || !res.Sync.Uploaded || res.Sync.Seq != 2 || res.Data.LedgerVersion != 3 {
		t.Fatalf("第三台 = %+v（%v）", res, err)
	}
	h.rates = nil
	h.mustRun(t, "sync")
	if len(h.subcategoriesNamed(t, "便當")) != 1 || len(h.subcategoriesNamed(t, "早午餐")) != 1 {
		t.Error("雲端最新快照必須同時包含兩台裝置的寫入")
	}
	if out := h.mustRun(t, "subcategory", "add", "--sync", "--category", "food", "--name", "下午茶", "--icon", "utensils", "--swatch", "1"); !strings.Contains(out, "已上傳快照 seq=3") {
		t.Errorf("文字模式 = %q", out)
	}
}

func TestWriteStopsBeforeCommitWhenPullFails(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
		code  cliproto.Code
		exit  int
	}{
		{"未配對", func(*testing.T, *writeHarness) {}, "SYNC_NOT_PAIRED", 1},
		{"網路錯誤", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.hook.listErr = errors.New("dial tcp: no route")
		}, "SYNC_FAILED", 1},
		{"憑證失效", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.srv.SetAccessKeyID("rotated")
		}, "SYNC_AUTH_FAILED", 4},
		{"憑證讀不到", func(_ *testing.T, h *writeHarness) { h.credStore = lockedCredStore{h.creds} }, "SYNC_STATE_UNKNOWN", 1},
		{"狀態不明", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.mustRun(t, "status")
			breakSyncState(t, h.cliHarness)
		}, "SYNC_STATE_UNKNOWN", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			code, out, errOut := h.run(bentoFlags("--sync", "--json")...)
			env := mustEnvelope(t, code, out, errOut)
			if code != tc.exit || env.Outcome != cliproto.OutcomeError || env.Error.Code != tc.code {
				t.Errorf("= %d %s", code, out)
			}
			if got := h.subcategoriesNamed(t, "便當"); len(got) != 0 || len(h.srv.Keys()) != 0 {
				t.Errorf("拉取失敗仍有寫入：本機 %+v，雲端 %v", got, h.srv.Keys())
			}
		})
	}
	t.Run("版本分歧", func(t *testing.T) {
		h := divergedHarness(t)
		code, out, errOut := h.run(bentoFlags("--sync", "--json")...)
		env := mustEnvelope(t, code, out, errOut)
		if code != 3 || env.Error.Code != "SYNC_DIVERGED" || env.Error.Details == nil || env.Error.Details.Divergence == nil {
			t.Errorf("= %d %s", code, out)
		}
		if got := h.subcategoriesNamed(t, "便當"); len(got) != 0 {
			t.Errorf("分歧時仍寫入本機：%+v", got)
		}
	})
}

func TestWriteReportsPartialWhenPushFailsAfterCommit(t *testing.T) {
	cases := []struct {
		name      string
		breakPush func(*testing.T, *writeHarness)
		code      cliproto.Code
		uploaded  bool
	}{
		{"網路錯誤", func(_ *testing.T, h *writeHarness) { h.hook.putErr = errors.New("connection reset") }, "SYNC_FAILED", false},
		{"憑證失效", func(_ *testing.T, h *writeHarness) {
			h.hook.beforePut = func() { h.srv.SetAccessKeyID("rotated") }
		}, "SYNC_AUTH_FAILED", false},
		{"分歧", func(_ *testing.T, h *writeHarness) {
			h.hook.beforePut = func() {
				h.srv.Put("snapshots/0000000001.enc", r2fake.Object{Body: []byte("別台裝置的快照"), LastModified: h.now})
			}
		}, "SYNC_DIVERGED", false},
		{"上傳後存不了狀態", func(t *testing.T, h *writeHarness) {
			h.hook.afterPut = func() { breakSyncState(t, h.cliHarness) }
		}, "SYNC_STATE_UNKNOWN", true},
	}
	for _, tc := range cases {
		for _, asJSON := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s json=%t", tc.name, asJSON), func(t *testing.T) {
				h := newWriteHarness(t)
				h.pair(t)
				tc.breakPush(t, h)
				if !asJSON {
					code, out, errOut := h.run(bentoFlags("--sync")...)
					if code != 5 || !strings.Contains(out, "已新增子類別 便當") || strings.Contains(out, "已上傳快照") || strings.Contains(out, "快照 seq=1 已經上傳") != tc.uploaded {
						t.Errorf("= %d %q", code, out)
					}
					next := "kuramai sync --env test"
					if tc.uploaded {
						next = "kuramai status --env test"
					}
					for _, want := range []string{"✗", "本機已經寫入", "不得重複送出", next} {
						if !strings.Contains(errOut, want) {
							t.Errorf("stderr 缺少 %q：%q", want, errOut)
						}
					}
					if len(h.subcategoriesNamed(t, "便當")) != 1 {
						t.Error("partial 必須保留本機寫入")
					}
					return
				}
				env := h.mustPartial(t, tc.code, bentoFlags("--sync")...)
				var data cliproto.SubcategoryAddResult
				if err := json.Unmarshal(env.Data, &data); err != nil {
					t.Fatal(err)
				}
				wantAdded(t, h.cliHarness, data, 1)
				if env.Sync == nil || env.Sync.Uploaded != tc.uploaded {
					t.Fatalf("sync = %+v", env.Sync)
				}
				if tc.code == cliproto.CodeSyncDiverged {
					wantDivergence(t, env.Sync.Error.Details, cliproto.Divergence{RemoteSeq: 1, PreviewError: "解不開"})
				}
			})
		}
	}
}
