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
	if env.ProtocolVersion != 1 {
		t.Errorf("protocol_version = %d", env.ProtocolVersion)
	}
	if env.ExitCode() != code {
		t.Errorf("exit code = %d，封套對應 %d：%s", code, env.ExitCode(), out)
	}
	return env
}

func TestVersionJSONWorksBeforeOrAfterSubcommand(t *testing.T) {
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
	res, err := newHarness(t).client(t).Version(context.Background())
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Data.Version != version {
		t.Errorf("Version() = %+v（%v）", res, err)
	}
}

func TestJSONUsageErrorsPrintOneEnvelopeAndNoStderr(t *testing.T) {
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
		{"list", "--json"},
		{"list", "--limit", "x", "--env", "test", "--json"},
		{"sync", "--json"},
		{"init", "--json"},
		{"pair", "--json"},
		{"rotate-key", "--json"},
		{"backup", "--json"},
		{"snapshots", "--json"},
		{"snapshots", "--json", "list"},
		{"snapshots", "restore", "--json"},
		{"snapshots", "nope", "--json"},
		{"export", "--json"},
		{"export", "csv", "--json"},
		{"categories", "--json"},
		{"categories", "--json", "list"},
		{"category", "list", "--json"},
		{"categories", "add", "--json"},
		{"categories", "--nope", "--json"},
		{"import", "--json"},
		{"import", "--json", "simple-accounting"},
		{"import", "prepared", "--json"},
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
	h := newHarness(t)
	for _, args := range [][]string{
		{"--json", "--help"}, {"help", "--json"}, {"--json", "help"}, {"version", "--json", "-h"},
		{"categories", "--json", "-h"}, {"list", "-h", "--json"},
	} {
		code, out, errOut := h.run(args...)
		env := mustEnvelope(t, code, out, errOut)
		var data struct {
			Help string `json:"help"`
		}
		if err := json.Unmarshal(env.Data, &data); err != nil || code != 0 || data.Help == "" {
			t.Errorf("run(%v) = %d %s", args, code, out)
		}
	}
}

func TestCommandsWithoutJSONSupportRejectBeforeAnySideEffect(t *testing.T) {
	h := newHarness(t)
	code, out, errOut := h.runWith(context.Background(), func(c *cli, _ context.Context, args []string) error {
		if err := c.parseWithEnv(c.newFlagSet("kuramai demo"), args); err != nil {
			return err
		}
		t.Error("未宣告支援 --json 的指令不得執行")
		return nil
	}, "--env", "test", "--json")
	if env := mustEnvelope(t, code, out, errOut); env.Error == nil || env.Error.Code != cliproto.CodeUsage {
		t.Errorf("= %d %s", code, out)
	}
}

func TestTextErrorsStayOnStderr(t *testing.T) {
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
	type request struct {
		Name string   `json:"name"`
		Tags []string `json:"tags"`
	}
	const body = `{"name":"第一行\n第二行","tags":["a","b"]}`
	path := writeTempFile(t, "req.json", []byte(body))
	bomPath := writeTempFile(t, "bom.json", append(bytes.Clone(utf8BOM), body...))
	missing := path + ".missing"
	cases := []struct {
		name  string
		stdin string
		args  []string
		used  bool
		code  int
	}{
		{"檔案", "", []string{"--input", path}, true, 0},
		{"UTF-8 BOM", "", []string{"--input", bomPath}, true, 0},
		{"標準輸入", body, []string{"--input", "-"}, true, 0},
		{"沒有 --input", body, []string{"--name", "x"}, false, 0},
		{"與欄位旗標併用", body, []string{"--input", "-", "--name", "x"}, false, 2},
		{"與空字串欄位旗標併用", body, []string{"--input", "-", "--name="}, false, 2},
		{"空路徑", body, []string{"--input="}, false, 2},
		{"找不到檔案", "", []string{"--input", missing}, false, 2},
		{"標準輸入空白", "", []string{"--input", "-"}, false, 2},
		{"不是 JSON", "name", []string{"--input", "-"}, false, 2},
		{"未知欄位", `{"nmae":"x"}`, []string{"--input", "-"}, false, 2},
		{"多個 JSON", body + body, []string{"--input", "-"}, false, 2},
		{"不是物件", "null", []string{"--input", "-"}, false, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.stdin = strings.NewReader(tc.stdin)
			var got request
			var used bool
			code, out, errOut := h.runWith(context.Background(), func(c *cli, _ context.Context, args []string) error {
				c.enableJSON()
				fs := c.newFlagSet("kuramai demo")
				fs.String("name", "", "")
				in := c.addInputFlag(fs, "name")
				err := c.parseWithEnv(fs, args)
				if err == nil {
					used, err = in.read(&got)
				}
				c.emit(result{data: struct{}{}})
				return err
			}, append([]string{"--env", "test", "--json"}, tc.args...)...)
			mustEnvelope(t, code, out, errOut)
			if code != tc.code || used != tc.used {
				t.Fatalf("code=%d used=%t，要 %d %t：%s", code, used, tc.code, tc.used, out)
			}
			if tc.used && (got.Name != "第一行\n第二行" || len(got.Tags) != 2) {
				t.Errorf("讀到 %+v", got)
			}
		})
	}
}
