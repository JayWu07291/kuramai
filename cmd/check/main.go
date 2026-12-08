package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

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
	if bin := os.Getenv("GOLANGCI_LINT"); bin != "" {
		return runCmd(root, bin, []string{"run", "./..."})
	}
	return runCmd(root, "go", []string{"tool", "-modfile=tools/go.mod", "golangci-lint", "run", "./..."})
}

type checkStep struct {
	name string
	run  func(root string) error
}

func allSteps() []checkStep {
	return []checkStep{
		{name: "comments", run: func(root string) error { return runComments(root, nil) }},
		{name: "avoid words", run: func(root string) error { return runAvoidWords(root, nil) }},
		{name: "doc sizes", run: runDocSizes},
		{name: "privacy", run: func(root string) error { return runPrivacyGuard(root, nil) }},
		{name: "gofmt", run: runGofmt},
		{name: "golangci-lint", run: runGolangciLint},
		{name: "actionlint", run: func(root string) error {
			return runCmd(root, "go", []string{"tool", "-modfile=tools/go.mod", "actionlint"})
		}},
		{name: "layout tests", run: func(root string) error {
			return runCmd(root, "go", []string{"run", "./cmd/layoutcheck"})
		}},
		{name: "go vet", run: func(root string) error { return runCmd(root, "go", []string{"vet", "./..."}) }},
		{name: "go test", run: func(root string) error { return runCmd(root, "go", []string{"test", "./..."}) }},
		{name: "GOOS=windows go build", run: func(root string) error {
			return runCmd(root, "go", []string{"build", "./..."}, "GOOS=windows")
		}},
	}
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
			return runPrivacyGuard(root, args[1:])
		default:
			return fmt.Errorf("不認得的子指令 %s，可用：comments、avoid-words、doc-sizes、privacy-guard", args[0])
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
