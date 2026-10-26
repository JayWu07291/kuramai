import { describe, expect, it } from "vitest";
import html from "../index.html?raw";
import styles from "./styles.css?raw";

// iOS 26 起，主畫面 Web App 的狀態列和它底下約 40pt 會蓋一層 Liquid Glass 模糊（scroll edge effect），
// 標題列會被糊掉（#69）。沒有 meta 或 CSS 能直接關掉，這裡鎖住兩個繞過的做法：本機瀏覽器看不出來，改壞了也不會發現。
describe("iOS 主畫面 App 的狀態列（#69）", () => {
  it("狀態列明確用 default（不透明），頁面從狀態列底下開始，不用 black-translucent", () => {
    expect(html).toMatch(/<meta name="apple-mobile-web-app-status-bar-style" content="default" \/>/);
    expect(html).not.toContain("black-translucent");
  });

  it("viewport-fit=cover 留著：底部的 home indicator 還要靠它避開", () => {
    expect(html).toContain("viewport-fit=cover");
  });

  it("最上緣有一條固定、實心、和狀態列一樣高的底色條，WebKit 取它的顏色，不再模糊", () => {
    expect(html).toMatch(/<div class="status-bar-shield" aria-hidden="true"><\/div>/);
    const rule = /\.status-bar-shield\s*\{([^}]*)\}/.exec(styles)?.[1] ?? "";
    expect(rule).toMatch(/position:\s*fixed/);
    expect(rule).toMatch(/top:\s*0/);
    expect(rule).toMatch(/inset-inline:\s*0/);
    expect(rule).toMatch(/height:\s*env\(safe-area-inset-top\)/);
    expect(rule).toMatch(/background:\s*var\(--background\)/);
  });
});
