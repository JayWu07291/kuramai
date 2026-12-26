package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

var (
	reInlineCode     = regexp.MustCompile("`[^`]*`")
	reFullwidthParen = regexp.MustCompile(`（[^）]*）`)
	reASCIIParen     = regexp.MustCompile(`\([^)]*\)`)
	reClauseSplit    = regexp.MustCompile(`[。！？；：，]`)
	reCompoundYu     = regexp.MustCompile(`參與`)
	reR15WithConj    = regexp.MustCompile(`、[^、]{1,10}[與或]`)
)

type adrR15Hit struct {
	Line int
	Text string
}

func hasR15Enumeration(clause string) bool {
	if strings.Count(clause, "、") >= 2 {
		return true
	}
	return reR15WithConj.MatchString(reCompoundYu.ReplaceAllString(clause, ""))
}

func adrR15HitsIn(source string) []adrR15Hit {
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	inFence := false
	var hits []adrR15Hit
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence || trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		cleaned := reInlineCode.ReplaceAllString(trimmed, "_")
		cleaned = reFullwidthParen.ReplaceAllString(cleaned, "")
		cleaned = reASCIIParen.ReplaceAllString(cleaned, "")
		for _, clause := range reClauseSplit.Split(cleaned, -1) {
			if hasR15Enumeration(clause) {
				hits = append(hits, adrR15Hit{Line: i + 1, Text: trimmed})
				break
			}
		}
	}
	return hits
}

func adrScannedFiles(allFiles []string) []string {
	var out []string
	for _, f := range allFiles {
		if strings.HasPrefix(f, "docs/adr/") && strings.HasSuffix(f, ".md") {
			out = append(out, f)
		}
	}
	return out
}

func runADRR15(root string) error {
	allFiles, err := checkutil.RepoFiles(root)
	if err != nil {
		return err
	}
	current, err := checkutil.ScanFiles(adrScannedFiles(allFiles), readRepoFile(root), func(_ string, source string) []adrR15Hit {
		return adrR15HitsIn(source)
	})
	if err != nil {
		return err
	}
	var problems []string
	for _, f := range sortedKeys(current) {
		for _, h := range current[f] {
			problems = append(problems, fmt.Sprintf("%s:%d\t%s", f, h.Line, h.Text))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("這些 ADR 句子違反 ste-zht R15（三個以上並列項改用列表）：\n%s", strings.Join(problems, "\n"))
	}
	fmt.Println("ADR 沒有 3 項以上頓號並列長句。")
	return nil
}
