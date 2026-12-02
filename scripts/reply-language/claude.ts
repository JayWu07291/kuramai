import { readStdin } from "../cloudflare-guard/stdin.ts";
import { judge } from "./rules.ts";

type StopInput = { stop_hook_active?: unknown; last_assistant_message?: unknown };

export type ClaudeOutput = { decision: "block"; reason: string };

export function claudeHook(stdin: string): ClaudeOutput | undefined {
  try {
    const input = JSON.parse(stdin) as StopInput;
    if (typeof input.last_assistant_message !== "string") return undefined;
    const verdict = judge(input.last_assistant_message, input.stop_hook_active === true);
    return verdict.block ? { decision: "block", reason: verdict.reason } : undefined;
  } catch {
    return undefined;
  }
}

if (import.meta.main) {
  const output = claudeHook(await readStdin());
  if (output) process.stdout.write(JSON.stringify(output));
}
