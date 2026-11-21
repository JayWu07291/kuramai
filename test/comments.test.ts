import { describe, expect, it } from "vitest";
import { commentsIn, compare, countFiles, deleteComments, lowered } from "../scripts/comments.ts";

const strip = (path: string, source: string) => deleteComments(source, commentsIn(path, source));

describe("找出註解", () => {
  it("TS 的行註解、區塊註解和 JSDoc 都算，字串和 regex 裡的不算", () => {
    const source = [
      "/** 說明 */",
      'const url = "http://example.com"; // 行尾',
      "const re = /\\/\\/x/;",
      "const t = `/* 不是註解 */`;",
      "/*",
      " * 2 行",
      " */",
    ].join("\n");
    expect(commentsIn("a.ts", source).map((c) => [c.line, c.endLine])).toEqual([
      [1, 1],
      [2, 2],
      [5, 7],
    ]);
  });

  it("TSX 的 JSX 註解也算", () => {
    expect(commentsIn("a.tsx", "const a = <div>{/* x */}http://b</div>;")).toHaveLength(1);
  });

  it("Go 的字串、rune 和 raw 字串裡的 // 不算", () => {
    const source = 'package a\n\nvar s = "//"\nvar r = \'/\'\nvar u = `\n// 不是\n`\n// 是\n';
    expect(commentsIn("a.go", source).map((c) => c.line)).toEqual([8]);
  });

  it("編譯器和工具讀的指令不算註解", () => {
    const source = "//go:build windows\n\npackage a\n\n//go:embed x.svg\nvar x string\n\n//nolint:errcheck\n";
    expect(commentsIn("a.go", source)).toEqual([]);
    expect(commentsIn("a.ts", "// @ts-expect-error\nconst a: number = '';\n")).toEqual([]);
  });

  it("CSS 只有區塊註解", () => {
    expect(commentsIn("a.css", 'a { content: "/* x */"; } /* 是 */\n')).toHaveLength(1);
  });

  it("不檢查的副檔名沒有註解", () => {
    expect(commentsIn("a.yml", "# x\n")).toEqual([]);
  });
});

describe("刪除註解", () => {
  it("整行的註解連同那一行刪掉", () => {
    expect(strip("a.ts", "const a = 1;\n// 說明\n/**\n * 2 行\n */\nconst b = 2;\n")).toBe("const a = 1;\nconst b = 2;\n");
  });

  it("行尾的註解只刪註解和前面的空白", () => {
    expect(strip("a.ts", "const a = 1; // 說明\n")).toBe("const a = 1;\n");
  });

  it("程式碼中間的註解刪掉後只留 1 個空白", () => {
    expect(strip("a.ts", "f(/* x */ 1);\n")).toBe("f(1);\n");
  });

  it("JSX 的註解連同大括號刪掉", () => {
    expect(strip("a.tsx", "const a = (\n  <div>\n    {/* x */}\n    <b />\n  </div>\n);\n")).toBe(
      "const a = (\n  <div>\n    <b />\n  </div>\n);\n",
    );
  });

  it("刪掉後不留連續的空行，檔案開頭也不留空行", () => {
    expect(strip("a.ts", "// 檔頭\n\nimport a from 'a';\n\n// 區段\n\nconst b = a;\n")).toBe("import a from 'a';\n\nconst b = a;\n");
  });

  it("保留指令", () => {
    expect(strip("a.go", "package a\n\n// 說明\n//go:embed x.svg\nvar x string\n")).toBe("package a\n\n//go:embed x.svg\nvar x string\n");
  });
});

describe("棘輪", () => {
  it("每個檔案的註解行數不能超過 baseline，新檔案的 baseline 是 0", () => {
    const { grew, shrank } = compare({ "a.ts": 3 }, { "a.ts": 4, "b.ts": 1 });
    expect(grew).toEqual(["a.ts: 3 → 4", "b.ts: 0 → 1"]);
    expect(shrank).toEqual([]);
  });

  it("註解變少時要降低 baseline", () => {
    expect(compare({ "a.ts": 3, "b.ts": 2 }, { "a.ts": 1 }).shrank).toEqual(["a.ts: 3 → 1", "b.ts: 2 → 0"]);
  });

  it("更新只會降低 baseline，不會加進新檔案或調高", () => {
    expect(lowered({ "b.ts": 2, "a.ts": 3, "c.ts": 1 }, { "a.ts": 5, "b.ts": 1, "d.ts": 4 })).toEqual({ "a.ts": 3, "b.ts": 1 });
  });

  it("算的是註解的行數，檔案不存在時略過", () => {
    const files: Record<string, string> = { "a.ts": "/**\n * x\n */\nconst a = 1; // y\n" };
    const read = (f: string) => {
      if (f in files) return files[f];
      throw Object.assign(new Error("missing"), { code: "ENOENT" });
    };
    expect(countFiles(["a.ts", "gone.ts"], read)).toEqual({ "a.ts": 4 });
  });
});
