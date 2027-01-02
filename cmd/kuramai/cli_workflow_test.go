package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var reWorkflowCLI = regexp.MustCompile(`&\s+[^\r\n]*kuramai\.exe['"]?\)?\s+([^\r\n]+)`)

func extractCLIWorkflowCommands(raw string) [][]string {
	var cmds [][]string
	for line := range strings.Lines(raw) {
		m := reWorkflowCLI.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		fields := strings.Fields(m[1])
		if len(fields) > 0 {
			cmds = append(cmds, fields)
		}
	}
	return cmds
}

func TestCLIWorkflowVerifyCommandsWork(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "cli.yml"))
	if err != nil {
		t.Fatal(err)
	}
	cmds := extractCLIWorkflowCommands(string(raw))
	if len(cmds) == 0 {
		t.Fatal(".github/workflows/cli.yml 沒有找到任何 kuramai.exe 驗證指令")
	}
	for _, args := range cmds {
		h := newHarness(t)
		code, stdout, stderr := h.run(args...)
		if code != 0 {
			t.Errorf(".github/workflows/cli.yml 的驗證指令 %v 失敗（exit %d）：stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}

	pastBroken := extractCLIWorkflowCommands(`& (Join-Path $verifyDir 'kuramai.exe') list --env test`)
	if len(pastBroken) != 1 {
		t.Fatalf("應抽出 1 條舊版指令，得到 %v", pastBroken)
	}
	h := newHarness(t)
	if code, _, _ := h.run(pastBroken[0]...); code == 0 {
		t.Errorf("舊版無效指令 %v 應失敗，卻回傳 exit 0", pastBroken[0])
	}
}
