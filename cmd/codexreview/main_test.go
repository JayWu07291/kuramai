package main

import (
	"bytes"
	"context"
	"errors"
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

func writeMinimalStandards(t *testing.T, dir string) {
	t.Helper()
	for _, f := range []string{"CODING_STANDARDS.md", "GLOSSARY.md", "AGENTS.md"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("content of "+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExtractIssueNumbersDedupesAndPreservesOrder(t *testing.T) {
	body := "Part of #488\nCloses #499, #500\nRefs #499 and foo#999 and #0 and #501.\n(#488)"
	got := extractIssueNumbers(body)
	want := []int{488, 499, 500, 501}
	if !slices.Equal(got, want) {
		t.Fatalf("extractIssueNumbers = %v, want %v", got, want)
	}
}

func TestRunExecutesStandardsAndSpecInParallelWithExpectedCodexFlags(t *testing.T) {
	dir := t.TempDir()
	writeMinimalStandards(t, dir)
	specPath := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(specPath, []byte("Requirement: keep screen pure."), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")

	var mu sync.Mutex
	var capturedArgs [][]string
	var capturedPrompts []string
	var started atomic.Int32
	bothStarted := make(chan struct{})

	var stdout, stderr bytes.Buffer
	deps := envDeps{
		workDir: dir,
		stdout:  &stdout,
		stderr:  &stderr,
		lookPath: func(name string) (string, error) {
			if name != "codex" {
				t.Errorf("unexpected LookPath %q", name)
			}
			return "/usr/bin/codex", nil
		},
		readFile: os.ReadFile,
		runCmd: func(ctx context.Context, _ string, name string, args []string, stdin io.Reader, cmdOut, cmdErr io.Writer) error {
			if name == "git" {
				switch args[0] {
				case "rev-parse":
					_, _ = io.WriteString(cmdOut, "abc1234\n")
				case "diff":
					_, _ = io.WriteString(cmdOut, "diff --git a/a.go b/a.go\n+func ok() {}\n")
				case "log":
					if slices.Contains(args, "--oneline") {
						_, _ = io.WriteString(cmdOut, "abc1234 feat: test (#488)\n")
					} else {
						_, _ = io.WriteString(cmdOut, "feat: test (#488)\n")
					}
				}
				return nil
			}
			if name != "/usr/bin/codex" {
				t.Fatalf("unexpected command %q", name)
			}
			if started.Add(1) == 2 {
				close(bothStarted)
			}
			select {
			case <-bothStarted:
			case <-time.After(2 * time.Second):
				return errors.New("expected both codex axes to run concurrently")
			}
			promptBytes, err := io.ReadAll(stdin)
			if err != nil {
				return err
			}
			outIdx := slices.Index(args, "-o")
			if outIdx < 0 || outIdx+1 >= len(args) {
				t.Fatalf("missing -o flag in %v", args)
			}
			outPath := args[outIdx+1]
			_, _ = io.WriteString(cmdErr, "stderr noise\n")
			label := "LGTM (spec)"
			if strings.HasSuffix(outPath, "standards.md") {
				label = "LGTM (standards)"
			}
			if err := os.WriteFile(outPath, []byte(label+"\n"), 0o644); err != nil {
				return err
			}
			mu.Lock()
			capturedArgs = append(capturedArgs, slices.Clone(args))
			capturedPrompts = append(capturedPrompts, string(promptBytes))
			mu.Unlock()
			return nil
		},
	}

	code := run(context.Background(), []string{"-base", "main", "-spec", specPath, "-out-dir", outDir}, deps)
	if code != 0 {
		t.Fatalf("run exited %d, stderr=%s", code, stderr.String())
	}

	if len(capturedArgs) != 2 {
		t.Fatalf("codex called %d times, want 2", len(capturedArgs))
	}
	for _, a := range capturedArgs {
		for _, wantFlag := range []string{"exec", "-m", defaultModel, "model_reasoning_effort=medium", "approval_policy=never", "-s", "read-only", "--ephemeral", "--color", "never", "-o", "-"} {
			if !slices.Contains(a, wantFlag) {
				t.Errorf("missing %q in codex args %v", wantFlag, a)
			}
		}
	}

	gotOut := stdout.String()
	if !strings.Contains(gotOut, "## Standards\n\nLGTM (standards)") {
		t.Errorf("missing Standards section in output:\n%s", gotOut)
	}
	if !strings.Contains(gotOut, "## Spec\n\nLGTM (spec)") {
		t.Errorf("missing Spec section in output:\n%s", gotOut)
	}
	if strings.Contains(gotOut, "stderr noise") {
		t.Errorf("stderr noise leaked into stdout:\n%s", gotOut)
	}

	joinedPrompts := strings.Join(capturedPrompts, "\n---\n")
	for _, wantText := range []string{"Do NOT run shell commands", "CODING_STANDARDS.md", "GLOSSARY.md", "Baseline Code Smells", "Requirement: keep screen pure.", "+func ok() {}"} {
		if !strings.Contains(joinedPrompts, wantText) {
			t.Errorf("prompts missing %q", wantText)
		}
	}
}

func TestGhFetchRefChecksPRBeforeIssue(t *testing.T) {
	var order []string
	text, err := ghFetchRef(context.Background(), func(_ context.Context, _, name string, args []string, _ io.Reader, cmdOut, cmdErr io.Writer) error {
		if name != "gh" {
			t.Fatalf("unexpected binary %q", name)
		}
		order = append(order, args[0])
		if args[0] == "pr" {
			_, _ = io.WriteString(cmdErr, "no pull requests found")
			return errors.New("exit status 1")
		}
		_, _ = io.WriteString(cmdOut, `{"number":488,"title":"spec","state":"OPEN","body":"details","comments":[]}`)
		return nil
	}, ".", 488)
	if err != nil {
		t.Fatalf("ghFetchRef failed: %v", err)
	}
	if !slices.Equal(order, []string{"pr", "issue"}) {
		t.Errorf("gh lookup order = %v, want [pr issue]", order)
	}
	if !strings.Contains(text, "### Issue #488 (OPEN): spec") {
		t.Errorf("unexpected issue format: %s", text)
	}

	prText, err := ghFetchRef(context.Background(), func(_ context.Context, _, _ string, args []string, _ io.Reader, cmdOut, _ io.Writer) error {
		if args[0] != "pr" {
			t.Fatalf("should not fall back to %q when pr succeeds", args[0])
		}
		_, _ = io.WriteString(cmdOut, `{"number":505,"title":"pr","state":"MERGED","body":"body","comments":[]}`)
		return nil
	}, ".", 505)
	if err != nil {
		t.Fatalf("ghFetchRef PR failed: %v", err)
	}
	if !strings.Contains(prText, "### PR #505 (MERGED): pr") {
		t.Errorf("unexpected PR format: %s", prText)
	}
}

func TestRunSkipsSpecWhenNoSpecFoundOnBothAxis(t *testing.T) {
	dir := t.TempDir()
	writeMinimalStandards(t, dir)
	var stdout, stderr bytes.Buffer
	calls := 0
	deps := envDeps{
		workDir:  dir,
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		runCmd: func(ctx context.Context, _ string, name string, args []string, stdin io.Reader, cmdOut, _ io.Writer) error {
			if name == "git" {
				switch args[0] {
				case "rev-parse":
					_, _ = io.WriteString(cmdOut, "abc\n")
				case "diff":
					_, _ = io.WriteString(cmdOut, "diff --git a/x.go b/x.go\n+var x = 1\n")
				case "log":
					_, _ = io.WriteString(cmdOut, "abc chore: cleanup\n")
				}
				return nil
			}
			calls++
			outPath := args[slices.Index(args, "-o")+1]
			return os.WriteFile(outPath, []byte("LGTM"), 0o644)
		},
	}

	code := run(context.Background(), []string{"-base", "main"}, deps)
	if code != 0 {
		t.Fatalf("exit %d, stderr=%s", code, stderr.String())
	}
	if calls != 1 {
		t.Fatalf("codex calls = %d, want 1", calls)
	}
	if !strings.Contains(stdout.String(), "## Spec\n\nno spec available") {
		t.Errorf("expected no spec available note, got:\n%s", stdout.String())
	}
}

func TestRunFailsWhenSpecAxisRequestedWithoutSpecOrFetchFails(t *testing.T) {
	dir := t.TempDir()
	writeMinimalStandards(t, dir)
	makeDeps := func(commitMsg string, fetchErr error) (*bytes.Buffer, *bytes.Buffer, envDeps) {
		var stdout, stderr bytes.Buffer
		return &stdout, &stderr, envDeps{
			workDir:  dir,
			stdout:   &stdout,
			stderr:   &stderr,
			lookPath: func(string) (string, error) { return "codex", nil },
			readFile: os.ReadFile,
			fetchRef: func(_ context.Context, _ string, _ int) (string, error) {
				if fetchErr != nil {
					return "", fetchErr
				}
				return "### Issue #488: spec text", nil
			},
			runCmd: func(_ context.Context, _ string, name string, args []string, _ io.Reader, cmdOut, _ io.Writer) error {
				if name == "git" {
					switch args[0] {
					case "rev-parse":
						_, _ = io.WriteString(cmdOut, "abc\n")
					case "diff":
						_, _ = io.WriteString(cmdOut, "diff --git a/x.go b/x.go\n+var x = 1\n")
					case "log":
						_, _ = io.WriteString(cmdOut, commitMsg)
					}
					return nil
				}
				return errors.New("codex should not run on spec load failure")
			},
		}
	}

	_, stderr, deps := makeDeps("abc chore: no ref\n", nil)
	if code := run(context.Background(), []string{"-base", "main", "-axis", "spec", "-no-spec"}, deps); code != 1 {
		t.Errorf("-axis spec -no-spec exit = %d, want 1", code)
	}
	stderr.Reset()
	if code := run(context.Background(), []string{"-base", "main", "-axis", "spec"}, deps); code != 1 {
		t.Errorf("-axis spec without spec exit = %d, want 1 (stderr=%s)", code, stderr.String())
	}

	_, stderr2, deps2 := makeDeps("abc feat: work (#488)\n", errors.New("network down"))
	if code := run(context.Background(), []string{"-base", "main", "-axis", "both"}, deps2); code != 1 {
		t.Errorf("partial issue fetch failure exit = %d, want 1 (stderr=%s)", code, stderr2.String())
	}
}

func TestRunFailsWhenStandardsDocsMissingOrUnreadable(t *testing.T) {
	dir := t.TempDir()
	gitStub := func(_ context.Context, _ string, _ string, args []string, _ io.Reader, cmdOut, _ io.Writer) error {
		switch args[0] {
		case "rev-parse":
			_, _ = io.WriteString(cmdOut, "abc\n")
		case "diff":
			_, _ = io.WriteString(cmdOut, "diff --git a/a b/a\n+x\n")
		case "log":
			_, _ = io.WriteString(cmdOut, "abc chore: test\n")
		}
		return nil
	}

	var stdout, stderr bytes.Buffer
	emptyDeps := envDeps{
		workDir:  dir,
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		runCmd:   gitStub,
	}
	if code := run(context.Background(), []string{"-base", "main", "-no-spec"}, emptyDeps); code != 1 {
		t.Errorf("missing all standards docs exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "找不到任何規範檔") {
		t.Errorf("expected missing standards error, got: %s", stderr.String())
	}

	stderr.Reset()
	permDeps := envDeps{
		workDir:  dir,
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: func(p string) ([]byte, error) {
			if strings.HasSuffix(p, "CODING_STANDARDS.md") {
				return nil, os.ErrPermission
			}
			return []byte("ok"), nil
		},
		runCmd: gitStub,
	}
	if code := run(context.Background(), []string{"-base", "main", "-no-spec"}, permDeps); code != 1 {
		t.Errorf("unreadable standards doc exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "CODING_STANDARDS.md") {
		t.Errorf("expected file name in error, got: %s", stderr.String())
	}
}

func TestRunAutoFetchesIssueFromCommitMessage(t *testing.T) {
	dir := t.TempDir()
	writeMinimalStandards(t, dir)
	var stdout, stderr bytes.Buffer
	var fetched []int
	deps := envDeps{
		workDir:  dir,
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		fetchRef: func(_ context.Context, _ string, n int) (string, error) {
			fetched = append(fetched, n)
			return "### Issue #488: spec text", nil
		},
		runCmd: func(ctx context.Context, _ string, name string, args []string, stdin io.Reader, cmdOut, _ io.Writer) error {
			if name == "git" {
				switch args[0] {
				case "rev-parse":
					_, _ = io.WriteString(cmdOut, "abc\n")
				case "diff":
					_, _ = io.WriteString(cmdOut, "diff --git a/x.go b/x.go\n+var x = 1\n")
				case "log":
					_, _ = io.WriteString(cmdOut, "abc feat: work (#488)\n")
				}
				return nil
			}
			raw, _ := io.ReadAll(stdin)
			if !strings.Contains(string(raw), "### Issue #488: spec text") {
				t.Errorf("spec prompt did not embed fetched issue")
			}
			outPath := args[slices.Index(args, "-o")+1]
			return os.WriteFile(outPath, []byte("LGTM"), 0o644)
		},
	}

	code := run(context.Background(), []string{"-base", "main", "-axis", "spec"}, deps)
	if code != 0 {
		t.Fatalf("exit %d, stderr=%s", code, stderr.String())
	}
	if !slices.Equal(fetched, []int{488}) {
		t.Errorf("fetched = %v, want [488]", fetched)
	}
}

func TestRunFailsFastOnEmptyDiffAndMissingCodex(t *testing.T) {
	dir := t.TempDir()
	writeMinimalStandards(t, dir)
	var stdout, stderr bytes.Buffer
	baseDeps := func(diff string, lookErr error) envDeps {
		return envDeps{
			workDir:  dir,
			stdout:   &stdout,
			stderr:   &stderr,
			lookPath: func(string) (string, error) { return "", lookErr },
			readFile: os.ReadFile,
			runCmd: func(_ context.Context, _ string, _ string, args []string, _ io.Reader, cmdOut, _ io.Writer) error {
				switch args[0] {
				case "rev-parse":
					_, _ = io.WriteString(cmdOut, "abc\n")
				case "diff":
					_, _ = io.WriteString(cmdOut, diff)
				case "log":
					_, _ = io.WriteString(cmdOut, "abc chore: test\n")
				}
				return nil
			},
		}
	}

	if code := run(context.Background(), []string{"-base", "main"}, baseDeps("", nil)); code != 1 {
		t.Errorf("empty diff exit = %d, want 1", code)
	}
	stderr.Reset()
	if code := run(context.Background(), []string{"-base", "main", "-no-spec"}, baseDeps("diff --git a/a b/a\n+x\n", errors.New("not found"))); code != exitCodexMiss {
		t.Errorf("missing codex exit = %d, want %d (stderr=%s)", code, exitCodexMiss, stderr.String())
	}
}

func TestRunDryRunAndTimeout(t *testing.T) {
	dir := t.TempDir()
	writeMinimalStandards(t, dir)
	outDir := filepath.Join(dir, "dry")
	var stdout, stderr bytes.Buffer
	gitOnly := func(ctx context.Context, _ string, name string, args []string, _ io.Reader, cmdOut, _ io.Writer) error {
		if name == "git" {
			switch args[0] {
			case "rev-parse":
				_, _ = io.WriteString(cmdOut, "abc\n")
			case "diff":
				_, _ = io.WriteString(cmdOut, "diff --git a/a b/a\n+x\n")
			case "log":
				_, _ = io.WriteString(cmdOut, "abc chore: test\n")
			}
			return nil
		}
		<-ctx.Done()
		return ctx.Err()
	}

	deps := envDeps{
		workDir:  dir,
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		runCmd:   gitOnly,
	}

	if code := run(context.Background(), []string{"-base", "main", "-no-spec", "-dry-run", "-out-dir", outDir}, deps); code != 0 {
		t.Fatalf("dry-run exit = %d, stderr=%s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(outDir, "standards-prompt.md")); err != nil {
		t.Fatalf("expected standards-prompt.md: %v", err)
	}

	stderr.Reset()
	if code := run(context.Background(), []string{"-base", "main", "-no-spec", "-timeout", (25 * time.Millisecond).String()}, deps); code != 1 {
		t.Fatalf("timeout exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "審查逾時") {
		t.Errorf("expected timeout message in stderr, got: %s", stderr.String())
	}
}
