import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { antigravityHook } from "../scripts/cloudflare-guard/antigravity.ts";
import { claudeHook } from "../scripts/cloudflare-guard/claude.ts";

const claude = (command: string, tool_name = "Bash") =>
  claudeHook(JSON.stringify({ tool_name, tool_input: { command } }))?.hookSpecificOutput.permissionDecision;

const antigravity = (command: string) =>
  antigravityHook(JSON.stringify({ toolCall: { name: "run_command", args: { CommandLine: command, Cwd: "/repo" } } }))
    .decision;

const ANTIGRAVITY_DECISION = { ask: "force_ask", allow: "auto_approve", none: "allow" } as const;

const COMMANDS: [command: string, expected: keyof typeof ANTIGRAVITY_DECISION][] = [
  ["pnpm deploy:prod", "ask"],
  ["pnpm exec cf deploy --mode kuramai", "ask"],
  ["npx wrangler delete --name kuramai-not-a-worker", "ask"],
  ["cf workers delete kuramai-not-a-worker", "ask"],
  ["cf zero-trust access applications update --body @a.json", "ask"],
  ["pnpm deploy:test", "allow"],
  ["pnpm exec cf deploy --mode kuramai-test", "allow"],
  ["git status", "none"],
  ["cf d1 list", "none"],
];

describe("Cloudflare 防護 hook 的 2 個轉接層", () => {
  it.each(COMMANDS)("同一個指令在 2 邊得到同一個判斷：%s", (command, expected) => {
    expect(claude(command) ?? "none").toBe(expected);
    expect(antigravity(command)).toBe(ANTIGRAVITY_DECISION[expected]);
  });

  it("Claude Code 的 PowerShell 工具照同一套規則", () => {
    expect(claude("pnpm exec cf deploy", "PowerShell")).toBe("ask");
    expect(claude("pnpm exec cf deploy --mode kuramai-test", "PowerShell")).toBe("allow");
  });

  it("Claude Code 的 Cloudflare MCP execute 一律要問", () => {
    const out = claudeHook(JSON.stringify({ tool_name: "mcp__cloudflare__execute", tool_input: {} }));
    expect(out?.hookSpecificOutput.permissionDecision).toBe("ask");
  });

  it("hook 的 matcher 和轉接層都認得 .mcp.json 中 Cloudflare MCP 的 execute", () => {
    const repoFile = (path: string) => JSON.parse(readFileSync(fileURLToPath(new URL(`../${path}`, import.meta.url)), "utf8"));
    const servers = repoFile(".mcp.json").mcpServers as Record<string, { url?: string }>;
    const [name] = Object.entries(servers).find(([, s]) => s.url === "https://mcp.cloudflare.com/mcp") ?? [];
    const matchers = (repoFile(".claude/settings.json").hooks.PreToolUse as { matcher: string }[]).flatMap((h) => h.matcher.split("|"));
    expect(matchers).toContain(`mcp__${name}__execute`);
    expect(claudeHook(JSON.stringify({ tool_name: `mcp__${name}__execute`, tool_input: {} }))?.hookSpecificOutput.permissionDecision).toBe("ask");
  });

  it("Antigravity 要問時回 force_ask，不回 ask，並附上理由", () => {
    const out = antigravityHook(JSON.stringify({ toolCall: { name: "run_command", args: { CommandLine: "pnpm deploy:prod" } } }));
    expect(out.decision).toBe("force_ask");
    expect(out.reason).toContain("正式環境");
  });

  it("Antigravity 的其他工具交給它自己的權限規則", () => {
    expect(antigravityHook(JSON.stringify({ toolCall: { name: "view_file", args: {} } })).decision).toBe("allow");
  });

  it("讀不懂輸入時 2 邊都要問", () => {
    expect(claudeHook("not json")?.hookSpecificOutput.permissionDecision).toBe("ask");
    expect(antigravityHook("not json").decision).toBe("force_ask");
  });
});

describe("hook 腳本的輸入和輸出", () => {
  const run = (adapter: string, stdin: string) => {
    const script = fileURLToPath(new URL(`../scripts/cloudflare-guard/${adapter}.ts`, import.meta.url));
    return spawnSync(process.execPath, [script], { input: stdin, encoding: "utf8" });
  };

  it("Claude Code 要問時輸出 PreToolUse 的 ask 決定", () => {
    const out = run("claude", JSON.stringify({ tool_name: "Bash", tool_input: { command: "pnpm deploy:prod" } }));
    expect(out.status).toBe(0);
    expect(JSON.parse(out.stdout).hookSpecificOutput).toMatchObject({ hookEventName: "PreToolUse", permissionDecision: "ask" });
  });

  it("Claude Code 和 Cloudflare 無關時不輸出", () => {
    const out = run("claude", JSON.stringify({ tool_name: "Bash", tool_input: { command: "git status" } }));
    expect(out.status).toBe(0);
    expect(out.stdout).toBe("");
  });

  it("Antigravity 在 .agents 目錄執行 hooks.json 的指令時輸出 force_ask", () => {
    const agents = fileURLToPath(new URL("../.agents/", import.meta.url));
    const config = JSON.parse(readFileSync(`${agents}hooks.json`, "utf8"));
    const [cmd, ...args] = config["cloudflare-guard"].PreToolUse[0].hooks[0].command.split(" ");
    const input = JSON.stringify({ toolCall: { name: "run_command", args: { CommandLine: "pnpm deploy:prod" } } });
    const out = spawnSync(cmd === "node" ? process.execPath : cmd, args, { cwd: agents, input, encoding: "utf8" });
    expect(out.status).toBe(0);
    expect(JSON.parse(out.stdout).decision).toBe("force_ask");
  });

  it("Antigravity 要問時輸出 force_ask", () => {
    const out = run("antigravity", JSON.stringify({ toolCall: { name: "run_command", args: { CommandLine: "pnpm deploy:prod" } } }));
    expect(out.status).toBe(0);
    expect(JSON.parse(out.stdout).decision).toBe("force_ask");
  });
});
