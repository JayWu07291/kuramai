import { describe, expect, it } from "vitest";
import styles from "./styles.css?raw";

/** styles.css 裡某個選擇器的那一段宣告。 */
const ruleOf = (selector: string) => {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return new RegExp(`(?:^|\\n)\\s*${escaped}\\s*\\{([^}]*)\\}`).exec(styles)?.[1] ?? "";
};

// 像原生 App：畫面上的文字不能選取，長按不跳出拷貝的選單；只有輸入框可以（#78）。
describe("文字選取", () => {
  it("整個 App 不能選取文字，iOS 長按不跳出選單", () => {
    const body = ruleOf("body");
    expect(body).toMatch(/-webkit-user-select:\s*none/);
    expect(body).toMatch(/(?<!-)user-select:\s*none/);
    expect(body).toMatch(/-webkit-touch-callout:\s*none/);
  });

  it("輸入框明確改回可以選取：舊版 iOS 在 body 設 none 時，輸入框會打不了字", () => {
    const fields = ruleOf('input,\n  textarea,\n  [contenteditable="true"]');
    expect(fields).toMatch(/-webkit-user-select:\s*text/);
    expect(fields).toMatch(/(?<!-)user-select:\s*text/);
    expect(fields).toMatch(/-webkit-touch-callout:\s*default/);
  });
});
