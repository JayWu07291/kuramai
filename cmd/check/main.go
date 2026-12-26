package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

func readRepoFile(root string) func(string) (string, error) {
	return func(rel string) (string, error) {
		b, err := os.ReadFile(filepath.Join(root, rel))
		return string(b), err
	}
}

type ratchetConfig[T any] struct {
	baselinePath string
	update       bool
	fingerprint  func(T) string
	formatItem   func(file string, item T) string
	unit         string
	updateUnit   string
	addedTitle   string
	removedTitle string
	okLabel      string
}

func runRatchet[T any](root string, current map[string][]T, cfg ratchetConfig[T]) error {
	raw, err := os.ReadFile(filepath.Join(root, cfg.baselinePath))
	if err != nil {
		return err
	}
	var base checkutil.Baseline
	if err := json.Unmarshal(raw, &base); err != nil {
		return err
	}
	if cfg.update {
		next := checkutil.Lowered(base, current, cfg.fingerprint)
		fmt.Printf("baseline：%d → %d %s\n", checkutil.Total(base), checkutil.Total(next), cfg.updateUnit)
		return os.WriteFile(filepath.Join(root, cfg.baselinePath), []byte(checkutil.FormatBaseline(next)), 0o644)
	}
	added, removed := checkutil.Compare(base, current, cfg.fingerprint)
	if len(added) > 0 {
		var lines []string
		for _, f := range sortedKeys(added) {
			for _, item := range added[f] {
				lines = append(lines, cfg.formatItem(f, item))
			}
		}
		return fmt.Errorf("%s\n%s", cfg.addedTitle, strings.Join(lines, "\n"))
	}
	if len(removed) > 0 {
		var lines []string
		for _, f := range sortedKeys(removed) {
			lines = append(lines, fmt.Sprintf("%s：少了 %d %s", f, removed[f], cfg.unit))
		}
		return fmt.Errorf("%s\n%s", cfg.removedTitle, strings.Join(lines, "\n"))
	}
	fmt.Printf("%s %d %s，都在 baseline 裡。\n", cfg.okLabel, checkutil.Total(base), cfg.unit)
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func runCmd(root, name string, args []string, extraEnv ...string) error {
	c := exec.Command(name, args...)
	c.Dir = root
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Stdin = os.Stdin
	if len(extraEnv) > 0 {
		c.Env = append(os.Environ(), extraEnv...)
	}
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s %s 失敗：%w", name, strings.Join(args, " "), err)
	}
	return nil
}

func runGofmt(root string) error {
	list := exec.Command("go", "list", "-f", "{{.Dir}}", "./...")
	list.Dir = root
	out, err := list.Output()
	if err != nil {
		return fmt.Errorf("go list：%w", err)
	}
	var dirs []string
	for line := range strings.Lines(string(out)) {
		d := strings.TrimSpace(line)
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	args := append([]string{"-l"}, dirs...)
	fmtCmd := exec.Command("gofmt", args...)
	fmtCmd.Dir = root
	unformatted, err := fmtCmd.Output()
	if err != nil {
		return fmt.Errorf("gofmt：%w", err)
	}
	if trimmed := strings.TrimSpace(string(unformatted)); trimmed != "" {
		return fmt.Errorf("這些檔案要執行 gofmt -w：\n%s", trimmed)
	}
	return nil
}

func runGolangciLint(root string) error {
	cacheDir, cleanup, err := golangciLintCacheDir(os.LookupEnv, os.UserCacheDir, os.TempDir())
	if err != nil {
		return err
	}
	defer cleanup()
	name, args, extraEnv := golangciLintCommand(os.Getenv("GOLANGCI_LINT"), cacheDir)
	return runCmd(root, name, args, extraEnv...)
}

type checkStep struct {
	name string
	run  func(root string) error
}

func allSteps() []checkStep {
	return []checkStep{
		{name: "comments", run: func(root string) error { return runComments(root, nil) }},
		{name: "avoid words", run: func(root string) error { return runAvoidWords(root, nil) }},
		{name: "adr r15", run: runADRR15},
		{name: "doc sizes", run: runDocSizes},
		{name: "privacy", run: func(root string) error { return runPrivacyGuard(root, nil) }},
		{name: "ui kit", run: runUIKit},
		{name: "gofmt", run: runGofmt},
		{name: "golangci-lint", run: runGolangciLint},
		{name: "actionlint", run: func(root string) error {
			return runCmd(root, "go", []string{"tool", "-modfile=tools/go.mod", "actionlint"})
		}},
		{name: "layout tests", run: func(root string) error {
			return runCmd(root, "go", []string{"run", "./cmd/layoutcheck"})
		}},
		{name: "mygo vet", run: func(root string) error { return runCmd(root, "go", []string{"tool", "mygo", "vet", "."}) }},
		{name: "go test", run: func(root string) error { return runCmd(root, "go", []string{"test", "./..."}) }},
		{name: "GOOS=windows go build", run: func(root string) error {
			return runCmd(root, "go", []string{"build", "./..."}, "GOOS=windows")
		}},
		{name: "GOOS=windows go test -c", run: runWindowsTestCompile},
	}
}

func runWindowsTestCompile(root string) error {
	tmpDir, err := os.MkdirTemp("", "kuramai-win-test-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	for _, pkg := range []string{"./sync", "./cmd/kuramai"} {
		if err := runCmd(root, "go", []string{"test", "-c", "-o", tmpDir, pkg}, "GOOS=windows"); err != nil {
			return err
		}
	}
	return nil
}

func dispatch(root string, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "comments":
			return runComments(root, args[1:])
		case "avoid-words":
			return runAvoidWords(root, args[1:])
		case "adr-r15":
			return runADRR15(root)
		case "doc-sizes":
			return runDocSizes(root)
		case "privacy-guard":
			return runPrivacyGuard(root, args[1:])
		case "ui-kit":
			return runUIKit(root)
		default:
			return fmt.Errorf("不認得的子指令 %s，可用：comments、avoid-words、adr-r15、doc-sizes、privacy-guard、ui-kit", args[0])
		}
	}
	for _, step := range allSteps() {
		fmt.Printf("\n▶ %s\n", step.name)
		if err := step.run(root); err != nil {
			return err
		}
	}
	fmt.Println("\n✓ go run ./cmd/check 全部通過")
	return nil
}

func main() {
	root, err := checkutil.RepoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := dispatch(root, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
