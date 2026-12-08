package main

import (
	"strings"
	"testing"
)

func TestForbiddenInstructionFiles(t *testing.T) {
	problems := forbiddenInstructionFiles([]string{"AGENTS.md", "CLAUDE.md", "sub/AGENTS.md", ".claude/worktrees/x/CLAUDE.md"})
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want 2", problems)
	}
}

func TestDocSizeProblems(t *testing.T) {
	base := map[string]int{"AGENTS.md": 100, "old.md": 50}
	sizes := map[string]int{"AGENTS.md": 25000, "new.md": 10}
	problems := docSizeProblems(base, sizes)
	joined := strings.Join(problems, "\n")
	for _, want := range []string{"old.md", "new.md", "AGENTS.md：上限 24000"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}
