package cliproto

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const builtVersion = "9.8.7-e2e"

func invalidateTestCacheWhenCLISourcesChange(t *testing.T) {
	t.Helper()
	for _, dir := range []string{"cmd/kuramai", "ledger", "ledger/view", "rates", "rules", "sync", "reconcile", "internal/dpapi"} {
		paths, err := filepath.Glob(filepath.Join("..", dir, "*.go"))
		if err != nil || len(paths) == 0 {
			t.Fatalf("找不到 %s 的原始檔：%v", dir, err)
		}
		for _, path := range paths {
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func buildKuramai(t *testing.T) ExecRunner {
	t.Helper()
	invalidateTestCacheWhenCLISourcesChange(t)
	path := filepath.Join(t.TempDir(), "kuramai")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	out, err := exec.Command("go", "build", "-ldflags", "-X main.version="+builtVersion, "-o", path, "../cmd/kuramai").CombinedOutput()
	if err != nil {
		t.Fatalf("go build：%v\n%s", err, out)
	}
	return ExecRunner{Path: path}
}

func buildKuramaiWithCredStore(t *testing.T, replacements map[string]string) ExecRunner {
	t.Helper()
	overlaid := map[string]string{}
	add := func(original, replacement string) {
		from, err := filepath.Abs(original)
		if err != nil {
			t.Fatal(err)
		}
		to, err := filepath.Abs(replacement)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(to); err != nil {
			t.Fatal(err)
		}
		overlaid[from] = to
	}
	if runtime.GOOS != "windows" {
		add("../cmd/kuramai/creds_default.go", "testdata/plain_creds.go")
	}
	for original, replacement := range replacements {
		add(original, replacement)
	}
	raw, err := json.Marshal(map[string]map[string]string{"Replace": overlaid})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(overlay, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", strings.TrimSpace(os.Getenv("GOFLAGS")+" '-overlay="+overlay+"'"))
	return buildKuramai(t)
}

func useDataDir(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	dir := filepath.Join(base, "kuramai")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestClientDrivesTheCompiledExecutable(t *testing.T) {
	runner := buildKuramai(t)
	ctx := context.Background()
	client := stubClient(t, runner)

	t.Run("version", func(t *testing.T) {
		res, err := client.Version(ctx)
		if err != nil || res.Outcome != OutcomeOK || res.Data.Version != builtVersion {
			t.Errorf("Version() = %+v（%v）", res, err)
		}
	})

	t.Run("用法錯誤", func(t *testing.T) {
		resp, err := runner.Run(ctx, Request{Args: []string{"version", "--no-such-flag", "--json"}})
		if err != nil || resp.ExitCode != 2 || len(resp.Stderr) != 0 {
			t.Errorf("Run() = exit %d stderr %q（%v）", resp.ExitCode, resp.Stderr, err)
		}
		_, err = call[VersionResult](ctx, client, invocation{args: []string{"version", "--no-such-flag"}})
		var cmdErr *Error
		if !errors.As(err, &cmdErr) || cmdErr.Category != CategoryUsage || cmdErr.Code != CodeUsage {
			t.Errorf("Client 得到 %v，要 USAGE_ERROR", err)
		}
	})

	t.Run("文字輸出不是協定", func(t *testing.T) {
		textMode := RunnerFunc(func(ctx context.Context, _ Request) (Response, error) {
			return runner.Run(ctx, Request{Args: []string{"version"}})
		})
		if _, err := stubClient(t, textMode).Version(ctx); !errors.Is(err, ErrInvalidOutput) {
			t.Errorf("得到 %v，要 ErrInvalidOutput", err)
		}
	})

	t.Run("執行前已取消", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := client.Version(canceled); !errors.Is(err, context.Canceled) {
			t.Errorf("得到 %v，要 context.Canceled", err)
		}
	})

	t.Run("執行中取消", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("這個情境用 /dev/stdin 讓子程序停在讀取")
		}
		csv := filepath.Join(t.TempDir(), "empty.csv")
		if err := os.WriteFile(csv, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		stdin, feed := io.Pipe()
		t.Cleanup(func() { _ = feed.Close() })
		blocking := RunnerFunc(func(ctx context.Context, _ Request) (Response, error) {
			return runner.Run(ctx, Request{
				Args:  []string{"import", "simple-accounting", "--env", "test", "--preview", "--file", csv, "--map", "/dev/stdin"},
				Stdin: stdin,
			})
		})
		running, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := stubClient(t, blocking).Version(running)
			done <- err
		}()
		if _, err := feed.Write([]byte("{")); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			t.Fatalf("取消前子程序就結束了：%v", err)
		case <-time.After(200 * time.Millisecond):
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("得到 %v，要 context.Canceled", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("取消後子程序沒有結束")
		}
	})
}

func TestExecRunnerReportsAMissingExecutable(t *testing.T) {
	missing := ExecRunner{Path: filepath.Join(t.TempDir(), "kuramai")}
	if _, err := stubClient(t, missing).Version(context.Background()); !errors.Is(err, os.ErrNotExist) && !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("得到 %v，要 os.ErrNotExist 或 exec.ErrNotFound", err)
	}
}
