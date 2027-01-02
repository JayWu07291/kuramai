package main

import (
	"context"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

func (h *writeHarness) loseTheRaceAndTheSyncState(t *testing.T, key string) {
	h.hook.beforePut = func() {
		h.srv.Put(key, r2fake.Object{Body: []byte("別台裝置的快照"), LastModified: h.now})
		breakSyncState(t, h.cliHarness)
	}
}

func TestPushKeepsTheDivergenceWhenTheSyncStateCannotBeSaved(t *testing.T) {
	t.Parallel()
	const first, second = "snapshots/0000000001.enc", "snapshots/0000000002.enc"
	t.Run("subcategory add", func(t *testing.T) {
		h := newWriteHarness(t)
		h.pair(t)
		h.loseTheRaceAndTheSyncState(t, first)
		env := h.mustPartial(t, cliproto.CodeSyncDiverged, bentoFlags("--sync")...)
		wantDivergence(t, env.Sync.Error.Details, cliproto.Divergence{RemoteSeq: 1, PreviewError: "解不開"})
	})
	t.Run("sync", func(t *testing.T) {
		h := newWriteHarness(t)
		h.pair(t)
		h.commitPendingRate(t)
		h.rates = rateFunc(fixedRate)
		h.loseTheRaceAndTheSyncState(t, first)
		env := h.mustPartial(t, cliproto.CodeSyncDiverged, "sync", "--env", "test")
		wantDivergence(t, env.Sync.Error.Details, cliproto.Divergence{LocalTxCount: 2, RemoteSeq: 1, PreviewError: "解不開"})
	})
	t.Run("sync 沒有本機變更", func(t *testing.T) {
		h := newWriteHarness(t)
		h.pair(t)
		h.commit(t, "test", saveCash())
		h.loseTheRaceAndTheSyncState(t, first)
		_, err := h.client(t).Sync(context.Background(), cliproto.ResolveNone)
		wantDivergence(t, h.wantCommandError(t, err, cliproto.CodeSyncDiverged, 3), cliproto.Divergence{RemoteSeq: 1, PreviewError: "解不開"})
	})
	t.Run("sync --resolve force-push", func(t *testing.T) {
		h := divergedHarness(t)
		h.rates = rateFunc(fixedRate)
		h.loseTheRaceAndTheSyncState(t, second)
		env := h.mustPartial(t, cliproto.CodeSyncDiverged, "sync", "--env", "test", "--resolve", "force-push")
		wantDivergence(t, env.Sync.Error.Details, cliproto.Divergence{LocalTxCount: 2, RemoteSeq: 2, PreviewError: "解不開"})
	})
}

func TestDivergenceCountsTheTransactionsWrittenAfterItWasDetected(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	other := h.device(t)
	other.commitPendingRate(t)
	other.mustRun(t, "sync")
	h.commit(t, "test", saveCash())
	sync := func(want cliproto.Divergence) {
		t.Helper()
		_, err := h.client(t).Sync(context.Background(), cliproto.ResolveNone)
		wantDivergence(t, h.wantCommandError(t, err, cliproto.CodeSyncDiverged, 3), want)
	}
	sync(cliproto.Divergence{RemoteSeq: 1, RemoteTxCount: 2})

	if code, out, errOut := h.run(simpleArgs(simpleSource(t, simpleCSV, simpleMap))...); code != 0 {
		t.Fatalf("匯入 = %d %q %q", code, out, errOut)
	}
	sync(cliproto.Divergence{LocalTxCount: 4, RemoteSeq: 1, RemoteTxCount: 2})
	if code, _, errOut := h.run("sync", "--env", "test"); code != 3 || !strings.Contains(errOut, "本機 seq=0（4 筆存活交易），雲端 seq=1（2 筆存活交易）") {
		t.Errorf("文字模式 = %d %q", code, errOut)
	}
}

func TestTextNeverDeniesAnUploadTheCloudAccepted(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args func(*testing.T) []string
		want string
	}{
		{"subcategory add", func(*testing.T) []string { return bentoFlags("--sync") }, "已新增子類別 便當"},
		{"import simple-accounting", func(t *testing.T) []string {
			return simpleArgs(simpleSource(t, simpleCSV, simpleMap), "--sync")
		}, "已匯入 3 筆交易"},
		{"import prepared", func(t *testing.T) []string {
			return []string{"import", "prepared", "--env", "test", "--sync", "--file", writeTempFile(t, "prepared.json", []byte(preparedProtoBody))}
		}, "已匯入 3 筆交易"},
	}
	denials := []string{"尚未上傳", "沒有上傳完成", "上傳沒有完成", "雲端同步沒有完成", "kuramai sync --env"}
	for _, tc := range cases {
		newBroken := func(t *testing.T) *writeHarness {
			h := newWriteHarness(t)
			h.pair(t)
			h.hook.afterPut = func() { breakSyncState(t, h.cliHarness) }
			return h
		}
		t.Run(tc.name+" 文字", func(t *testing.T) {
			h := newBroken(t)
			code, out, errOut := h.run(tc.args(t)...)
			if code != 5 || !strings.Contains(out, tc.want) || len(h.srv.Keys()) != 1 {
				t.Fatalf("= %d %q %q，雲端 %v", code, out, errOut, h.srv.Keys())
			}
			for stream, text := range map[string]string{"stdout": out, "stderr": errOut} {
				if !strings.Contains(text, "快照 seq=1 已經上傳") {
					t.Errorf("%s 沒有說明快照已經上傳：%q", stream, text)
				}
				for _, denial := range denials {
					if strings.Contains(text, denial) {
						t.Errorf("%s 不得出現 %q：%q", stream, denial, text)
					}
				}
			}
			for _, want := range []string{"本機已經寫入", "不得重複送出", "kuramai status --env test"} {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr 缺少 %q：%q", want, errOut)
				}
			}
		})
		t.Run(tc.name+" json", func(t *testing.T) {
			h := newBroken(t)
			env := h.mustPartial(t, cliproto.CodeSyncStateUnknown, tc.args(t)...)
			if !env.Sync.Uploaded || env.Sync.Seq != 1 || !strings.Contains(env.Error.Message, "快照 seq=1 已經上傳") {
				t.Errorf("sync = %+v，error = %+v", env.Sync, env.Error)
			}
		})
	}
}
