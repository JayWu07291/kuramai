import { ENVIRONMENTS, PRODUCTION, TEST } from "../../api/environments.ts";

export type ToolCall = { tool_name: string; tool_input: { command?: unknown } };
export type Decision = "allow" | "ask";

/** 指向測試環境的字：環境名稱（`--mode`、`--worker`、D1 名稱）和測試 D1 的 ID。 */
const TEST_TARGETS = new Set<string>([TEST, ENVIRONMENTS[TEST].d1Id]);
/** 指向正式環境的字。和測試的字同時出現時，當成正式。 */
const PRODUCTION_TARGETS = new Set<string>([PRODUCTION, ENVIRONMENTS[PRODUCTION].d1Id]);

/** 把一段指令拆成字。去掉引號，`--mode=x` 拆成 `--mode` 和 `x`。 */
function words(segment: string): string[] {
  return (segment.match(/"[^"]*"|'[^']*'|[^\s"']+/g) ?? [])
    .map((w) => w.replace(/^["']|["']$/g, ""))
    .flatMap((w) => w.split("="));
}

/** `cf`、`npx cf`、`node_modules/.bin/wrangler.cmd` 都算。 */
function isCloudflareCli(ws: string[]): boolean {
  return ws.some((w) => /^(cf|wrangler)(\.cmd|\.exe)?$/.test(w.split(/[\\/]/).pop() ?? ""));
}

/** 不論本機或遠端，出現就算改動雲端的字：部署、切換版本、secret、restore、刪除。 */
const CLOUD_WORDS = new Set(["deploy", "rollback", "upload", "secret", "secrets", "restore", "delete", "--remote"]);

/** 部署、遠端 D1 操作、secret。只寫 `--local` 的 D1 操作只碰本機。 */
function touchesCloud(ws: string[]): boolean {
  if (ws.some((w) => CLOUD_WORDS.has(w))) return true;
  if ((ws.includes("deployments") || ws.includes("versions")) && ws.includes("create")) return true;
  const d1Write = ws.includes("execute") || ws.includes("query") || (ws.includes("migrations") && ws.includes("apply"));
  return d1Write && !ws.includes("--local");
}

function decideSegment(segment: string): Decision | undefined {
  const ws = words(segment);
  // 部署測試環境的固定 script（scripts/deploy.ts kuramai-test）。
  if (ws.includes("deploy:test")) return "allow";
  // `--dry-run` 只在本機建置和檢查，不上傳。
  if (!isCloudflareCli(ws) || !touchesCloud(ws) || ws.includes("--dry-run")) return undefined;
  const test = ws.some((w) => TEST_TARGETS.has(w));
  const production = ws.some((w) => PRODUCTION_TARGETS.has(w));
  return test && !production ? "allow" : "ask";
}

/** Cloudflare MCP 的 `execute` 能呼叫任何 Cloudflare API，看不出指向哪個環境。 */
const CLOUDFLARE_MCP_EXECUTE = "mcp__plugin_cloudflare_cloudflare__execute";

/**
 * 回傳 `"allow"`（明確指向測試環境）、`"ask"`（可能碰正式環境），或 `undefined`（和 Cloudflare 無關，交給一般的權限規則）。
 * 規則來自 #148 決定 11。
 */
export function decide(call: ToolCall): Decision | undefined {
  if (call.tool_name === CLOUDFLARE_MCP_EXECUTE) return "ask";
  const command = typeof call.tool_input.command === "string" ? call.tool_input.command : "";
  // 正式部署只用這個 script。
  if (/\bdeploy:prod\b/.test(command)) return "ask";
  const decisions = command.split(/&&|\|\||[;|\n]/).map(decideSegment);
  if (decisions.includes("ask")) return "ask";
  if (decisions.includes("allow")) return "allow";
  return undefined;
}

const REASONS: Record<Decision, string> = {
  allow: "明確指向測試環境（kuramai-test）。",
  ask: "可能碰到正式環境：沒寫環境、指向正式環境、pnpm deploy:prod 或 Cloudflare MCP 的 execute（#148 決定 11）。",
};

/** Claude Code 從 stdin 送來工具呼叫的 JSON，從 stdout 讀決定。讀不懂輸入時要問。 */
async function main() {
  let input = "";
  for await (const chunk of process.stdin) input += chunk;
  let decision: Decision | undefined;
  try {
    decision = decide(JSON.parse(input) as ToolCall);
  } catch {
    decision = "ask";
  }
  if (!decision) return;
  const hookSpecificOutput = {
    hookEventName: "PreToolUse",
    permissionDecision: decision,
    permissionDecisionReason: REASONS[decision],
  };
  process.stdout.write(JSON.stringify({ hookSpecificOutput }));
}

if (import.meta.main) await main();
