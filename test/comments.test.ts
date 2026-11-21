import { describe, expect, it } from "vitest";
import { baselineFrom, commentsIn, compare, deleteComments, formatBaseline, lowered, scanFiles } from "../scripts/comments.ts";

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

  const texts = (path: string, source: string) => commentsIn(path, source).map((c) => c.text);

  it("YAML、shell 和 .example 的 # 在行首或空白後面時是註解", () => {
    const source = "# 是\nrun: echo # 是\n  name: Check Closes #<issue>\nx=${v#prefix} ${#arr[@]} $#\n";
    for (const path of ["a.yml", "a.yaml", "a.sh", ".dev.vars.example"]) {
      expect(texts(path, source)).toEqual(["# 是", "# 是", "#<issue>"]);
    }
  });

  it("YAML 和 shell 引號裡的 # 不算", () => {
    expect(texts("a.yml", `a: "# 不是" '# 不是'\n`)).toEqual([]);
  });

  it("SQL 的 -- 和區塊註解都算", () => {
    expect(texts("a.sql", "-- 是\nSELECT 1 /* 是 */;\n")).toEqual(["-- 是", "/* 是 */"]);
  });

  it("SQL 字串裡的註解記號不算，反斜線不跳脫引號", () => {
    expect(texts("a.sql", "SELECT '--', \"/*\", 'C:\\' -- 是\n")).toEqual(["-- 是"]);
  });

  it("JSON、JSONC 和 .strings 的 // 和區塊註解都算，字串裡的不算", () => {
    for (const path of ["a.json", "a.jsonc", "a.strings"]) {
      expect(texts(path, '// 是\n{ "url": "http://x/*y*/" /* 是 */ }\n')).toEqual(["// 是", "/* 是 */"]);
    }
  });

  it("HTML 的 <!-- --> 和內嵌 script 的 // 都算，屬性裡的網址不算", () => {
    expect(texts("a.html", '<!-- 是 -->\n<a href="https://x">x</a>\n<script>\n  f(); // 是\n</script>\n')).toEqual(["<!-- 是 -->", "// 是"]);
  });

  it(".gitignore 的 # 只有在行首時是註解", () => {
    expect(texts(".gitignore", "# 是\n  # 是\nfoo#bar\nbaz #qux\n")).toEqual(["# 是", "# 是"]);
  });

  it("shebang、shellcheck 和 yaml-language-server 的指令不算註解", () => {
    expect(commentsIn("a.sh", "#!/usr/bin/env bash\n# shellcheck disable=SC2086\nx=1\n")).toEqual([]);
    expect(commentsIn("a.yml", "# yaml-language-server: $schema=x.json\na: 1\n")).toEqual([]);
  });

  it("不檢查的副檔名沒有註解", () => {
    expect(commentsIn("a.md", "# x\n")).toEqual([]);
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

  it("JSX 以外的大括號留著", () => {
    expect(strip("a.ts", "if (a) { /* x */ }\nfoo();\n")).toBe("if (a) { }\nfoo();\n");
    expect(strip("a.tsx", "const o = { /* x */ };\nconst b = <i>{/* y */}</i>;\n")).toBe("const o = { };\nconst b = <i></i>;\n");
    expect(strip("a.css", ".empty { /* x */ }\n.b { color: red; }\n")).toBe(".empty { }\n.b { color: red; }\n");
    expect(strip("a.go", "package a\n\nfunc f() { /* x */ }\n")).toBe("package a\n\nfunc f() { }\n");
  });

  it("2 個字中間的註解刪掉後留 1 個空白，字不會連在一起", () => {
    expect(strip("a.ts", "const a/* x */= 1;\nlet/* y */b = 2;\n")).toBe("const a= 1;\nlet b = 2;\n");
  });

  it("刪掉後不留連續的空行，檔案開頭也不留空行", () => {
    expect(strip("a.ts", "// 檔頭\n\nimport a from 'a';\n\n// 區段\n\nconst b = a;\n")).toBe("import a from 'a';\n\nconst b = a;\n");
  });

  it("保留指令", () => {
    expect(strip("a.go", "package a\n\n// 說明\n//go:embed x.svg\nvar x string\n")).toBe("package a\n\n//go:embed x.svg\nvar x string\n");
  });
});

describe("棘輪", () => {
  const scan = (files: Record<string, string>) => scanFiles(Object.keys(files), (f) => files[f]);
  const texts = (found: Record<string, { text: string }[]>) =>
    Object.fromEntries(Object.entries(found).map(([file, comments]) => [file, comments.map((c) => c.text)]));
  const before = baselineFrom(scan({ "a.ts": "// 甲\nconst a = 1; // 乙\n", "b.ts": "// 丙\n" }));

  it("baseline 裡的註解照常通過，換位置和縮排不算新的註解", () => {
    const { added, removed } = compare(before, scan({ "a.ts": "const a = 1; // 乙\n\n    // 甲\n", "b.ts": "// 丙\n" }));
    expect(added).toEqual({});
    expect(removed).toEqual({});
  });

  it("新的註解不能加進來，即使同時刪掉 1 則舊的", () => {
    const { added } = compare(before, scan({ "a.ts": "// 甲\nconst a = 1; // 新的\n", "b.ts": "// 丙\n", "c.ts": "// 新檔案\n" }));
    expect(texts(added)).toEqual({ "a.ts": ["// 新的"], "c.ts": ["// 新檔案"] });
  });

  it("改寫舊的註解也算新的註解", () => {
    const { added } = compare(before, scan({ "a.ts": "// 甲改\nconst a = 1; // 乙\n", "b.ts": "// 丙\n" }));
    expect(texts(added)).toEqual({ "a.ts": ["// 甲改"] });
  });

  it("註解變少時要降低 baseline", () => {
    expect(compare(before, scan({ "a.ts": "// 甲\n" })).removed).toEqual({ "a.ts": 1, "b.ts": 1 });
  });

  it("更新只會移除 baseline 的註解，不會加進新的", () => {
    const next = lowered(before, scan({ "a.ts": "// 甲\n// 新的\n", "c.ts": "// 新檔案\n" }));
    expect(next).toEqual(baselineFrom(scan({ "a.ts": "// 甲\n" })));
  });

  it("同樣的註解出現 2 次時，baseline 也記 2 次", () => {
    const twice = baselineFrom(scan({ "a.ts": "// 甲\n// 甲\n" }));
    expect(compare(twice, scan({ "a.ts": "// 甲\n// 甲\n// 甲\n" })).added["a.ts"]).toHaveLength(1);
    expect(lowered(twice, scan({ "a.ts": "// 甲\n" }))["a.ts"]).toHaveLength(1);
  });

  it("檔案不存在時略過", () => {
    const read = (f: string) => {
      if (f === "a.ts") return "// 甲\n";
      throw Object.assign(new Error("missing"), { code: "ENOENT" });
    };
    expect(Object.keys(scanFiles(["a.ts", "gone.ts"], read))).toEqual(["a.ts"]);
  });

  it("baseline 一個檔案一行", () => {
    expect(formatBaseline({ "a.ts": ["x", "y"], "b.ts": ["z"] })).toBe('{\n  "a.ts": ["x","y"],\n  "b.ts": ["z"]\n}\n');
  });

  it("沒有註解時 baseline 是 {}", () => {
    expect(formatBaseline({})).toBe("{}\n");
  });
});
