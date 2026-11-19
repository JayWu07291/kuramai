import { ENVIRONMENTS, PRODUCTION, TEST } from "../../api/environments.ts";

export type ToolCall = { tool_name: string; tool_input: { command?: unknown } };
export type Decision = "allow" | "ask";

/** 比對用的寫法：小寫、去掉連字號。`cf` 也收 32 個十六進位字元的 D1 ID，大小寫也不同。 */
const normalize = (w: string) => w.toLowerCase().replaceAll("-", "");

/** 指向測試環境的字：環境名稱（`--mode`、`--worker`、D1 名稱）和測試 D1 的 ID。 */
const TEST_TARGETS = new Set([TEST, ENVIRONMENTS[TEST].d1Id].map(normalize));
/** 指向正式環境的字，含舊 Worker 的 `ledger`。和測試的字同時出現時，當成正式。 */
const PRODUCTION_TARGETS = new Set([PRODUCTION, ENVIRONMENTS[PRODUCTION].d1Id, "ledger"].map(normalize));

/** 行尾反斜線的續行接回同一行。 */
const joinContinuations = (command: string) => command.replace(/\\\r?\n/g, " ");

/** 把指令拆成可以各自判斷的片段：`&&`、`||`、`&`、`;`、`|`、換行，子 shell（`$(…)`、`(…)`、反引號）的邊界。 */
const segments = (command: string) => command.split(/[;&|\n()`]+/).filter((s) => s.trim() !== "");

/**
 * 引號裡含空白的字串。`bash -lc "…"`、`pwsh -Command "…"`、`kero send x "…"` 都把指令放在引號裡，
 * 所以每個這樣的字串也當成指令判斷，不必列舉外面是哪個程式。
 */
const quotedCommands = (command: string) =>
  [...command.matchAll(/"([^"]*)"|'([^']*)'/g)].map((m) => m[1] ?? m[2] ?? "").filter((q) => /\s/.test(q.trim()));

/** 把一段指令拆成字，照 shell 的方式把相連的引號片段合成 1 個字再去掉引號。`--mode=x` 拆成 `--mode` 和 `x`。 */
function words(segment: string): string[] {
  return (segment.match(/(?:"[^"]*"|'[^']*'|[^\s"'])+/g) ?? [])
    .map((w) => w.replace(/["']/g, ""))
    .flatMap((w) => w.split("="));
}

const basename = (w: string) => w.split(/[\\/]/).pop() ?? "";

/** `cf`、`npx cf`、`node_modules/.bin/wrangler.cmd` 都算。 */
function isCloudflareCli(ws: string[]): boolean {
  return ws.some((w) => /^(cf|wrangler)(\.cmd|\.exe|\.ps1)?$/.test(basename(w)));
}

/**
 * 改動雲端的腳本：`node scripts/deploy.ts <環境>`（`pnpm deploy:prod`、`pnpm deploy:test` 背後的腳本），
 * 和 `node scripts/reset-db.ts <環境>`（`pnpm api:db:reset:test` 背後的腳本）。重設腳本只寫 `local` 時只碰本機 D1。
 */
function isCloudScript(ws: string[]): boolean {
  if (ws.some((w) => basename(w) === "deploy.ts")) return true;
  const reset = ws.findIndex((w) => basename(w) === "reset-db.ts");
  return reset >= 0 && ws.slice(reset + 1).join(" ") !== "local";
}

/** 只碰測試環境的 pnpm script：部署測試環境、重設測試 D1。 */
const TEST_SCRIPTS = new Set(["pnpm deploy:test", "pnpm api:db:reset:test"]);

/** 整段就是 `pnpm [run] <TEST_SCRIPTS 之一>`。 */
const isTestScript = (ws: string[]) => TEST_SCRIPTS.has(ws.filter((w) => w !== "run").join(" "));

/** 不論本機或遠端，出現就算改動雲端的字：部署、切換版本、secret、restore、刪除。 */
const CLOUD_WORDS = new Set(["deploy", "rollback", "upload", "secret", "secrets", "restore", "delete", "--remote"]);

/** 部署、遠端 D1 操作、secret。只寫 `--local` 的 D1 操作只碰本機。 */
function touchesCloud(ws: string[]): boolean {
  if (ws.some((w) => CLOUD_WORDS.has(w))) return true;
  if ((ws.includes("deployments") || ws.includes("versions")) && ws.includes("create")) return true;
  // `cf d1` 改動雲端資料庫的子指令。
  if (ws.includes("d1") && ["edit", "undelete", "create"].some((w) => ws.includes(w))) return true;
  const d1Write =
    ["execute", "query", "raw"].some((w) => ws.includes(w)) || (ws.includes("migrations") && ws.includes("apply"));
  return d1Write && !ws.includes("--local");
}

/** `cf zero-trust` 的唯讀動詞。 */
const ZERO_TRUST_READS = new Set(["list", "get"]);
/** `cf zero-trust` 會改動的動詞：用來找出子指令的動詞，參數剛好叫 list 或 get 時不誤判成唯讀。 */
const ZERO_TRUST_WRITES = new Set(["create", "update", "delete", "edit", "rotate", "refresh", "revoke", "make-reusable"]);

/**
 * 改動 Access 的 `cf zero-trust` 指令（#208）。Access 的應用程式、policy 和 service token 在正式和測試環境共用的帳號，
 * 指令中的名稱看不出影響哪個環境的登入，所以寫了測試環境也要問。
 * 唯讀的條件：`--help`、`-h`，或 `zero-trust` 之後第一個認得的動詞是 list 或 get。認不得動詞時要問。
 */
function changesAccess(ws: string[]): boolean {
  const at = ws.indexOf("zero-trust");
  if (!isCloudflareCli(ws) || at < 0) return false;
  if (ws.includes("--help") || ws.includes("-h")) return false;
  const verb = ws.slice(at + 1).find((w) => ZERO_TRUST_READS.has(w) || ZERO_TRUST_WRITES.has(w));
  return verb === undefined || !ZERO_TRUST_READS.has(verb);
}

function decideSegment(segment: string): Decision | undefined {
  const ws = words(segment);
  if (isTestScript(ws)) return "allow";
  if (changesAccess(ws)) return "ask";
  const cloud = isCloudScript(ws) || (isCloudflareCli(ws) && touchesCloud(ws));
  // `--dry-run` 只在本機建置和檢查，不上傳。
  if (!cloud || ws.includes("--dry-run")) return undefined;
  // 測試環境只用 `cf`。Wrangler 的 `--env` 在 wrangler.jsonc 沒有那個環境時，沿用正式的 ledger 設定。
  if (ws.some((w) => /^wrangler(\.cmd|\.exe|\.ps1)?$/.test(basename(w)))) return "ask";
  const test = ws.some((w) => TEST_TARGETS.has(normalize(w)));
  const production = ws.some((w) => PRODUCTION_TARGETS.has(normalize(w)));
  // `--mode` 只決定讀哪份設定，`cf d1` 實際操作的是參數中的 ID，所以測試 D1 以外的 ID 都當成正式。
  const otherD1 = ws.some((w) => D1_ID.test(w) && !TEST_TARGETS.has(normalize(w)));
  return test && !production && !otherD1 ? "allow" : "ask";
}

/** D1 的 ID：UUID，或去掉連字號的 32 個十六進位字元。 */
const D1_ID = /^[0-9a-f]{8}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{12}$/i;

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
  return decideCommand(joinContinuations(command));
}

function decideCommand(command: string): Decision | undefined {
  // 引號裡的指令只能讓結果變成 ask，不擋外層的 allow（例如 `--sql "SELECT 1"`）。
  if (quotedCommands(command).some((q) => decideCommand(q) === "ask")) return "ask";
  const decisions = segments(command).map(decideSegment);
  if (decisions.includes("ask")) return "ask";
  // allow 會略過一般的權限提示，所以每一段都是測試環境的指令時才放行；串了其他指令就交給一般的權限規則。
  if (decisions.length > 0 && decisions.every((d) => d === "allow")) return "allow";
  return undefined;
}

const REASONS: Record<Decision, string> = {
  allow: `明確指向測試環境（${TEST}）。`,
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
