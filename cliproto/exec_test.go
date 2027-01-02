package cliproto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

const builtVersion = "9.8.7-e2e"

var (
	builtBinDir        string
	plainBuildOnce     sync.Once
	plainBuildPath     string
	plainBuildErr      error
	credStoreBuildOnce sync.Once
	credStoreBuildPath string
	credStoreBuildErr  error
	sourceCheckOnce    sync.Once
	sourceCheckErr     error
)

func executableTempBase() string {
	if dir := os.Getenv("GOTMPDIR"); dir != "" {
		return dir
	}
	return ""
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp(executableTempBase(), "kuramai-cliproto-bin-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	builtBinDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func invalidateTestCacheWhenCLISourcesChange(t *testing.T) {
	t.Helper()
	sourceCheckOnce.Do(func() {
		for _, dir := range []string{"cmd/kuramai", "ledger", "ledger/view", "rates", "rules", "sync", "reconcile", "internal/dpapi"} {
			paths, err := filepath.Glob(filepath.Join("..", dir, "*.go"))
			if err != nil || len(paths) == 0 {
				sourceCheckErr = fmt.Errorf("找不到 %s 的原始檔：%v", dir, err)
				return
			}
			for _, path := range paths {
				if _, err := os.Stat(path); err != nil {
					sourceCheckErr = err
					return
				}
			}
		}
	})
	if sourceCheckErr != nil {
		t.Fatal(sourceCheckErr)
	}
}

func compileKuramai(outPath, overlayPath string) error {
	args := []string{"build", "-ldflags", "-X main.version=" + builtVersion}
	if overlayPath != "" {
		args = append(args, "-overlay="+overlayPath)
	}
	args = append(args, "-o", outPath, "../cmd/kuramai")
	out, err := exec.Command("go", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("go build：%w\n%s", err, out)
	}
	return nil
}

func kuramaiExeName(stem string) string {
	if runtime.GOOS == "windows" {
		return stem + ".exe"
	}
	return stem
}

func buildKuramai(t *testing.T) ExecRunner {
	t.Helper()
	invalidateTestCacheWhenCLISourcesChange(t)
	plainBuildOnce.Do(func() {
		plainBuildPath = filepath.Join(builtBinDir, kuramaiExeName("kuramai-plain"))
		plainBuildErr = compileKuramai(plainBuildPath, "")
	})
	if plainBuildErr != nil {
		t.Fatal(plainBuildErr)
	}
	return ExecRunner{Path: plainBuildPath}
}

func writeOverlayFile(dir string, replacements map[string]string) (string, error) {
	overlaid := map[string]string{}
	add := func(original, replacement string) error {
		from, err := filepath.Abs(original)
		if err != nil {
			return err
		}
		to, err := filepath.Abs(replacement)
		if err != nil {
			return err
		}
		if _, err := os.Stat(to); err != nil {
			return err
		}
		overlaid[from] = to
		return nil
	}
	if runtime.GOOS != "windows" {
		if err := add("../cmd/kuramai/creds_default.go", "testdata/plain_creds.go"); err != nil {
			return "", err
		}
	}
	for original, replacement := range replacements {
		if err := add(original, replacement); err != nil {
			return "", err
		}
	}
	if len(overlaid) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(map[string]map[string]string{"Replace": overlaid})
	if err != nil {
		return "", err
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlay, raw, 0o600); err != nil {
		return "", err
	}
	return overlay, nil
}

func buildKuramaiWithCredStore(t *testing.T, replacements map[string]string) ExecRunner {
	t.Helper()
	invalidateTestCacheWhenCLISourcesChange(t)
	if len(replacements) == 0 {
		if runtime.GOOS == "windows" {
			return buildKuramai(t)
		}
		credStoreBuildOnce.Do(func() {
			overlay, err := writeOverlayFile(builtBinDir, nil)
			if err != nil {
				credStoreBuildErr = err
				return
			}
			credStoreBuildPath = filepath.Join(builtBinDir, kuramaiExeName("kuramai-cred"))
			credStoreBuildErr = compileKuramai(credStoreBuildPath, overlay)
		})
		if credStoreBuildErr != nil {
			t.Fatal(credStoreBuildErr)
		}
		return ExecRunner{Path: credStoreBuildPath}
	}
	dir, err := os.MkdirTemp(builtBinDir, "overlay-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	overlay, err := writeOverlayFile(dir, replacements)
	if err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, kuramaiExeName("kuramai"))
	if err := compileKuramai(outPath, overlay); err != nil {
		t.Fatal(err)
	}
	return ExecRunner{Path: outPath}
}

type scopedRunner struct {
	path string
	base string
}

func newScopedRunner(base ExecRunner) *scopedRunner {
	return &scopedRunner{path: base.Path}
}

func (r *scopedRunner) useDataDir(t *testing.T) string {
	t.Helper()
	r.base = t.TempDir()
	dir := filepath.Join(r.base, "kuramai")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (r *scopedRunner) Run(ctx context.Context, req Request) (Response, error) {
	return ExecRunner{Path: r.path, Env: []string{"LOCALAPPDATA=" + r.base}}.Run(ctx, req)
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
	t.Parallel()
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
			defer func() { _ = stdin.Close() }()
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
	t.Parallel()
	missing := ExecRunner{Path: filepath.Join(t.TempDir(), "kuramai")}
	if _, err := stubClient(t, missing).Version(context.Background()); !errors.Is(err, os.ErrNotExist) && !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("得到 %v，要 os.ErrNotExist 或 exec.ErrNotFound", err)
	}
}
