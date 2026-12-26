package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type decisionCase struct {
	name string
	cmd  string
	want Decision
}

func decisionCases(want Decision, cmds ...string) []decisionCase {
	cases := make([]decisionCase, 0, len(cmds))
	for _, cmd := range cmds {
		cases = append(cases, decisionCase{name: cmd, cmd: cmd, want: want})
	}
	return cases
}

func runDecisionCases(t *testing.T, projectDir string, cases []decisionCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Decide(Call{Kind: CallShell, Command: tc.cmd, ProjectDir: projectDir}); got != tc.want {
				t.Errorf("Decide(%q) = %q, want %q", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestDecideCloudflareAndR2CLI(t *testing.T) {
	cases := []decisionCase{
		{"cf r2 list", "cf r2 bucket list", DecisionNone},
		{"cf r2 object get", "cf r2 object get my-bucket/key", DecisionNone},
		{"cf r2 object put", "cf r2 object put my-bucket/key --file a", DecisionAsk},
		{"cf r2 bucket delete", "cf r2 bucket delete test-bucket", DecisionAsk},
		{"cf d1 query even test", "cf d1 query kuramai-test --sql 'SELECT 1'", DecisionAsk},
		{"cf dry-run", "cf r2 object put my-bucket/key --dry-run", DecisionNone},
		{"wrangler whoami", "wrangler whoami", DecisionNone},
		{"wrangler deploy", "wrangler deploy", DecisionAsk},
		{"aws s3 ls", "aws s3 ls s3://bucket", DecisionNone},
		{"aws profile s3 ls", "aws --profile prod s3 ls", DecisionNone},
		{"aws profile s3 rm", "aws --profile prod s3 rm s3://bucket/key", DecisionAsk},
		{"aws attached profile s3 rm", "aws --profile=prod s3 rm s3://bucket/key", DecisionAsk},
		{"aws endpoint s3api put", "aws --region us-east-1 --endpoint-url https://example.com/?a=b s3api put-object --bucket b", DecisionAsk},
		{"aws attached endpoint s3 rm", "aws --endpoint-url=https://example.com/?a=b s3 rm s3://b/k", DecisionAsk},
		{"aws boolean flags s3 rm", "aws --debug --no-verify-ssl --no-paginate --no-sign-request s3 rm s3://b/k", DecisionAsk},
		{"aws boolean flag s3api read", "aws --no-sign-request --output json s3api list-objects-v2 --bucket b", DecisionNone},
		{"aws option before action", "aws s3 --profile prod rm s3://b/k", DecisionAsk},
		{"aws other service", "aws --profile prod sts get-caller-identity", DecisionNone},
		{"aws version", "aws --version", DecisionNone},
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
		{"curl r2 attached delete", "curl -XDELETE https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl r2 attached long delete", "curl --request=DELETE https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl r2 clustered put", "curl -sXPUT https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl r2 clustered separate put", "curl -sX PUT https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl r2 attached upload", "curl -Tk.enc https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl r2 attached data", "curl -dbody https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl r2 attached form", "curl -Ffile=@k https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl r2 json body", "curl --json {} https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionAsk},
		{"curl r2 attached get", "curl -XGET https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionNone},
		{"curl r2 long head", "curl --request=HEAD https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionNone},
		{"curl r2 output file", "curl -soTd.enc https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionNone},
		{"curl r2 fail and location", "curl -fsSL https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/b/k", DecisionNone},
		{"quoted ask inside bash", `bash -lc "aws s3 rm s3://b/k"`, DecisionAsk},
		{"git commit message ignored", `git commit -m "remove wrangler deploy and kuramai sync"`, DecisionNone},
		{"git commit subshell in message not ignored", `git commit -m "$(aws s3 rm s3://b/k)"`, DecisionAsk},
		{"quoted heredoc cat ignored", "cat > notes.md <<'EOF'\nwrangler deploy\nkuramai sync --env prod\nEOF", DecisionNone},
		{"unquoted heredoc not ignored", "cat > notes.md <<EOF\nwrangler deploy\nEOF", DecisionAsk},
		{"heredoc with bash executor not ignored", "cat > run.sh <<'EOF'\nwrangler deploy\nEOF\nbash run.sh", DecisionAsk},
	}
	runDecisionCases(t, "", cases)
}

func TestDecideKuramaiCLI(t *testing.T) {
	cases := []decisionCase{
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
	runDecisionCases(t, "", cases)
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

const (
	testRoot  = "D:/work/kuramai"
	linuxHome = "/ho" + "me/user"
	linuxRoot = linuxHome + "/repos/kuramai"
)

func TestDecideRepoRootAndSrc(t *testing.T) {
	cases := []decisionCase{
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
		{"src api attached delete asks", "src api -XDELETE repos/o/r/issues/1", DecisionAsk},
		{"src api long method put asks", "src api --method=PUT repos/o/r/issues/1", DecisionAsk},
		{"src api attached field asks", "src api repos/o/r/issues -ftitle=x", DecisionAsk},
		{"src api method without a value asks", "src api repos/o/r/issues -X", DecisionAsk},
		{"src api attached get allowed", "src api -XGET repos/o/r/issues/1", DecisionNone},
		{"src api long method head allowed", "src api --method=HEAD repos/o/r/issues/1", DecisionNone},
		{"src factory set-key asks", "src factory set-key anthropic < k.txt", DecisionAsk},
		{"src mcp connect asks", "src mcp connect linear", DecisionAsk},
		{"backticks inside single quotes", "cd D:/work/kuramai && sed -i 's/`DESIGN.md`/`README.md`/' GLOSSARY.md", DecisionNone},
		{"line continuation between words", "cd D:/work/kuramai && sed -i \\\n  -e 's/a/b/' x.md", DecisionNone},
		{"relative path to the repo still asks", "cd ../kuramai && git status", DecisionAsk},
		{"another directory named kuramai still asks", "cd D:/other/kuramai", DecisionAsk},
		{"cd into the repo root then a prod write", "cd D:/work/kuramai && kuramai sync", DecisionAsk},
		{"cd into the repo root then a cloud write", "cd D:/work/kuramai && wrangler deploy", DecisionAsk},
	}
	runDecisionCases(t, testRoot, cases)
}

func TestDecideIgnoresKuramaiInArguments(t *testing.T) {
	runDecisionCases(t, linuxRoot, decisionCases(DecisionNone,
		"rex split -b block:abc --split=right --ratio 50 --label \"6.3 Astra Final: Spec\" --keep-open --focus=false -c "+linuxRoot+" --json -- sh -c 'codex exec -m gpt-6.3-astra --effort medium -s read-only -C "+linuxRoot+" -o /tmp/out.md - < /tmp/in.md; echo $? > /tmp/out.exit'",
		"codex exec -C "+linuxRoot+" \"review kuramai sync\"",
		"ls "+linuxRoot+"",
		"git -C "+linuxRoot+" log -1",
		"gh repo view JayWu07291/kuramai",
		"gh repo view --web JayWu07291/kuramai",
		"src repo view JayWu07291/kuramai",
		"src import status JayWu07291/kuramai",
		"rg wrangler docs",
		"rg 'kuramai sync|wrangler deploy' docs",
		"echo \"kuramai sync --env prod\"",
		"git log --grep \"wrangler deploy; kuramai sync\"",
		"git log -- cmd/kuramai",
		"command -v wrangler",
		"cat cmd/kuramai/main.go > /tmp/kuramai",
		"printf '%s' 'x; wrangler deploy'",
		"# don't run kuramai sync here\ngit status",
	))
	runDecisionCases(t, linuxRoot, decisionCases(DecisionAsk,
		"rex split -c "+linuxRoot+" -- sh -c 'kuramai --env prod sync'",
		"echo \"$(kuramai sync)\"",
		"echo `kuramai sync`",
		"git log --grep \"$(wrangler deploy)\"",
		"rg x docs; kuramai sync",
		"# don't stop\nkuramai sync --env prod\n# it's done",
	))
}

func TestDecideFindsTheExecutedProgram(t *testing.T) {
	runDecisionCases(t, testRoot, decisionCases(DecisionNone,
		"npx -c 'echo ok'",
		"npx --call='wrangler whoami'",
		"npx prettier -c wrangler",
		"npx -c",
		"pnpm --dir tools exec wrangler whoami",
		"sh -c 'echo ok' kuramai sync",
		"bash kuramai.sh sync",
		"uv run --project tools pytest",
		"env kuramai list",
		"timeout 60 kuramai --env test sync",
		"sh -c \"kuramai --env test sync\"",
		"npx wrangler whoami",
		"bash -c 'go test ./cmd/kuramai'",
	))
	runDecisionCases(t, testRoot, decisionCases(DecisionAsk,
		"npx -c 'wrangler deploy'",
		"npx --call 'kuramai --env prod sync'",
		"npx --call='wrangler deploy'",
		"npx -p wrangler -c 'wrangler deploy'",
		"npm exec --package wrangler -c 'wrangler deploy'",
		"pnpm --dir tools exec wrangler deploy",
		"pnpm -C tools dlx wrangler deploy",
		"pnpm --filter web exec wrangler deploy",
		"pnpm dlx --package wrangler wrangler deploy",
		"pnpm --dir=tools exec wrangler deploy",
		"uv run --project tools wrangler deploy",
		"uv --directory tools run wrangler deploy",
		"uv run --with boto3 --python 3.13 kuramai sync",
		"uvx --from tools wrangler deploy",
		"npm --prefix tools exec -- wrangler deploy",
		"npm exec --package wrangler -- wrangler deploy",
		"yarn --cwd tools wrangler deploy",
		"bun --cwd tools x wrangler deploy",
		"npx --prefix tools wrangler deploy",
		"sh -c 'kuramai --env prod sync' sh --help",
		"bash -lc 'wrangler deploy' bash --dry-run",
		"zsh -c 'kuramai sync' --help",
		"bash -c -e 'kuramai sync' --help",
		"KURAMAI_X=1 kuramai sync",
		"env kuramai sync",
		"env -u HOME A=b kuramai sync",
		"sudo -u root kuramai sync",
		"timeout 60 kuramai sync",
		"timeout -k 5 60 kuramai sync",
		"time kuramai sync",
		"nice -n 5 kuramai sync",
		"nohup kuramai sync &",
		"command kuramai sync",
		"exec kuramai sync",
		"ls | xargs -n 1 kuramai delete",
		"stdbuf -oL kuramai sync",
		"stdbuf -o L kuramai sync",
		"setsid kuramai sync",
		"watch -n 5 kuramai sync",
		"watch 'kuramai sync'",
		"sudo env A=b timeout 5 wrangler deploy",
		"npx wrangler deploy",
		"npx -y wrangler@latest deploy",
		"pnpm exec wrangler deploy",
		"pnpm wrangler deploy",
		"bunx wrangler deploy",
		"./node_modules/.bin/wrangler deploy",
		"uv run wrangler deploy",
		"op run -- wrangler deploy",
		"& \"C:\\Program Files\\kuramai.exe\" sync",
		"call kuramai sync",
		"Start-Process kuramai -ArgumentList sync",
		"sh -c 'kuramai sync'",
		"bash -lc \"wrangler deploy\"",
		"zsh -c \"kuramai sync\"",
		"pwsh -c 'kuramai sync'",
		"powershell -NoProfile -Command kuramai sync",
		"cmd /c kuramai sync",
		"cmd //c \"kuramai sync\"",
		"eval 'kuramai sync'",
		"eval kuramai sync",
		"ssh -p 22 host 'kuramai sync'",
		"sh -c \"echo \\\"a\\\" | kuramai sync\"",
		"sh -c 'echo ok|wrangler deploy'",
		"kuramai 2>&1 sync --env prod",
		"kuramai sync --env prod 2>&1 | tail",
		">/dev/null kuramai sync",
		"src 2>&1 secret set K",
		"kura\\\nmai sync --env prod",
		"kuramai \\\n  sync",
		"(kuramai sync)",
		"cat <(kuramai sync)",
		"if true; then kuramai sync; fi",
		"f() { kuramai sync; }",
		"cat <<EOF\n$(kuramai sync)\nEOF",
	))
}

func TestDecideGoRun(t *testing.T) {
	runDecisionCases(t, testRoot, decisionCases(DecisionNone,
		"go run ./cmd/check -exec /tmp/x",
		"GOFLAGS=-mod=mod go run ./cmd/check",
		"cd cmd && go run ./kuramai --env test sync",
		"cd cmd && go run ./check",
		"go run -C ../kuramai ./cmd/check",
		"go run ./cmd/kuramai --env test sync",
		"go run ./cmd/kuramai list",
		"go run ./cmd/check",
		"go run ./cmd/check ./cmd/kuramai",
	))
	runDecisionCases(t, testRoot, decisionCases(DecisionAsk,
		"go run -exec kuramai ./cmd/check",
		"go run -toolexec=/tmp/x ./cmd/check",
		"GOFLAGS=-exec=/tmp/x go run ./cmd/check",
		"export GOFLAGS=-toolexec=/tmp/x; go run ./cmd/check",
		"go run -exec /tmp/x ./cmd/kuramai list",
		"cd cmd && go run ./kuramai --env prod sync",
		"go run ./kuramai sync",
		"go run kuramai sync",
		"go run ./kuramai/main.go sync",
		"go run -C cmd/kuramai . sync",
		"go run -C ../kuramai . sync",
		"cd cmd/kuramai && go run . sync",
		"go run ./cmd/kuramai --env prod sync",
		"go run ./cmd/kuramai/ sync",
		"go run cmd/kuramai sync",
		"go run .\\cmd\\kuramai sync",
		"go run -race ./cmd/kuramai sync",
		"go run -tags dev ./cmd/kuramai sync",
		"go run --tags=dev ./cmd/kuramai sync",
		"go run github.com/JayWu07291/kuramai/cmd/kuramai sync",
		"go run github.com/JayWu07291/kuramai/cmd/kuramai@latest sync",
		"go -C ../kuramai run ./cmd/kuramai sync",
		"go run -C ../kuramai/cmd/kuramai . sync",
		"go run -C cmd ./kuramai sync",
		"go run ./cmd/kuramai/main.go sync",
		"env GOWORK=off go run ./cmd/kuramai sync",
	))
}

func TestDecideGoTools(t *testing.T) {
	runDecisionCases(t, testRoot, decisionCases(DecisionNone,
		"result=$(go build ./...); export GOFLAGS=-toolexec=/tmp/tool",
		"GOFLAGS='\"-ldflags=-X main.version=1\"' go build ./...",
		"$env:GOFLAGS='-exec=/tmp/tool'; Remove-Item Env:GOFLAGS; go test ./...",
		"$env:GOFLAGS='-exec=/tmp/tool'; rm Env:\\GOFLAGS; go test ./...",
		"$env:GOFLAGS='-exec=/tmp/tool'; $env:GOFLAGS=''; go test ./...",
		"$env:GOFLAGS='-mod=mod'; go test ./...",
		"export GOFLAGS=-exec=/tmp/x; GOFLAGS= go test ./...",
		"export GOFLAGS=-exec=/tmp/x; unset GOFLAGS; go test ./...",
		"export GOFLAGS=-mod=mod; go test ./...",
		"echo GOFLAGS=-exec=/tmp/x; go test ./...",
		"go test ./cmd/kuramai",
		"go test -c -o /tmp ./cmd/kuramai",
		"go test github.com/JayWu07291/kuramai/cmd/kuramai",
		"go test -run 'TestA|TestB' ./cmd/kuramai",
		"go test -run \"TestA|TestB\" ./cmd/kuramai",
		"go test -run '^(TestA|TestB)$' ./cmd/kuramai 2>&1 | tail",
		"go test 2>&1 ./cmd/kuramai",
		"go build ./cmd/kuramai",
		"go build -o /tmp/kuramai ./cmd/kuramai",
		"go vet ./cmd/kuramai",
		"go fmt ./cmd/kuramai",
		"go list -f \"{{.Dir}}\" ./cmd/kuramai",
		"go test ./rules -args -exec",
		"go test -v -args -exec /tmp/x",
		"go test ./rules --args -exec /tmp/x",
		"echo go test -exec",
		"go test ./... && find . -name '*.png' -exec ls {} +",
		"GOFLAGS=-mod=mod go test ./cmd/kuramai",
	))
	runDecisionCases(t, testRoot, decisionCases(DecisionAsk,
		"export GOFLAGS=-toolexec=/tmp/tool; result=$(go build ./...)",
		"export GOFLAGS=-toolexec=/tmp/tool; echo `go build ./...`",
		"export GOFLAGS=-exec=/tmp/x; echo \"$(go test ./...)\"",
		"GOFLAGS='\"-exec=/tmp/tool -v\"' go test ./...",
		"GOFLAGS=\"'-toolexec=/tmp/a b'\" go build ./...",
		"GOFLAGS='-v \"-exec=/tmp/tool -v\"' go test ./...",
		"$env:GOFLAGS='-exec=/tmp/tool'; go test ./...",
		"$env:GOFLAGS = \"-v -exec=/tmp/tool\"; go test ./...",
		"$Env:GoFlags=\"-toolexec=/tmp/tool\"; go build ./...",
		"$env:GOFLAGS += \" -exec=/tmp/tool\"; go test ./...",
		"Set-Item Env:GOFLAGS \"-exec=/tmp/tool\"; go test ./...",
		"cat > $(go test -exec /tmp/x ./rules)",
		"export GOFLAGS=-toolexec=/tmp/tool; go build ./...",
		"GOFLAGS=-exec=/tmp/x; go test ./...",
		"export A=b GOFLAGS='-v -exec=/tmp/x' && go test ./...",
		"go env -w GOFLAGS=-vettool=/tmp/x && go vet ./...",
		"GOFLAGS=-exec=/tmp/x sh -c 'go test ./...'",
		"export GOFLAGS=-exec=/tmp/x; sh -c 'go test ./...'",
		"go test -exec kuramai ./...",
		"go test -exec=/tmp/x ./rules",
		"go test --exec /tmp/x ./rules",
		"go test '-exec' /tmp/x ./rules",
		"go test ./rules -exec /tmp/x",
		"go vet -vettool=kuramai ./...",
		"go vet --vettool /tmp/x ./...",
		"go build -toolexec=/tmp/x ./...",
		"go list -toolexec /tmp/x ./...",
		"go fmt --toolexec=/tmp/x ./...",
		"go -C sync test -exec /tmp/x .",
		"go test -run -args -exec /tmp/x ./rules",
		"go test -run 'TestA|TestB' -exec /tmp/x ./cmd/kuramai",
		"go test 2>&1 -exec /tmp/x ./rules",
		"go vet >&2 -vettool=/tmp/x ./rules",
		"go build &>/dev/null -toolexec /tmp/x ./rules",
		"go test -run $(printf Test) -exec /tmp/x ./rules",
		"go test -ex\\\nec=/tmp/x ./...",
		"go test -run $(kuramai sync) ./rules",
		"GOFLAGS=-exec=/tmp/x go test ./rules",
		"GOFLAGS='-v -toolexec=/tmp/x' go build ./rules",
		"env GOFLAGS=-vettool=/tmp/x go vet ./rules",
		"env go test -exec /tmp/x ./rules",
		"timeout 60 go test -exec /tmp/x ./rules",
		"bash -c 'go test -exec /tmp/x ./rules'",
		"go test -run 'TestA|TestB' ./cmd/kuramai; kuramai sync",
	))
}

func TestDecideChangesDirectory(t *testing.T) {
	t.Setenv("HOME", linuxHome)
	runDecisionCases(t, linuxRoot, decisionCases(DecisionNone,
		"cd ~/repos/kuramai && git status",
		"cd ~/repos/kuramai/ && git status",
		"pushd ~/repos/kuramai",
		"cd "+linuxRoot+" && git status",
		"cd '"+linuxRoot+"' && src pr status",
		"cd ~/repos/kuramai && echo \"$HOME\"",
		"cd ~/repos/kuramai && ls /home",
		"cd ~",
		"cd ~/repos/kuramai/cmd",
		"cd - && git status",
		"sh -c 'cd ~/repos/kuramai && git status'",
	))
	runDecisionCases(t, linuxRoot, decisionCases(DecisionAsk,
		"cd ../kuramai && git status",
		"cd ./cmd/kuramai",
		"cd cmd/kuramai && go run . sync --env prod",
		"cd cmd && cd kuramai",
		"cd ~/repos/kuramai/cmd/./kuramai",
		"cd ~/repos/kuramai/cmd//kuramai",
		"pushd ../kuramai/cmd/kuramai",
		"cd ~/REPOS/kuramai && git status",
		"cd ~/other/kuramai",
		"cd \"~/repos/kuramai\"",
		"cd -P ../kuramai",
		"cd ../kuramai 2>/dev/null",
		"HOME=/tmp cd ~/repos/kuramai",
		"export HOME=/tmp; cd ~/repos/kuramai",
		"unset HOME && cd ~/repos/kuramai",
		"$env:HOME = \"/tmp\"; cd ~/repos/kuramai",
		"cd ~/repos/kuramai && kuramai sync",
		"cd "+linuxRoot+" && src secret delete API_KEY",
	))
}

func TestDecideAsksForAnyKuramaiDirectoryWithoutAProjectDir(t *testing.T) {
	runDecisionCases(t, "", decisionCases(DecisionAsk, "cd "+testRoot+" && git status"))
}

func TestDecideFallsBackToUserProfile(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "D:\\work")
	runDecisionCases(t, testRoot, decisionCases(DecisionNone, "cd ~/kuramai && git status"))
	t.Setenv("USERPROFILE", "")
	runDecisionCases(t, testRoot, decisionCases(DecisionAsk, "cd ~/kuramai && git status"))
}

func TestDecideKeepsCatchingChainedWrites(t *testing.T) {
	runDecisionCases(t, testRoot, decisionCases(DecisionAsk,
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
		"go run .\\cmd\\kuramai sync --env prod",
		"go test -exec kuramai ./...",
		"go vet -vettool=kuramai ./...",
		"cd $(kuramai deploy)",
		"cd ../kuramai kuramai sync",
		"cd ../kuramai; kuramai sync",
		"sh -c \"cd ../kuramai && kuramai sync\"",
		"cd ../kuramai/cmd/kuramai && go run . sync --env prod",
		"pushd ../kuramai/cmd/kuramai && go run . sync",
		"cd cmd/kuramai && go run . sync --env prod",
		"cd ..\\kuramai\\cmd\\kuramai && go run . sync --env prod",
		"cd D:/work/kuramai/cmd && cd kuramai && go run . sync --env prod",
		"cd D:/work/kuramai && cd cmd && cd kuramai && go run . sync --env prod",
		"cd D:/work/kuramai/cmd/./kuramai && go run . sync --env prod",
		"cd D:/work/kuramai/cmd//kuramai && go run . sync --env prod",
		"cd D:/work/kuramai/c?d/kuramai && go run . sync --env prod",
		"CDPATH=D:/work/kuramai/cmd cd kuramai && go run . sync --env prod",
		"cd D:/work/kuramai\\ && kuramai sync",
		"cd D:/work/kuramai\\\r\n/cmd/kuramai && go run . sync --env prod",
	))
}

func TestDecideStaysFastOnUnbalancedQuotes(t *testing.T) {
	start := time.Now()
	runDecisionCases(t, testRoot, []decisionCase{
		{"nested openings", strings.Repeat("\"$(", 2000) + "; kuramai sync", DecisionAsk},
		{"commit message heredoc", "git commit -m \"$(cat <<'EOF'\nfix: don't run (wrangler deploy)\n\nIt's \"kuramai sync\" text\nEOF\n)\"", DecisionNone},
	})
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Decide took %v", elapsed)
	}
}

func TestClaudeHookSkipsAProjectDirWithSpaces(t *testing.T) {
	t.Setenv("CLAUDE_PROJECT_DIR", "D:\\My Projects\\kuramai")
	payload := `{"tool_name":"Bash","tool_input":{"command":"cd \"D:\\My Projects\\kuramai\" && git status"}}`
	if out := claudeHook(payload); out != nil {
		t.Errorf("claudeHook(%s) = %+v, want nil", payload, out)
	}
}

func TestAntigravityHookComparesTheProjectDir(t *testing.T) {
	enter := func(dir string) antigravityDecision {
		payload := fmt.Sprintf(`{"toolCall":{"name":"run_command","args":{"CommandLine":"cd %s && git status"}}}`, dir)
		return antigravityHook(payload).Decision
	}
	t.Setenv("CLAUDE_PROJECT_DIR", linuxRoot)
	if got := enter(linuxRoot); got != antigravityAllow {
		t.Errorf("CLAUDE_PROJECT_DIR = %q, want %q", got, antigravityAllow)
	}
	if got := enter("../kuramai"); got != antigravityForceAsk {
		t.Errorf("another kuramai directory = %q, want %q", got, antigravityForceAsk)
	}
	workDir := filepath.Join(t.TempDir(), "kuramai")
	if err := os.Mkdir(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workDir)
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	if got := enter(filepath.ToSlash(workDir)); got != antigravityAllow {
		t.Errorf("working directory = %q, want %q", got, antigravityAllow)
	}
}

func TestDecideReadsInheritedGoFlags(t *testing.T) {
	t.Setenv("GOFLAGS", "-exec=/tmp/x")
	runDecisionCases(t, testRoot, decisionCases(DecisionAsk, "go test ./...", "sh -c 'go test ./...'"))
	runDecisionCases(t, testRoot, decisionCases(DecisionNone, "GOFLAGS= go test ./...", "go version"))
}

func TestDecideComparesDriveLettersOnlyForWindowsProjects(t *testing.T) {
	runDecisionCases(t, "/a/Repos/kuramai", []decisionCase{
		{"other case", "cd /a/repos/kuramai", DecisionAsk},
		{"same case", "cd /a/Repos/kuramai", DecisionNone},
	})
	runDecisionCases(t, testRoot, decisionCases(DecisionNone, "cd /d/WORK/kuramai"))
}
