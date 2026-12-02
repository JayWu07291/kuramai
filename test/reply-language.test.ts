import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { claudeHook, lastAssistantText } from "../scripts/reply-language/claude.ts";
import { isMostlyEnglish, judge, prose, REASON } from "../scripts/reply-language/rules.ts";

const ENGLISH =
  "I updated the Stop hook so it reads the last reply and blocks it once when the reply is mostly English. All tests pass and pnpm check is green.";
const CHINESE =
  "已經修改 Stop hook。它讀取最後一則回覆，回覆主要是英文時擋下 1 次。測試全部通過，pnpm check 也通過。下一步是開 PR，請確認 PR 的標題和內文。";

const stop = (fields: Record<string, unknown>) => JSON.stringify({ hook_event_name: "Stop", ...fields });

describe("回覆語言的判斷規則", () => {
  it("英文回覆會被擋下，原因要求用繁體中文重寫", () => {
    expect(judge(ENGLISH, false)).toEqual({ block: true, reason: REASON });
    expect(REASON).toContain("繁體中文");
  });

  it("中文回覆會放行", () => {
    expect(judge(CHINESE, false)).toEqual({ block: false });
  });

  it("stop_hook_active 是 true 時放行", () => {
    expect(judge(ENGLISH, true)).toEqual({ block: false });
  });

  it("去掉 code 和 URL 後不到 80 字元時放行", () => {
    expect(isMostlyEnglish("Done.")).toBe(false);
    const code = "```ts\n" + "const value = someFunction(argument);\n".repeat(10) + "```";
    expect(isMostlyEnglish(`改好了：\n${code}\n請看 https://example.com/${"a".repeat(100)}`)).toBe(false);
  });

  it("行內 code 不算英文字母", () => {
    const reply = `改了 \`${"scripts/reply-language/rules.ts ".repeat(5)}\` 這些檔案，並在設定檔註冊 hook，測試全部通過，可以開始審查了。`;
    expect(prose(reply)).not.toContain("rules.ts");
    expect(isMostlyEnglish(reply)).toBe(false);
  });

  it("英文字母剛好是中文字的 3 倍時放行，超過時擋下", () => {
    const at = "中".repeat(30) + "a".repeat(90);
    expect(isMostlyEnglish(at)).toBe(false);
    expect(isMostlyEnglish(at + "a")).toBe(true);
  });
});

describe("Claude Code 的 Stop hook", () => {
  it("從 last_assistant_message 讀回覆", () => {
    expect(claudeHook(stop({ last_assistant_message: ENGLISH, stop_hook_active: false }))).toEqual({
      decision: "block",
      reason: REASON,
    });
    expect(claudeHook(stop({ last_assistant_message: CHINESE, stop_hook_active: false }))).toBeUndefined();
    expect(claudeHook(stop({ last_assistant_message: ENGLISH, stop_hook_active: true }))).toBeUndefined();
  });

  it("沒有 last_assistant_message 時讀 transcript 中最後一則有文字的 assistant 回覆", () => {
    const transcript = [
      { type: "user", message: { content: "請修改" } },
      { type: "assistant", message: { content: [{ type: "text", text: CHINESE }] } },
      { type: "assistant", message: { content: [{ type: "text", text: ENGLISH }] } },
      { type: "assistant", message: { content: [{ type: "tool_use", name: "Bash" }] } },
    ]
      .map((e) => JSON.stringify(e))
      .join("\n");
    expect(lastAssistantText(transcript)).toBe(ENGLISH);
    const out = claudeHook(stop({ transcript_path: "/t.jsonl", stop_hook_active: false }), () => transcript);
    expect(out?.decision).toBe("block");
  });

  it("讀不懂輸入時放行", () => {
    expect(claudeHook("not json")).toBeUndefined();
    expect(claudeHook(stop({ transcript_path: "/missing.jsonl" }), () => { throw new Error("ENOENT"); })).toBeUndefined();
  });

  it("用 node 執行時輸出 block 的 JSON", () => {
    const script = fileURLToPath(new URL("../scripts/reply-language/claude.ts", import.meta.url));
    const run = (input: string) => spawnSync(process.execPath, [script], { input, encoding: "utf8" });
    const blocked = run(stop({ last_assistant_message: ENGLISH, stop_hook_active: false }));
    expect(blocked.status).toBe(0);
    expect(JSON.parse(blocked.stdout)).toEqual({ decision: "block", reason: REASON });
    expect(run(stop({ last_assistant_message: CHINESE, stop_hook_active: false })).stdout).toBe("");
  });
});
