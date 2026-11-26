import { type Decision, decide, REASONS } from "./rules.ts";
import { readStdin } from "./stdin.ts";

type AntigravityInput = { toolCall?: { name?: unknown; args?: { CommandLine?: unknown } } };

export type AntigravityOutput = { decision: "allow" | "auto_approve" | "force_ask"; reason?: string };

const OUTPUTS: Record<Decision, AntigravityOutput> = {
  allow: { decision: "auto_approve", reason: REASONS.allow },
  ask: { decision: "force_ask", reason: REASONS.ask },
};

export function antigravityHook(stdin: string): AntigravityOutput {
  let decision: Decision | undefined;
  try {
    const { toolCall } = JSON.parse(stdin) as AntigravityInput;
    if (toolCall?.name !== "run_command") return { decision: "allow" };
    decision = decide({ kind: "shell", command: toolCall.args?.CommandLine });
  } catch {
    decision = "ask";
  }
  return decision ? OUTPUTS[decision] : { decision: "allow" };
}

if (import.meta.main) process.stdout.write(JSON.stringify(antigravityHook(await readStdin())));
