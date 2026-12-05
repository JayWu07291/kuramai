import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { antigravityHook, runAntigravityHook } from "../scripts/cloudflare-guard/antigravity.ts";
import { claudeHook, runClaudeHook } from "../scripts/cloudflare-guard/claude.ts";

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

  it("Antigravity 的 hooks.json matcher 同時攔截 run_command、call_mcp_tool 和 mcp__cloudflare__execute", () => {
    const config = JSON.parse(readFileSync(fileURLToPath(new URL("../.agents/hooks.json", import.meta.url)), "utf8"));
    const matchers = (config["cloudflare-guard"].PreToolUse as { matcher: string }[]).flatMap((h) => h.matcher.split("|"));
    expect(matchers).toEqual(expect.arrayContaining(["run_command", "call_mcp_tool", "mcp__cloudflare__execute"]));
  });

  it("Antigravity 的 call_mcp_tool 只放行 Cloudflare 唯讀工具與其他合法 MCP 呼叫", () => {
    for (const tool of ["execute", "d1_studio", "usage_alert", "submit_feedback"]) {
      const out = antigravityHook(
        JSON.stringify({ toolCall: { name: "call_mcp_tool", args: { ServerName: "cloudflare", ToolName: tool } } }),
      );
      expect(out.decision).toBe("force_ask");
      expect(out.reason).toContain("正式環境");
    }

    for (const tool of ["docs", "search", "whoami"]) {
      expect(
        antigravityHook(
          JSON.stringify({ toolCall: { name: "call_mcp_tool", args: { ServerName: "cloudflare", ToolName: tool } } }),
        ).decision,
      ).toBe("allow");
    }

    expect(
      antigravityHook(
        JSON.stringify({ toolCall: { name: "call_mcp_tool", args: { ServerName: "other", ToolName: "execute" } } }),
      ).decision,
    ).toBe("allow");
  });

  it("Antigravity 的 call_mcp_tool 缺少或非字串的 ServerName / ToolName 時回 force_ask", () => {
    const malformed = [
      { toolCall: { name: "call_mcp_tool" } },
      { toolCall: { name: "call_mcp_tool", args: {} } },
      { toolCall: { name: "call_mcp_tool", args: { ServerName: "cloudflare" } } },
      { toolCall: { name: "call_mcp_tool", args: { ToolName: "search" } } },
      { toolCall: { name: "call_mcp_tool", args: { ServerName: 123, ToolName: "search" } } },
      { toolCall: { name: "call_mcp_tool", args: { ServerName: "cloudflare", ToolName: null } } },
      { toolCall: { name: "call_mcp_tool", args: { ServerName: "", ToolName: "search" } } },
    ];
    for (const payload of malformed) {
      expect(antigravityHook(JSON.stringify(payload)).decision).toBe("force_ask");
    }
  });

  it("Antigravity 的 eager 模式 mcp__cloudflare__execute 一律回 force_ask", () => {
    const out = antigravityHook(JSON.stringify({ toolCall: { name: "mcp__cloudflare__execute", args: {} } }));
    expect(out.decision).toBe("force_ask");
    expect(out.reason).toContain("正式環境");
  });

  it("Antigravity 對精確白名單單一指令回 auto_approve，且不改動 Claude Code 行為", () => {
    for (const command of ["pnpm api:db:reset:local", "gh pr merge --auto --merge"]) {
      expect(antigravity(command)).toBe("auto_approve");
      expect(claude(command)).toBeUndefined();
    }
  });

  it("Antigravity 白名單不接受串接、重導向或額外參數", () => {
    const bypasses = [
      "pnpm api:db:reset:local && git status",
      "pnpm api:db:reset:local; echo hi",
      "pnpm api:db:reset:local | cat",
      "pnpm api:db:reset:local > out.txt",
      "pnpm api:db:reset:local --extra",
      "gh pr merge --auto --merge && echo hi",
      "gh pr merge --auto --merge; whoami",
      "gh pr merge --auto --merge | cat",
      "gh pr merge --auto --merge < in.txt",
      "gh pr merge --auto --merge --admin",
      "gh pr merge --auto --merge\necho hi",
    ];
    for (const command of bypasses) {
      expect(antigravity(command)).not.toBe("auto_approve");
    }
    expect(antigravity("pnpm api:db:reset:local && pnpm deploy:prod")).toBe("force_ask");
  });

  it("Antigravity 遇到未知 toolCall.name、缺 toolCall 或缺／非字串 CommandLine 時一律回 force_ask", () => {
    const failClosedCases = [
      "{}",
      "[]",
      JSON.stringify({ toolCall: { name: "view_file", args: {} } }),
      JSON.stringify({ toolCall: { name: "run_command" } }),
      JSON.stringify({ toolCall: { name: "run_command", args: {} } }),
      JSON.stringify({ toolCall: { name: "run_command", args: { CommandLine: 123 } } }),
      JSON.stringify({ toolCall: { name: "run_command", args: { CommandLine: null } } }),
    ];
    for (const stdin of failClosedCases) {
      expect(antigravityHook(stdin).decision).toBe("force_ask");
    }
  });

  it("讀不懂輸入或空輸入時 2 邊都要問", () => {
    expect(claudeHook("not json")?.hookSpecificOutput.permissionDecision).toBe("ask");
    expect(claudeHook("")?.hookSpecificOutput.permissionDecision).toBe("ask");
    expect(antigravityHook("not json").decision).toBe("force_ask");
    expect(antigravityHook("").decision).toBe("force_ask");
  });

  it("readStdin 拋出 I/O 錯誤時 2 邊都維持 fail-closed", async () => {
    const failRead = () => Promise.reject(new Error("EIO"));
    expect((await runClaudeHook(failRead))?.hookSpecificOutput.permissionDecision).toBe("ask");
    expect((await runAntigravityHook(failRead)).decision).toBe("force_ask");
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
