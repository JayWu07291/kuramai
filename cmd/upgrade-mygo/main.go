package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

const (
	mygoModule = "github.com/egoist/mygo"
	mygoTool   = "github.com/egoist/mygo/cmd/mygo"
)

var versionPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)

type upgradeOptions struct {
	version string
	dryRun  bool
	lang    string
}

type commandStep struct {
	label string
	cmd   string
	args  []string
}

func parseLang(val string) (string, error) {
	if val != "en" && val != "zh" {
		return "", fmt.Errorf("--lang 只接受 en 或 zh，收到 %q", val)
	}
	return val, nil
}

func parseUpgradeArgs(argv []string) (upgradeOptions, error) {
	opts := upgradeOptions{lang: "en"}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch {
		case arg == "--dry-run":
			opts.dryRun = true
		case arg == "--lang":
			val := ""
			if i+1 < len(argv) {
				i++
				val = argv[i]
			}
			lang, err := parseLang(val)
			if err != nil {
				return opts, err
			}
			opts.lang = lang
		case strings.HasPrefix(arg, "--lang="):
			lang, err := parseLang(strings.TrimPrefix(arg, "--lang="))
			if err != nil {
				return opts, err
			}
			opts.lang = lang
		case strings.HasPrefix(arg, "-"):
			return opts, fmt.Errorf("不認得的旗標 %s", arg)
		case opts.version == "":
			opts.version = arg
		default:
			return opts, fmt.Errorf("多餘的參數 %s", arg)
		}
	}
	if !versionPattern.MatchString(opts.version) {
		return opts, fmt.Errorf("用法：go run ./cmd/upgrade-mygo <vX.Y.Z[-prerelease]> [--lang en|zh] [--dry-run]")
	}
	return opts, nil
}

func buildUpgradePlan(opts upgradeOptions) []commandStep {
	return []commandStep{
		{label: fmt.Sprintf("升級 %s@%s", mygoModule, opts.version), cmd: "go", args: []string{"get", mygoModule + "@" + opts.version}},
		{label: fmt.Sprintf("同步 CLI tool %s@%s", mygoTool, opts.version), cmd: "go", args: []string{"get", "-tool", mygoTool + "@" + opts.version}},
		{label: "整理 go.mod 與 go.sum", cmd: "go", args: []string{"mod", "tidy"}},
		{label: "安裝／更新官方 MyGo Skills", cmd: "go", args: []string{"tool", "mygo", "install-skills"}},
		{label: fmt.Sprintf("預熱新版本文件查詢快取（%s）", opts.lang), cmd: "go", args: []string{"run", "./cmd/mygodocs", "warmup", "--rebuild", "--lang", opts.lang}},
	}
}

func main() {
	opts, err := parseUpgradeArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	root, err := checkutil.RepoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, step := range buildUpgradePlan(opts) {
		fmt.Printf("\n▶ %s\n", step.label)
		if opts.dryRun {
			fmt.Printf("  [dry-run] %s %s\n", step.cmd, strings.Join(step.args, " "))
			continue
		}
		c := exec.Command(step.cmd, step.args...)
		c.Dir = root
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		c.Stdin = os.Stdin
		if err := c.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "\n✗ %s %s 失敗：%v\n", step.cmd, strings.Join(step.args, " "), err)
			os.Exit(1)
		}
	}
	fmt.Printf("\n✓ 已將 MyGo 對齊至 %s 並更新官方 Skills 與文件查詢快取。\n", opts.version)
	fmt.Println("\n建議後續檢查：")
	fmt.Println("  1. 預覽 UI 遷移差異：go tool mygo migrate-ui .")
	fmt.Println("  2. 執行靜態與 UI 檢查：go tool mygo vet ./...")
	if _, err := os.Stat(filepath.Join(root, "app/mygo-fixes.patch")); err == nil {
		fmt.Println("  3. 核對本機 patch：確認 app/mygo-fixes.patch 對新版本仍適用或已上游化")
	}
	fmt.Println("  4. 執行完整驗證：go run ./cmd/check")
}
