package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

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

func runCmdBuffered(root, name string, args []string, extraEnv ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Dir = root
	if len(extraEnv) > 0 {
		c.Env = append(os.Environ(), extraEnv...)
	}
	out, err := c.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s 失敗：%w", name, strings.Join(args, " "), err)
	}
	return string(out), nil
}

func runGofmt(root string) (string, error) {
	list := exec.Command("go", "list", "-f", "{{.Dir}}", "./...")
	list.Dir = root
	out, err := list.Output()
	if err != nil {
		return "", fmt.Errorf("go list：%w", err)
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
		return "", fmt.Errorf("gofmt：%w", err)
	}
	if trimmed := strings.TrimSpace(string(unformatted)); trimmed != "" {
		return "", fmt.Errorf("這些檔案要執行 gofmt -w：\n%s", trimmed)
	}
	return "", nil
}

func runGolangciLint(root string) (string, error) {
	cacheDir, cleanup, err := golangciLintCacheDir(os.LookupEnv, os.UserCacheDir, os.TempDir())
	if err != nil {
		return "", err
	}
	defer cleanup()
	name, args, extraEnv := golangciLintCommand(os.Getenv("GOLANGCI_LINT"), cacheDir)
	return runCmdBuffered(root, name, args, extraEnv...)
}

func runLayoutcheck(root string) (string, error) {
	if bin := os.Getenv("LAYOUTCHECK"); bin != "" {
		return runCmdBuffered(root, bin, nil)
	}
	return runCmdBuffered(root, "go", []string{"run", "./cmd/layoutcheck"})
}

func runMygoVet(root string) (string, error) {
	if bin := os.Getenv("MYGO"); bin != "" {
		return runCmdBuffered(root, bin, []string{"vet", "."})
	}
	return runCmdBuffered(root, "go", []string{"tool", "mygo", "vet", "."})
}

func runNonIOSTests(root string) (string, error) {
	listCmd := exec.Command("go", "list", "./...")
	listCmd.Dir = root
	var listErr bytes.Buffer
	listCmd.Stderr = &listErr
	listOut, err := listCmd.Output()
	if err != nil {
		return listErr.String() + string(listOut), fmt.Errorf("go list ./... 失敗：%w", err)
	}
	var pkgs []string
	for line := range strings.Lines(string(listOut)) {
		p := strings.TrimSpace(line)
		if p == "" || strings.HasSuffix(p, "/app/ios") {
			continue
		}
		pkgs = append(pkgs, p)
	}
	args := append([]string{"test", "-skip", "^TestSeededReadsStayUnderTheLatencyLimit$"}, pkgs...)
	return runCmdBuffered(root, "go", args, testTempDirEnv()...)
}

func runLatencyTest(root string) (string, error) {
	return runCmdBuffered(root, "go", []string{"test", "-count=1", "-run", "^TestSeededReadsStayUnderTheLatencyLimit$", "./ledger"}, testTempDirEnv()...)
}

type parallelStep struct {
	name string
	run  func(root string) (string, error)
}

func runParallelSteps(root string, steps []parallelStep) error {
	type outcome struct {
		out string
		err error
	}
	results := make([]outcome, len(steps))
	var wg sync.WaitGroup
	for i, step := range steps {
		wg.Add(1)
		go func(idx int, s parallelStep) {
			defer wg.Done()
			out, err := s.run(root)
			results[idx] = outcome{out: out, err: err}
		}(i, step)
	}
	wg.Wait()
	for i, step := range steps {
		fmt.Printf("\n▶ %s\n", step.name)
		if results[i].out != "" {
			fmt.Print(results[i].out)
			if !strings.HasSuffix(results[i].out, "\n") {
				fmt.Println()
			}
		}
		if results[i].err != nil {
			return results[i].err
		}
	}
	return nil
}

func inProcessStaticSteps() []parallelStep {
	return []parallelStep{
		{name: "comments", run: func(r string) (string, error) { return "", runComments(r, nil) }},
		{name: "avoid words", run: func(r string) (string, error) { return "", runAvoidWords(r, nil) }},
		{name: "doc sizes", run: func(r string) (string, error) { return "", runDocSizes(r) }},
		{name: "privacy", run: func(r string) (string, error) { return "", runPrivacyGuard(r) }},
		{name: "ui kit", run: func(r string) (string, error) { return "", runUIKit(r) }},
	}
}

func externalStaticSteps() []parallelStep {
	return []parallelStep{
		{name: "gofmt", run: runGofmt},
		{name: "golangci-lint", run: runGolangciLint},
		{name: "actionlint", run: runActionlint},
		{name: "layout tests", run: runLayoutcheck},
	}
}

func windowsBuildSteps() []parallelStep {
	return []parallelStep{
		{name: "GOOS=windows go build", run: func(root string) (string, error) {
			return runCmdBuffered(root, "go", []string{"build", "./..."}, "GOOS=windows")
		}},
		{name: "GOOS=windows go test -c", run: runWindowsTestCompile},
	}
}

func runStatic(root string) error {
	steps := append(inProcessStaticSteps(), externalStaticSteps()...)
	mygoVet := parallelStep{name: "mygo vet", run: runMygoVet}
	if runtime.NumCPU() > 2 {
		return runParallelSteps(root, append(steps, mygoVet))
	}
	if err := runParallelSteps(root, steps); err != nil {
		return err
	}
	return runParallelSteps(root, []parallelStep{mygoVet})
}

func runWindows(root string) error {
	out, err := runCmdBuffered(root, "go", []string{"build", "./..."}, "GOOS=windows")
	fmt.Printf("\n▶ GOOS=windows go build\n")
	if out != "" {
		fmt.Print(out)
		if !strings.HasSuffix(out, "\n") {
			fmt.Println()
		}
	}
	if err != nil {
		return err
	}
	out, err = runWindowsTestCompile(root)
	fmt.Printf("\n▶ GOOS=windows go test -c\n")
	if out != "" {
		fmt.Print(out)
		if !strings.HasSuffix(out, "\n") {
			fmt.Println()
		}
	}
	return err
}

func runWindowsTestCompile(root string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "kuramai-win-test-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	pkgs := []string{"./sync", "./cliproto", "./cmd/kuramai"}
	outs := make([]string, len(pkgs))
	errs := make([]error, len(pkgs))
	var wg sync.WaitGroup
	for i, pkg := range pkgs {
		wg.Add(1)
		go func(idx int, p string) {
			defer wg.Done()
			outs[idx], errs[idx] = runCmdBuffered(root, "go", []string{"test", "-c", "-o", tmpDir, p}, "GOOS=windows")
		}(i, pkg)
	}
	wg.Wait()
	var out strings.Builder
	var firstErr error
	for i := range pkgs {
		out.WriteString(outs[i])
		if errs[i] != nil && firstErr == nil {
			firstErr = errs[i]
		}
	}
	return out.String(), firstErr
}

func dispatch(root string, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "comments":
			return runComments(root, args[1:])
		case "avoid-words":
			return runAvoidWords(root, args[1:])
		case "doc-sizes":
			return runDocSizes(root)
		case "privacy-guard":
			return runPrivacyGuard(root)
		case "ui-kit":
			return runUIKit(root)
		case "static":
			return runStatic(root)
		case "windows":
			return runWindows(root)
		case "test-shard":
			return runShardedTest(root, args[1:])
		default:
			return fmt.Errorf("不認得的子指令 %s，可用：comments、avoid-words、doc-sizes、privacy-guard、ui-kit、static、windows、test-shard", args[0])
		}
	}
	if err := runStatic(root); err != nil {
		return err
	}
	phase2 := append([]parallelStep{
		{name: "go test (other)", run: runNonIOSTests},
		{name: "go test (app/ios sharded)", run: func(r string) (string, error) {
			return runShardedTestBuffered(r, []string{"./app/ios"})
		}},
	}, windowsBuildSteps()...)
	if err := runParallelSteps(root, phase2); err != nil {
		return err
	}
	if err := runParallelSteps(root, []parallelStep{{name: "ledger latency", run: runLatencyTest}}); err != nil {
		return err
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
