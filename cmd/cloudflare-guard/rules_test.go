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

const testRoot = "D:/work/kuramai"

func decideInProject(cmd string) Decision {
	return Decide(Call{Kind: CallShell, Command: cmd, ProjectDir: testRoot})
}

func TestDecideSkipsTheRepoRootAndSlug(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want Decision
	}{
		{"cd into the repo root then a local command", "cd D:/work/kuramai && git status", DecisionNone},
		{"cd into the repo root alone", "cd D:/work/kuramai", DecisionNone},
		{"git bash form of the repo root", "cd /d/work/kuramai && git status", DecisionNone},
		{"backslash form of the repo root", `cd "D:\work\kuramai\" && git log -1`, DecisionNone},
		{"upper case repo root", "cd D:/WORK/Kuramai/", DecisionNone},
		{"pushd into the repo root", "pushd D:/work/kuramai && git status", DecisionNone},
		{"cd -P into the repo root", "cd -P D:/work/kuramai", DecisionNone},
		{"repo root after git -C", "git -C D:/work/kuramai log -1", DecisionNone},
		{"attached git -C repo root", "git -CD:/work/kuramai status", DecisionNone},
		{"harmless env before git", "MSYS_NO_PATHCONV=1 git -C D:/work/kuramai show main:go.mod", DecisionNone},
		{"git status with no-pager", "git --no-pager -C D:/work/kuramai status", DecisionNone},
		{"repo slug as an argument", "gh issue view 363 -R JayWu07291/kuramai", DecisionNone},
		{"repo slug with --repo=", "gh pr list --repo=JayWu07291/kuramai", DecisionNone},
		{"cd into the repo root then gh with the slug", "cd D:/work/kuramai && gh pr view 436 -R JayWu07291/kuramai", DecisionNone},
		{"backticks inside single quotes", "cd D:/work/kuramai && sed -i 's/`DESIGN.md`/`README.md`/' GLOSSARY.md", DecisionNone},
		{"line continuation between words", "cd D:/work/kuramai && sed -i \\\n  -e 's/a/b/' x.md", DecisionNone},
		{"relative path to the repo still asks", "cd ../kuramai && git status", DecisionAsk},
		{"another directory named kuramai still asks", "cd D:/other/kuramai", DecisionAsk},
		{"a path that ends in kuramai still asks", "ls D:/work/kuramai-iPhone/ds/kuramai", DecisionAsk},
		{"searching for a cloud tool name still asks", "rg wrangler docs", DecisionAsk},
		{"cd into the repo root then a prod write", "cd D:/work/kuramai && kuramai sync", DecisionAsk},
		{"cd into the repo root then a cloud write", "cd D:/work/kuramai && wrangler deploy", DecisionAsk},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decideInProject(tc.cmd); got != tc.want {
				t.Errorf("Decide(%q) = %q, want %q", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestDecideSkipsNoDirectoryWithoutAProjectDir(t *testing.T) {
	if got := Decide(Call{Kind: CallShell, Command: "cd D:/work/kuramai && git status"}); got != DecisionAsk {
		t.Errorf("Decide without ProjectDir = %q, want %q", got, DecisionAsk)
	}
}

func TestDecideStillAsksForEveryOtherKuramaiOrCloudWord(t *testing.T) {
	cmds := []string{
		"! kuramai sync --env prod",
		"if kuramai sync --env prod; then echo ok; fi",
		"if true; then kuramai sync --env prod; fi",
		"if false; then :; else wrangler deploy; fi",
		"while kuramai sync --env prod; do :; done",
		"for i in 1; do kuramai sync --env prod; done",
		"{ kuramai sync --env prod; }",
		"function f { kuramai sync; }",
		">/dev/null kuramai sync --env prod",
		"2>err.log wrangler deploy",
		"<in.txt aws s3 rm s3://b/a",
		"K=kuramai; $K sync --env prod",
		"\"$(which kuramai)\" sync --env prod",
		"go run ./cmd/kuramai/ sync --env prod",
		"go run -tags dev ./cmd/kuramai sync --env prod",
		"go -C ../kuramai run ./cmd/kuramai sync --env prod",
		"go run github.com/JayWu07291/kuramai/cmd/kuramai@latest sync --env prod",
		"aws-vault exec r2 -- aws s3 rm s3://b/a",
		"op run -- wrangler deploy",
		"uv run wrangler deploy",
		"gsudo kuramai sync --env prod",
		"setsid kuramai sync --env prod",
		"ls | entr -r wrangler deploy",
		"Start-Process kuramai -ArgumentList sync",
		"A=x\\ y kuramai sync --env prod",
		"rg --pre kuramai sync docs",
		"git -c core.pager=kuramai log",
		"go run .\\cmd\\kuramai sync --env prod",
		"git bisect run kuramai sync --env prod",
		"git bisect start HEAD HEAD~1 && git bisect run wrangler deploy",
		"git submodule foreach kuramai sync --env prod",
		"git rebase -x kuramai main",
		"git difftool -x kuramai",
		"git grep -O kuramai x",
		"git fetch --upload-pack=kuramai origin",
		"git push --receive-pack=kuramai origin",
		"git --config-env=core.pager=X log kuramai",
		"git log --ext-diff --exec=kuramai",
		"GIT_PAGER=kuramai git log",
		"GIT_EXTERNAL_DIFF=wrangler git diff",
		"GH_BROWSER=kuramai gh browse",
		"gh extension exec kuramai",
		"gh repo clone x -- --upload-pack=kuramai",
		"sort --compress-program=kuramai f",
		"echo wrangler deploy | sh",
		"echo kuramai sync --env prod | bash",
		"$(echo wrangler) deploy",
		"$(realpath ./kuramai.exe) sync --env prod",
		"echo wrangler deploy > d.sh && sh d.sh",
		"go test -exec kuramai ./...",
		"go vet -vettool=kuramai ./...",
		"cd $(kuramai deploy)",
		"cd ../kuramai kuramai sync",
		"cd ../kuramai; kuramai sync",
		"git bisect run env -C kuramai",
		"git -C ../kuramai bisect run kuramai sync",
		"git -C ../kuramai -c core.fsmonitor=kuramai status",
		"git status -C kuramai",
		"gh extension exec ext -R ./kuramai",
		"gh -R o/kuramai extension exec ./kuramai",
		"gh alias set k -R o/kuramai",
		"gh pr view 1 -R ../kuramai",
		"sh -c \"cd ../kuramai && kuramai sync\"",
		"cd ../kuramai/cmd/kuramai && go run . sync --env prod",
		"pushd ../kuramai/cmd/kuramai && go run . sync",
		"cd cmd/kuramai && go run . sync --env prod",
		"cd ..\\kuramai\\cmd\\kuramai && go run . sync --env prod",
		"git -C ../kuramai/cmd/kuramai bisect run go run . sync --env prod",
		"cd D:/work/kuramai/cmd && cd kuramai && go run . sync --env prod",
		"cd D:/work/kuramai && cd cmd && cd kuramai && go run . sync --env prod",
		"cd D:/work/kuramai/cmd/./kuramai && go run . sync --env prod",
		"cd D:/work/kuramai/cmd//kuramai && go run . sync --env prod",
		"cd D:/work/kuramai/c?d/kuramai && go run . sync --env prod",
		"CDPATH=D:/work/kuramai/cmd cd kuramai && go run . sync --env prod",
		"cd D:/work/kuramai && git -C D:/work/kuramai bisect run kuramai sync",
		"cd D:/work/kuramai\\ && kuramai sync",
		"cd D:/work/kuramai`printf /cmd/kura; printf mai` && go run . sync --env prod",
		"pushd \"D:/work/kuramai\"`printf /cmd/kuramai` && go run . sync --env prod",
		"git -C D:/work/kuramai`printf /cmd/kuramai` bisect run go run . sync --env prod",
		"cd D:/work/kuramai\\\n/cmd/kurama? && go run . sync --env prod",
		"cd \"D:/work/kuramai`printf /cmd/kuramai`\" && go run . sync --env prod",
		"cd D:/work/kuramai\\\r\n/cmd/kuramai && go run . sync --env prod",
		"gh PR view 1 -R o/kuramai",
	}
	for _, cmd := range cmds {
		t.Run(cmd, func(t *testing.T) {
			if got := decideInProject(cmd); got != DecisionAsk {
				t.Errorf("Decide(%q) = %q, want %q", cmd, got, DecisionAsk)
			}
		})
	}
}
