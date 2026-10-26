import { describe, expect, it } from "vitest";
import html from "../index.html?raw";
import styles from "./styles.css?raw";
import { readTopTest, TOP_TEST_KEY, TOP_TESTS } from "./top-blur-test";

// 暫時的診斷（#69）：在 iPhone 上切換幾種上緣的做法，看哪一種讓 iOS 不再模糊標題列。確認後整組拿掉。
describe("上緣模糊的測試版本", () => {
  const storage = (value: string | null) => ({ getItem: (key: string) => (key === TOP_TEST_KEY ? value : null) });

  it("沒存過或存了不認得的值時，用現在的做法", () => {
    expect(readTopTest(storage(null))).toBe("shield");
    expect(readTopTest(storage("rainbow"))).toBe("shield");
  });

  it("讀得到存下的版本", () => {
    for (const { value } of TOP_TESTS) expect(readTopTest(storage(value))).toBe(value);
  });

  it("讀不到 localStorage（無痕模式）時不壞掉", () => {
    expect(readTopTest({ getItem: () => { throw new Error("blocked"); } })).toBe("shield");
  });

  it("index.html 在第一個畫面之前就套上版本，iOS 一載入就看得到", () => {
    expect(html).toContain(`localStorage.getItem("${TOP_TEST_KEY}")`);
    expect(html).toContain("data-top-test");
  });

  it("每個版本在 styles.css 都有對應的規則", () => {
    for (const { value } of TOP_TESTS.filter((t) => t.value !== "shield")) {
      expect(styles).toContain(`[data-top-test="${value}"]`);
    }
  });
});
