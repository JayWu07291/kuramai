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

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

func (h *writeHarness) mustPartial(t *testing.T, code cliproto.Code, args ...string) cliproto.Envelope {
	t.Helper()
	exit, out, errOut := h.run(append([]string{"--env", "test", "--json"}, args...)...)
	env := mustEnvelope(t, exit, out, errOut)
	if exit != 5 || env.Outcome != cliproto.OutcomePartial {
		t.Fatalf("run(%v) = %d %s，要 partial", args, exit, out)
	}
	cause := env.Error
	if env.Sync != nil {
		if cause.Code != cliproto.CodeSyncIncomplete {
			t.Errorf("error = %+v", cause)
		}
		cause = env.Sync.Error
	}
	if cause == nil || cause.Code != code {
		t.Errorf("原因 = %+v，要 %s", cause, code)
	}
	return env
}

func (h *writeHarness) wantPartialText(t *testing.T, args []string, stdout, stderr string) {
	t.Helper()
	code, out, errOut := h.run(append([]string{"--env", "test"}, args...)...)
	if code != 5 || !strings.Contains(out, stdout) || !strings.Contains(errOut, "✗") || !strings.Contains(errOut, stderr) {
		t.Errorf("run(%v) = %d %q %q，要 5、stdout 含 %q、stderr 含 %q", args, code, out, errOut, stdout, stderr)
	}
}

func TestSyncKeepsTheRemoteOrLocalResultWhenTheStateFileCannotBeSaved(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(*testing.T) *writeHarness
		args  []string
		want  cliproto.SyncRunResult
		text  string
		hint  string
	}{
		{"一般上傳", func(t *testing.T) *writeHarness {
			h := newWriteHarness(t)
			h.pair(t)
			h.commit(t, "test", saveCash())
			h.hook.afterPut = func() { breakSyncState(t, h.cliHarness) }
			return h
		}, []string{"sync"}, cliproto.SyncRunResult{Uploaded: true, Seq: 1}, "上傳=true（seq=1）", "快照 seq=1 已經上傳"},
		{"force-push", func(t *testing.T) *writeHarness {
			h := divergedHarness(t)
			h.hook.afterPut = func() { breakSyncState(t, h.cliHarness) }
			return h
		}, []string{"sync", "--resolve", "force-push"}, cliproto.SyncRunResult{Uploaded: true, Seq: 2}, "上傳=true（seq=2）", "快照 seq=2 已經上傳"},
		{"use-remote", func(t *testing.T) *writeHarness {
			h := divergedHarness(t)
			h.hook.afterGet = func() { breakSyncState(t, h.cliHarness) }
			return h
		}, []string{"sync", "--resolve", "use-remote"}, cliproto.SyncRunResult{PullUpdated: true, Seq: 1}, "拉取更新=true", "本機帳本已經變更"},
	}
	for _, tc := range cases {
		t.Run(tc.name+" json", func(t *testing.T) {
			h := tc.setup(t)
			env := h.mustPartial(t, "SYNC_STATE_UNKNOWN", tc.args...)
			var data cliproto.SyncRunResult
			if err := json.Unmarshal(env.Data, &data); err != nil {
				t.Fatal(err)
			}
			version, _ := h.ledgerState(t)
			want := tc.want
			want.Env, want.LedgerVersion = cliproto.EnvTest, version
			if data != want || version == 0 {
				t.Errorf("data = %+v，要 %+v", data, want)
			}
			if s := env.Sync; s == nil || s.Uploaded != tc.want.Uploaded || s.PullUpdated != tc.want.PullUpdated || s.Seq != tc.want.Seq {
				t.Errorf("sync = %+v", s)
			}
			if _, ok := h.srv.Get(fmt.Sprintf("snapshots/%010d.enc", tc.want.Seq)); !ok {
				t.Errorf("雲端沒有 seq=%d：%v", tc.want.Seq, h.srv.Keys())
			}
		})
		t.Run(tc.name+" 文字", func(t *testing.T) {
			tc.setup(t).wantPartialText(t, tc.args, tc.text, tc.hint)
		})
	}
}

func TestSnapshotsRestoreKeepsTheUploadedSeqWhenALaterStepFails(t *testing.T) {
	t.Parallel()
	blockSwap := func(t *testing.T, h *writeHarness) {
		if os.Geteuid() <= 0 {
			t.Skip("這個情境需要目錄權限擋住本機替換")
		}
		if err := os.Chmod(h.dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(h.dir, 0o700) })
	}
	cases := []struct {
		name string
		fail func(*testing.T, *writeHarness)
		code cliproto.Code
		text string
		hint string
	}{
		{"狀態檔無法儲存", func(t *testing.T, h *writeHarness) { breakSyncState(t, h.cliHarness) },
			"SYNC_STATE_UNKNOWN", "已還原快照 seq=1，並上傳為最新快照 seq=3", "不得重複還原"},
		{"本機替換失敗", blockSwap,
			"SYNC_FAILED", "快照 seq=1 已上傳為最新快照 seq=3，但本機還原未完成", "kuramai sync --env test"},
	}
	setup := func(t *testing.T, fail func(*testing.T, *writeHarness)) *writeHarness {
		h := newWriteHarness(t)
		h.pair(t)
		h.commit(t, "test", saveCash())
		h.mustRun(t, "sync")
		h.commitPendingRate(t)
		h.mustRun(t, "sync")
		h.hook.afterPut = func() { fail(t, h) }
		return h
	}
	for _, tc := range cases {
		t.Run(tc.name+" json", func(t *testing.T) {
			h := setup(t, tc.fail)
			env := h.mustPartial(t, tc.code, "snapshot", "restore", "--seq", "1")
			if err := os.Chmod(h.dir, 0o700); err != nil {
				t.Fatal(err)
			}
			var data cliproto.SnapshotRestoreResult
			if err := json.Unmarshal(env.Data, &data); err != nil {
				t.Fatal(err)
			}
			version, _ := h.ledgerState(t)
			if data.RestoredSeq != 1 || data.Seq != 3 || data.LedgerVersion != version {
				t.Errorf("data = %s，要 seq 3 與 v%d", env.Data, version)
			}
			if _, ok := h.srv.Get("snapshots/0000000003.enc"); !ok {
				t.Errorf("雲端沒有 seq=3：%v", h.srv.Keys())
			}
		})
		t.Run(tc.name+" 文字", func(t *testing.T) {
			setup(t, tc.fail).wantPartialText(t, []string{"snapshot", "restore", "--seq", "1"}, tc.text, tc.hint)
		})
	}
}

func wantDivergence(t *testing.T, details *cliproto.ErrorDetails, want cliproto.Divergence) {
	t.Helper()
	if details == nil || details.Divergence == nil {
		t.Fatalf("缺少 details.divergence：%+v", details)
	}
	got := *details.Divergence
	if want.PreviewError != "" && got.PreviewError != "" {
		got.PreviewError = want.PreviewError
	}
	if got != want {
		t.Errorf("divergence = %+v，要 %+v", got, want)
	}
}

func TestRotateKeyCarriesTheDivergenceWhenBothDevicesChanged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	h.pair(t)
	other := h.device(t)
	other.commitPendingRate(t)
	other.mustRun(t, "sync")
	h.commit(t, "test", saveCash())

	_, err := h.client(t).RotateKey(ctx, cliproto.RotateKeyRequest{})
	wantDivergence(t, h.wantCommandError(t, err, "SYNC_DIVERGED", 3), cliproto.Divergence{RemoteSeq: 1, RemoteTxCount: 2})

	code, _, errOut := h.run("rotate-key", "--env", "test")
	if code != 3 || !strings.Contains(errOut, "雲端 seq=1（2 筆存活交易）") || !strings.Contains(errOut, "--resolve use-remote") {
		t.Errorf("文字模式 = %d %q", code, errOut)
	}
	if out := h.mustRun(t, "sync", "--resolve", "use-remote"); !strings.Contains(out, "拉取更新=true") {
		t.Errorf("照提示解決分歧 = %q", out)
	}
}

func TestRotateKeyCarriesTheDivergenceWhenTheUploadIsRejected(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		dirty   bool
		advises bool
	}{{"本機有未上傳的修改", true, true}, {"本機沒有修改", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			h.pair(t)
			if tc.dirty {
				h.commitPendingRate(t)
			}
			h.hook.beforePut = func() {
				h.srv.Put("snapshots/0000000001.enc", r2fake.Object{Body: []byte("別台裝置的快照"), LastModified: h.now})
			}
			want := cliproto.Divergence{RemoteSeq: 1, PreviewError: "解不開"}
			if tc.dirty {
				want.LocalTxCount = 2
			}
			_, err := h.client(t).RotateKey(context.Background(), cliproto.RotateKeyRequest{})
			wantDivergence(t, h.wantCommandError(t, err, "SYNC_DIVERGED", 3), want)
			code, _, errOut := h.run("status", "--env", "test")
			if code != 0 {
				t.Fatalf("status = %d %q", code, errOut)
			}
			if out := h.mustRun(t, "status"); strings.Contains(out, "狀態：diverged") != tc.advises {
				t.Errorf("只有本機也有修改時才是分歧狀態：%s", out)
			}
		})
	}
}

func TestSnapshotsRestoreCarriesTheDivergenceWhenTheUploadIsRejected(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	h.commitPendingRate(t)
	h.mustRun(t, "sync")
	first, _ := h.srv.Get("snapshots/0000000001.enc")
	h.hook.beforePut = func() {
		h.srv.Put("snapshots/0000000002.enc", r2fake.Object{Body: first.Body, LastModified: h.now})
	}
	_, err := h.client(t).SnapshotRestore(context.Background(), cliproto.SnapshotRestoreRequest{Seq: 1})
	wantDivergence(t, h.wantCommandError(t, err, "SYNC_DIVERGED", 3),
		cliproto.Divergence{LocalSeq: 1, LocalTxCount: 2, RemoteSeq: 2, RemoteTxCount: 2})
	h.hook.beforePut = nil
	if out := h.mustRun(t, "sync"); !strings.Contains(out, "拉取更新=true") {
		t.Errorf("本機沒有修改時不得留下分歧狀態：%q", out)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "test.db")); errors.Is(err, os.ErrNotExist) {
		t.Error("本機帳本不見了")
	}
}
