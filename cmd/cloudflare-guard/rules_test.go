package main

import (
	"testing"
)

func TestDecideCloudflareAndR2CLI(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want Decision
	}{
		{"cf r2 list", "cf r2 bucket list", DecisionNone},
		{"cf r2 object get", "cf r2 object get my-bucket/key", DecisionNone},
		{"cf r2 object put", "cf r2 object put my-bucket/key --file a", DecisionAsk},
		{"cf r2 bucket delete", "cf r2 bucket delete test-bucket", DecisionAsk},
		{"cf d1 query even test", "cf d1 query kuramai-test --sql 'SELECT 1'", DecisionAsk},
		{"cf dry-run", "cf r2 object put my-bucket/key --dry-run", DecisionNone},
		{"wrangler whoami", "wrangler whoami", DecisionNone},
		{"wrangler deploy", "wrangler deploy", DecisionAsk},
		{"aws s3 ls", "aws s3 ls s3://bucket", DecisionNone},
		{"aws s3 cp", "aws s3 cp a s3://bucket/a", DecisionAsk},
		{"aws s3 rm", "aws s3 rm s3://bucket/a", DecisionAsk},
		{"aws s3api list-objects-v2", "aws s3api list-objects-v2 --bucket b", DecisionNone},
		{"aws s3api put-object", "aws s3api put-object --bucket b --key k", DecisionAsk},
		{"rclone ls", "rclone ls r2:bucket", DecisionNone},
		{"rclone sync", "rclone sync ./a r2:bucket", DecisionAsk},
		{"curl get r2", "curl -s https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionNone},
		{"curl put r2", "curl -T a.enc https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl delete r2", "curl -X DELETE https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl non-r2 post", "curl -X POST https://example.com/api -d '{}'", DecisionNone},
		{"quoted ask inside bash", `bash -lc "aws s3 rm s3://b/k"`, DecisionAsk},
		{"git commit message ignored", `git commit -m "remove wrangler deploy and kuramai sync"`, DecisionNone},
		{"git commit subshell in message not ignored", `git commit -m "$(aws s3 rm s3://b/k)"`, DecisionAsk},
		{"quoted heredoc cat ignored", "cat > notes.md <<'EOF'\nwrangler deploy\nkuramai sync --env prod\nEOF", DecisionNone},
		{"unquoted heredoc not ignored", "cat > notes.md <<EOF\nwrangler deploy\nEOF", DecisionAsk},
		{"heredoc with bash executor not ignored", "cat > run.sh <<'EOF'\nwrangler deploy\nEOF\nbash run.sh", DecisionAsk},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Decide(Call{Kind: CallShell, Command: tc.cmd}); got != tc.want {
				t.Errorf("Decide(%q) = %q, want %q", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestDecideKuramaiCLI(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want Decision
	}{
		{"prod read-only list", "kuramai --env prod list", DecisionNone},
		{"prod read-only list with sync", "kuramai --env prod list --sync", DecisionNone},
		{"prod read-only balance", "kuramai --env=prod balance --sync", DecisionNone},
		{"prod read-only snapshots", "kuramai --env prod snapshots", DecisionNone},
		{"prod snapshots restore asks", "kuramai --env prod snapshots restore 5", DecisionAsk},
		{"prod sync asks", "kuramai --env prod sync", DecisionAsk},
		{"prod init asks", "kuramai --env prod init", DecisionAsk},
		{"prod pair asks", "kuramai --env prod pair", DecisionAsk},
		{"prod rotate-key asks", "kuramai --env prod rotate-key", DecisionAsk},
		{"prod add asks", "kuramai --env prod add --amount 100", DecisionAsk},
		{"prod unknown subcommand asks", "kuramai --env prod frobnicate", DecisionAsk},
		{"missing env treated as prod for write", "kuramai sync", DecisionAsk},
		{"missing env treated as prod for read", "kuramai list", DecisionNone},
		{"both prod and test treated as prod", "kuramai --env test --env prod sync", DecisionAsk},
		{"explicit test write deferred to normal rules", "kuramai --env test sync", DecisionNone},
		{"explicit test init deferred to normal rules", "kuramai --env=test init", DecisionNone},
		{"explicit test chained with cloud write asks", "kuramai --env test sync && wrangler deploy", DecisionAsk},
		{"go run cmd/kuramai prod sync asks", "go run ./cmd/kuramai --env prod sync", DecisionAsk},
		{"go run cmd/kuramai test sync deferred", "go run ./cmd/kuramai --env test sync", DecisionNone},
		{"kuramai unknown flag before subcommand asks", "kuramai --config list delete --env prod", DecisionAsk},
		{"kuramai prod delete with dry-run still asks", "kuramai delete --env prod --dry-run", DecisionAsk},
		{"kuramai help deferred", "kuramai --help", DecisionNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Decide(Call{Kind: CallShell, Command: tc.cmd}); got != tc.want {
				t.Errorf("Decide(%q) = %q, want %q", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestAdapters(t *testing.T) {
	if out := claudeHook(`{"tool_name":"mcp__cloudflare__execute"}`); out == nil || out.HookSpecificOutput.PermissionDecision != DecisionAsk {
		t.Fatalf("claude mcp execute want ask, got %+v", out)
	}
	if out := claudeHook(`{"tool_name":"mcp__cloudflare__d1_delete"}`); out == nil || out.HookSpecificOutput.PermissionDecision != DecisionAsk {
		t.Fatalf("claude non-readonly cloudflare mcp want ask, got %+v", out)
	}
	if out := claudeHook(`{"tool_name":"mcp__cloudflare__search"}`); out != nil {
		t.Fatalf("claude readonly cloudflare mcp want nil, got %+v", out)
	}
	if out := claudeHook(`{}`); out == nil || out.HookSpecificOutput.PermissionDecision != DecisionAsk {
		t.Fatalf("claude empty object want ask, got %+v", out)
	}
	if out := claudeHook(`{"tool_name":"Bash","tool_input":{"command":123}}`); out == nil || out.HookSpecificOutput.PermissionDecision != DecisionAsk {
		t.Fatalf("claude non-string command want ask, got %+v", out)
	}
	if out := claudeHook(`not-json`); out == nil || out.HookSpecificOutput.PermissionDecision != DecisionAsk {
		t.Fatalf("claude bad json want ask, got %+v", out)
	}
	if out := claudeHook(`{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`); out != nil {
		t.Fatalf("claude safe command want nil, got %+v", out)
	}

	if got := antigravityHook(`{"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"cloudflare","ToolName":"search"}}}`); got.Decision != "allow" {
		t.Errorf("antigravity cloudflare search want allow, got %+v", got)
	}
	if got := antigravityHook(`{"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"cloudflare","ToolName":"execute"}}}`); got.Decision != "force_ask" {
		t.Errorf("antigravity cloudflare execute want force_ask, got %+v", got)
	}
	if got := antigravityHook(`{"toolCall":{"name":"run_command","args":{"CommandLine":"gh pr merge --auto --merge"}}}`); got.Decision != "auto_approve" {
		t.Errorf("antigravity auto-approve want auto_approve, got %+v", got)
	}
	if got := antigravityHook(`{"toolCall":{"name":"run_command","args":{"CommandLine":"kuramai --env prod sync"}}}`); got.Decision != "force_ask" {
		t.Errorf("antigravity prod sync want force_ask, got %+v", got)
	}
	if got := antigravityHook(`not-json`); got.Decision != "force_ask" {
		t.Errorf("antigravity bad json want force_ask, got %+v", got)
	}
}
