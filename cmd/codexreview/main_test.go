package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	stubBaseSHA = "1111111111111111111111111111111111111111"
	stubHeadSHA = "2222222222222222222222222222222222222222"
)

type gitStub struct {
	diff        string
	commits     string
	files       map[string]string
	seenGitArgs *[][]string
	onCodex     func(ctx context.Context, dir, name string, args []string, stdin io.Reader, cmdOut, cmdErr io.Writer) error
}

func (g gitStub) run(ctx context.Context, dir, name string, args []string, stdin io.Reader, cmdOut, cmdErr io.Writer) error {
	if name == "git" {
		if g.seenGitArgs != nil {
			*g.seenGitArgs = append(*g.seenGitArgs, slices.Clone(args))
		}
		switch args[0] {
		case "rev-parse":
			if strings.HasPrefix(args[len(args)-1], "main") {
				_, _ = io.WriteString(cmdOut, stubBaseSHA+"\n")
			} else {
				_, _ = io.WriteString(cmdOut, stubHeadSHA+"\n")
			}
		case "diff":
			_, _ = io.WriteString(cmdOut, g.diff)
		case "log":
			_, _ = io.WriteString(cmdOut, g.commits)
		case "cat-file":
			if len(args) < 3 || args[1] != "blob" {
				return fmt.Errorf("unexpected cat-file args %v", args)
			}
			text, ok := g.files[args[2]]
			if !ok {
				_, _ = io.WriteString(cmdErr, "missing "+args[2])
				return errors.New("exit status 128")
			}
			_, _ = io.WriteString(cmdOut, text)
		}
		return nil
	}
	if g.onCodex == nil {
		return fmt.Errorf("unexpected command %q", name)
	}
	return g.onCodex(ctx, dir, name, args, stdin, cmdOut, cmdErr)
}

func newTestDeps(t *testing.T, stdin string, stub gitStub) (envDeps, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if stub.diff == "" {
		stub.diff = "diff --git a/a.go b/a.go\n+func ok() {}\n"
	}
	if stub.commits == "" {
		stub.commits = "abc1234 feat: test\n"
	}
	return envDeps{
		workDir:  t.TempDir(),
		stdin:    strings.NewReader(stdin),
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "/usr/bin/codex", nil },
		readFile: os.ReadFile,
		runCmd:   stub.run,
	}, &stdout, &stderr
}

type blockingReader struct {
	readCalled atomic.Bool
}

func (b *blockingReader) Read([]byte) (int, error) {
	b.readCalled.Store(true)
	return 0, errors.New("stdin should not have been read")
}

func TestRunParallelJobsWithFilesIsolationAndFlags(t *testing.T) {
	var mu sync.Mutex
	var capturedArgs [][]string
	var capturedDirs []string
	var capturedPrompts []string
	var seenGit [][]string
	var started atomic.Int32
	bothStarted := make(chan struct{})

	deps, stdout, stderr := newTestDeps(t, "", gitStub{
		files: map[string]string{
			stubHeadSHA + ":CODING_STANDARDS.md": "standard rules",
		},
		seenGitArgs: &seenGit,
		onCodex: func(_ context.Context, dir, name string, args []string, stdin io.Reader, _, cmdErr io.Writer) error {
			if name != "/usr/bin/codex" {
				return fmt.Errorf("unexpected binary %q", name)
			}
			if started.Add(1) == 2 {
				close(bothStarted)
			}
			select {
			case <-bothStarted:
			case <-time.After(2 * time.Second):
				return errors.New("expected parallel job execution")
			}
			raw, err := io.ReadAll(stdin)
			if err != nil {
				return err
			}
			outPath := args[slices.Index(args, "-o")+1]
			if !filepath.IsAbs(outPath) {
				return fmt.Errorf("expected absolute -o path, got %q", outPath)
			}
			_, _ = io.WriteString(cmdErr, "stderr noise\n")
			body := "LGTM spec"
			if strings.Contains(outPath, "standards") {
				body = "LGTM standards"
			}
			if err := os.WriteFile(outPath, []byte(body+"\n"), 0o644); err != nil {
				return err
			}
			mu.Lock()
			capturedArgs = append(capturedArgs, slices.Clone(args))
			capturedDirs = append(capturedDirs, dir)
			capturedPrompts = append(capturedPrompts, string(raw))
			mu.Unlock()
			return nil
		},
	})

	stdPrompt := filepath.Join(deps.workDir, "std.md")
	specPrompt := filepath.Join(deps.workDir, "spec.md")
	if err := os.WriteFile(stdPrompt, []byte("Check standards."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specPrompt, []byte("Check spec."), 0o644); err != nil {
		t.Fatal(err)
	}

	code := run(context.Background(), []string{
		"-base", "main",
		"-head", "feature/x",
		"-file", "./CODING_STANDARDS.md",
		"-job", "Standards=" + stdPrompt,
		"-job", "Spec=" + specPrompt,
		"-out-dir", deps.workDir,
	}, deps)
	if code != 0 {
		t.Fatalf("exit %d, stderr=%s", code, stderr.String())
	}
	if len(capturedArgs) != 2 {
		t.Fatalf("codex calls = %d, want 2", len(capturedArgs))
	}
	for _, a := range capturedArgs {
		for _, want := range []string{"exec", "-m", defaultModel, "--effort", "high", "approval_policy=never", "-s", "read-only", "--ephemeral", "--skip-git-repo-check", "--color", "never", "-o", "-"} {
			if !slices.Contains(a, want) {
				t.Errorf("missing %q in %v", want, a)
			}
		}
		effortIdx := slices.Index(a, "--effort")
		if effortIdx < 0 || effortIdx+1 >= len(a) || a[effortIdx+1] != "high" {
			t.Errorf("expected --effort high in %v", a)
		}
		if strings.Contains(strings.Join(a, " "), "model_reasoning_effort=") {
			t.Errorf("unexpected deprecated model_reasoning_effort flag in %v", a)
		}
	}
	for _, dir := range capturedDirs {
		if dir == deps.workDir {
			t.Errorf("codex ran in repo workDir %q instead of isolated empty dir", dir)
		}
	}
	out := stdout.String()
	if !strings.Contains(out, "## Standards\n\nLGTM standards") || !strings.Contains(out, "## Spec\n\nLGTM spec") {
		t.Errorf("unexpected stdout:\n%s", out)
	}
	if strings.Contains(out, "stderr noise") {
		t.Errorf("stderr leaked into stdout")
	}
	joined := strings.Join(capturedPrompts, "\n")
	for _, want := range []string{"Check standards.", "Check spec.", "standard rules", "+func ok() {}", "<review-context-"} {
		if !strings.Contains(joined, want) {
			t.Errorf("prompts missing %q", want)
		}
	}
	for _, g := range seenGit {
		switch g[0] {
		case "rev-parse":
			continue
		case "diff":
			if !slices.Contains(g, "--no-ext-diff") || !slices.Contains(g, "--no-color") {
				t.Errorf("git diff missing --no-ext-diff/--no-color: %v", g)
			}
		case "log":
			if !slices.Contains(g, "--no-color") {
				t.Errorf("git log missing --no-color: %v", g)
			}
		}
		if strings.Contains(strings.Join(g, " "), "feature/x") {
			t.Errorf("expected pinned SHA instead of mutable ref in %v", g)
		}
	}
	if got, err := os.ReadFile(specPrompt); err != nil || string(got) != "Check spec." {
		t.Errorf("input spec.md was modified or removed: err=%v got=%q", err, string(got))
	}
}

func TestRunSingleStdinJob(t *testing.T) {
	deps, stdout, stderr := newTestDeps(t, "Review this diff.", gitStub{
		onCodex: func(_ context.Context, _, _ string, args []string, stdin io.Reader, _, _ io.Writer) error {
			raw, _ := io.ReadAll(stdin)
			if !strings.HasPrefix(string(raw), "Review this diff.") {
				return errors.New("missing stdin prompt")
			}
			outPath := args[slices.Index(args, "-o")+1]
			return os.WriteFile(outPath, []byte("LGTM\n"), 0o644)
		},
	})

	if code := run(context.Background(), []string{"-base", "main"}, deps); code != 0 {
		t.Fatalf("exit %d, stderr=%s", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "LGTM" {
		t.Errorf("stdout = %q, want LGTM", stdout.String())
	}
}

func TestRunErrorsFailFastBeforeReadingStdinAndReportJobNames(t *testing.T) {
	br := &blockingReader{}
	depsNoCodex, _, _ := newTestDeps(t, "", gitStub{})
	depsNoCodex.stdin = br
	depsNoCodex.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	if code := run(context.Background(), []string{"-base", "main"}, depsNoCodex); code != exitCodexMiss {
		t.Errorf("missing codex exit = %d, want %d", code, exitCodexMiss)
	}
	if br.readCalled.Load() {
		t.Errorf("stdin was read even though codex was missing")
	}

	br2 := &blockingReader{}
	depsNoDiff, _, _ := newTestDeps(t, "", gitStub{diff: "  \n"})
	depsNoDiff.stdin = br2
	if code := run(context.Background(), []string{"-base", "main"}, depsNoDiff); code != 1 {
		t.Errorf("empty diff exit = %d, want 1", code)
	}
	if br2.readCalled.Load() {
		t.Errorf("stdin was read even though diff was empty")
	}

	depsPos, _, stderrPos := newTestDeps(t, "prompt", gitStub{})
	if code := run(context.Background(), []string{"main"}, depsPos); code != 1 {
		t.Errorf("positional arg exit = %d, want 1", code)
	}
	if !strings.Contains(stderrPos.String(), "不接受位置參數") {
		t.Errorf("unexpected positional stderr: %s", stderrPos.String())
	}

	depsBadFile, _, stderrBadFile := newTestDeps(t, "prompt", gitStub{})
	if code := run(context.Background(), []string{"-base", "main", "-file", "../secret.txt"}, depsBadFile); code != 1 {
		t.Errorf("parent traversal -file exit = %d, want 1", code)
	}
	if !strings.Contains(stderrBadFile.String(), "無效的 repo 檔案路徑") {
		t.Errorf("unexpected bad file stderr: %s", stderrBadFile.String())
	}

	depsEmptyJobName, _, stderrEmptyName := newTestDeps(t, "", gitStub{})
	if code := run(context.Background(), []string{"-base", "main", "-job", "=prompt.md"}, depsEmptyJobName); code != 1 {
		t.Errorf("empty job name exit = %d, want 1", code)
	}
	if !strings.Contains(stderrEmptyName.String(), "等號前不可為空") {
		t.Errorf("unexpected empty job name stderr: %s", stderrEmptyName.String())
	}

	depsTimeout, _, stderrTO := newTestDeps(t, "", gitStub{
		onCodex: func(ctx context.Context, _, _ string, _ []string, _ io.Reader, _, _ io.Writer) error {
			<-ctx.Done()
			return ctx.Err()
		},
	})
	p := filepath.Join(depsTimeout.workDir, "spec.md")
	if err := os.WriteFile(p, []byte("Check spec."), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"-base", "main", "-job", "Spec=" + p, "-timeout", (25 * time.Millisecond).String()}, depsTimeout); code != 1 {
		t.Errorf("timeout exit = %d, want 1", code)
	}
	if !strings.Contains(stderrTO.String(), "Spec 審查逾時") || !strings.Contains(stderrTO.String(), "輸出與日誌保留於：") {
		t.Errorf("expected job name and runDir in timeout stderr, got: %s", stderrTO.String())
	}
}
