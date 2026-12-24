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

type gitStub struct {
	diff        string
	changedPath []string
	commits     string
	docsByRef   map[string]string
	onOther     func(ctx context.Context, name string, args []string, stdin io.Reader, cmdOut, cmdErr io.Writer) error
}

func defaultDocsForRef(ref string) map[string]string {
	m := make(map[string]string, len(standardsFiles))
	for _, f := range standardsFiles {
		m[ref+":"+f] = "content of " + ref + ":" + f
	}
	return m
}

func (g gitStub) run(ctx context.Context, _ string, name string, args []string, stdin io.Reader, cmdOut, cmdErr io.Writer) error {
	if name == "git" {
		switch args[0] {
		case "rev-parse":
			_, _ = io.WriteString(cmdOut, "abc1234\n")
		case "diff":
			if slices.Contains(args, "--name-only") {
				for _, p := range g.changedPath {
					_, _ = io.WriteString(cmdOut, p+"\x00")
				}
				return nil
			}
			_, _ = io.WriteString(cmdOut, g.diff)
		case "log":
			_, _ = io.WriteString(cmdOut, g.commits)
		case "show":
			docs := g.docsByRef
			if docs == nil {
				docs = defaultDocsForRef("HEAD")
			}
			text, ok := docs[args[1]]
			if !ok {
				_, _ = io.WriteString(cmdErr, "path not in tree: "+args[1])
				return errors.New("exit status 128")
			}
			_, _ = io.WriteString(cmdOut, text)
		}
		return nil
	}
	if g.onOther == nil {
		return errors.New("unexpected non-git command: " + name)
	}
	return g.onOther(ctx, name, args, stdin, cmdOut, cmdErr)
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
		runCmd: gitStub{
			diff:        "diff --git app/ios/home.go app/ios/home.go\n+func ok() {}\n",
			changedPath: []string{"app/ios/home.go"},
			commits:     "abc1234 feat: test (#488)\n",
			onOther: func(_ context.Context, name string, args []string, stdin io.Reader, _, cmdErr io.Writer) error {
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
		}.run,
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

	var specPrompt string
	for _, p := range capturedPrompts {
		if strings.Contains(p, "You are the **Spec**") {
			specPrompt = p
		}
	}
	if !strings.Contains(specPrompt, "content of HEAD:DESIGN.md") {
		t.Errorf("spec prompt missing DESIGN.md when --name-only includes app/ios")
	}

	joinedPrompts := strings.Join(capturedPrompts, "\n---\n")
	for _, wantText := range []string{"Do NOT run shell commands", "HEAD:CODING_STANDARDS.md", "HEAD:GLOSSARY.md", "HEAD:DESIGN.md", "Baseline Code Smells", "Requirement: keep screen pure.", "+func ok() {}"} {
		if !strings.Contains(joinedPrompts, wantText) {
			t.Errorf("prompts missing %q", wantText)
		}
	}
}

func TestRunReadsStandardsFromTargetHeadRefNotWorktree(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "DESIGN.md"), []byte("WORKTREE_OLD_DESIGN"), 0o644); err != nil {
		t.Fatal(err)
	}
	targetDocs := defaultDocsForRef("feature/ui")
	targetDocs["feature/ui:DESIGN.md"] = "TARGET_REF_DESIGN"

	var gotPrompt string
	var stdout, stderr bytes.Buffer
	deps := envDeps{
		workDir:  dir,
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		runCmd: gitStub{
			diff:        "diff --git a/app/ios/x.go b/app/ios/x.go\n+x\n",
			changedPath: []string{"app/ios/x.go"},
			commits:     "abc feat: ui\n",
			docsByRef:   targetDocs,
			onOther: func(_ context.Context, _ string, args []string, stdin io.Reader, _, _ io.Writer) error {
				raw, _ := io.ReadAll(stdin)
				gotPrompt = string(raw)
				outPath := args[slices.Index(args, "-o")+1]
				return os.WriteFile(outPath, []byte("LGTM"), 0o644)
			},
		}.run,
	}

	code := run(context.Background(), []string{"-base", "main", "-head", "feature/ui", "-no-spec"}, deps)
	if code != 0 {
		t.Fatalf("exit %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(gotPrompt, "TARGET_REF_DESIGN") || strings.Contains(gotPrompt, "WORKTREE_OLD_DESIGN") {
		t.Errorf("expected target ref DESIGN.md, not worktree copy")
	}
}

func TestRunPreservesSpecFileInOutDirAndIsolatesStaleFiles(t *testing.T) {
	dir := t.TempDir()
	specPath := filepath.Join(dir, "spec.md")
	wantSpec := "Important original spec content"
	if err := os.WriteFile(specPath, []byte(wantSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "standards.md"), []byte("STALE LGTM\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	deps := envDeps{
		workDir:  dir,
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		runCmd: gitStub{
			diff:        "diff --git a/x.go b/x.go\n+var x = 1\n",
			changedPath: []string{"x.go"},
			commits:     "abc chore: test\n",
			onOther: func(_ context.Context, _ string, _ []string, _ io.Reader, _, _ io.Writer) error {
				return nil
			},
		}.run,
	}

	code := run(context.Background(), []string{"-base", "main", "-spec", specPath, "-out-dir", dir}, deps)
	if code != 1 {
		t.Fatalf("expected failure when codex writes no output, got exit %d (stdout=%s)", code, stdout.String())
	}
	if strings.Contains(stdout.String(), "STALE LGTM") {
		t.Errorf("stale output leaked into stdout: %s", stdout.String())
	}
	gotSpec, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("spec.md was deleted or unreadable: %v", err)
	}
	if string(gotSpec) != wantSpec {
		t.Errorf("spec.md was modified: got %q, want %q", string(gotSpec), wantSpec)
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

func TestRunRejectsPositionalArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	deps := envDeps{
		workDir:  t.TempDir(),
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
	}
	if code := run(context.Background(), []string{"main", "-no-spec"}, deps); code != 1 {
		t.Errorf("positional args exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "不接受位置參數") {
		t.Errorf("expected positional args error, got: %s", stderr.String())
	}
}

func TestRunSkipsSpecWhenNoSpecFoundOnBothAxis(t *testing.T) {
	var stdout, stderr bytes.Buffer
	calls := 0
	deps := envDeps{
		workDir:  t.TempDir(),
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		runCmd: gitStub{
			diff:        "diff --git a/x.go b/x.go\n+var x = 1\n",
			changedPath: []string{"x.go"},
			commits:     "abc chore: cleanup\n",
			onOther: func(_ context.Context, _ string, args []string, _ io.Reader, _, _ io.Writer) error {
				calls++
				outPath := args[slices.Index(args, "-o")+1]
				return os.WriteFile(outPath, []byte("LGTM"), 0o644)
			},
		}.run,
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
	makeDeps := func(commitMsg string, fetchErr error) (*bytes.Buffer, envDeps) {
		var stdout, stderr bytes.Buffer
		return &stderr, envDeps{
			workDir:  t.TempDir(),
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
			runCmd: gitStub{
				diff:        "diff --git a/x.go b/x.go\n+var x = 1\n",
				changedPath: []string{"x.go"},
				commits:     commitMsg,
			}.run,
		}
	}

	stderr, deps := makeDeps("abc chore: no ref\n", nil)
	if code := run(context.Background(), []string{"-base", "main", "-axis", "spec", "-no-spec"}, deps); code != 1 {
		t.Errorf("-axis spec -no-spec exit = %d, want 1", code)
	}
	stderr.Reset()
	if code := run(context.Background(), []string{"-base", "main", "-axis", "spec"}, deps); code != 1 {
		t.Errorf("-axis spec without spec exit = %d, want 1 (stderr=%s)", code, stderr.String())
	}

	stderr2, deps2 := makeDeps("abc feat: work (#488)\n", errors.New("network down"))
	if code := run(context.Background(), []string{"-base", "main", "-axis", "both"}, deps2); code != 1 {
		t.Errorf("partial issue fetch failure exit = %d, want 1 (stderr=%s)", code, stderr2.String())
	}
}

func TestRunFailsWhenAnyRequiredStandardsDocMissingAtHead(t *testing.T) {
	docs := defaultDocsForRef("HEAD")
	delete(docs, "HEAD:DESIGN.md")

	var stdout, stderr bytes.Buffer
	deps := envDeps{
		workDir:  t.TempDir(),
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		runCmd: gitStub{
			diff:        "diff --git a/a b/a\n+x\n",
			changedPath: []string{"a"},
			commits:     "abc chore: test\n",
			docsByRef:   docs,
		}.run,
	}
	if code := run(context.Background(), []string{"-base", "main", "-no-spec"}, deps); code != 1 {
		t.Errorf("missing DESIGN.md exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "DESIGN.md") {
		t.Errorf("expected DESIGN.md in missing error, got: %s", stderr.String())
	}
}

func TestRunAutoFetchesIssueFromCommitMessage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var fetched []int
	deps := envDeps{
		workDir:  t.TempDir(),
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		fetchRef: func(_ context.Context, _ string, n int) (string, error) {
			fetched = append(fetched, n)
			return "### Issue #488: spec text", nil
		},
		runCmd: gitStub{
			diff:        "diff --git a/x.go b/x.go\n+var x = 1\n",
			changedPath: []string{"x.go"},
			commits:     "abc feat: work (#488)\n",
			onOther: func(_ context.Context, _ string, args []string, stdin io.Reader, _, _ io.Writer) error {
				raw, _ := io.ReadAll(stdin)
				if !strings.Contains(string(raw), "### Issue #488: spec text") {
					t.Errorf("spec prompt did not embed fetched issue")
				}
				outPath := args[slices.Index(args, "-o")+1]
				return os.WriteFile(outPath, []byte("LGTM"), 0o644)
			},
		}.run,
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
	var stdout, stderr bytes.Buffer
	baseDeps := func(diff string, lookErr error) envDeps {
		return envDeps{
			workDir:  t.TempDir(),
			stdout:   &stdout,
			stderr:   &stderr,
			lookPath: func(string) (string, error) { return "", lookErr },
			readFile: os.ReadFile,
			runCmd: gitStub{
				diff:        diff,
				changedPath: []string{"a"},
				commits:     "abc chore: test\n",
			}.run,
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
	outDir := filepath.Join(t.TempDir(), "dry")
	var stdout, stderr bytes.Buffer
	deps := envDeps{
		workDir:  t.TempDir(),
		stdout:   &stdout,
		stderr:   &stderr,
		lookPath: func(string) (string, error) { return "codex", nil },
		readFile: os.ReadFile,
		runCmd: gitStub{
			diff:        "diff --git a/a b/a\n+x\n",
			changedPath: []string{"a"},
			commits:     "abc chore: test\n",
			onOther: func(ctx context.Context, _ string, _ []string, _ io.Reader, _, _ io.Writer) error {
				<-ctx.Done()
				return ctx.Err()
			},
		}.run,
	}

	if code := run(context.Background(), []string{"-base", "main", "-no-spec", "-dry-run", "-out-dir", outDir}, deps); code != 0 {
		t.Fatalf("dry-run exit = %d, stderr=%s", code, stderr.String())
	}
	matches, err := filepath.Glob(filepath.Join(outDir, "run-*", "standards-prompt.md"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected run-*/standards-prompt.md, got %v (err=%v)", matches, err)
	}

	stderr.Reset()
	if code := run(context.Background(), []string{"-base", "main", "-no-spec", "-timeout", (25 * time.Millisecond).String()}, deps); code != 1 {
		t.Fatalf("timeout exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "審查逾時") {
		t.Errorf("expected timeout message in stderr, got: %s", stderr.String())
	}
}
