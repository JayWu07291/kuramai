import { readFileSync } from "node:fs";
import { readStdin } from "../cloudflare-guard/stdin.ts";
import { judge } from "./rules.ts";

type StopInput = { stop_hook_active?: unknown; last_assistant_message?: unknown; transcript_path?: unknown };

type ContentBlock = { type?: unknown; text?: unknown };
type TranscriptEntry = { type?: unknown; message?: { content?: unknown } };

export type ClaudeOutput = { decision: "block"; reason: string };

const textOf = (content: unknown): string => {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  return content
    .filter((b: ContentBlock) => b?.type === "text" && typeof b.text === "string")
    .map((b: ContentBlock) => b.text as string)
    .join("\n");
};

export function lastAssistantText(transcript: string): string {
  const lines = transcript.split(/\r?\n/).filter((l) => l.trim() !== "");
  for (let i = lines.length - 1; i >= 0; i--) {
    let entry: TranscriptEntry;
    try {
      entry = JSON.parse(lines[i]) as TranscriptEntry;
    } catch {
      continue;
    }
    if (entry.type !== "assistant") continue;
    const text = textOf(entry.message?.content);
    if (text.trim() !== "") return text;
  }
  return "";
}

function replyOf(input: StopInput, readFile: (path: string) => string): string {
  if (typeof input.last_assistant_message === "string") return input.last_assistant_message;
  if (typeof input.transcript_path !== "string") return "";
  return lastAssistantText(readFile(input.transcript_path));
}

const readUtf8 = (path: string) => readFileSync(path, "utf8");

export function claudeHook(stdin: string, readFile: (path: string) => string = readUtf8): ClaudeOutput | undefined {
  try {
    const input = JSON.parse(stdin) as StopInput;
    const verdict = judge(replyOf(input, readFile), input.stop_hook_active === true);
    return verdict.block ? { decision: "block", reason: verdict.reason } : undefined;
  } catch {
    return undefined;
  }
}

if (import.meta.main) {
  const output = claudeHook(await readStdin());
  if (output) process.stdout.write(JSON.stringify(output));
}
