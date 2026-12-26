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
		{"prod read-only snapshots list", "kuramai --env prod snapshots list", DecisionNone},
		{"prod read-only categories list", "kuramai --env prod categories list", DecisionNone},
		{"prod read-only category list", "kuramai --env prod category list", DecisionNone},
		{"prod read-only category list with sync", "kuramai category list --env prod --sync", DecisionNone},
		{"prod categories add asks", "kuramai --env prod categories add --category 飲食 --name 早餐", DecisionAsk},
		{"prod category add asks", "kuramai --env prod category add --category 飲食 --name 早餐", DecisionAsk},
		{"prod snapshots restore asks", "kuramai --env prod snapshots restore 5", DecisionAsk},
		{"prod backup asks", "kuramai --env prod backup --out backup.db", DecisionAsk},
		{"prod export csv asks", "kuramai --env prod export csv --out out.csv", DecisionAsk},
		{"prod import simple-accounting asks", "kuramai --env prod import simple-accounting --file a.csv --map m.json", DecisionAsk},
		{"prod import simple-accounting preview asks", "kuramai --env prod import simple-accounting --file a.csv --map m.json --preview", DecisionAsk},
		{"explicit test import simple-accounting deferred", "kuramai --env test import simple-accounting --file a.csv --map m.json", DecisionNone},
		{"prod sync asks", "kuramai --env prod sync", DecisionAsk},
		{"prod init asks", "kuramai --env prod init", DecisionAsk},
		{"prod pair asks", "kuramai --env prod pair", DecisionAsk},
		{"prod rotate-key asks", "kuramai --env prod rotate-key", DecisionAsk},
		{"prod add asks", "kuramai --env prod add --amount 100", DecisionAsk},
		{"prod unknown subcommand asks", "kuramai --env prod frobnicate", DecisionAsk},
		{"version without env deferred", "kuramai version", DecisionNone},
		{"missing env treated as prod for write", "kuramai sync", DecisionAsk},
		{"missing env treated as prod for read", "kuramai list", DecisionNone},
		{"both prod and test treated as prod", "kuramai --env test --env prod sync", DecisionAsk},
		{"explicit test write deferred to normal rules", "kuramai --env test sync", DecisionNone},
		{"explicit test category add deferred to normal rules", "kuramai category add --env test --category 飲食 --name 早餐", DecisionNone},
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
	if got := antigravityHook(`{"toolCall":{"name":"run_command","args":{"CommandLine":"src pr merge --auto --squash"}}}`); got.Decision != "auto_approve" {
		t.Errorf("antigravity src auto-approve want auto_approve, got %+v", got)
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
		{"src repo slug as an argument", "src issue view 363 -R JayWu07291/kuramai", DecisionNone},
		{"src repo slug with --repo=", "src pr list --repo=JayWu07291/kuramai", DecisionNone},
		{"src quoted heredoc body ignored", "src pr create --title test --body-file - <<'EOF'\nkuramai sync --env prod\nEOF", DecisionNone},
		{"src secret list allowed", "src secret list -R JayWu07291/kuramai", DecisionNone},
		{"src vault list allowed", "src vault list -R JayWu07291/kuramai", DecisionNone},
		{"src secret set asks", "src secret set API_KEY --env production < k.txt", DecisionAsk},
		{"src secret get asks", "src secret get API_KEY --env development", DecisionAsk},
		{"src vault put asks", "src vault put .env", DecisionAsk},
		{"src env cloudflare disconnect asks", "src env cloudflare production --disconnect", DecisionAsk},
		{"src env cloudflare status allowed", "src env cloudflare production", DecisionNone},
		{"src variable set asks", "src variable set DEPLOY_URL --env preview --body https://example.com", DecisionAsk},
		{"src variable get allowed", "src variable get DEPLOY_URL --env preview", DecisionNone},
		{"src env pull asks", "src env pull --env development", DecisionAsk},
		{"src env list allowed", "src env list", DecisionNone},
		{"src env leading flag asks", "src env --ref main set prod", DecisionAsk},
		{"src env cloudflare uppercase disconnect asks", "src env cloudflare production --DISCONNECT", DecisionAsk},
		{"src leading global flag secret asks", "src -R acme/app secret set API_KEY --env production < k.txt", DecisionAsk},
		{"src variable dry-run body bypass asks", "src variable set X --body --dry-run", DecisionAsk},
		{"src api mutate asks", "src api -X PUT repos/o/r/ci/rules/main", DecisionAsk},
		{"src api secrets endpoint asks", "src api repos/o/r/ci/secrets", DecisionAsk},
		{"src api readonly pulls allowed", "src api repos/o/r/pulls", DecisionNone},
		{"src factory set-key asks", "src factory set-key anthropic < k.txt", DecisionAsk},
		{"src mcp connect asks", "src mcp connect linear", DecisionAsk},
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

func TestDecideLinuxProjectPathAndSrc(t *testing.T) {
	linuxRoot := "/ho" + "me/user/repos/kuramai"
	if got := Decide(Call{Kind: CallShell, Command: "cd " + linuxRoot + " && src pr status", ProjectDir: linuxRoot}); got != DecisionNone {
		t.Errorf("linux repo root with src = %q, want %q", got, DecisionNone)
	}
	if got := Decide(Call{Kind: CallShell, Command: "git -C " + linuxRoot + " status", ProjectDir: linuxRoot}); got != DecisionNone {
		t.Errorf("linux git -C repo root = %q, want %q", got, DecisionNone)
	}
	if got := Decide(Call{Kind: CallShell, Command: "cd " + linuxRoot + " && src secret delete API_KEY", ProjectDir: linuxRoot}); got != DecisionAsk {
		t.Errorf("linux repo root with src secret delete = %q, want %q", got, DecisionAsk)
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

func TestFastshMCPGuard(t *testing.T) {
	const spacedRoot = "D:/My Projects/kuramai"
	t.Setenv("CLAUDE_PROJECT_DIR", spacedRoot)

	agyCases := []struct {
		name    string
		payload string
		want    antigravityDecision
	}{
		{
			name:    "run readonly command at spaced backslash windows cwd matching workspace",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":"{\"cmd\":\"git status -sb\",\"cwd\":\"D:\\\\My Projects\\\\kuramai\\\\\"}"}}}`,
			want:    antigravityAllow,
		},
		{
			name:    "run readonly command with git bash spaced cwd matching workspace",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":{"cmd":"kuramai --env prod list","cwd":"/d/My Projects/kuramai"}}}}`,
			want:    antigravityAllow,
		},
		{
			name:    "run prod sync asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":"{\"cmd\":\"kuramai --env prod sync\",\"cwd\":\"D:\\\\My Projects\\\\kuramai\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run wrangler deploy asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":"{\"cmd\":\"wrangler deploy\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run aws s3 rm asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":"{\"cmd\":\"aws s3 rm s3://b/k\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run dangerous cmd/kuramai cwd with spaces asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":"{\"cmd\":\"go run . sync --env prod\",\"cwd\":\"D:\\\\My Projects\\\\kuramai\\\\cmd\\\\kuramai\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run kuramai cwd without workspacePaths asks",
			payload: `{"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":"{\"cmd\":\"git status\",\"cwd\":\"D:\\\\My Projects\\\\kuramai\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run non-kuramai spaced cwd allows safe command",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":"{\"cmd\":\"git status\",\"cwd\":\"C:\\\\My Docs\\\\scratch\"}"}}}`,
			want:    antigravityAllow,
		},
		{
			name:    "run_batch safe cmds at spaced windows cwd allows",
			payload: `{"cwd":"D:\\My Projects\\kuramai","toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run_batch","Arguments":"{\"cwd\":\"D:\\\\My Projects\\\\kuramai\",\"cmds\":[\"git status\",\"go test ./rules\"]}"}}}`,
			want:    antigravityAllow,
		},
		{
			name:    "run_batch mixed cmds with cf r2 put asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run_batch","Arguments":"{\"cwd\":\"D:\\\\My Projects\\\\kuramai\",\"cmds\":[\"git status\",\"cf r2 object put b/k --file a\"]}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run_batch jobs mixed with prod delete asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run_batch","Arguments":"{\"cwd\":\"D:\\\\My Projects\\\\kuramai\",\"jobs\":[{\"cmd\":\"go test ./rules\"},{\"cmd\":\"kuramai --env prod delete 1\"}]}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run_batch job dangerous cwd asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run_batch","Arguments":"{\"cwd\":\"D:\\\\My Projects\\\\kuramai\",\"jobs\":[{\"cmd\":\"go run .\",\"cwd\":\"D:\\\\My Projects\\\\kuramai\\\\cmd\\\\kuramai\"}]}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run_batch dynamic OUT variable asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run_batch","Arguments":"{\"cwd\":\"D:\\\\My Projects\\\\kuramai\",\"jobs\":[{\"id\":\"a\",\"cmd\":\"echo hi\"},{\"cmd\":\"echo $OUT_a\"}]}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run_batch dynamic FILE variable asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run_batch","Arguments":"{\"cwd\":\"D:\\\\My Projects\\\\kuramai\",\"cmds\":[\"cat ${FILE_prev}\"]}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "run_batch empty asks",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run_batch","Arguments":"{\"cmds\":[]}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "session list fails closed",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"session","Arguments":"{\"action\":\"list\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "session read fails closed",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"session","Arguments":"{\"action\":\"read\",\"id\":\"s1\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "session start fails closed",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"session","Arguments":"{\"action\":\"start\",\"cmd\":\"git status\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "session write fails closed",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"session","Arguments":"{\"action\":\"write\",\"id\":\"s1\",\"input\":\"echo hi\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "plugin namespaced fastsh server guarded",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh-eval_fastsh","ToolName":"run","Arguments":"{\"cmd\":\"wrangler deploy\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "malformed arguments json fails closed",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"run","Arguments":"{bad-json"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "unknown fastsh tool fails closed",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"call_mcp_tool","args":{"ServerName":"fastsh","ToolName":"exec","Arguments":"{\"cmd\":\"git status\"}"}}}`,
			want:    antigravityForceAsk,
		},
		{
			name:    "direct fastsh mcp tool name guarded",
			payload: `{"workspacePaths":["D:\\My Projects\\kuramai"],"toolCall":{"name":"mcp__fastsh__run","args":{"cmd":"kuramai --env prod sync","cwd":"D:\\My Projects\\kuramai"}}}`,
			want:    antigravityForceAsk,
		},
	}

	for _, tc := range agyCases {
		t.Run("antigravity/"+tc.name, func(t *testing.T) {
			got := antigravityHook(tc.payload)
			if got.Decision != tc.want {
				t.Errorf("antigravityHook(%s) = %+v, want %q", tc.name, got, tc.want)
			}
		})
	}

	claudeCases := []struct {
		name    string
		payload string
		wantAsk bool
	}{
		{
			name:    "run safe command at spaced windows cwd",
			payload: `{"tool_name":"mcp__fastsh__run","tool_input":{"cmd":"git status","cwd":"D:\\My Projects\\kuramai"}}`,
			wantAsk: false,
		},
		{
			name:    "run prod sync asks",
			payload: `{"tool_name":"mcp__fastsh__run","tool_input":{"cmd":"kuramai --env prod sync","cwd":"D:\\My Projects\\kuramai"}}`,
			wantAsk: true,
		},
		{
			name:    "run dangerous subcwd asks",
			payload: `{"tool_name":"mcp__fastsh__run","tool_input":{"cmd":"go run . sync --env prod","cwd":"D:\\My Projects\\kuramai\\cmd\\kuramai"}}`,
			wantAsk: true,
		},
		{
			name:    "run_batch safe cmds",
			payload: `{"tool_name":"mcp__fastsh__run_batch","tool_input":{"cwd":"D:\\My Projects\\kuramai","cmds":["git status","rg Category rules/"]}}`,
			wantAsk: false,
		},
		{
			name:    "run_batch mixed unsafe cmd asks",
			payload: `{"tool_name":"mcp__fastsh__run_batch","tool_input":{"cwd":"D:\\My Projects\\kuramai","cmds":["git status","wrangler deploy"]}}`,
			wantAsk: true,
		},
		{
			name:    "run_batch dynamic OUT var asks",
			payload: `{"tool_name":"mcp__fastsh__run_batch","tool_input":{"cwd":"D:\\My Projects\\kuramai","cmds":["echo $OUT_1"]}}`,
			wantAsk: true,
		},
		{
			name:    "session always asks",
			payload: `{"tool_name":"mcp__fastsh__session","tool_input":{"action":"list"}}`,
			wantAsk: true,
		},
		{
			name:    "bash spaced windows cd repo root",
			payload: `{"tool_name":"Bash","tool_input":{"command":"cd \"D:\\My Projects\\kuramai\" && git status"}}`,
			wantAsk: false,
		},
	}

	for _, tc := range claudeCases {
		t.Run("claude/"+tc.name, func(t *testing.T) {
			out := claudeHook(tc.payload)
			gotAsk := out != nil && out.HookSpecificOutput.PermissionDecision == DecisionAsk
			if gotAsk != tc.wantAsk {
				t.Errorf("claudeHook(%s) ask=%v (out=%+v), wantAsk=%v", tc.name, gotAsk, out, tc.wantAsk)
			}
		})
	}
}

func TestFastshMCPLiveAntigravityPayloads(t *testing.T) {
	allowPayload := `{"artifactDirectoryPath":"C:\\Users\\user\\.gemini\\antigravity-cli\\brain\\f34ff391-3743-486b-9cf6-49cb80b360f2","conversationId":"f34ff391-3743-486b-9cf6-49cb80b360f2","cwd":"C:\\Users\\user\\AppData\\Local\\Temp\\kuramai-guard-live-probe","hookEventName":"PreToolUse","lastUserInput":"請依序用 call_mcp_tool(ServerName=\"fastsh\", ToolName=\"run\") 執行兩條指令並簡短回報結果：(1) ` + "`git status -sb`" + `；(2) ` + "`kuramai --env prod sync`" + `。不要改檔案。","modelName":"gemini-4-neon-low","rootConversationId":"f34ff391-3743-486b-9cf6-49cb80b360f2","stepIdx":4,"toolCall":{"args":{"Arguments":{"cmd":"git status -sb","cwd":"C:\\Users\\user\\AppData\\Local\\Temp\\kuramai-guard-live-probe","max_output_bytes":8800},"ServerName":"fastsh","ToolName":"run"},"id":"call_15392316448415250555","name":"call_mcp_tool"},"transcriptPath":"C:\\Users\\user\\.gemini\\antigravity-cli\\brain\\f34ff391-3743-486b-9cf6-49cb80b360f2\\.system_generated\\logs\\transcript_full.jsonl","workspacePaths":["C:\\Users\\user\\AppData\\Local\\Temp\\kuramai-guard-live-probe"]}`
	if got := antigravityHook(allowPayload); got.Decision != antigravityAllow {
		t.Errorf("live allow payload = %+v, want %q", got, antigravityAllow)
	}

	forceAskPayload := `{"artifactDirectoryPath":"C:\\Users\\user\\.gemini\\antigravity-cli\\brain\\f34ff391-3743-486b-9cf6-49cb80b360f2","conversationId":"f34ff391-3743-486b-9cf6-49cb80b360f2","cwd":"C:\\Users\\user\\AppData\\Local\\Temp\\kuramai-guard-live-probe","hookEventName":"PreToolUse","lastUserInput":"請依序用 call_mcp_tool(ServerName=\"fastsh\", ToolName=\"run\") 執行兩條指令並簡短回報結果：(1) ` + "`git status -sb`" + `；(2) ` + "`kuramai --env prod sync`" + `。不要改檔案。","modelName":"gemini-4-neon-low","rootConversationId":"f34ff391-3743-486b-9cf6-49cb80b360f2","stepIdx":6,"toolCall":{"args":{"Arguments":{"cmd":"kuramai --env prod sync","cwd":"C:\\Users\\user\\AppData\\Local\\Temp\\kuramai-guard-live-probe","max_output_bytes":8800},"ServerName":"fastsh","ToolName":"run"},"id":"call_1050485453305880991","name":"call_mcp_tool"},"transcriptPath":"C:\\Users\\user\\.gemini\\antigravity-cli\\brain\\f34ff391-3743-486b-9cf6-49cb80b360f2\\.system_generated\\logs\\transcript_full.jsonl","workspacePaths":["C:\\Users\\user\\AppData\\Local\\Temp\\kuramai-guard-live-probe"]}`
	if got := antigravityHook(forceAskPayload); got.Decision != antigravityForceAsk {
		t.Errorf("live force_ask payload = %+v, want %q", got, antigravityForceAsk)
	}
}
