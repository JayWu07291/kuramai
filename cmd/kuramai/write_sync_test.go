package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

type demoWritten struct {
	LedgerVersion int64 `json:"ledger_version"`
}

type hookedS3 struct {
	kuramaisync.S3Client
	calls   *[]string
	listErr error
	putErr  error
}

func (s hookedS3) ListObjectsV2(ctx context.Context, prefix, startAfter string) ([]kuramaisync.ObjectMeta, error) {
	*s.calls = append(*s.calls, "list")
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.S3Client.ListObjectsV2(ctx, prefix, startAfter)
}

func (s hookedS3) PutObjectIfNoneMatch(ctx context.Context, key string, body []byte) error {
	*s.calls = append(*s.calls, "put")
	if s.putErr != nil {
		return s.putErr
	}
	return s.S3Client.PutObjectIfNoneMatch(ctx, key, body)
}

type writeHarness struct {
	*cliHarness
	srv    *r2fake.Server
	calls  []string
	hook   hookedS3
	commit func()
}

func newWriteHarness(t *testing.T) *writeHarness {
	t.Helper()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := &writeHarness{cliHarness: newHarness(t), srv: srv}
	h.s3Factory = func(cfg kuramaisync.S3Config) kuramaisync.S3Client {
		hook := h.hook
		hook.S3Client, hook.calls = kuramaisync.NewS3Client(cfg), &h.calls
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

func (h *writeHarness) write(args ...string) (int, string, string) {
	h.calls = nil
	return h.runWith(context.Background(), func(c *cli, ctx context.Context, args []string) error {
		c.enableJSON()
		fs := c.newFlagSet("kuramai demo")
		doSync := fs.Bool("sync", false, "")
		if err := c.parseWithEnv(fs, args); err != nil {
			return err
		}
		return runWrite(ctx, c, *doSync, func(ctx context.Context, ec *envContext) (demoWritten, error) {
			h.calls = append(h.calls, "commit")
			res, err := ec.store.Commit(ctx, []rules.Change{saveCash()}, c.d.now(), rules.Rates{})
			if h.commit != nil {
				h.commit()
			}
			return demoWritten{LedgerVersion: res.LedgerVersion}, err
		}, func(w io.Writer, data demoWritten, sync *cliproto.SyncResult) {
			_, _ = fmt.Fprintf(w, "已寫入 v%d 同步=%t\n", data.LedgerVersion, sync != nil)
		})
	}, append([]string{"--env", "test"}, args...)...)
}

func (h *writeHarness) hasCash(t *testing.T) bool {
	t.Helper()
	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	defer func() { _ = s.Close() }()
	set, err := s.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(set.PaymentAccounts, func(a rules.PaymentAccount) bool { return a.ID == "cash" })
}

func TestWriteIsLocalOnlyByDefault(t *testing.T) {
	h := newWriteHarness(t)
	if err := os.WriteFile(filepath.Join(h.dir, "test.sync_state.json"), []byte("{壞"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := h.write("--json")
	env := mustEnvelope(t, code, out, errOut)
	var data demoWritten
	if err := json.Unmarshal(env.Data, &data); err != nil || code != 0 || env.Sync != nil || data.LedgerVersion == 0 {
		t.Errorf("= %d %s", code, out)
	}
	if !slices.Equal(h.calls, []string{"commit"}) || !h.hasCash(t) {
		t.Errorf("本機寫入不得碰雲端：%v", h.calls)
	}
}

func TestWriteWithSyncPullsCommitsThenPushes(t *testing.T) {
	h := newWriteHarness(t)
	h.pair(t)
	code, out, errOut := h.write("--sync", "--json")
	env := mustEnvelope(t, code, out, errOut)
	if code != 0 || env.Sync == nil || !env.Sync.Uploaded || env.Sync.Seq != 1 || env.Sync.PullUpdated || env.Sync.Error != nil {
		t.Errorf("= %d %s", code, out)
	}
	if len(h.calls) < 3 || !slices.Equal(h.calls[:3], []string{"list", "commit", "put"}) {
		t.Errorf("順序 = %v，要先拉取、寫本機、再上傳", h.calls)
	}

	other := newWriteHarness(t)
	other.srv, other.creds = h.srv, h.creds
	code, out, errOut = other.write("--sync", "--json")
	if env := mustEnvelope(t, code, out, errOut); code != 0 || !env.Sync.PullUpdated || env.Sync.Seq != 2 {
		t.Errorf("第二台 = %d %s", code, out)
	}
	if code, out, errOut := h.write("--sync"); code != 0 || !strings.Contains(out, "同步=true") || errOut != "" {
		t.Errorf("文字模式 = %d %q %q", code, out, errOut)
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
		{"狀態不明", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			if err := os.WriteFile(filepath.Join(h.dir, "test.sync_state.json"), []byte("{壞"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "SYNC_STATE_UNKNOWN", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			code, out, errOut := h.write("--sync", "--json")
			env := mustEnvelope(t, code, out, errOut)
			if code != tc.exit || env.Outcome != cliproto.OutcomeError || env.Error.Code != tc.code {
				t.Errorf("= %d %s", code, out)
			}
			if slices.Contains(h.calls, "commit") || h.hasCash(t) {
				t.Errorf("拉取失敗仍寫入本機：%v", h.calls)
			}
		})
	}
}

func TestWriteReportsPartialWhenPushFailsAfterCommit(t *testing.T) {
	cases := []struct {
		name      string
		breakPush func(*writeHarness)
		code      cliproto.Code
	}{
		{"網路錯誤", func(h *writeHarness) { h.hook.putErr = errors.New("connection reset") }, "SYNC_FAILED"},
		{"憑證失效", func(h *writeHarness) { h.commit = func() { h.srv.SetAccessKeyID("rotated") } }, "SYNC_AUTH_FAILED"},
		{"分歧", func(h *writeHarness) {
			h.commit = func() {
				h.srv.Put("snapshots/0000000001.enc", r2fake.Object{Body: []byte("別台裝置的快照"), LastModified: h.now})
			}
		}, "SYNC_DIVERGED"},
	}
	for _, tc := range cases {
		for _, asJSON := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s json=%t", tc.name, asJSON), func(t *testing.T) {
				h := newWriteHarness(t)
				h.pair(t)
				tc.breakPush(h)
				args := []string{"--sync"}
				if asJSON {
					args = append(args, "--json")
				}
				code, out, errOut := h.write(args...)
				if code != 5 {
					t.Fatalf("exit code = %d，要 5：%s %s", code, out, errOut)
				}
				h.commit = nil
				if !h.hasCash(t) {
					t.Error("partial 必須保留本機寫入")
				}
				if !asJSON {
					if !strings.Contains(out, "已寫入 v") {
						t.Errorf("stdout 缺少本機結果：%q", out)
					}
					for _, want := range []string{"✗", "本機已經寫入", "不得重複送出", "kuramai sync --env test"} {
						if !strings.Contains(errOut, want) {
							t.Errorf("stderr 缺少 %q：%q", want, errOut)
						}
					}
					return
				}
				env := mustEnvelope(t, code, out, errOut)
				var data demoWritten
				if err := json.Unmarshal(env.Data, &data); err != nil || data.LedgerVersion == 0 || env.Outcome != cliproto.OutcomePartial {
					t.Errorf("partial 缺少本機結果：%s", out)
				}
				if env.Error.Code != "SYNC_INCOMPLETE" || env.Sync == nil || env.Sync.Uploaded || env.Sync.Error == nil || env.Sync.Error.Code != tc.code {
					t.Fatalf("= %s", out)
				}
				if tc.code == cliproto.CodeSyncDiverged {
					if d := env.Sync.Error.Details; d == nil || d.Divergence == nil || d.Divergence.RemoteSeq != 1 {
						t.Errorf("分歧缺少 details.divergence：%s", out)
					}
				}
			})
		}
	}
}

func TestPartialWithoutSyncResultCarriesTheLocalFailure(t *testing.T) {
	run := func(c *cli, _ context.Context, args []string) error {
		c.enableJSON()
		if err := c.parseWithEnv(c.newFlagSet("kuramai demo"), args); err != nil {
			return err
		}
		return &partialError{
			result: result{data: map[string]string{"recovery_key": "k"}, text: func(w io.Writer) { _, _ = fmt.Fprintln(w, "必須保存 k") }},
			err:    errors.New("憑證寫入拒絕存取"),
		}
	}
	h := newHarness(t)
	code, out, errOut := h.runWith(context.Background(), run, "--env", "test", "--json")
	env := mustEnvelope(t, code, out, errOut)
	if code != 5 || string(env.Data) != `{"recovery_key":"k"}` || env.Sync != nil || env.Error.Code != "INTERNAL_ERROR" || !strings.Contains(env.Error.Message, "憑證寫入拒絕存取") {
		t.Errorf("= %d %s", code, out)
	}
	code, out, errOut = h.runWith(context.Background(), run, "--env", "test")
	if code != 5 || out != "必須保存 k\n" || errOut != "✗ 憑證寫入拒絕存取\n" {
		t.Errorf("文字模式 = %d %q %q", code, out, errOut)
	}
}
