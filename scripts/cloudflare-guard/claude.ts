import { type Call, type Decision, decide, REASONS } from "./rules.ts";
import { readStdin } from "./stdin.ts";

const CLOUDFLARE_MCP_EXECUTE = "mcp__cloudflare__execute";

type ClaudeInput = { tool_name?: unknown; tool_input?: { command?: unknown } };

export type ClaudeOutput = {
  hookSpecificOutput: { hookEventName: "PreToolUse"; permissionDecision: Decision; permissionDecisionReason: string };
};

function callOf(input: ClaudeInput): Call {
  if (input.tool_name === CLOUDFLARE_MCP_EXECUTE) return { kind: "cloudflare-mcp-execute" };
  return { kind: "shell", command: input.tool_input?.command };
}

function outputOf(decision: Decision): ClaudeOutput {
  return {
    hookSpecificOutput: {
      hookEventName: "PreToolUse",
      permissionDecision: decision,
      permissionDecisionReason: REASONS[decision],
    },
  };
}

export function claudeHook(stdin: string): ClaudeOutput | undefined {
  let decision: Decision | undefined;
  try {
    decision = decide(callOf(JSON.parse(stdin) as ClaudeInput));
  } catch {
    decision = "ask";
  }
  return decision ? outputOf(decision) : undefined;
}

export async function runClaudeHook(read: () => Promise<string> = readStdin): Promise<ClaudeOutput | undefined> {
  try {
    return claudeHook(await read());
  } catch {
    return outputOf("ask");
  }
}

if (import.meta.main) {
  const output = await runClaudeHook();
  if (output) process.stdout.write(JSON.stringify(output));
}
