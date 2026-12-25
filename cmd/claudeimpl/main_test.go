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
	"testing"
)

type stubRunner struct {
	seenGit       [][]string
	claudeDir     string
	claudeBin     string
	claudeArgs    []string
	claudeEnv     []string
	claudeStdin   string
	claudeJSON    string
	claudeErr     error
	branchName    string
	headSHA       string
	gitDir        string
	commonDir     string
	repoCommonDir string
	repoWorkDir   string
}

func fallback(val, def string) string {
	if val != "" {
		return val
	}
	return def
}

func (s *stubRunner) run(_ context.Context, spec commandSpec) error {
	if spec.name == "git" {
		s.seenGit = append(s.seenGit, slices.Clone(spec.args))
		if len(spec.args) >= 2 && spec.args[0] == "rev-parse" {
			switch spec.args[1] {
			case "--verify":
				_, _ = io.WriteString(spec.stdout, "1111111111111111111111111111111111111111\n")
				return nil
			case "--git-dir":
				_, _ = io.WriteString(spec.stdout, fallback(s.gitDir, "/repo/.git/worktrees/wt-1")+"\n")
				return nil
			case "--git-common-dir":
				if s.repoWorkDir != "" && spec.dir == s.repoWorkDir {
					_, _ = io.WriteString(spec.stdout, fallback(s.repoCommonDir, "/repo/.git")+"\n")
					return nil
				}
				_, _ = io.WriteString(spec.stdout, fallback(s.commonDir, "/repo/.git")+"\n")
				return nil
			case "--abbrev-ref":
				_, _ = io.WriteString(spec.stdout, fallback(s.branchName, "feat/ticket-1")+"\n")
				return nil
			case "--short":
				_, _ = io.WriteString(spec.stdout, fallback(s.headSHA, "abc1234")+"\n")
				return nil
			}
		}
		if len(spec.args) >= 5 && spec.args[0] == "worktree" && spec.args[1] == "add" {
			return os.MkdirAll(spec.args[4], 0o755)
		}
		return nil
	}

	s.claudeDir = spec.dir
	s.claudeBin = spec.name
	s.claudeArgs = slices.Clone(spec.args)
	s.claudeEnv = slices.Clone(spec.env)
	if spec.stdin != nil {
		b, err := io.ReadAll(spec.stdin)
		if err != nil {
			return err
		}
		s.claudeStdin = string(b)
	}
	if s.claudeJSON != "" {
		_, _ = io.WriteString(spec.stdout, s.claudeJSON)
	}
	if s.claudeErr != nil {
		_, _ = io.WriteString(spec.stderr, "claude failed\n")
		return s.claudeErr
	}
	return nil
}

func newTestDeps(t *testing.T, stdin string, runner *stubRunner) (envDeps, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	workDir := t.TempDir()
	runner.repoWorkDir = workDir
	if runner.repoCommonDir == "" {
		runner.repoCommonDir = filepath.Join(workDir, ".git")
	}
	if runner.commonDir == "" {
		runner.commonDir = filepath.Join(workDir, ".git")
	}
	if runner.gitDir == "" {
		runner.gitDir = filepath.Join(workDir, ".git", "worktrees", "wt-1")
	}
	return envDeps{
		workDir: workDir,
		stdin:   strings.NewReader(stdin),
		stdout:  &stdout,
		stderr:  &stderr,
		environ: func() []string {
			return []string{
				"PATH=/usr/bin",
				"CLAUDECODE=1",
				"CLAUDE_CODE_ENTRYPOINT=cli",
				"CLAUDE_PROJECT_DIR=/tmp/old",
				"CLAUDE_CODE_SIMPLE=1",
				"ANTHROPIC_API_KEY=sk-ant-test",
				"ANTHROPIC_AUTH_TOKEN=tok-test",
				"ANTHROPIC_BASE_URL=https://proxy.example",
				"CLAUDE_CODE_USE_BEDROCK=1",
				"CLAUDE_CODE_USE_VERTEX=1",
				"CLAUDE_CODE_USE_FOUNDRY=1",
				"KEEP_ME=ok",
			}
		},
		lookPath: func(name string) (string, error) {
			if name != "claude" {
				return "", fmt.Errorf("unexpected lookup %s", name)
			}
			return "/usr/bin/claude", nil
		},
		runCmd: runner.run,
	}, &stdout, &stderr
}

func assertNoWorktreeCommand(t *testing.T, seenGit [][]string) {
	t.Helper()
	for _, g := range seenGit {
		if len(g) > 0 && g[0] == "worktree" {
			t.Errorf("unexpected git worktree command: %v", g)
		}
	}
}

func TestRunCreatesWorktreeStripsNoiseAndPrintsConciseSummary(t *testing.T) {
	runner := &stubRunner{
		branchName: "feat/ticket-42",
		headSHA:    "9f8e7d6",
		claudeJSON: `{"subtype":"success","is_error":false,"result":"Implemented #42\nTests: go test ./... pass","num_turns":5,"duration_ms":12340,"total_cost_usd":0.1234,"permission_denials":[]}`,
	}
	deps, stdout, stderr := newTestDeps(t, "", runner)

	notesDir := t.TempDir()
	skillDir := t.TempDir()
	promptPath := filepath.Join(t.TempDir(), "prompt.md")
	if err := os.WriteFile(promptPath, []byte("Implement ticket #42"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtDir := filepath.Join(t.TempDir(), "wt-42")

	code := run(context.Background(), []string{
		"-base", "feat/integration",
		"-branch", "feat/ticket-42",
		"-worktree", wtDir,
		"-prompt", promptPath,
		"-add-dir", notesDir,
		"-add-dir", skillDir,
		"-add-dir", notesDir,
		"-model", "sonnet",
		"-effort", "medium",
	}, deps)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr.String())
	}

	if runner.claudeDir != wtDir {
		t.Errorf("claude cwd = %q, want %q", runner.claudeDir, wtDir)
	}
	if runner.claudeStdin != "Implement ticket #42" {
		t.Errorf("stdin = %q, want prompt content", runner.claudeStdin)
	}

	wantArgs := []string{
		"-p",
		"--safe-mode",
		"--disable-slash-commands",
		"--setting-sources", "",
		"--strict-mcp-config",
		"--no-session-persistence",
		"--tools", "Read,Edit,Write,Glob,Grep,Bash",
		"--permission-mode", "auto",
		"--permission-prompts", "none",
		"--disallowedTools",
		"Bash(wrangler *)",
		"Bash(npx wrangler *)",
		"Bash(pnpm exec wrangler *)",
		"Bash(pnpm dlx wrangler *)",
		"Bash(git push)",
		"Bash(git push *)",
		"Bash(git * push)",
		"Bash(git * push *)",
		"--output-format", "json",
		"--model", "sonnet",
		"--effort", "medium",
		"--add-dir", notesDir,
		"--add-dir", skillDir,
	}
	if !slices.Equal(runner.claudeArgs, wantArgs) {
		t.Errorf("claude args mismatch:\ngot:  %q\nwant: %q", runner.claudeArgs, wantArgs)
	}

	blockedPrefixes := []string{
		"CLAUDECODE=",
		"CLAUDE_CODE_ENTRYPOINT=",
		"CLAUDE_PROJECT_DIR=",
		"CLAUDE_CODE_SIMPLE=",
		"ANTHROPIC_API_KEY=",
		"ANTHROPIC_AUTH_TOKEN=",
		"ANTHROPIC_BASE_URL=",
		"CLAUDE_CODE_USE_BEDROCK=",
		"CLAUDE_CODE_USE_VERTEX=",
		"CLAUDE_CODE_USE_FOUNDRY=",
	}
	for _, kv := range runner.claudeEnv {
		for _, prefix := range blockedPrefixes {
			if strings.HasPrefix(kv, prefix) {
				t.Errorf("unexpected leaked env %q", kv)
			}
		}
	}
	if !slices.Contains(runner.claudeEnv, "KEEP_ME=ok") {
		t.Errorf("expected KEEP_ME=ok in env, got %v", runner.claudeEnv)
	}

	if len(runner.seenGit) < 2 {
		t.Fatalf("expected git verify + worktree add, got %v", runner.seenGit)
	}
	wantWTArgs := []string{"worktree", "add", "-b", "feat/ticket-42", wtDir, "feat/integration"}
	if !slices.Equal(runner.seenGit[1], wantWTArgs) {
		t.Errorf("git worktree args = %v, want %v", runner.seenGit[1], wantWTArgs)
	}

	if got := stdout.String(); got != "Implemented #42\nTests: go test ./... pass\n" {
		t.Errorf("stdout = %q", got)
	}
	if !strings.Contains(stderr.String(), "worktree="+wtDir) ||
		!strings.Contains(stderr.String(), "branch=feat/ticket-42") ||
		!strings.Contains(stderr.String(), "head=9f8e7d6") ||
		!strings.Contains(stderr.String(), "turns=5") {
		t.Errorf("unexpected stderr:\n%s", stderr.String())
	}
}

func TestRunWithExistingLinkedWorktreeAndStdinPrompt(t *testing.T) {
	runner := &stubRunner{
		claudeJSON: `{"subtype":"success","is_error":false,"result":"done","num_turns":2,"duration_ms":500,"total_cost_usd":0.01}`,
	}
	deps, stdout, stderr := newTestDeps(t, "  fix review findings  \n", runner)
	existingDir := t.TempDir()

	code := run(context.Background(), []string{"-cwd", existingDir}, deps)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr.String())
	}
	if runner.claudeDir != existingDir {
		t.Errorf("cwd = %q, want %q", runner.claudeDir, existingDir)
	}
	if runner.claudeStdin != "fix review findings" {
		t.Errorf("stdin = %q", runner.claudeStdin)
	}
	if stdout.String() != "done\n" {
		t.Errorf("stdout = %q", stdout.String())
	}
	assertNoWorktreeCommand(t, runner.seenGit)
}

func TestRunRejectsInvalidCwdWorktrees(t *testing.T) {
	cases := []struct {
		name      string
		runner    stubRunner
		wantError string
	}{
		{
			name:      "primary checkout",
			runner:    stubRunner{gitDir: ".git", commonDir: ".git"},
			wantError: "不可直接指向主工作目錄",
		},
		{
			name:      "different repository worktree",
			runner:    stubRunner{gitDir: filepath.Join(t.TempDir(), ".git", "worktrees", "w"), commonDir: filepath.Join(t.TempDir(), ".git")},
			wantError: "必須屬於目前儲存庫",
		},
		{
			name:      "detached HEAD worktree",
			runner:    stubRunner{branchName: "HEAD"},
			wantError: "detached HEAD",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.runner
			deps, _, stderr := newTestDeps(t, "do work", &r)
			code := run(context.Background(), []string{"-cwd", t.TempDir()}, deps)
			if code != 1 {
				t.Fatalf("code = %d, want 1", code)
			}
			if !strings.Contains(stderr.String(), tc.wantError) {
				t.Errorf("stderr = %q, want %q", stderr.String(), tc.wantError)
			}
			if r.claudeBin != "" {
				t.Errorf("claude should not run for invalid -cwd")
			}
		})
	}
}

func TestRunFlagValidationAndMissingClaude(t *testing.T) {
	t.Run("missing cwd and base/branch", func(t *testing.T) {
		deps, _, stderr := newTestDeps(t, "hi", &stubRunner{})
		if code := run(context.Background(), nil, deps); code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if !strings.Contains(stderr.String(), "參數錯誤") {
			t.Errorf("stderr = %q", stderr.String())
		}
	})

	t.Run("cwd conflicts with base", func(t *testing.T) {
		deps, _, stderr := newTestDeps(t, "hi", &stubRunner{})
		code := run(context.Background(), []string{"-cwd", t.TempDir(), "-base", "main", "-branch", "x"}, deps)
		if code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if !strings.Contains(stderr.String(), "不可與") {
			t.Errorf("stderr = %q", stderr.String())
		}
	})

	t.Run("missing claude binary returns exit 2", func(t *testing.T) {
		deps, _, _ := newTestDeps(t, "hi", &stubRunner{})
		deps.lookPath = func(string) (string, error) { return "", errors.New("not found") }
		if code := run(context.Background(), []string{"-cwd", t.TempDir()}, deps); code != exitClaudeMiss {
			t.Fatalf("code = %d, want %d", code, exitClaudeMiss)
		}
	})

	t.Run("empty prompt rejected before creating worktree", func(t *testing.T) {
		runner := &stubRunner{}
		deps, _, stderr := newTestDeps(t, "   \n", runner)
		code := run(context.Background(), []string{"-base", "main", "-branch", "feat/x"}, deps)
		if code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if !strings.Contains(stderr.String(), "prompt 不可為空") {
			t.Errorf("stderr = %q", stderr.String())
		}
		assertNoWorktreeCommand(t, runner.seenGit)
	})
}

func TestRunPropagatesClaudeErrorAndReportsWorktreeAndLogs(t *testing.T) {
	cases := []struct {
		name      string
		rawJSON   string
		wantError string
	}{
		{
			name:      "error JSON reports worktree and logs",
			rawJSON:   `{"subtype":"error_during_execution","is_error":true,"result":"boom"}`,
			wantError: "boom",
		},
		{
			name:      "malformed JSON still reports worktree and logs",
			rawJSON:   "not-json",
			wantError: "解析 Claude Code JSON 輸出失敗",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &stubRunner{claudeJSON: tc.rawJSON}
			deps, stdout, stderr := newTestDeps(t, "do work", runner)
			wtDir := filepath.Join(t.TempDir(), "wt-err")

			code := run(context.Background(), []string{
				"-base", "main",
				"-branch", "feat/err",
				"-worktree", wtDir,
				"-out-dir", t.TempDir(),
			}, deps)
			if code != 1 {
				t.Fatalf("code = %d, want 1", code)
			}
			if stdout.Len() != 0 {
				t.Errorf("expected empty stdout on error, got %q", stdout.String())
			}
			if !strings.Contains(stderr.String(), tc.wantError) ||
				!strings.Contains(stderr.String(), "worktree="+wtDir) ||
				!strings.Contains(stderr.String(), "日誌保留於") {
				t.Errorf("stderr = %q", stderr.String())
			}
		})
	}
}

func TestExpandHomeResolvesTildePrefix(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	got, err := expandHome("~/.agents/skills/tdd")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".agents", "skills", "tdd")
	if got != want {
		t.Errorf("expandHome = %q, want %q", got, want)
	}
	plain, err := expandHome("relative/path")
	if err != nil {
		t.Fatal(err)
	}
	if plain != "relative/path" {
		t.Errorf("plain = %q, want relative/path", plain)
	}
}
