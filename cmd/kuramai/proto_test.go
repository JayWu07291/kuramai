package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/cliproto"
)

func (h *cliHarness) runner() cliproto.Runner {
	return cliproto.RunnerFunc(func(ctx context.Context, req cliproto.Request) (cliproto.Response, error) {
		h.stdin = req.Stdin
		code, out, errOut := h.runCtx(ctx, req.Args...)
		return cliproto.Response{Stdout: []byte(out), Stderr: []byte(errOut), ExitCode: code}, nil
	})
}

func (h *cliHarness) client(t *testing.T) *cliproto.Client {
	t.Helper()
	c, err := cliproto.NewClient(cliproto.EnvTest, h.runner())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustEnvelope(t *testing.T, code int, out, errOut string) cliproto.Envelope {
	t.Helper()
	if errOut != "" {
		t.Errorf("--json 的標準錯誤必須空白，得到 %q", errOut)
	}
	var keys map[string]json.RawMessage
	dec := json.NewDecoder(strings.NewReader(out))
	if err := dec.Decode(&keys); err != nil {
		t.Fatalf("標準輸出不是 JSON：%v\n%s", err, out)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		t.Fatalf("標準輸出不是單一 JSON：%s", out)
	}
	for _, key := range []string{"protocol_version", "outcome", "sync", "error"} {
		if _, ok := keys[key]; !ok {
			t.Errorf("封套缺少 %s：%s", key, out)
		}
	}
	var env cliproto.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if _, hasData := keys["data"]; hasData == (env.Outcome == cliproto.OutcomeError) {
		t.Errorf("outcome %s 的 data 存在=%t：%s", env.Outcome, hasData, out)
	}
	if env.ProtocolVersion != 2 {
		t.Errorf("protocol_version = %d", env.ProtocolVersion)
	}
	if env.ExitCode() != code {
		t.Errorf("exit code = %d，封套對應 %d：%s", code, env.ExitCode(), out)
	}
	return env
}

func TestVersionJSONWorksBeforeOrAfterSubcommand(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, args := range [][]string{
		{"version", "--json"},
		{"--json", "version"},
		{"-json", "version"},
		{"--json=true", "version"},
		{"--env", "test", "--json", "version"},
		{"--json", "--env=test", "version"},
		{"version", "--env", "test", "--json"},
	} {
		code, out, errOut := h.run(args...)
		env := mustEnvelope(t, code, out, errOut)
		if code != 0 || string(env.Data) != fmt.Sprintf(`{"version":%q}`, version) {
			t.Errorf("run(%v) = %d %s", args, code, out)
		}
	}
	for _, args := range [][]string{{"version"}, {"version", "--json=false"}, {"--json=false", "version"}} {
		if code, out, errOut := h.run(args...); code != 0 || out != "kuramai "+version+"\n" || errOut != "" {
			t.Errorf("run(%v) = %d %q %q", args, code, out, errOut)
		}
	}
}

func TestClientVersionThroughTheCLIEntryPoint(t *testing.T) {
	t.Parallel()
	res, err := newHarness(t).client(t).Version(context.Background())
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Data.Version != version {
		t.Errorf("Version() = %+v（%v）", res, err)
	}
}

func TestJSONUsageErrorsPrintOneEnvelopeAndNoStderr(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, args := range [][]string{
		{"--json"},
		{"--json", "--env", "test"},
		{"--json", "nope"},
		{"nope", "--json"},
		{"--json", "version", "extra"},
		{"version", "extra", "--json"},
		{"version", "--nope", "--json"},
		{"--nope", "version", "--json"},
		{"--json=maybe", "version"},
		{"version", "--json=maybe"},
		{"--env", "staging", "status", "--json"},
		{"--env", "test", "status", "--env", "prod", "--json"},
		{"status", "--json", "--env"},
		{"--env", "--json"},
		{"status", "--json"},
		{"tx", "list", "--json"},
		{"tx", "list", "--limit", "x", "--env", "test", "--json"},
		{"list", "--env", "test", "--json"},
		{"categories", "list", "--env", "test", "--json"},
		{"snapshots", "list", "--env", "test", "--json"},
		{"tx", "--env", "test", "--json"},
		{"tx", "nope", "--env", "test", "--json"},
		{"sync", "--json"},
		{"init", "--json"},
		{"pair", "--json"},
		{"pair", "--env", "test", "--json"},
		{"pair", "show", "--json"},
		{"pair", "join", "--json"},
		{"pair", "remove", "--json"},
		{"rotate-key", "--json"},
		{"backup", "--json"},
		{"snapshot", "--json"},
		{"snapshot", "--env", "test", "--json"},
		{"snapshot", "--json", "list"},
		{"snapshot", "restore", "--json"},
		{"snapshot", "inspect", "--json"},
		{"snapshot", "inspect", "--env", "test", "--json"},
		{"snapshot", "nope", "--json"},
		{"export", "--json"},
		{"export", "csv", "--json"},
		{"category", "--json"},
		{"category", "--json", "list"},
		{"category", "add", "--env", "test", "--json"},
		{"category", "--nope", "--json"},
		{"subcategory", "--json"},
		{"subcategory", "add", "--json"},
		{"subcategory", "list", "--json"},
		{"subcategory", "remove", "--env", "test", "--json"},
		{"tx", "--json"},
		{"tx", "nope", "--json"},
		{"tx", "get", "--env", "test", "--json"},
		{"tx", "add", "--env", "test", "--json"},
		{"tx", "edit", "--env", "test", "--json", "--id", "x"},
		{"tx", "delete", "--env", "test", "--json"},
		{"tx", "search", "--env", "test", "--json"},
		{"tx", "get", "--env", "test", "--json", "--id", "x", "extra"},
		{"tx", "cash-count", "--json"},
		{"tx", "cash-count", "nope", "--json"},
		{"tx", "opening-balance", "set", "--env", "test", "--json"},
		{"account", "--json"},
		{"account", "detail", "--env", "test", "--json"},
		{"account", "balance", "--env", "test", "--json", "--id", "x", "--date", "2026-11-01"},
		{"account", "balance", "--env", "test", "--json", "--id", "x", "--date", "2026-11-01", "--mode", "market"},
		{"account", "add", "--env", "test", "--json"},
		{"account", "archive", "--env", "test", "--json"},
		{"merchant", "add", "--env", "test", "--json"},
		{"tag", "edit", "--env", "test", "--json", "--id", "x"},
		{"budget", "get", "--env", "test", "--json"},
		{"budget", "set", "--env", "test", "--json"},
		{"recurring", "add", "--env", "test", "--json"},
		{"recurring", "generate", "--env", "test", "--json", "--today", "2026/11/05"},
		{"batch", "--json"},
		{"batch", "apply", "--env", "test", "--json"},
		{"view", "--json"},
		{"view", "nope", "--env", "test", "--json"},
		{"view", "home", "--env", "test", "--json"},
		{"rate", "--json"},
		{"rate", "get", "--json"},
		{"rate", "fill", "--json"},
		{"meta", "extra", "--json"},
		{"import", "--json"},
		{"import", "--json", "simple-accounting"},
		{"import", "prepared", "--json"},
		{"backup", "--env", "test", "--json", "--out", "x.db", "--include-local", "y.bundle"},
		{"backup", "--env", "test", "--json", "--out", "x.db", "--passphrase-stdin"},
		{"backup", "--env", "test", "--json", "--out", "x.db", "--include-local", "", "--passphrase-stdin"},
		{"backup", "--env", "test", "--json", "--out", "x.db", "--include-local", "./x.db", "--passphrase-stdin"},
		{"backup", "--env", "test", "--json", "--out", "x.db", "--include-local", "y.bundle", "--passphrase-stdin"},
		{"backup", "restore-local", "--json", "--in", "x", "--passphrase-stdin"},
		{"backup", "--env", "test", "restore-local", "--json", "--passphrase-stdin"},
		{"backup", "restore-local", "--env", "test", "--json", "--in", "x"},
		{"backup", "restore-local", "--env", "test", "--json", "--in", "x", "--passphrase-stdin"},
		{"reconcile", "--json"},
		{"reconcile", "nope", "--json"},
		{"reconcile", "show", "--json", "--account", "bank"},
		{"reconcile", "show", "--env", "test", "--json"},
		{"reconcile", "start", "--env", "test", "--json", "--account", "bank"},
		{"reconcile", "start", "--env", "test", "--json", "--account", "bank", "--file", "missing.json"},
		{"reconcile", "start", "--env", "test", "--json", "--account", "bank", "--file", "x", "--format", "xlsx"},
		{"reconcile", "start", "--env", "test", "--json", "--account", "bank", "--file", "x", "--format", "csv"},
		{"reconcile", "start", "--env", "test", "--json", "--account", "bank", "--file", "x", "--password-stdin"},
		{"reconcile", "start", "--env", "test", "--json", "--account", "bank", "--file", "x", "--password", "x"},
		{"reconcile", "start", "--env", "test", "--json", "--account", "bank", "--file", "x", "--password-stdin", "--use-saved-password"},
		{"reconcile", "resolve", "--env", "test", "--json", "--account", "bank"},
		{"reconcile", "commit", "--env", "test", "--json"},
		{"reconcile", "nickname", "set", "--env", "test", "--json"},
		{"reconcile", "nickname", "test", "--env", "test", "--json"},
		{"reconcile", "nickname", "test", "--env", "test", "--json", "--text", "x"},
		{"reconcile", "profile", "test", "--env", "test", "--json", "--profile", "x"},
		{"reconcile", "password", "set", "--env", "test", "--json", "--profile", "x", "--account", "bank"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, out, errOut := h.run(args...)
			env := mustEnvelope(t, code, out, errOut)
			if code != 2 || env.Error == nil || env.Error.Category != "usage" || env.Error.Code != "USAGE_ERROR" || env.Error.Message == "" {
				t.Errorf("= %d %s", code, out)
			}
		})
	}
}

func TestJSONHelpIsStillOneEnvelope(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, args := range [][]string{
		{"--json", "--help"}, {"help", "--json"}, {"--json", "help"}, {"version", "--json", "-h"},
		{"category", "--json", "-h"}, {"pair", "--help", "--json"}, {"meta", "-h", "--json"}, {"tx", "list", "-h", "--json"}, {"view", "-h", "--json"}, {"view", "stats", "-h", "--json"},
		{"backup", "-h", "--json"}, {"backup", "restore-local", "-h", "--json"}, {"reconcile", "-h", "--json"}, {"reconcile", "nickname", "-h", "--json"}, {"reconcile", "start", "-h", "--json"},
	} {
		code, out, errOut := h.run(args...)
		env := mustEnvelope(t, code, out, errOut)
		var data cliproto.HelpResult
		if err := json.Unmarshal(env.Data, &data); err != nil || code != 0 || data.Help == "" {
			t.Errorf("run(%v) = %d %s", args, code, out)
		}
	}
}

func TestTextErrorsStayOnStderr(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	code, out, errOut := h.run()
	if code != 2 || out != "" || !strings.HasPrefix(errOut, "用法：kuramai") || strings.Contains(errOut, "✗") {
		t.Errorf("沒有子指令 = %d %q %q", code, out, errOut)
	}
	code, out, errOut = h.run("--env", "test", "nope")
	if code != 2 || out != "" || !strings.HasPrefix(errOut, "✗ 不認得的子指令") {
		t.Errorf("未知子指令 = %d %q %q", code, out, errOut)
	}
}

func writeTempFile(t *testing.T, name string, body []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadInputFromFileOrStdin(t *testing.T) {
	t.Parallel()
	const body = `{"category":"food","name":"便當 \"大\"","icon":"utensils","swatch":1}`
	path := writeTempFile(t, "req.json", []byte(body))
	bomPath := writeTempFile(t, "bom.json", append(bytes.Clone(utf8BOM), body...))
	fields := []string{"--category", "food", "--name", "便當 \"大\"", "--icon", "utensils", "--swatch", "1"}
	cases := []struct {
		name  string
		stdin string
		args  []string
		code  int
	}{
		{"檔案", "", []string{"--input", path}, 0},
		{"UTF-8 BOM", "", []string{"--input", bomPath}, 0},
		{"標準輸入", body, []string{"--input", "-"}, 0},
		{"沒有 --input 時不讀標準輸入", "不是 JSON", fields, 0},
		{"與欄位旗標併用", body, []string{"--input", "-", "--name", "x"}, 2},
		{"與空字串欄位旗標併用", body, []string{"--input", "-", "--name="}, 2},
		{"空路徑", body, []string{"--input="}, 2},
		{"找不到檔案", "", []string{"--input", path + ".missing"}, 2},
		{"標準輸入空白", "", []string{"--input", "-"}, 2},
		{"不是 JSON", "name", []string{"--input", "-"}, 2},
		{"未知欄位", `{"nmae":"x"}`, []string{"--input", "-"}, 2},
		{"多個 JSON", body + body, []string{"--input", "-"}, 2},
		{"不是物件", "null", []string{"--input", "-"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.stdin = strings.NewReader(tc.stdin)
			code, out, errOut := h.run(append([]string{"subcategory", "add", "--env", "test", "--json"}, tc.args...)...)
			env := mustEnvelope(t, code, out, errOut)
			if code != tc.code || (code == 2 && env.Error.Code != cliproto.CodeUsage) {
				t.Fatalf("= %d %s，要 %d", code, out, tc.code)
			}
			if added := h.subcategoriesNamed(t, "便當 \"大\""); (len(added) == 1) != (tc.code == 0) {
				t.Errorf("帳本裡的子類別 = %+v", added)
			}
		})
	}
}
