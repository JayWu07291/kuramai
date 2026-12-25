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

type worktreeOptions struct {
	cwd      string
	base     string
	branch   string
	worktree string
}

func (w worktreeOptions) validate() error {
	hasCwd := strings.TrimSpace(w.cwd) != ""
	hasBase := strings.TrimSpace(w.base) != ""
	hasBranch := strings.TrimSpace(w.branch) != ""
	hasWorktree := strings.TrimSpace(w.worktree) != ""

	if hasCwd && (hasBase || hasBranch || hasWorktree) {
		return errors.New("-cwd 不可與 -base、-branch 或 -worktree 併用")
	}
	if !hasCwd && (!hasBase || !hasBranch) {
		return errors.New("請指定 -cwd，或同時指定 -base 與 -branch")
	}
	return nil
}

type worktreeTarget struct {
	dir     string
	reused  bool
	created bool
}

type runPaths struct {
	worktree string
	runDir   string
	isTemp   bool
	keepLogs bool
}

type options struct {
	wt         worktreeOptions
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
	configureProcessTree(cmd)
	return cmd.Run()
}

func parseFlags(args []string, stderr io.Writer) (options, error) {
	var opts options
	fs := flag.NewFlagSet("claudeimpl", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.wt.cwd, "cwd", "", "既有獨立 git worktree 目錄（與 -base/-branch/-worktree 互斥）")
	fs.StringVar(&opts.wt.base, "base", "", "建立獨立 worktree 的基準分支或 commit")
	fs.StringVar(&opts.wt.branch, "branch", "", "建立獨立 worktree 的新分支名稱")
	fs.StringVar(&opts.wt.worktree, "worktree", "", "獨立 worktree 路徑（省略時建在系統暫存目錄）")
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
	if err := opts.wt.validate(); err != nil {
		return opts, err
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
		raw, err = os.ReadFile(p)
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

func filterEnv(base []string, blocked map[string]bool) []string {
	filtered := make([]string, 0, len(base))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || blocked[strings.ToUpper(key)] {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func cleanGitEnv(base []string) []string {
	return filterEnv(base, map[string]bool{
		"GIT_DIR":        true,
		"GIT_WORK_TREE":  true,
		"GIT_INDEX_FILE": true,
	})
}

func cleanClaudeEnv(base []string) []string {
	return filterEnv(base, map[string]bool{
		"GIT_DIR":                 true,
		"GIT_WORK_TREE":           true,
		"GIT_INDEX_FILE":          true,
		"CLAUDECODE":              true,
		"CLAUDE_CODE_ENTRYPOINT":  true,
		"CLAUDE_PROJECT_DIR":      true,
		"CLAUDE_CODE_SIMPLE":      true,
		"ANTHROPIC_API_KEY":       true,
		"ANTHROPIC_AUTH_TOKEN":    true,
		"ANTHROPIC_BASE_URL":      true,
		"CLAUDE_CODE_USE_BEDROCK": true,
		"CLAUDE_CODE_USE_VERTEX":  true,
		"CLAUDE_CODE_USE_FOUNDRY": true,
	})
}

func appendOptionalFlag(args []string, flagName, value string) []string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return args
	}
	return append(args, flagName, trimmed)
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
		"--disallowedTools",
		"Bash(wrangler *)",
		"Bash(npx wrangler *)",
		"Bash(pnpm wrangler *)",
		"Bash(pnpm exec wrangler *)",
		"Bash(pnpm dlx wrangler *)",
		"Bash(npm exec *wrangler*)",
		"Bash(git push)",
		"Bash(git push *)",
		"Bash(git * push)",
		"Bash(git * push *)",
		"--output-format", "json",
	}
	args = appendOptionalFlag(args, "--model", opts.model)
	args = appendOptionalFlag(args, "--effort", opts.effort)
	for _, dir := range addDirs {
		args = append(args, "--add-dir", dir)
	}
	return args
}

func currentEnv(d envDeps) []string {
	if d.environ == nil {
		return nil
	}
	return d.environ()
}

func gitOutput(ctx context.Context, d envDeps, dir string, args ...string) (string, error) {
	var out, errBuf bytes.Buffer
	err := d.runCmd(ctx, commandSpec{
		dir:    dir,
		name:   "git",
		args:   args,
		env:    cleanGitEnv(currentEnv(d)),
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

func gitResolvedPath(ctx context.Context, d envDeps, dir, revParseFlag string) (string, error) {
	raw, err := gitOutput(ctx, d, dir, "rev-parse", revParseFlag)
	if err != nil {
		return "", err
	}
	abs, err := resolvePath(raw, dir)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func verifyLinkedWorktree(ctx context.Context, d envDeps, dir string) error {
	absGitDir, err := gitResolvedPath(ctx, d, dir, "--git-dir")
	if err != nil {
		return fmt.Errorf("無法確認 git worktree：%w", err)
	}
	absCommonDir, err := gitResolvedPath(ctx, d, dir, "--git-common-dir")
	if err != nil {
		return fmt.Errorf("無法確認 git common dir：%w", err)
	}
	if absGitDir == absCommonDir {
		return errors.New("-cwd 必須指向獨立 git worktree，不可直接指向主工作目錄；請改用 -base 與 -branch")
	}
	repoCommonDir, err := gitResolvedPath(ctx, d, d.workDir, "--git-common-dir")
	if err != nil {
		return fmt.Errorf("無法確認主儲存庫 git 目錄：%w", err)
	}
	if absCommonDir != repoCommonDir {
		return errors.New("-cwd 必須屬於目前儲存庫的獨立 git worktree")
	}
	branch, err := gitOutput(ctx, d, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return fmt.Errorf("無法確認 worktree 分支：%w", err)
	}
	if branch == "" || branch == "HEAD" {
		return errors.New("-cwd 的 worktree 不可處於 detached HEAD，必須切在專屬分支上")
	}
	return nil
}

func allocateWorktreePath(rawPath, branch, baseDir string) (string, error) {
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
	dir, err := os.MkdirTemp("", "kuramai-claudeimpl-wt-"+sanitizeName(branch)+"-*")
	if err != nil {
		return "", err
	}
	return filepath.Abs(dir)
}

func resolveWorktreeTarget(ctx context.Context, wt worktreeOptions, d envDeps) (worktreeTarget, error) {
	if strings.TrimSpace(wt.cwd) != "" {
		targetDir, err := resolveExistingDir(wt.cwd, d.workDir)
		if err != nil {
			return worktreeTarget{}, fmt.Errorf("-cwd 無效：%w", err)
		}
		if err := verifyLinkedWorktree(ctx, d, targetDir); err != nil {
			return worktreeTarget{}, err
		}
		return worktreeTarget{dir: targetDir, reused: true}, nil
	}
	if _, err := gitOutput(ctx, d, d.workDir, "rev-parse", "--verify", wt.base+"^{commit}"); err != nil {
		return worktreeTarget{}, fmt.Errorf("基準參考無效：%w", err)
	}
	return worktreeTarget{}, nil
}

func createWorktree(ctx context.Context, wt worktreeOptions, d envDeps) (worktreeTarget, error) {
	wtPath, err := allocateWorktreePath(wt.worktree, wt.branch, d.workDir)
	if err != nil {
		return worktreeTarget{}, fmt.Errorf("準備 worktree 路徑失敗：%w", err)
	}
	if _, err := gitOutput(ctx, d, d.workDir, "worktree", "add", "-b", wt.branch, wtPath, wt.base); err != nil {
		if strings.TrimSpace(wt.worktree) == "" {
			_ = os.RemoveAll(wtPath)
		}
		return worktreeTarget{}, fmt.Errorf("建立 worktree 失敗：%w", err)
	}
	return worktreeTarget{dir: wtPath, created: true}, nil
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

func executeClaude(ctx context.Context, d envDeps, claudeBin string, paths runPaths, opts options, addDirs []string, promptText string) (claudeJSONResult, error) {
	jsonPath := filepath.Join(paths.runDir, "result.json")
	errLogPath := filepath.Join(paths.runDir, "stderr.log")

	jsonFile, err := os.Create(jsonPath)
	if err != nil {
		return claudeJSONResult{}, fmt.Errorf("建立輸出檔 %s 失敗：%w", jsonPath, err)
	}
	errFile, err := os.Create(errLogPath)
	if err != nil {
		_ = jsonFile.Close()
		return claudeJSONResult{}, fmt.Errorf("建立日誌檔 %s 失敗：%w", errLogPath, err)
	}

	cmdErr := d.runCmd(ctx, commandSpec{
		dir:    paths.worktree,
		name:   claudeBin,
		args:   claudeArgs(opts, addDirs),
		env:    cleanClaudeEnv(currentEnv(d)),
		stdin:  strings.NewReader(promptText),
		stdout: jsonFile,
		stderr: errFile,
	})
	_ = jsonFile.Close()
	_ = errFile.Close()

	rawJSON, readErr := os.ReadFile(jsonPath)
	parsed, parseErr := parseClaudeResult(rawJSON)

	if cmdErr != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return claudeJSONResult{}, fmt.Errorf("claude 執行逾時（%s）", opts.timeout)
		}
		if parseErr == nil && strings.TrimSpace(parsed.Result) != "" {
			return claudeJSONResult{}, fmt.Errorf("claude 執行失敗：%w（%s）", cmdErr, strings.TrimSpace(parsed.Result))
		}
		return claudeJSONResult{}, fmt.Errorf("claude 執行失敗：%w", cmdErr)
	}
	if readErr != nil {
		return claudeJSONResult{}, fmt.Errorf("讀取輸出檔失敗：%w", readErr)
	}
	if parseErr != nil {
		return claudeJSONResult{}, parseErr
	}
	if parsed.IsError || (parsed.Subtype != "" && parsed.Subtype != "success") {
		return claudeJSONResult{}, fmt.Errorf("claude 回報失敗（subtype=%s）：%s", parsed.Subtype, strings.TrimSpace(parsed.Result))
	}
	if strings.TrimSpace(parsed.Result) == "" {
		return claudeJSONResult{}, errors.New("claude 回傳結果為空")
	}
	return parsed, nil
}

func worktreeOriginLabel(t worktreeTarget) string {
	if t.created {
		return "created"
	}
	return "reused"
}

func reportFailure(stderr io.Writer, err error, target worktreeTarget, paths runPaths) int {
	_, _ = fmt.Fprintf(stderr, "%v\nworktree=%s origin=%s，輸出與日誌保留於：%s\n",
		err, paths.worktree, worktreeOriginLabel(target), paths.runDir)
	return 1
}

func reportSuccess(ctx context.Context, d envDeps, target worktreeTarget, paths runPaths, parsed claudeJSONResult) error {
	if _, err := fmt.Fprintln(d.stdout, strings.TrimSpace(parsed.Result)); err != nil {
		return fmt.Errorf("寫出結果失敗：%w", err)
	}
	branchOut, _ := gitOutput(ctx, d, paths.worktree, "rev-parse", "--abbrev-ref", "HEAD")
	headOut, _ := gitOutput(ctx, d, paths.worktree, "rev-parse", "--short", "HEAD")
	_, _ = fmt.Fprintf(d.stderr, "worktree=%s origin=%s branch=%s head=%s\n",
		paths.worktree, worktreeOriginLabel(target), branchOut, headOut)
	_, _ = fmt.Fprintf(d.stderr, "claudeimpl 完成：turns=%d duration=%s cost=$%.4f denials=%d\n",
		parsed.NumTurns,
		(time.Duration(parsed.DurationMS) * time.Millisecond).Round(time.Millisecond),
		parsed.TotalCostUSD,
		len(parsed.PermissionDenials),
	)
	if paths.keepLogs {
		_, _ = fmt.Fprintf(d.stderr, "輸出與日誌保留於：%s\n", paths.runDir)
	}
	return nil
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

	jobCtx, cancel := context.WithTimeout(ctx, opts.timeout)
	defer cancel()

	target, err := resolveWorktreeTarget(jobCtx, opts.wt, d)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "%v\n", err)
		return 1
	}

	promptText, err := loadPrompt(opts, d)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "%v\n", err)
		return 1
	}

	if !target.reused {
		target, err = createWorktree(jobCtx, opts.wt, d)
		if err != nil {
			_, _ = fmt.Fprintf(d.stderr, "%v\n", err)
			return 1
		}
	}

	runDir, isTemp, err := createRunDir(opts.outDir)
	if err != nil {
		_, _ = fmt.Fprintf(d.stderr, "建立輸出目錄失敗：%v\nworktree=%s origin=%s\n",
			err, target.dir, worktreeOriginLabel(target))
		return 1
	}
	paths := runPaths{
		worktree: target.dir,
		runDir:   runDir,
		isTemp:   isTemp,
		keepLogs: true,
	}
	defer func() {
		if paths.isTemp && !paths.keepLogs {
			_ = os.RemoveAll(paths.runDir)
		}
	}()

	parsed, err := executeClaude(jobCtx, d, claudeBin, paths, opts, addDirs, promptText)
	if err != nil {
		return reportFailure(d.stderr, err, target, paths)
	}

	paths.keepLogs = !paths.isTemp || opts.keepLogs
	if err := reportSuccess(jobCtx, d, target, paths, parsed); err != nil {
		paths.keepLogs = true
		return reportFailure(d.stderr, err, target, paths)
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
