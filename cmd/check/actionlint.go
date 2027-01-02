package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func flattenParallelStepsYAML(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	changed := false
	out := make([]string, len(lines))
	copy(out, lines)

	for i := 0; i < len(out); i++ {
		trimmed := strings.TrimSpace(out[i])
		if trimmed != "- parallel:" {
			continue
		}
		parentIndent := leadingSpaces(out[i])
		childIndent := -1
		end := i + 1
		for end < len(out) {
			if strings.TrimSpace(out[end]) == "" {
				end++
				continue
			}
			ind := leadingSpaces(out[end])
			if ind <= parentIndent {
				break
			}
			if childIndent < 0 {
				childIndent = ind
			}
			end++
		}
		if childIndent <= parentIndent {
			continue
		}
		shift := childIndent - parentIndent
		out[i] = ""
		for j := i + 1; j < end; j++ {
			if strings.TrimSpace(out[j]) == "" {
				continue
			}
			if leadingSpaces(out[j]) >= shift {
				out[j] = out[j][shift:]
			}
		}
		changed = true
	}
	return strings.Join(out, "\n"), changed
}

func leadingSpaces(line string) int {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	return n
}

func runActionlint(root string) (string, error) {
	return runActionlintWithModRoot(root, root)
}

func runActionlintWithModRoot(workRoot, modRoot string) (string, error) {
	wfDir := filepath.Join(workRoot, ".github", "workflows")
	entries, err := os.ReadDir(wfDir)
	if err != nil {
		if os.IsNotExist(err) {
			return runActionlintArgs(workRoot, modRoot, nil)
		}
		return "", fmt.Errorf("讀取 %s：%w", wfDir, err)
	}

	type workflowFile struct {
		name    string
		content string
	}
	files := make([]workflowFile, 0, len(entries))
	needsFlatten := false
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(wfDir, name))
		if err != nil {
			return "", err
		}
		flattened, changed := flattenParallelStepsYAML(string(raw))
		if changed {
			needsFlatten = true
		}
		files = append(files, workflowFile{name: name, content: flattened})
	}
	if !needsFlatten {
		return runActionlintArgs(workRoot, modRoot, nil)
	}

	tmpDir, err := os.MkdirTemp("", "kuramai-actionlint-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	tmpWF := filepath.Join(tmpDir, ".github", "workflows")
	if err := os.MkdirAll(tmpWF, 0o755); err != nil {
		return "", err
	}
	args := make([]string, 0, len(files))
	for _, f := range files {
		p := filepath.Join(tmpWF, f.name)
		if err := os.WriteFile(p, []byte(f.content), 0o644); err != nil {
			return "", err
		}
		args = append(args, p)
	}
	out, err := runActionlintArgs(workRoot, modRoot, args)
	out = strings.ReplaceAll(out, tmpWF+string(filepath.Separator), filepath.Join(".github", "workflows")+string(filepath.Separator))
	return out, err
}

func runActionlintArgs(workRoot, modRoot string, files []string) (string, error) {
	if bin := os.Getenv("ACTIONLINT"); bin != "" {
		return runCmdBuffered(workRoot, bin, files)
	}
	args := append([]string{"tool", "-modfile=tools/go.mod", "actionlint"}, files...)
	return runCmdBuffered(modRoot, "go", args)
}
