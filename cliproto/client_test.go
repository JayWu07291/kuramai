package cliproto

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

type stubRunner struct {
	stdout string
	exit   int
	err    error
	got    Request
	stdin  string
}

func (s *stubRunner) Run(_ context.Context, req Request) (Response, error) {
	s.got = req
	if req.Stdin != nil {
		raw, err := io.ReadAll(req.Stdin)
		if err != nil {
			return Response{}, err
		}
		s.stdin = string(raw)
	}
	return Response{Stdout: []byte(s.stdout), ExitCode: s.exit}, s.err
}

func stubClient(t *testing.T, r Runner) *Client {
	t.Helper()
	c, err := NewClient(EnvTest, r)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewClientRequiresAnExplicitEnv(t *testing.T) {
	t.Parallel()
	for _, env := range []Env{"", "staging", "PROD"} {
		if _, err := NewClient(env, &stubRunner{}); err == nil {
			t.Errorf("NewClient(%q) 應拒絕", env)
		}
	}
	for _, env := range []Env{EnvProd, EnvTest} {
		r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","data":{"version":"1.2.3"},"sync":null,"error":null}`}
		c, err := NewClient(env, r)
		if err != nil {
			t.Fatalf("NewClient(%q)：%v", env, err)
		}
		if _, err := c.Version(context.Background()); err != nil {
			t.Fatal(err)
		}
		if want := []string{"--env", string(env), "--json", "version"}; !slices.Equal(r.got.Args, want) {
			t.Errorf("引數 = %v，要 %v", r.got.Args, want)
		}
	}
}

func TestClientDecodesOKPartialAndErrorOutcomes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	ok, err := stubClient(t, &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"version":"1.2.3","future":true}}` + "\n"}).Version(ctx)
	if err != nil || ok.Outcome != OutcomeOK || ok.Data.Version != "1.2.3" {
		t.Errorf("ok = %+v（%v）", ok, err)
	}

	partial, err := stubClient(t, &stubRunner{exit: 5, stdout: `{"protocol_version":2,"outcome":"partial","data":{"version":"kept"},
"sync":{"pull_updated":true,"uploaded":false,"seq":7,"error":{"category":"sync","code":"SYNC_DIVERGED","message":"分歧","details":{"divergence":{"local_seq":7,"local_tx_count":3,"remote_seq":8,"remote_tx_count":4,"preview_error":"壞檔"}}}},
"error":{"category":"sync","code":"SYNC_INCOMPLETE","message":"未同步"}}`}).Version(ctx)
	if err != nil {
		t.Fatalf("partial 是結果，不是呼叫失敗：%v", err)
	}
	if partial.Outcome != OutcomePartial || partial.Data.Version != "kept" || partial.Error.Code != CodeSyncIncomplete {
		t.Errorf("partial = %+v", partial)
	}
	if partial.Sync == nil || !partial.Sync.PullUpdated || partial.Sync.Seq != 7 || partial.Sync.Error.Code != CodeSyncDiverged {
		t.Fatalf("partial.Sync = %+v", partial.Sync)
	}
	if d := partial.Sync.Error.Details.Divergence; *d != (Divergence{LocalSeq: 7, LocalTxCount: 3, RemoteSeq: 8, RemoteTxCount: 4, PreviewError: "壞檔"}) {
		t.Errorf("divergence = %+v", d)
	}

	_, err = stubClient(t, &stubRunner{exit: 4, stdout: `{"protocol_version":2,"outcome":"error","sync":null,"error":{"category":"auth","code":"SYNC_AUTH_FAILED","message":"403"}}`}).Version(ctx)
	var cmdErr *Error
	if !errors.As(err, &cmdErr) || cmdErr.Code != CodeSyncAuthFailed || cmdErr.Category != CategoryAuth {
		t.Errorf("error outcome 得到 %v", err)
	}

	_, err = stubClient(t, &stubRunner{exit: 1, stdout: `{"protocol_version":2,"outcome":"error","sync":null,"error":{"category":"sync","code":"SYNC_FROM_THE_FUTURE","message":"新碼"}}`}).Version(ctx)
	if !errors.As(err, &cmdErr) || cmdErr.Code != "SYNC_FROM_THE_FUTURE" || cmdErr.Category != CategorySync || cmdErr.Message != "新碼" {
		t.Errorf("同一版協定新增的錯誤碼應原樣交給呼叫端，得到 %v", err)
	}
}

func TestClientReportsMalformedResponses(t *testing.T) {
	t.Parallel()
	const okBody = `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"version":"1"}}`
	const usage = `"error":{"category":"usage","code":"USAGE_ERROR","message":"x"}`
	const incomplete = `"error":{"category":"sync","code":"SYNC_INCOMPLETE","message":"x"}`
	cases := []struct {
		name   string
		stdout string
		exit   int
		want   error
	}{
		{"純文字", "kuramai 1.2.3\n", 0, ErrInvalidOutput},
		{"JSON 陣列", `[]`, 0, ErrInvalidOutput},
		{"JSON null", `null`, 0, ErrInvalidOutput},
		{"封套後夾帶文字", okBody + "\n完成", 0, ErrInvalidOutput},
		{"兩個封套", okBody + okBody, 0, ErrInvalidOutput},
		{"data 型別不符", `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"version":7}}`, 0, ErrInvalidOutput},
		{"沒有輸出", "", 1, ErrTruncatedOutput},
		{"截斷", okBody[:30], 0, ErrTruncatedOutput},
		{"較新協定且外形不同", `{"protocol_version":3,"outcome":{"kind":"ok"}}`, 0, ErrUnsupportedProtocol},
		{"缺少協定版本", `{"outcome":"ok","data":{}}`, 0, ErrUnsupportedProtocol},
		{"未知 outcome", `{"protocol_version":2,"outcome":"maybe","sync":null,"error":null,"data":{}}`, 0, ErrInconsistentEnvelope},
		{"ok 缺 data", `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":null}`, 0, ErrInconsistentEnvelope},
		{"ok 帶 error", `{"protocol_version":2,"outcome":"ok","sync":null,"data":{},` + usage + `}`, 0, ErrInconsistentEnvelope},
		{"ok 帶 sync.error", `{"protocol_version":2,"outcome":"ok","error":null,"data":{},"sync":{` + usage + `}}`, 0, ErrInconsistentEnvelope},
		{"ok 但 exit code 1", okBody, 1, ErrInconsistentEnvelope},
		{"partial 缺 data", `{"protocol_version":2,"outcome":"partial","sync":null,` + usage + `}`, 5, ErrInconsistentEnvelope},
		{"partial 缺 error", `{"protocol_version":2,"outcome":"partial","sync":null,"error":null,"data":{}}`, 5, ErrInconsistentEnvelope},
		{"partial 但 exit code 1", `{"protocol_version":2,"outcome":"partial","sync":null,"data":{},` + usage + `}`, 1, ErrInconsistentEnvelope},
		{"error 缺 error", `{"protocol_version":2,"outcome":"error","sync":null,"error":null}`, 1, ErrInconsistentEnvelope},
		{"error 帶 data", `{"protocol_version":2,"outcome":"error","sync":null,"data":{},` + usage + `}`, 2, ErrInconsistentEnvelope},
		{"error 但 exit code 0", `{"protocol_version":2,"outcome":"error","sync":null,` + usage + `}`, 0, ErrInconsistentEnvelope},
		{"錯誤碼與 exit code 不符", `{"protocol_version":2,"outcome":"error","sync":null,` + usage + `}`, 3, ErrInconsistentEnvelope},
		{"錯誤碼與 category 不符", `{"protocol_version":2,"outcome":"error","sync":null,"error":{"category":"sync","code":"USAGE_ERROR","message":"x"}}`, 1, ErrInconsistentEnvelope},
		{"錯誤缺 code", `{"protocol_version":2,"outcome":"error","sync":null,"error":{"category":"internal","message":"x"}}`, 1, ErrInconsistentEnvelope},
		{"錯誤缺 message", `{"protocol_version":2,"outcome":"error","sync":null,"error":{"category":"usage","code":"USAGE_ERROR"}}`, 2, ErrInconsistentEnvelope},
		{"錯誤的 message 是空字串", `{"protocol_version":2,"outcome":"error","sync":null,"error":{"category":"usage","code":"USAGE_ERROR","message":""}}`, 2, ErrInconsistentEnvelope},
		{"錯誤的 message 只有空白", `{"protocol_version":2,"outcome":"error","sync":null,"error":{"category":"usage","code":"USAGE_ERROR","message":" \n"}}`, 2, ErrInconsistentEnvelope},
		{"未知錯誤碼帶未知 category", `{"protocol_version":2,"outcome":"error","sync":null,"error":{"category":"bogus","code":"FROM_THE_FUTURE","message":"x"}}`, 1, ErrInconsistentEnvelope},
		{"sync.error 帶未知 category", `{"protocol_version":2,"outcome":"partial","data":{},"sync":{"pull_updated":false,"uploaded":false,"seq":0,"error":{"category":"bogus","code":"FROM_THE_FUTURE","message":"x"}},` + incomplete + `}`, 5, ErrInconsistentEnvelope},
		{"sync.error 缺 message", `{"protocol_version":2,"outcome":"partial","data":{},"sync":{"pull_updated":false,"uploaded":false,"seq":0,"error":{"category":"sync","code":"SYNC_FAILED"}},` + incomplete + `}`, 5, ErrInconsistentEnvelope},
		{"ok 缺 sync", `{"protocol_version":2,"outcome":"ok","data":{},"error":null}`, 0, ErrInconsistentEnvelope},
		{"ok 缺頂層 error", `{"protocol_version":2,"outcome":"ok","data":{},"sync":null}`, 0, ErrInconsistentEnvelope},
		{"ok 只有 data", `{"protocol_version":2,"outcome":"ok","data":{}}`, 0, ErrInconsistentEnvelope},
		{"鍵的大小寫不符", `{"protocol_version":2,"outcome":"ok","data":{},"Sync":null,"error":null}`, 0, ErrInconsistentEnvelope},
		{"缺 outcome", `{"protocol_version":2,"data":{},"sync":null,"error":null}`, 0, ErrInconsistentEnvelope},
		{"partial 缺 sync", `{"protocol_version":2,"outcome":"partial","data":{},` + usage + `}`, 5, ErrInconsistentEnvelope},
		{"error 缺 sync", `{"protocol_version":2,"outcome":"error",` + usage + `}`, 2, ErrInconsistentEnvelope},
		{"error 帶 null data", `{"protocol_version":2,"outcome":"error","data":null,"sync":null,` + usage + `}`, 2, ErrInconsistentEnvelope},
		{"同步未完成但 sync 是 null", `{"protocol_version":2,"outcome":"partial","data":{},"sync":null,` + incomplete + `}`, 5, ErrInconsistentEnvelope},
		{"同步未完成但沒有 sync.error", `{"protocol_version":2,"outcome":"partial","data":{},"sync":{"pull_updated":false,"uploaded":false,"seq":0,"error":null},` + incomplete + `}`, 5, ErrInconsistentEnvelope},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := stubClient(t, &stubRunner{stdout: tc.stdout, exit: tc.exit}).Version(context.Background())
			var pe *ProtocolError
			if !errors.As(err, &pe) || !errors.Is(err, tc.want) {
				t.Fatalf("得到 %v，要 ProtocolError 且原因是 %v", err, tc.want)
			}
			if pe.ExitCode != tc.exit {
				t.Errorf("ProtocolError.ExitCode = %d，要 %d", pe.ExitCode, tc.exit)
			}
		})
	}
}

func TestStatusValidatesTheSyncError(t *testing.T) {
	t.Parallel()
	const head = `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"env":"test","ledger_version":7,"sync_status":"unknown","sync_error":`
	for _, tc := range []struct {
		name      string
		syncError string
		valid     bool
	}{
		{"有效", `{"category":"sync","code":"SYNC_STATE_UNKNOWN","message":"同步狀態不明"}`, true},
		{"null", `null`, true},
		{"缺 message", `{"category":"sync","code":"SYNC_STATE_UNKNOWN"}`, false},
		{"缺 code", `{"category":"sync","message":"x"}`, false},
		{"未知 category", `{"category":"bogus","code":"FROM_THE_FUTURE","message":"x"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := stubClient(t, &stubRunner{stdout: head + tc.syncError + `}}`}).Status(context.Background(), StatusRequest{})
			if tc.valid {
				if err != nil || res.Data.LedgerVersion != 7 || (res.Data.SyncError == nil) != (tc.syncError == "null") {
					t.Errorf("Status() = %+v（%v）", res, err)
				}
				return
			}
			var pe *ProtocolError
			if !errors.As(err, &pe) || !errors.Is(err, ErrInconsistentEnvelope) {
				t.Errorf("得到 %v，要 ProtocolError 且原因是 %v", err, ErrInconsistentEnvelope)
			}
		})
	}
}

func TestProtocolErrorDoesNotRepeatStdout(t *testing.T) {
	t.Parallel()
	_, err := stubClient(t, &stubRunner{stdout: "前導文字 top-secret"}).Version(context.Background())
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("錯誤訊息不得帶出標準輸出內容：%v", err)
	}
}

func TestClientReturnsRunnerFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("找不到執行檔")
	if _, err := stubClient(t, &stubRunner{err: boom}).Version(context.Background()); !errors.Is(err, boom) {
		t.Errorf("得到 %v，要包住 %v", err, boom)
	}
}

func TestCallSendsInputAsJSONOnStdin(t *testing.T) {
	t.Parallel()
	r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{}}`}
	input := map[string]string{"note": "第一行\n\"第二行\""}
	if _, err := call[struct{}](context.Background(), stubClient(t, r), invocation{args: []string{"subcategory", "add"}, input: input}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"--env", "test", "--json", "subcategory", "add", "--input", "-"}; !slices.Equal(r.got.Args, want) {
		t.Errorf("引數 = %v，要 %v", r.got.Args, want)
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(r.stdin), &got); err != nil || got["note"] != input["note"] {
		t.Errorf("標準輸入 = %q（%v）", r.stdin, err)
	}
}
