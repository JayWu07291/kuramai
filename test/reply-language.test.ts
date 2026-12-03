import { spawnSync } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { claudeHook } from "../scripts/reply-language/claude.ts";
import { judge, REASON } from "../scripts/reply-language/rules.ts";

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

  it("不到 80 字元的英文回覆放行", () => {
    expect(judge("Done. All tests pass and the PR is open.", false)).toEqual({ block: false });
  });

  it("fenced code 和 URL 不算字數", () => {
    const code = "```ts\n" + "const value = someFunction(argument);\n".repeat(10) + "```";
    expect(judge(`改好了：\n${code}\n請看 https://example.com/${"a".repeat(100)}`, false)).toEqual({ block: false });
  });

  it("行內 code 不算英文字母", () => {
    const reply = `改了 \`${"scripts/reply-language/rules.ts ".repeat(5)}\` 這些檔案，並在設定檔註冊 hook，測試全部通過，可以開始審查了。`;
    expect(judge(reply, false)).toEqual({ block: false });
  });

  it("英文字母剛好是中文字的 3 倍時放行，超過時擋下", () => {
    const threeTimes = "中".repeat(30) + "a".repeat(90);
    expect(judge(threeTimes, false).block).toBe(false);
    expect(judge(threeTimes + "a", false).block).toBe(true);
  });
});

describe("Claude Code 的 Stop hook", () => {
  it("英文的 last_assistant_message 會被擋下", () => {
    expect(claudeHook(stop({ last_assistant_message: ENGLISH, stop_hook_active: false }))).toEqual({
      decision: "block",
      reason: REASON,
    });
  });

  it("stop_hook_active 是 true 時放行", () => {
    expect(claudeHook(stop({ last_assistant_message: ENGLISH, stop_hook_active: true }))).toBeUndefined();
  });

  it("最後一則回覆沒有文字時放行，不讀 transcript 中較早的回覆", () => {
    const dir = mkdtempSync(join(tmpdir(), "reply-language-"));
    const transcript = join(dir, "t.jsonl");
    writeFileSync(transcript, JSON.stringify({ type: "assistant", message: { content: [{ type: "text", text: ENGLISH }] } }));
    expect(claudeHook(stop({ transcript_path: transcript, stop_hook_active: false }))).toBeUndefined();
  });

  it("讀不懂輸入時放行", () => {
    expect(claudeHook("not json")).toBeUndefined();
  });

  it("用 node 執行時輸出 block 的 JSON", () => {
    const script = fileURLToPath(new URL("../scripts/reply-language/claude.ts", import.meta.url));
    const run = spawnSync(process.execPath, [script], {
      input: stop({ last_assistant_message: ENGLISH, stop_hook_active: false }),
      encoding: "utf8",
    });
    expect(run.status).toBe(0);
    expect(JSON.parse(run.stdout)).toEqual({ decision: "block", reason: REASON });
  });
});
