import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { ENVIRONMENTS } from "../../api/environments.ts";
import { decide } from "./cloudflare-guard.ts";

const PROD_D1 = ENVIRONMENTS.kuramai.d1Id;
const TEST_D1 = ENVIRONMENTS["kuramai-test"].d1Id;

const bash = (command: string) => decide({ tool_name: "Bash", tool_input: { command } });

describe("Cloudflare 指令的 hook", () => {
  it("放行明確部署到測試環境的指令", () => {
    expect(bash("pnpm exec cf deploy --mode kuramai-test")).toBe("allow");
  });

  it("沒寫環境的部署要問", () => {
    expect(bash("pnpm exec cf deploy")).toBe("ask");
  });

  it("部署到正式環境要問", () => {
    expect(bash("npx cf deploy --mode=kuramai")).toBe("ask");
  });

  it("同一行串了測試和正式的部署時要問", () => {
    expect(bash("cf deploy --mode kuramai-test && cf deploy --mode kuramai")).toBe("ask");
    expect(bash("cf deploy --mode kuramai-test; cf deploy")).toBe("ask");
  });

  it("沒寫環境或指向正式的遠端 D1 操作要問", () => {
    expect(bash(`cf d1 migrations apply ${PROD_D1} --dir migrations`)).toBe("ask");
    expect(bash(`cf d1 query ${PROD_D1} --sql "DELETE FROM entries"`)).toBe("ask");
    expect(bash("wrangler d1 execute ledger --remote --command 'SELECT 1'")).toBe("ask");
    expect(bash("pnpm exec wrangler d1 migrations apply ledger --remote")).toBe("ask");
  });

  it("放行指向測試 D1 的遠端操作", () => {
    expect(bash(`cf d1 migrations apply ${TEST_D1} --dir migrations`)).toBe("allow");
    expect(bash(`cf d1 query ${TEST_D1} --sql "SELECT 1"`)).toBe("allow");
  });

  it("沒寫環境或指向正式的 secret 指令要問", () => {
    expect(bash("cf workers secrets bulk --worker kuramai --body @s.json")).toBe("ask");
    expect(bash("wrangler secret put ACCESS_AUD")).toBe("ask");
  });

  it("放行指向測試 Worker 的 secret 指令", () => {
    expect(bash("cf workers secrets bulk --worker kuramai-test --body @s.json")).toBe("allow");
  });

  it("切換版本、restore、刪除正式資源要問", () => {
    expect(bash(`cf workers deployments create --worker kuramai --versions '[]'`)).toBe("ask");
    expect(bash("cf workers versions upload --mode kuramai")).toBe("ask");
    expect(bash("cf workers versions create --mode kuramai")).toBe("ask");
    expect(bash(`cf d1 time-travel restore ${PROD_D1} --bookmark b`)).toBe("ask");
    expect(bash(`cf d1 delete ${PROD_D1}`)).toBe("ask");
    expect(bash("wrangler rollback")).toBe("ask");
  });

  it("本機 D1 的操作交給一般的權限規則", () => {
    expect(bash("cf d1 migrations apply 6b0c64a0-3f4e-4c2a-9a51-7d3e2f8b1c90 --local --dir migrations")).toBeUndefined();
    expect(bash("wrangler d1 execute ledger --local --command 'SELECT 1'")).toBeUndefined();
  });

  it("唯讀的 Cloudflare 指令交給一般的權限規則", () => {
    expect(bash("cf d1 list")).toBeUndefined();
    expect(bash("cf deploy --dry-run --mode kuramai")).toBeUndefined();
    expect(bash("cf workers deployments list --worker kuramai")).toBeUndefined();
  });

  it("Cloudflare MCP 的 execute 一律要問", () => {
    expect(decide({ tool_name: "mcp__plugin_cloudflare_cloudflare__execute", tool_input: {} })).toBe("ask");
  });

  it("pnpm deploy:prod 一律要問", () => {
    expect(bash("pnpm deploy:prod")).toBe("ask");
    expect(bash("pnpm run deploy:prod")).toBe("ask");
    expect(bash("cf deploy --mode kuramai-test && pnpm deploy:prod")).toBe("ask");
  });

  it("放行部署測試環境的 pnpm deploy:test", () => {
    expect(bash("pnpm deploy:test")).toBe("allow");
    expect(bash("pnpm deploy:test && pnpm deploy:prod")).toBe("ask");
  });

  it("PowerShell 工具的指令照同一套規則", () => {
    const ps = (command: string) => decide({ tool_name: "PowerShell", tool_input: { command } });
    expect(ps("pnpm exec cf deploy")).toBe("ask");
    expect(ps("pnpm deploy:prod")).toBe("ask");
    expect(ps("pnpm exec cf deploy --mode kuramai-test")).toBe("allow");
  });

  it("deploy:test 只在整段就是 pnpm deploy:test 時放行", () => {
    expect(bash("X=deploy:test cf deploy --mode kuramai")).toBe("ask");
    expect(bash("cf deploy --mode kuramai # deploy:test")).toBe("ask");
    expect(bash("pnpm run deploy:test")).toBe("allow");
  });

  it("正式 D1 的 ID 換成無連字號或大寫的寫法時也要問", () => {
    const hex = PROD_D1.replaceAll("-", "");
    expect(bash(`cf d1 query ${hex} --sql "DROP TABLE x" --mode kuramai-test`)).toBe("ask");
    expect(bash(`cf d1 query ${PROD_D1.toUpperCase()} --sql "DROP TABLE x" --mode kuramai-test`)).toBe("ask");
  });

  it("用單一 & 串接的指令分開判斷", () => {
    expect(bash("cf deploy --mode kuramai-test & cf deploy")).toBe("ask");
  });

  it("同一段同時寫了測試環境和舊的 ledger 時要問", () => {
    expect(bash("wrangler d1 execute ledger --remote --command 'SELECT 1' --env kuramai-test")).toBe("ask");
  });

  it("直接用 node 執行部署腳本時照環境判斷", () => {
    expect(bash("node scripts/deploy.ts kuramai")).toBe("ask");
    expect(bash("node scripts/deploy.ts")).toBe("ask");
    expect(bash("node scripts/deploy.ts kuramai-test")).toBe("allow");
  });

  it("放行重設測試 D1 的 pnpm api:db:reset:test", () => {
    expect(bash("pnpm api:db:reset:test")).toBe("allow");
    expect(bash("pnpm run api:db:reset:test")).toBe("allow");
    expect(bash("pnpm api:db:reset:test && pnpm deploy:prod")).toBe("ask");
  });

  it("直接用 node 執行重設腳本時照環境判斷，本機交給一般的權限規則", () => {
    expect(bash("node scripts/reset-db.ts kuramai-test")).toBe("allow");
    expect(bash("node scripts/reset-db.ts kuramai")).toBe("ask");
    expect(bash("node scripts/reset-db.ts")).toBe("ask");
    expect(bash("node scripts/reset-db.ts local")).toBeUndefined();
    expect(bash("pnpm api:db:reset:local")).toBeUndefined();
  });

  it("包在子 shell 或 bash -c 裡的指令也要判斷", () => {
    expect(bash("echo $(cf deploy --mode kuramai)")).toBe("ask");
    expect(bash("(cf deploy --mode kuramai)")).toBe("ask");
    expect(bash("echo `cf deploy`")).toBe("ask");
    expect(bash(`bash -c "cf deploy --mode kuramai"`)).toBe("ask");
    expect(bash("./node_modules/.bin/cf.ps1 deploy")).toBe("ask");
  });

  it("測試環境的指令串了其他指令時，整串交給一般的權限規則", () => {
    expect(bash("pnpm deploy:test && git push --force origin main")).toBeUndefined();
    expect(bash("cf deploy --mode kuramai-test; curl -X DELETE https://api.cloudflare.com/x")).toBeUndefined();
  });

  it("指向測試 D1 以外的 D1 ID 時要問，即使寫了測試環境", () => {
    const oldLedgerD1 = "00000000-0000-4000-8000-000000000003";
    expect(bash(`cf d1 query ${oldLedgerD1} --sql "DELETE FROM entries" --mode kuramai-test`)).toBe("ask");
    expect(bash(`cf d1 migrations apply ${TEST_D1} ${oldLedgerD1} --mode kuramai-test`)).toBe("ask");
  });

  it("wrangler 的雲端操作一律要問：測試環境只用 cf", () => {
    expect(bash("wrangler d1 execute DB --remote --env kuramai-test --command 'DROP TABLE entries'")).toBe("ask");
    expect(bash("wrangler deploy --env kuramai-test")).toBe("ask");
  });

  it("cf d1 raw、edit、undelete、create 照環境判斷", () => {
    expect(bash(`cf d1 raw ${PROD_D1} --sql "DROP TABLE entries"`)).toBe("ask");
    expect(bash(`cf d1 edit ${PROD_D1} --read-replication-mode auto`)).toBe("ask");
    expect(bash(`cf d1 undelete ${PROD_D1}`)).toBe("ask");
    expect(bash("cf d1 create --name kuramai")).toBe("ask");
    expect(bash(`cf d1 raw ${TEST_D1} --sql "SELECT 1"`)).toBe("allow");
  });

  it("引號裡的指令也要判斷，不論外面是哪個程式", () => {
    expect(bash(`bash -lc "cf deploy --mode kuramai"`)).toBe("ask");
    expect(bash(`sh -ec "pnpm exec cf deploy --mode kuramai"`)).toBe("ask");
    expect(bash(`pwsh -Command "cf deploy --mode kuramai"`)).toBe("ask");
    expect(bash(`kero send 2 "pnpm exec cf deploy --mode kuramai"`)).toBe("ask");
    expect(bash(`grep -rn "cf deploy" docs`)).toBe("ask");
  });

  it("行尾反斜線續行的指令當成同一行判斷", () => {
    expect(bash(`cf d1 query --mode kuramai-test \\\n  ${PROD_D1} --sql 'DELETE FROM entries'`)).toBe("ask");
    expect(bash(`cf d1 query ${TEST_D1} \\\n  --sql 'SELECT 1'`)).toBe("allow");
  });

  it("相連的引號片段合成 1 個字再比對", () => {
    expect(bash("cf deploy --mode kuramai-test --mode kura'mai'")).toBe("ask");
    expect(bash(`cf d1 query ${PROD_D1.slice(0, 8)}''${PROD_D1.slice(8)} --mode kuramai-test`)).toBe("ask");
  });

  it("改動 Access 的 cf zero-trust 指令一律要問，即使寫了測試環境", () => {
    expect(bash("pnpm exec cf zero-trust access service-tokens create --body @token.json")).toBe("ask");
    expect(bash("cf zero-trust access applications policies create kuramai-test --body @policy.json")).toBe("ask");
    expect(bash("npx cf zero-trust access applications update abc --body @app.json")).toBe("ask");
    expect(bash("cf zero-trust access service-tokens rotate abc")).toBe("ask");
    expect(bash("cf zero-trust access service-tokens create --name list")).toBe("ask");
    expect(bash("cf zero-trust access policies update get --body @policy.json")).toBe("ask");
  });

  it("唯讀的 cf zero-trust 指令交給一般的權限規則", () => {
    expect(bash("cf zero-trust access applications list")).toBeUndefined();
    expect(bash("cf zero-trust access service-tokens get abc")).toBeUndefined();
    expect(bash("cf zero-trust access applications policies list abc --help")).toBeUndefined();
  });

  it("和 Cloudflare 無關的指令交給一般的權限規則", () => {
    expect(bash('git commit -m "deploy kuramai"')).toBeUndefined();
    expect(bash('grep -rn "wrangler d1 list" docs')).toBeUndefined();
  });

  it("讀取部署和重設腳本的指令交給一般的權限規則", () => {
    expect(bash("cat scripts/run.ts scripts/deploy.ts scripts/reset-db.ts")).toBeUndefined();
    expect(bash("cat -n scripts/reset-db.ts; sed -n 1,25p test/dev-ports.test.ts")).toBeUndefined();
    expect(bash("git show main:scripts/deploy.ts > d.ts; npx prettier --check scripts/deploy.ts")).toBeUndefined();
    expect(bash("git log --oneline -8 -- scripts/deploy.ts scripts/reset-db.ts")).toBeUndefined();
  });

  it("用其他方式執行部署腳本時照環境判斷", () => {
    expect(bash("pnpm exec tsx scripts/deploy.ts kuramai")).toBe("ask");
    expect(bash("node.exe ./scripts/deploy.ts")).toBe("ask");
    expect(bash("timeout 300 node scripts/reset-db.ts kuramai")).toBe("ask");
    expect(bash("./scripts/deploy.ts kuramai")).toBe("ask");
    expect(bash("npx ts-node scripts/deploy.ts kuramai")).toBe("ask");
    expect(bash("npx vite-node scripts/reset-db.ts kuramai")).toBe("ask");
    expect(bash("npx -y tsx@4 scripts/deploy.ts")).toBe("ask");
    expect(bash("pnpm dlx tsx@latest scripts/deploy.ts kuramai")).toBe("ask");
  });

  it("寫進檔案或 commit 的 heredoc 內文不當成指令", () => {
    const commit = "git commit -q -F - <<'EOF'\nrefactor(scripts): 改 cf 的錯誤處理\n\ncf 的 API 錯誤包含 migrations apply 和 deploy。\nEOF\ngit push";
    expect(bash(commit)).toBeUndefined();
    expect(bash('cat > issue.md <<"EOF"\n執行 cf deploy --mode kuramai 部署\nEOF')).toBeUndefined();
    expect(bash("gh issue create --title t --body-file - <<'EOF'\n用 cf deploy 部署\nEOF")).toBeUndefined();
    expect(bash("cat > a.md <<'A'\ncf deploy\nA\ncf deploy --mode kuramai")).toBe("ask");
  });

  it("可能被執行的 heredoc 內文照樣判斷", () => {
    expect(bash("bash <<'EOF'\ncf deploy --mode kuramai\nEOF")).toBe("ask");
    expect(bash("sh -s <<EOF\npnpm deploy:prod\nEOF")).toBe("ask");
    expect(bash("cat <<EOF | bash\ncf deploy\nEOF")).toBe("ask");
    expect(bash("bash<<EOF\ncf deploy --mode kuramai\nEOF")).toBe("ask");
    expect(bash("/bin/bash <<EOF\ncf deploy --mode kuramai\nEOF")).toBe("ask");
    expect(bash("eval \"$(cat <<'EOF'\nnpx wrangler deploy\nEOF\n)\"")).toBe("ask");
    expect(bash("source /dev/stdin <<EOF\ncf deploy\nEOF")).toBe("ask");
    expect(bash("cat > x.sh <<'EOF'\nnpx wrangler deploy\nEOF\nbash x.sh")).toBe("ask");
    expect(bash("node - <<EOF\nrequire('child_process').execSync('npx wrangler deploy')\nEOF")).toBe("ask");
    expect(bash("python - <<EOF\nimport os; os.system('cf deploy --mode kuramai')\nEOF")).toBe("ask");
    expect(bash("cat > notes.md <<EOF\nVersion: $(cf deploy --mode kuramai)\nEOF")).toBe("ask");
    expect(bash("git commit -F - <<EOF\nfix: x\n\n`npx wrangler deploy`\nEOF")).toBe("ask");
    expect(bash("cat > x.sh <<'EOF'\nnpx wrangler deploy\nEOF\nchmod +x x.sh && scripts/x.sh")).toBe("ask");
    expect(bash("cat > t.ts <<'EOF'\nexecSync('cf deploy')\nEOF\nnpx vite-node t.ts")).toBe("ask");
  });

  it("不是 heredoc 的 << 不略過後面的行", () => {
    expect(bash("echo '<<X'\nnpx wrangler deploy")).toBe("ask");
    expect(bash("echo $((1<<2))\nnpx wrangler deploy")).toBe("ask");
    expect(bash("cat <<<EOF\ncf deploy --mode kuramai")).toBe("ask");
  });

  it("commit、PR 和 issue 的訊息參數不當成指令", () => {
    expect(bash('git commit -q -m "fix(scripts): cf deploy 改成 --mode kuramai" -m "cf d1 query 的說明"')).toBeUndefined();
    expect(bash("gh pr create --title 'docs: cf deploy' --body 'wrangler rollback (舊 Worker)'")).toBeUndefined();
    expect(bash('git commit -m "x" && cf deploy --mode kuramai')).toBe("ask");
  });

  it("cf 的 -m 是 --mode，不當成訊息略過", () => {
    expect(bash("cf deploy --mode kuramai-test -m 'kuramai'")).toBe("ask");
    expect(bash('cf deploy -m "kuramai" --tag kuramai-test')).toBe("ask");
    expect(bash("cf d1 execute kuramai-test --remote -m 'kuramai' --command 'DELETE FROM t'")).toBe("ask");
    expect(bash('cf deploy -m "kuramai-test"')).toBe("allow");
    expect(bash('git add -A && git commit -q -m "cf deploy" -m "kuramai" && cf deploy --mode kuramai-test')).toBeUndefined();
  });

  it("訊息參數裡的指令替換照樣判斷", () => {
    expect(bash('git commit -m "$(npx wrangler deploy)"')).toBe("ask");
    expect(bash('gh issue create --body "$(cf deploy --mode kuramai)"')).toBe("ask");
    expect(bash('git commit -m "`pnpm deploy:prod`"')).toBe("ask");
  });

  it("同一段指令同時寫了測試和正式時要問", () => {
    expect(bash("cf deploy --mode kuramai-test --mode kuramai")).toBe("ask");
  });
});

describe("hook 腳本的輸入和輸出", () => {
  const script = fileURLToPath(new URL("./cloudflare-guard.ts", import.meta.url));
  const run = (stdin: string) => spawnSync(process.execPath, [script], { input: stdin, encoding: "utf8" });

  it("要問時輸出 PreToolUse 的 ask 決定", () => {
    const out = run(JSON.stringify({ tool_name: "Bash", tool_input: { command: "pnpm deploy:prod" } }));
    expect(out.status).toBe(0);
    expect(JSON.parse(out.stdout).hookSpecificOutput).toMatchObject({ hookEventName: "PreToolUse", permissionDecision: "ask" });
  });

  it("和 Cloudflare 無關時不輸出", () => {
    const out = run(JSON.stringify({ tool_name: "Bash", tool_input: { command: "git status" } }));
    expect(out.status).toBe(0);
    expect(out.stdout).toBe("");
  });

  it("讀不懂輸入時要問", () => {
    const out = run("not json");
    expect(JSON.parse(out.stdout).hookSpecificOutput.permissionDecision).toBe("ask");
  });
});
