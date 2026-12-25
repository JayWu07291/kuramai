package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	defaultTimeout = 20 * time.Minute
	waitDelay      = 5 * time.Second
	exitClaudeMiss = 2
	allowedToolSet = "Read,Edit,Write,Glob,Grep,Bash"
)

type directoryList []string

func (d *directoryList) String() string { return strings.Join(*d, ",") }
func (d *directoryList) Set(v string) error {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return errors.New("目錄不可為空")
	}
	*d = append(*d, trimmed)
	return nil
}

type options struct {
	cwd        string
	base       string
	branch     string
	worktree   string
	promptFile string
	addDirs    directoryList
	model      string
	effort     string
	timeout    time.Duration
	outDir     string
	keepLogs   bool
}

type claudeJSONResult struct {
	Subtype           string  `json:"subtype"`
	IsError           bool    `json:"is_error"`
	Result            string  `json:"result"`
	NumTurns          int     `json:"num_turns"`
	DurationMS        int64   `json:"duration_ms"`
	TotalCostUSD      float64 `json:"total_cost_usd"`
	PermissionDenials []any   `json:"permission_denials"`
}

type commandSpec struct {
	dir    string
	name   string
	args   []string
	env    []string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

type envDeps struct {
	workDir  string
	stdin    io.Reader
	stdout   io.Writer
	stderr   io.Writer
	environ  func() []string
	lookPath func(string) (string, error)
	runCmd   func(ctx context.Context, spec commandSpec) error
	readFile func(string) ([]byte, error)
}

func defaultDeps(workDir string, stdin io.Reader, stdout, stderr io.Writer) envDeps {
	return envDeps{
		workDir:  workDir,
		stdin:    stdin,
		stdout:   stdout,
		stderr:   stderr,
		environ:  os.Environ,
		lookPath: exec.LookPath,
		runCmd:   execCommand,
		readFile: os.ReadFile,
	}
}

func execCommand(ctx context.Context, spec commandSpec) error {
	cmd := exec.CommandContext(ctx, spec.name, spec.args...)
	cmd.Dir = spec.dir
	if len(spec.env) > 0 {
		cmd.Env = spec.env
	}
	cmd.Stdin = spec.stdin
	cmd.Stdout = spec.stdout
	cmd.Stderr = spec.stderr
	cmd.WaitDelay = waitDelay
	return cmd.Run()
}

func parseFlags(args []string, stderr io.Writer) (options, error) {
	var opts options
	fs := flag.NewFlagSet("claudeimpl", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.cwd, "cwd", "", "既有獨立 git worktree 目錄（與 -base/-branch/-worktree 互斥）")
	fs.StringVar(&opts.base, "base", "", "建立獨立 worktree 的基準分支或 commit")
	fs.StringVar(&opts.branch, "branch", "", "建立獨立 worktree 的新分支名稱")
	fs.StringVar(&opts.worktree, "worktree", "", "獨立 worktree 路徑（省略時建在系統暫存目錄）")
	fs.StringVar(&opts.promptFile, "prompt", "", "任務 prompt 檔路徑（省略時從 stdin 讀取）")
	fs.Var(&opts.addDirs, "add-dir", "允許子代理讀取的額外目錄，可重複指定")
	fs.StringVar(&opts.model, "model", "", "覆蓋 Claude Code 預設模型")
	fs.StringVar(&opts.effort, "effort", "", "覆蓋 Claude Code 預設推理強度")
	fs.DurationVar(&opts.timeout, "timeout", defaultTimeout, "執行逾時時間")
	fs.StringVar(&opts.outDir, "out-dir", "", "保留原始 JSON 與日誌的目錄")
	fs.BoolVar(&opts.keepLogs, "keep-logs", false, "成功時也保留暫存輸出目錄")

	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	if fs.NArg() > 0 {
		return opts, fmt.Errorf("不支援多餘位置參數：%s", strings.Join(fs.Args(), " "))
	}
	if opts.timeout <= 0 {
		return opts, errors.New("-timeout 必須大於 0")
	}

	hasCwd := strings.TrimSpace(opts.cwd) != ""
	hasBase := strings.TrimSpace(opts.base) != ""
	hasBranch := strings.TrimSpace(opts.branch) != ""
	hasWorktree := strings.TrimSpace(opts.worktree) != ""

	if hasCwd && (hasBase || hasBranch || hasWorktree) {
		return opts, errors.New("-cwd 不可與 -base、-branch 或 -worktree 併用")
	}
	if !hasCwd && (!hasBase || !hasBranch) {
		return opts, errors.New("請指定 -cwd，或同時指定 -base 與 -branch")
	}
	return opts, nil
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "task"
	}
	return out
}

func expandHome(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}

func resolvePath(raw, baseDir string) (string, error) {
	p, err := expandHome(raw)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, p)
	}
	return filepath.Abs(p)
}

func resolveExistingDir(raw, baseDir string) (string, error) {
	abs, err := resolvePath(raw, baseDir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s 不是目錄", abs)
	}
	return abs, nil
}

func resolveAddDirs(dirs []string, baseDir string) ([]string, error) {
	resolved := make([]string, 0, len(dirs))
	seen := make(map[string]bool, len(dirs))
	for _, raw := range dirs {
		abs, err := resolveExistingDir(raw, baseDir)
		if err != nil {
			return nil, fmt.Errorf("-add-dir %s 無效：%w", raw, err)
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		resolved = append(resolved, abs)
	}
	return resolved, nil
}

func loadPrompt(opts options, d envDeps) (string, error) {
	var raw []byte
	var err error
	if strings.TrimSpace(opts.promptFile) != "" {
		p, err := resolvePath(opts.promptFile, d.workDir)
		if err != nil {
			return "", fmt.Errorf("解析 prompt 路徑 %s 失敗：%w", opts.promptFile, err)
		}
		raw, err = d.readFile(p)
		if err != nil {
			return "", fmt.Errorf("讀取 prompt 檔 %s 失敗：%w", opts.promptFile, err)
		}
	} else {
		raw, err = io.ReadAll(d.stdin)
		if err != nil {
			return "", fmt.Errorf("讀取 stdin prompt 失敗：%w", err)
		}
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", errors.New("prompt 不可為空")
	}
	return text, nil
}

func cleanClaudeEnv(base []string) []string {
	filtered := make([]string, 0, len(base))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(key) {
		case "CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_PROJECT_DIR", "CLAUDE_CODE_SIMPLE", "ANTHROPIC_API_KEY":
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func claudeArgs(opts options, addDirs []string) []string {
	args := []string{
		"-p",
		"--safe-mode",
		"--disable-slash-commands",
		"--setting-sources", "",
		"--strict-mcp-config",
		"--no-session-persistence",
		"--tools", allowedToolSet,
		"--permission-mode", "auto",
		"--permission-prompts", "none",
		"--disallowedTools", "Bash(wrangler *)", "Bash(git push *)",
		"--output-format", "json",
	}
	if strings.TrimSpace(opts.model) != "" {
		args = append(args, "--model", strings.TrimSpace(opts.model))
	}
	if strings.TrimSpace(opts.effort) != "" {
		args = append(args, "--effort", strings.TrimSpace(opts.effort))
	}
	for _, dir := range addDirs {
		args = append(args, "--add-dir", dir)
	}
	return args
}

func gitOutput(ctx context.Context, d envDeps, dir string, args ...string) (string, error) {
	var out, errBuf bytes.Buffer
	err := d.runCmd(ctx, commandSpec{
		dir:    dir,
		name:   "git",
		args:   args,
		stdout: &out,
		stderr: &errBuf,
	})
	if err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg != "" {
			return "", fmt.Errorf("git %s：%w（%s）", strings.Join(args, " "), err, msg)
		}
		return "", fmt.Errorf("git %s：%w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(out.String()), nil
}

func verifyLinkedWorktree(ctx context.Context, d envDeps, dir string) error {
	gitDir, err := gitOutput(ctx, d, dir, "rev-parse", "--git-dir")
	if err != nil {
		return fmt.Errorf("無法確認 git worktree：%w", err)
	}
	commonDir, err := gitOutput(ctx, d, dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return fmt.Errorf("無法確認 git common dir：%w", err)
	}
	absGitDir, err := resolvePath(gitDir, dir)
	if err != nil {
		return err
	}
	absCommonDir, err := resolvePath(commonDir, dir)
	if err != nil {
		return err
	}
	if filepath.Clean(absGitDir) == filepath.Clean(absCommonDir) {
		return errors.New("-cwd 必須指向獨立 git worktree，不可直接指向主工作目錄；請改用 -base 與 -branch")
	}
	return nil
}

func prepareWorktreePath(rawPath, branch, baseDir string) (string, error) {
	if strings.TrimSpace(rawPath) != "" {
		abs, err := resolvePath(rawPath, baseDir)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return "", err
		}
		return abs, nil
	}
	parent, err := os.MkdirTemp("", "kuramai-claudeimpl-wt-*")
	if err != nil {
		return "", err
	}
	absParent, err := filepath.Abs(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(absParent, sanitizeName(branch)), nil
}

func createRunDir(parent string) (string, bool, error) {
	var dir string
	var isTemp bool
	var err error
	if strings.TrimSpace(parent) == "" {
		dir, err = os.MkdirTemp("", "kuramai-claudeimpl-*")
		isTemp = true
	} else {
		if err = os.MkdirAll(parent, 0o755); err != nil {
			return "", false, err
		}
		dir, err = os.MkdirTemp(parent, "run-*")
	}
	if err != nil {
		return "", false, err
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", false, err
	}
	return absDir, isTemp, nil
}

func parseClaudeResult(raw []byte) (claudeJSONResult, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return claudeJSONResult{}, errors.New("claude 沒有輸出任何 JSON")
	}
	var res claudeJSONResult
	if err := json.Unmarshal(trimmed, &res); err != nil {
		return claudeJSONResult{}, fmt.Errorf("解析 Claude Code JSON 輸出失敗：%w", err)
	}
	return res, nil
}

func run(ctx context.Context, args []string, d envDeps) int {
	opts, err := parseFlags(args, d.stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		_, _ = fmt.Fprintf(d.stderr, "參數錯誤：%v\n", err)
		return 1
	}

	claudeBin, err := d.lookPath("claude")
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "找不到 claude：%v\n", err)
		return exitClaudeMiss
	}

	addDirs, err := resolveAddDirs(opts.addDirs, d.workDir)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "%v\n", err)
		return 1
	}

	var targetDir string
	if strings.TrimSpace(opts.cwd) != "" {
		targetDir, err = resolveExistingDir(opts.cwd, d.workDir)
		if err != nil {
			_, _ = fmt.Fprintf(d.stderr, "-cwd 無效：%v\n", err)
			return 1
		}
		if err := verifyLinkedWorktree(ctx, d, targetDir); err != nil {
			_, _ = fmt.Fprintf(d.stderr, "%v\n", err)
			return 1
		}
	} else {
		if _, err := gitOutput(ctx, d, d.workDir, "rev-parse", "--verify", opts.base+"^{commit}"); err != nil {
			_, _ = fmt.Fprintf(d.stderr, "基準參考無效：%v\n", err)
			return 1
		}
	}

	promptText, err := loadPrompt(opts, d)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "%v\n", err)
		return 1
	}

	runDir, isTemp, err := createRunDir(opts.outDir)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "建立輸出目錄失敗：%v\n", err)
		return 1
	}
	keepRunDir := true
	defer func() {
		if isTemp && !keepRunDir {
			_ = os.RemoveAll(runDir)
		}
	}()

	if targetDir == "" {
		wtPath, err := prepareWorktreePath(opts.worktree, opts.branch, d.workDir)
		if err != nil {
			_, _ = fmt.Fprintf(d.stderr, "準備 worktree 路徑失敗：%v\n", err)
			return 1
		}
		if _, err := gitOutput(ctx, d, d.workDir, "worktree", "add", "-b", opts.branch, wtPath, opts.base); err != nil {
			_, _ = fmt.Fprintf(d.stderr, "建立 worktree 失敗：%v\n", err)
			return 1
		}
		targetDir = wtPath
	}

	failWithContext := func(format string, fmtArgs ...any) int {
		_, _ = fmt.Fprintf(d.stderr, format+"\n", fmtArgs...)
		_, _ = fmt.Fprintf(d.stderr, "worktree=%s，輸出與日誌保留於：%s\n", targetDir, runDir)
		return 1
	}

	jsonPath := filepath.Join(runDir, "result.json")
	errLogPath := filepath.Join(runDir, "stderr.log")

	jsonFile, err := os.Create(jsonPath)
	if err != nil {
		return failWithContext("建立輸出檔 %s 失敗：%v", jsonPath, err)
	}
	errFile, err := os.Create(errLogPath)
	if err != nil {
		_ = jsonFile.Close()
		return failWithContext("建立日誌檔 %s 失敗：%v", errLogPath, err)
	}

	jobCtx, cancel := context.WithTimeout(ctx, opts.timeout)
	defer cancel()

	var baseEnv []string
	if d.environ != nil {
		baseEnv = d.environ()
	}
	cmdErr := d.runCmd(jobCtx, commandSpec{
		dir:    targetDir,
		name:   claudeBin,
		args:   claudeArgs(opts, addDirs),
		env:    cleanClaudeEnv(baseEnv),
		stdin:  strings.NewReader(promptText),
		stdout: jsonFile,
		stderr: errFile,
	})
	_ = jsonFile.Close()
	_ = errFile.Close()

	rawJSON, readErr := os.ReadFile(jsonPath)
	parsed, parseErr := parseClaudeResult(rawJSON)

	if cmdErr != nil {
		if errors.Is(jobCtx.Err(), context.DeadlineExceeded) {
			return failWithContext("Claude Code 執行逾時（%s）", opts.timeout)
		}
		if parseErr == nil && strings.TrimSpace(parsed.Result) != "" {
			return failWithContext("Claude Code 執行失敗：%v（%s）", cmdErr, strings.TrimSpace(parsed.Result))
		}
		return failWithContext("Claude Code 執行失敗：%v", cmdErr)
	}
	if readErr != nil {
		return failWithContext("讀取輸出檔失敗：%v", readErr)
	}
	if parseErr != nil {
		return failWithContext("%v", parseErr)
	}
	if parsed.IsError || (parsed.Subtype != "" && parsed.Subtype != "success") {
		return failWithContext("Claude Code 回報失敗（subtype=%s）：%s", parsed.Subtype, strings.TrimSpace(parsed.Result))
	}
	resultText := strings.TrimSpace(parsed.Result)
	if resultText == "" {
		return failWithContext("Claude Code 回傳結果為空")
	}

	if _, err := fmt.Fprintln(d.stdout, resultText); err != nil {
		return failWithContext("寫出結果失敗：%v", err)
	}

	keepRunDir = !isTemp || opts.keepLogs

	branchOut, _ := gitOutput(ctx, d, targetDir, "rev-parse", "--abbrev-ref", "HEAD")
	headOut, _ := gitOutput(ctx, d, targetDir, "rev-parse", "--short", "HEAD")
	_, _ = fmt.Fprintf(d.stderr, "worktree=%s branch=%s head=%s\n", targetDir, branchOut, headOut)
	_, _ = fmt.Fprintf(d.stderr, "claudeimpl 完成：turns=%d duration=%s cost=$%.4f denials=%d\n",
		parsed.NumTurns,
		(time.Duration(parsed.DurationMS) * time.Millisecond).Round(time.Millisecond),
		parsed.TotalCostUSD,
		len(parsed.PermissionDenials),
	)
	if keepRunDir {
		_, _ = fmt.Fprintf(d.stderr, "輸出與日誌保留於：%s\n", runDir)
	}
	return 0
}

func main() {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "無法取得工作目錄：%v\n", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], defaultDeps(wd, os.Stdin, os.Stdout, os.Stderr))
	stop()
	os.Exit(code)
}
