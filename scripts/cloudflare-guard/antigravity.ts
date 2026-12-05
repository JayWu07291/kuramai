import { type Decision, decide, REASONS } from "./rules.ts";
import { readStdin } from "./stdin.ts";

const CLOUDFLARE_MCP_EXECUTE = "mcp__cloudflare__execute";
const CLOUDFLARE_MCP_READONLY_TOOLS = new Set(["docs", "search", "whoami"]);
const AUTO_APPROVE_COMMANDS = new Set(["pnpm api:db:reset:local", "gh pr merge --auto --merge"]);
const AUTO_APPROVE_REASON = "符合專案自動放行白名單的單一指令。";

export type AntigravityOutput = { decision: "allow" | "auto_approve" | "force_ask"; reason?: string };

const OUTPUTS: Record<Decision, AntigravityOutput> = {
  allow: { decision: "auto_approve", reason: REASONS.allow },
  ask: { decision: "force_ask", reason: REASONS.ask },
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function handleCall(input: unknown): AntigravityOutput {
  if (!isRecord(input) || !isRecord(input.toolCall)) return OUTPUTS.ask;
  const { name, args } = input.toolCall;

  if (name === CLOUDFLARE_MCP_EXECUTE) {
    return OUTPUTS[decide({ kind: "cloudflare-mcp-execute" }) ?? "ask"];
  }

  if (name === "call_mcp_tool") {
    if (!isRecord(args)) return OUTPUTS.ask;
    const { ServerName, ToolName } = args;
    if (typeof ServerName !== "string" || ServerName.trim() === "") return OUTPUTS.ask;
    if (typeof ToolName !== "string" || ToolName.trim() === "") return OUTPUTS.ask;
    if (ServerName === "cloudflare") {
      return CLOUDFLARE_MCP_READONLY_TOOLS.has(ToolName)
        ? { decision: "allow" }
        : OUTPUTS[decide({ kind: "cloudflare-mcp-execute" }) ?? "ask"];
    }
    return { decision: "allow" };
  }

  if (name === "run_command") {
    if (!isRecord(args) || typeof args.CommandLine !== "string") return OUTPUTS.ask;
    const command = args.CommandLine;
    const decision = decide({ kind: "shell", command });
    if (decision) return OUTPUTS[decision];
    if (AUTO_APPROVE_COMMANDS.has(command.trim())) {
      return { decision: "auto_approve", reason: AUTO_APPROVE_REASON };
    }
    return { decision: "allow" };
  }

  return OUTPUTS.ask;
}

export function antigravityHook(stdin: string): AntigravityOutput {
  try {
    return handleCall(JSON.parse(stdin));
  } catch {
    return OUTPUTS.ask;
  }
}

export async function runAntigravityHook(read: () => Promise<string> = readStdin): Promise<AntigravityOutput> {
  try {
    return antigravityHook(await read());
  } catch {
    return OUTPUTS.ask;
  }
}

if (import.meta.main) process.stdout.write(JSON.stringify(await runAntigravityHook()));
