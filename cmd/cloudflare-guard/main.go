package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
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
)

const autoApproveReason = "符合專案自動放行白名單的單一指令。"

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

func antigravityProjectDir() string {
	if dir := os.Getenv("CLAUDE_PROJECT_DIR"); dir != "" {
		return dir
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	return dir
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

	if name == cloudflareMCPExecute {
		return antigravityAsk()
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
		if Decide(Call{Kind: CallShell, Command: cmd, ProjectDir: antigravityProjectDir()}) == DecisionAsk {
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
