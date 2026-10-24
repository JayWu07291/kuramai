import { describe, expect, it } from "vitest";

// 帳本紙的設計規則（見 web/README.md「設計語言：帳本紙」）。
// shadcn/ui 的 components/ui/ 是 CLI 產生的原始碼，外觀由頁面和 paper.tsx 覆寫，不在掃描範圍內。
const sources = import.meta.glob<string>(["./**/*.{ts,tsx}", "!./**/*.test.ts", "!./components/ui/**"], {
  query: "?raw",
  import: "default",
  eager: true,
});

// 字級只用 12／14／16／22／28。
const FONT_SIZE = /\btext-(?:xs|sm|base|lg|[2-9]?xl|\[[\d.]+(?:px|rem|em)\])(?![\w-])/g;
const ALLOWED_FONT_SIZES = new Set(["text-xs", "text-sm", "text-base", "text-[22px]", "text-[28px]"]);

// 字重只用 400 和 600。
const FONT_WEIGHT = /\bfont-(?:thin|extralight|light|normal|medium|semibold|bold|extrabold|black)\b/g;
const ALLOWED_FONT_WEIGHTS = new Set(["font-normal", "font-semibold"]);

// 頁面用 paper.tsx 的 Sheet、PaperInput，不直接用底層的 Drawer、Input。
const RAW_PAPER_IMPORT = /from\s+["']@\/components\/ui\/(?:drawer|input)["']/g;

function violations(pattern: RegExp, allowed?: Set<string>, only?: (path: string) => boolean) {
  return Object.entries(sources)
    .filter(([path]) => !only || only(path))
    .flatMap(([path, code]) =>
      [...code.matchAll(pattern)].filter((m) => !allowed?.has(m[0])).map((m) => `${path}: ${m[0]}`),
    );
}

describe("design rules", () => {
  it("scans the pages and shared components", () => {
    expect(Object.keys(sources)).toEqual(expect.arrayContaining(["./pages/EntryPage.tsx", "./components/paper.tsx"]));
    expect(Object.keys(sources).some((path) => path.startsWith("./components/ui/"))).toBe(false);
  });

  it("only uses the 12/14/16/22/28 type scale", () => {
    expect(violations(FONT_SIZE, ALLOWED_FONT_SIZES)).toEqual([]);
  });

  it("only uses font weights 400 and 600", () => {
    expect(violations(FONT_WEIGHT, ALLOWED_FONT_WEIGHTS)).toEqual([]);
  });

  it("builds pages from the paper components instead of the raw Drawer and Input", () => {
    expect(violations(RAW_PAPER_IMPORT, undefined, (path) => path.startsWith("./pages/"))).toEqual([]);
  });

  it("catches violations", () => {
    const sample = 'className="text-lg font-bold" import { Drawer } from "@/components/ui/drawer";';
    expect([...sample.matchAll(FONT_SIZE)].map((m) => m[0])).toEqual(["text-lg"]);
    expect([...sample.matchAll(FONT_WEIGHT)].map((m) => m[0])).toEqual(["font-bold"]);
    expect([...sample.matchAll(RAW_PAPER_IMPORT)]).toHaveLength(1);
    expect([..."text-[15px] text-[1.4rem] text-left text-primary".matchAll(FONT_SIZE)].map((m) => m[0])).toEqual([
      "text-[15px]",
      "text-[1.4rem]",
    ]);
  });
});
