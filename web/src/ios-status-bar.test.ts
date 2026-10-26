import { describe, expect, it } from "vitest";
import html from "../index.html?raw";
import styles from "./styles.css?raw";

const pages = import.meta.glob<string>("./pages/*Page.tsx", { query: "?raw", import: "default", eager: true });

// iOS 26 起主畫面 App 一律畫在狀態列底下，iOS 27 還會在上緣蓋一層延伸到狀態列下方的模糊，標題列被糊掉（#69）。
// 在 iPhone（iOS 27.0.1）上試過幾種做法，只有「標題列從螢幕最上緣開始、實心、黏在頂端」有效。
// 本機瀏覽器看不出來，改壞了也不會發現，所以鎖住這些規則。
describe("iOS 主畫面 App 的上緣（#69）", () => {
  const rule = /@utility page-header\s*\{([^}]*)\}/.exec(styles)?.[1] ?? "";

  it("標題列黏在頂端、實心底色", () => {
    expect(rule).toMatch(/position:\s*sticky/);
    expect(rule).toMatch(/top:\s*0/);
    expect(rule).toMatch(/background:\s*var\(--background\)/);
  });

  it("標題列往上延伸到狀態列底下，從螢幕最上緣開始，內容仍在狀態列下面", () => {
    expect(rule).toMatch(/margin-top:\s*calc\(-1 \* env\(safe-area-inset-top\)\)/);
    expect(rule).toMatch(/padding-top:\s*env\(safe-area-inset-top\)/);
    expect(rule).toMatch(/height:\s*calc\(3\.5rem \+ env\(safe-area-inset-top\)\)/);
  });

  it("每一頁的標題列都用 page-header", () => {
    for (const [path, code] of Object.entries(pages)) {
      expect(code, path).toMatch(/<header className="[^"]*\bpage-header\b/);
    }
  });

  it("整頁不彈性捲動：觸底再往下拉時，標題列不會被一起拉走", () => {
    for (const selector of ["html", "body"]) {
      const block = new RegExp(`(?:^|\\n)\\s*${selector}\\s*\\{([^}]*)\\}`).exec(styles)?.[1] ?? "";
      expect(block, selector).toMatch(/overscroll-behavior-y:\s*none/);
    }
  });

  it("viewport-fit=cover 留著：標題列要能延伸到狀態列底下，底部的 home indicator 也要靠它避開", () => {
    expect(html).toContain("viewport-fit=cover");
  });
});
