import { type Call, type Decision, decide, REASONS } from "./rules.ts";
import { readStdin } from "./stdin.ts";

const CLOUDFLARE_MCP_EXECUTE = "mcp__plugin_cloudflare_cloudflare__execute";

type ClaudeInput = { tool_name?: unknown; tool_input?: { command?: unknown } };

export type ClaudeOutput = {
  hookSpecificOutput: { hookEventName: "PreToolUse"; permissionDecision: Decision; permissionDecisionReason: string };
};

function callOf(input: ClaudeInput): Call {
  if (input.tool_name === CLOUDFLARE_MCP_EXECUTE) return { kind: "cloudflare-mcp-execute" };
  return { kind: "shell", command: input.tool_input?.command };
}

export function claudeHook(stdin: string): ClaudeOutput | undefined {
  let decision: Decision | undefined;
  try {
    decision = decide(callOf(JSON.parse(stdin) as ClaudeInput));
  } catch {
    decision = "ask";
  }
  if (!decision) return undefined;
  return {
    hookSpecificOutput: {
      hookEventName: "PreToolUse",
      permissionDecision: decision,
      permissionDecisionReason: REASONS[decision],
    },
  };
}

if (import.meta.main) {
  const output = claudeHook(await readStdin());
  if (output) process.stdout.write(JSON.stringify(output));
}
