package checkutil

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func RepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("找不到 go.mod")
		}
		dir = parent
	}
}

func RepoFiles(root string) ([]string, error) {
	cmd := exec.Command("git", "ls-files", "--cached", "--others", "--exclude-standard")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files：%w", err)
	}
	var files []string
	for line := range strings.Lines(string(out)) {
		f := strings.TrimSpace(line)
		if f == "" {
			continue
		}
		f = filepath.ToSlash(f)
		if strings.HasPrefix(f, ".claude/worktrees/") {
			continue
		}
		files = append(files, f)
	}
	return files, nil
}
