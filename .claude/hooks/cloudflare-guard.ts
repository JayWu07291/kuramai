import { ENVIRONMENTS, PRODUCTION, TEST } from "../../api/environments.ts";

export type ToolCall = { tool_name: string; tool_input: { command?: unknown } };
export type Decision = "allow" | "ask";

const normalize = (w: string) => w.toLowerCase().replaceAll("-", "");

const TEST_TARGETS = new Set([TEST, ENVIRONMENTS[TEST].d1Id].map(normalize));
const PRODUCTION_TARGETS = new Set([PRODUCTION, ENVIRONMENTS[PRODUCTION].d1Id, "ledger"].map(normalize));

const joinContinuations = (command: string) => command.replace(/\\\r?\n/g, " ");

const QUOTED_HEREDOC = /(?<![<\w$(])<<(?!<)-?\s*(["'])([A-Za-z_]\w*)\1/;
const WRITES_TEXT = /^\s*(cat\s+>>?\s*\S+|git\s+commit\b.*\s-F\s*-|gh\s.*\s(-F|--body-file)\s*-)\s*$/;
const EXECUTOR =
  /(^|[\s;&|(`/\\-])(bash|sh|zsh|pwsh|powershell|eval|source|node|python3?|py|tsx|bun|deno|xargs|\.)(\.exe)?(\s|$)|(^|[\s;&|(])\.{1,2}\/|\S\.sh(\s|$)/m;

function textHeredoc(line: string): string | undefined {
  const m = QUOTED_HEREDOC.exec(line);
  if (!m) return undefined;
  const consumer = line.slice(0, m.index).split(/&&|\|\||;/).pop() ?? "";
  const rest = line.slice(m.index + m[0].length);
  return WRITES_TEXT.test(consumer) && !/[|<]/.test(rest) ? m[2] : undefined;
}

function dropTextHeredocs(command: string): string {
  const kept: string[] = [];
  const lines = command.split("\n");
  for (let i = 0; i < lines.length; i++) {
    kept.push(lines[i]);
    const delimiter = textHeredoc(lines[i]);
    if (delimiter === undefined) continue;
    while (i + 1 < lines.length && lines[i + 1].trim() !== delimiter) i++;
    i++;
  }
  const stripped = kept.join("\n");
  return EXECUTOR.test(stripped) ? command : stripped;
}

const LITERAL = String.raw`("(?:[^"\x60$]|\$(?!\())*"|'[^']*')`;
const MESSAGE_ARGS = new RegExp(String.raw`(^|\s)(--message|--title|--body|--notes)(\s+|=)` + LITERAL, "g");
const GIT_COMMIT = /\bgit\s+(-\S+\s+)*commit\b[^;&|\n]*/g;
const COMMIT_MESSAGE = new RegExp(String.raw`(\s-m)(\s+|=)` + LITERAL, "g");

const dropMessages = (command: string) =>
  command
    .replace(GIT_COMMIT, (commit) => commit.replace(COMMIT_MESSAGE, "$1$2''"))
    .replace(MESSAGE_ARGS, "$1$2$3''");

const segments = (command: string) => command.split(/[;&|\n()`]+/).filter((s) => s.trim() !== "");

const quotedCommands = (command: string) =>
  [...command.matchAll(/"([^"]*)"|'([^']*)'/g)].map((m) => m[1] ?? m[2] ?? "").filter((q) => /\s/.test(q.trim()));

function words(segment: string): string[] {
  return (segment.match(/(?:"[^"]*"|'[^']*'|[^\s"'])+/g) ?? [])
    .map((w) => w.replace(/["']/g, ""))
    .flatMap((w) => w.split("="));
}

const basename = (w: string) => w.split(/[\\/]/).pop() ?? "";

const program = (w: string) =>
  basename(w)
    .replace(/@[^@]*$/, "")
    .replace(/\.(cmd|exe|ps1)$/i, "");

function isCloudflareCli(ws: string[]): boolean {
  return ws.some((w) => program(w) === "cf" || program(w) === "wrangler");
}

const LAUNCHERS = /^(npx|pnpm|exec|timeout|\d+)$/;
const RUNNERS = new Set(["node", "tsx", "bun", "deno", "ts-node", "vite-node"]);

function runScriptAt(ws: string[], name: string): number {
  const at = ws.findIndex((w) => basename(w) === name);
  if (at < 0) return -1;
  const before = ws.slice(0, at).filter((w) => !LAUNCHERS.test(w));
  return before.length === 0 || before.some((w) => RUNNERS.has(program(w))) ? at : -1;
}

function isCloudScript(ws: string[]): boolean {
  if (runScriptAt(ws, "deploy.ts") >= 0) return true;
  const reset = runScriptAt(ws, "reset-db.ts");
  return reset >= 0 && ws.slice(reset + 1).join(" ") !== "local";
}

const TEST_SCRIPTS = new Set(["pnpm deploy:test", "pnpm api:db:reset:test"]);

const isTestScript = (ws: string[]) => TEST_SCRIPTS.has(ws.filter((w) => w !== "run").join(" "));

const CLOUD_WORDS = new Set(["deploy", "rollback", "upload", "secret", "secrets", "restore", "delete", "--remote"]);

function touchesCloud(ws: string[]): boolean {
  if (ws.some((w) => CLOUD_WORDS.has(w))) return true;
  if ((ws.includes("deployments") || ws.includes("versions")) && ws.includes("create")) return true;
  if (ws.includes("d1") && ["edit", "undelete", "create"].some((w) => ws.includes(w))) return true;
  const d1Write =
    ["execute", "query", "raw"].some((w) => ws.includes(w)) || (ws.includes("migrations") && ws.includes("apply"));
  return d1Write && !ws.includes("--local");
}

const ZERO_TRUST_READS = new Set(["list", "get"]);
const ZERO_TRUST_WRITES = new Set(["create", "update", "delete", "edit", "rotate", "refresh", "revoke", "make-reusable"]);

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
  if (!cloud || ws.includes("--dry-run")) return undefined;
  if (ws.some((w) => program(w) === "wrangler")) return "ask";
  const test = ws.some((w) => TEST_TARGETS.has(normalize(w)));
  const production = ws.some((w) => PRODUCTION_TARGETS.has(normalize(w)));
  const otherD1 = ws.some((w) => D1_ID.test(w) && !TEST_TARGETS.has(normalize(w)));
  return test && !production && !otherD1 ? "allow" : "ask";
}

const D1_ID = /^[0-9a-f]{8}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{12}$/i;

const CLOUDFLARE_MCP_EXECUTE = "mcp__plugin_cloudflare_cloudflare__execute";

export function decide(call: ToolCall): Decision | undefined {
  if (call.tool_name === CLOUDFLARE_MCP_EXECUTE) return "ask";
  const command = typeof call.tool_input.command === "string" ? call.tool_input.command : "";
  const text = dropMessages(dropTextHeredocs(command));
  if (/\bdeploy:prod\b/.test(text)) return "ask";
  return decideCommand(joinContinuations(text));
}

function decideCommand(command: string): Decision | undefined {
  if (quotedCommands(command).some((q) => decideCommand(q) === "ask")) return "ask";
  const decisions = segments(command).map(decideSegment);
  if (decisions.includes("ask")) return "ask";
  if (decisions.length > 0 && decisions.every((d) => d === "allow")) return "allow";
  return undefined;
}

const REASONS: Record<Decision, string> = {
  allow: `明確指向測試環境（${TEST}）。`,
  ask: "可能碰到正式環境：沒寫環境、指向正式環境、pnpm deploy:prod 或 Cloudflare MCP 的 execute（#148 決定 11）。",
};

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
