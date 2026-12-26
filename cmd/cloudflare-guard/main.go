package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

const (
	cloudflareMCPPrefix  = "mcp__cloudflare__"
	cloudflareMCPExecute = "mcp__cloudflare__execute"
)

var (
	cloudflareMCPReadonlyTools = map[string]bool{"docs": true, "search": true, "whoami": true}
	autoApproveCommands        = map[string]bool{
		"gh pr merge --auto --merge":   true,
		"src pr merge --auto --squash": true,
		"src pr merge --auto --merge":  true,
	}
	reFastshBatchVar = regexp.MustCompile(`\$\{?(?:OUT|FILE)_`)
)

const autoApproveReason = "符合專案自動放行白名單的單一指令。"

func isFastshServer(name string) bool {
	return name == "fastsh" || strings.HasSuffix(name, "_fastsh")
}

func fastshDirectTool(name string) (string, bool) {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return "", false
	}
	idx := strings.LastIndex(rest, "__")
	if idx <= 0 || idx+2 >= len(rest) {
		return "", false
	}
	server := rest[:idx]
	tool := rest[idx+2:]
	if !isFastshServer(server) {
		return "", false
	}
	return tool, true
}

func unpackFastshArgs(raw any) (map[string]any, bool) {
	switch v := raw.(type) {
	case map[string]any:
		if v == nil {
			return nil, false
		}
		return v, true
	case string:
		var m map[string]any
		if err := json.Unmarshal([]byte(v), &m); err != nil || m == nil {
			return nil, false
		}
		return m, true
	default:
		return nil, false
	}
}

func optionalStringField(m map[string]any, key string) (string, bool) {
	v, exists := m[key]
	if !exists || v == nil {
		return "", true
	}
	s, ok := v.(string)
	return s, ok
}

func quoteFastshCwd(cwd string) (string, bool) {
	if strings.ContainsAny(cwd, "\r\n") {
		return "", false
	}
	if !strings.Contains(cwd, "'") {
		return "'" + cwd + "'", true
	}
	if !strings.Contains(cwd, `"`) {
		return `"` + cwd + `"`, true
	}
	return "", false
}

func decideFastshCommand(cmd, cwd, projectDir string) Decision {
	if strings.TrimSpace(cmd) == "" {
		return DecisionAsk
	}
	full := cmd
	if strings.TrimSpace(cwd) != "" {
		quoted, ok := quoteFastshCwd(cwd)
		if !ok {
			return DecisionAsk
		}
		full = "cd " + quoted + " && " + cmd
	}
	return Decide(Call{Kind: CallShell, Command: full, ProjectDir: projectDir})
}

func decideFastshMCP(tool string, rawArgs any, projectDir string) Decision {
	if tool == "session" {
		return DecisionAsk
	}
	m, ok := unpackFastshArgs(rawArgs)
	if !ok {
		return DecisionAsk
	}
	switch tool {
	case "run":
		cmd, ok := m["cmd"].(string)
		if !ok || strings.TrimSpace(cmd) == "" {
			return DecisionAsk
		}
		cwd, ok := optionalStringField(m, "cwd")
		if !ok {
			return DecisionAsk
		}
		return decideFastshCommand(cmd, cwd, projectDir)
	case "run_batch":
		topCwd, ok := optionalStringField(m, "cwd")
		if !ok {
			return DecisionAsk
		}
		count := 0
		if rawCmds, exists := m["cmds"]; exists && rawCmds != nil {
			arr, ok := rawCmds.([]any)
			if !ok {
				return DecisionAsk
			}
			for _, el := range arr {
				c, ok := el.(string)
				if !ok || strings.TrimSpace(c) == "" {
					return DecisionAsk
				}
				if reFastshBatchVar.MatchString(c) {
					return DecisionAsk
				}
				if decideFastshCommand(c, topCwd, projectDir) == DecisionAsk {
					return DecisionAsk
				}
				count++
			}
		}
		if rawJobs, exists := m["jobs"]; exists && rawJobs != nil {
			arr, ok := rawJobs.([]any)
			if !ok {
				return DecisionAsk
			}
			for _, el := range arr {
				jm, ok := el.(map[string]any)
				if !ok || jm == nil {
					return DecisionAsk
				}
				c, ok := jm["cmd"].(string)
				if !ok || strings.TrimSpace(c) == "" {
					return DecisionAsk
				}
				jobCwd, ok := optionalStringField(jm, "cwd")
				if !ok {
					return DecisionAsk
				}
				effCwd := topCwd
				if strings.TrimSpace(jobCwd) != "" {
					effCwd = jobCwd
				}
				if reFastshBatchVar.MatchString(c) {
					return DecisionAsk
				}
				if decideFastshCommand(c, effCwd, projectDir) == DecisionAsk {
					return DecisionAsk
				}
				count++
			}
		}
		if count == 0 {
			return DecisionAsk
		}
		return DecisionNone
	default:
		return DecisionAsk
	}
}

func antigravityProjectDir(raw map[string]any) string {
	if ws, ok := raw["workspacePaths"].([]any); ok && len(ws) > 0 {
		if p, ok := ws[0].(string); ok && strings.TrimSpace(p) != "" {
			return p
		}
	}
	if p, ok := raw["cwd"].(string); ok && strings.TrimSpace(p) != "" {
		return p
	}
	return ""
}

type claudeInput struct {
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
}

type claudeOutput struct {
	HookSpecificOutput struct {
		HookEventName            string   `json:"hookEventName"`
		PermissionDecision       Decision `json:"permissionDecision"`
		PermissionDecisionReason string   `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

func claudeAsk() *claudeOutput {
	var out claudeOutput
	out.HookSpecificOutput.HookEventName = "PreToolUse"
	out.HookSpecificOutput.PermissionDecision = DecisionAsk
	out.HookSpecificOutput.PermissionDecisionReason = askReason
	return &out
}

func claudeHook(stdin string) *claudeOutput {
	var in claudeInput
	if err := json.Unmarshal([]byte(stdin), &in); err != nil {
		return claudeAsk()
	}
	if in.ToolName == "" {
		return claudeAsk()
	}
	if tool, ok := strings.CutPrefix(in.ToolName, cloudflareMCPPrefix); ok {
		if cloudflareMCPReadonlyTools[tool] {
			return nil
		}
		return claudeAsk()
	}
	if tool, ok := fastshDirectTool(in.ToolName); ok {
		if decideFastshMCP(tool, in.ToolInput, os.Getenv("CLAUDE_PROJECT_DIR")) == DecisionAsk {
			return claudeAsk()
		}
		return nil
	}
	cmd, ok := in.ToolInput["command"].(string)
	if !ok {
		return claudeAsk()
	}
	if Decide(Call{Kind: CallShell, Command: cmd, ProjectDir: os.Getenv("CLAUDE_PROJECT_DIR")}) == DecisionAsk {
		return claudeAsk()
	}
	return nil
}

type antigravityDecision string

const (
	antigravityAllow       antigravityDecision = "allow"
	antigravityForceAsk    antigravityDecision = "force_ask"
	antigravityAutoApprove antigravityDecision = "auto_approve"
)

type antigravityOutput struct {
	Decision antigravityDecision `json:"decision"`
	Reason   string              `json:"reason,omitempty"`
}

func antigravityAsk() antigravityOutput {
	return antigravityOutput{Decision: antigravityForceAsk, Reason: askReason}
}

func antigravityHook(stdin string) antigravityOutput {
	var raw map[string]any
	if err := json.Unmarshal([]byte(stdin), &raw); err != nil {
		return antigravityAsk()
	}
	tc, ok := raw["toolCall"].(map[string]any)
	if !ok {
		return antigravityAsk()
	}
	name, _ := tc["name"].(string)
	args, _ := tc["args"].(map[string]any)
	projectDir := antigravityProjectDir(raw)

	if name == cloudflareMCPExecute {
		return antigravityAsk()
	}
	if tool, ok := fastshDirectTool(name); ok {
		if decideFastshMCP(tool, args, projectDir) == DecisionAsk {
			return antigravityAsk()
		}
		return antigravityOutput{Decision: antigravityAllow}
	}
	if name == "call_mcp_tool" {
		if args == nil {
			return antigravityAsk()
		}
		serverName, ok1 := args["ServerName"].(string)
		toolName, ok2 := args["ToolName"].(string)
		if !ok1 || strings.TrimSpace(serverName) == "" || !ok2 || strings.TrimSpace(toolName) == "" {
			return antigravityAsk()
		}
		if serverName == "cloudflare" {
			if cloudflareMCPReadonlyTools[toolName] {
				return antigravityOutput{Decision: antigravityAllow}
			}
			return antigravityAsk()
		}
		if isFastshServer(serverName) {
			if decideFastshMCP(toolName, args["Arguments"], projectDir) == DecisionAsk {
				return antigravityAsk()
			}
			return antigravityOutput{Decision: antigravityAllow}
		}
		return antigravityOutput{Decision: antigravityAllow}
	}
	if name == "run_command" {
		if args == nil {
			return antigravityAsk()
		}
		cmd, ok := args["CommandLine"].(string)
		if !ok {
			return antigravityAsk()
		}
		if Decide(Call{Kind: CallShell, Command: cmd}) == DecisionAsk {
			return antigravityAsk()
		}
		if autoApproveCommands[strings.TrimSpace(cmd)] {
			return antigravityOutput{Decision: antigravityAutoApprove, Reason: autoApproveReason}
		}
		return antigravityOutput{Decision: antigravityAllow}
	}
	return antigravityAsk()
}

func main() {
	adapter := "claude"
	if len(os.Args) > 1 {
		adapter = os.Args[1]
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		raw = nil
	}
	switch adapter {
	case "claude":
		if out := claudeHook(string(raw)); out != nil {
			b, _ := json.Marshal(out)
			_, _ = os.Stdout.Write(b)
		}
	case "antigravity":
		b, _ := json.Marshal(antigravityHook(string(raw)))
		_, _ = os.Stdout.Write(b)
	default:
		fmt.Fprintf(os.Stderr, "不認得的 adapter：%s\n", adapter)
		os.Exit(1)
	}
}
