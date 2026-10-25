import { describe, expect, it } from "vitest";

// 顏色一律走主題變數（見 web/README.md）。主題定義在 styles.css 和 palette-presets.json，不在掃描範圍內。
const sources = import.meta.glob<string>(["./**/*.{ts,tsx}", "!./**/*.test.ts"], {
  query: "?raw",
  import: "default",
  eager: true,
});

const HARDCODED_COLOR = /#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|oklch|oklab)\(/gi;
const PALETTE =
  "slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose";
const TAILWIND_PALETTE = new RegExp(`-(?:(?:${PALETTE})-\\d{2,3}|black|white)\\b`, "g");

function violations(pattern: RegExp) {
  return Object.entries(sources).flatMap(([path, code]) =>
    [...code.matchAll(pattern)].map((m) => `${path}: ${m[0]}`),
  );
}

describe("theme colors", () => {
  it("scans the frontend sources", () => {
    expect(Object.keys(sources)).toContain("./pages/EntryPage.tsx");
  });

  it("does not hardcode color values outside the theme", () => {
    expect(violations(HARDCODED_COLOR)).toEqual([]);
  });

  it("does not use Tailwind's built-in palette", () => {
    expect(violations(TAILWIND_PALETTE)).toEqual([]);
  });
});
