import { describe, expect, it } from "vitest";
import { composite, contrastRatio, evaluate, parseColor, type Rgba, type TextSample } from "./dev-check";

const ink: Rgba = [31, 28, 24, 1];
const paper: Rgba = [255, 253, 249, 1];
const text = (over: Partial<TextSample>): TextSample => ({
  text: "午餐",
  fontSize: 16,
  fontWeight: 400,
  color: ink,
  background: paper,
  ...over,
});

describe("dev-check", () => {
  it("讀得懂瀏覽器算出的顏色", () => {
    expect(parseColor("rgb(31, 28, 24)")).toEqual([31, 28, 24, 1]);
    expect(parseColor("rgba(31, 28, 24, 0.5)")).toEqual([31, 28, 24, 0.5]);
    expect(parseColor("color(srgb 1 0.5 0 / 50%)")).toEqual([255, 127.5, 0, 0.5]);
    expect(parseColor("transparent")).toBeNull();
  });

  it("半透明的字先疊到底色上再算對比", () => {
    expect(composite([0, 0, 0, 0.5], [255, 255, 255, 1])).toEqual([127.5, 127.5, 127.5, 1]);
    expect(contrastRatio([0, 0, 0, 1], [255, 255, 255, 1])).toBeCloseTo(21);
  });

  it("合規則的畫面每一項都是空的", () => {
    expect(evaluate([text({}), text({ fontSize: 28, fontWeight: 600 })], [{ text: "OK", height: 48 }])).toEqual({
      fontSizes: [],
      fontWeights: [],
      contrast: [],
      tapTargets: [],
    });
  });

  it("列出字級、字重、對比和點擊區不合規則的元素", () => {
    const result = evaluate(
      [text({ fontSize: 15 }), text({ fontWeight: 700 }), text({ color: [200, 200, 200, 1] })],
      [
        { text: "標籤", height: 32 },
        { text: "幣別", height: 40 },
        { text: "小按鈕", height: 36 },
      ],
    );
    expect(result.fontSizes).toEqual(["15px 午餐"]);
    expect(result.fontWeights).toEqual(["700 午餐"]);
    expect(result.contrast).toHaveLength(1);
    expect(result.tapTargets).toEqual(["36px 小按鈕"]);
  });
});
