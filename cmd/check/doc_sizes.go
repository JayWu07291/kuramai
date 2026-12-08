package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

const (
	docSizeBaselinePath = "cmd/check/doc-size-baseline.json"
	docRulesHint        = "先以 lint、型別或測試強制執行規則，再決定是否新增散文"
	agentsMDPath        = "AGENTS.md"
	agentsMDLimit       = 24000
)

var (
	agentDocsOutside = map[string]bool{
		agentsMDPath:          true,
		"CODING_STANDARDS.md": true,
	}
	reDocsAgentsFile = regexp.MustCompile(`^docs/agents/[^/]+\.md$`)
)

func isAgentDoc(p string) bool {
	return agentDocsOutside[p] || reDocsAgentsFile.MatchString(p)
}

func forbiddenInstructionFiles(files []string) []string {
	var problems []string
	for _, f := range files {
		if strings.HasPrefix(f, ".claude/worktrees/") {
			continue
		}
		switch {
		case f == "CLAUDE.md" || strings.HasSuffix(f, "/CLAUDE.md"):
			problems = append(problems, fmt.Sprintf("%s：禁止建立 CLAUDE.md，統一寫在根目錄 AGENTS.md。", f))
		case strings.HasSuffix(f, "/AGENTS.md"):
			problems = append(problems, fmt.Sprintf("%s：禁止在子目錄建立 AGENTS.md（Antigravity 不讀子目錄規則檔）。", f))
		}
	}
	sort.Strings(problems)
	return problems
}

func docSizeProblems(baseline, sizes map[string]int) []string {
	fileSet := map[string]bool{}
	for f := range baseline {
		fileSet[f] = true
	}
	for f := range sizes {
		fileSet[f] = true
	}
	files := sortedKeys(fileSet)
	var problems []string
	for _, f := range files {
		allowed, hasAllowed := baseline[f]
		size, hasSize := sizes[f]
		switch {
		case !hasSize:
			problems = append(problems, fmt.Sprintf("%s：基準 %d bytes，檔案已不存在。在同一個 PR 從 %s 刪除這一筆。", f, allowed, docSizeBaselinePath))
		case !hasAllowed:
			problems = append(problems, fmt.Sprintf("%s：沒有基準，現在 %d bytes。先照 %s判斷內容該放哪裡，再在同一個 PR 於 %s 加上這一筆，PR 內文寫出理由。", f, size, docRulesHint, docSizeBaselinePath))
		case size > allowed:
			problems = append(problems, fmt.Sprintf("%s：基準 %d bytes，現在 %d bytes。先照 %s判斷新內容該放哪裡。真的要加時，在同一個 PR 調高 %s，PR 內文寫出理由。", f, allowed, size, docRulesHint, docSizeBaselinePath))
		case size < allowed:
			problems = append(problems, fmt.Sprintf("%s：基準 %d bytes，現在 %d bytes。在同一個 PR 把 %s 的基準調低到 %d。", f, allowed, size, docSizeBaselinePath, size))
		}
	}
	if size, ok := sizes[agentsMDPath]; ok && size > agentsMDLimit {
		problems = append(problems, fmt.Sprintf("%s：上限 %d bytes，現在 %d bytes。Antigravity 會截斷超過的部分，調高基準也不能超過。照 %s把內容搬到其他地方。", agentsMDPath, agentsMDLimit, size, docRulesHint))
	}
	return problems
}

func runDocSizes(root string) error {
	allFiles, err := checkutil.RepoFiles(root)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(root, docSizeBaselinePath))
	if err != nil {
		return err
	}
	var baseline map[string]int
	if err := json.Unmarshal(raw, &baseline); err != nil {
		return err
	}
	sizes := map[string]int{}
	for _, f := range allFiles {
		if !isAgentDoc(f) {
			continue
		}
		info, err := os.Stat(filepath.Join(root, f))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		sizes[f] = int(info.Size())
	}
	problems := append(forbiddenInstructionFiles(allFiles), docSizeProblems(baseline, sizes)...)
	if len(problems) > 0 {
		return fmt.Errorf("指引大小檢查失敗：\n%s", strings.Join(problems, "\n"))
	}
	fmt.Printf("Agent 指引 %d 份，大小都和基準相同。\n", len(baseline))
	return nil
}
