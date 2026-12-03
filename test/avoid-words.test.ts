import { describe, expect, it } from "vitest";
import { avoidWords, baselineFrom, compare, formatBaseline, hitsIn, lowered, scanFiles } from "../scripts/avoid-words.ts";

const GLOSSARY = [
  "**店家**:",
  "支出或收入發生的地方。",
  "_Avoid_: 商家、商店",
  "",
  "**付款帳戶**:",
  "錢包裡的現金也是付款帳戶。",
  "_Avoid_: 錢包、卡片",
  "",
  "**備註**:",
  "_Avoid_: 說明、memo",
  "",
  "**明細**:",
  "_Avoid_: 交易（交易指的是帳本裡的紀錄）",
  "",
  "**交易**:",
  "_Avoid_: 帳目、明細（「明細」保留給對帳單）",
  "",
  "**標籤**:",
  "_Avoid_: 用「分類」「類別」稱呼標籤（標籤不是子類別）",
].join("\n");

describe("從 GLOSSARY.md 讀出 _Avoid_ 詞", () => {
  it("讀出每一行 _Avoid_: 的詞，括號裡的說明不算", () => {
    expect(avoidWords(GLOSSARY)).toEqual(["商家", "商店", "卡片", "說明", "memo", "帳目"]);
  });

  it("GLOSSARY.md 自己在 _Avoid_ 以外用到的詞不算，例如另一個名詞和定義裡的「錢包」", () => {
    expect(avoidWords(GLOSSARY)).not.toContain("交易");
    expect(avoidWords(GLOSSARY)).not.toContain("明細");
    expect(avoidWords(GLOSSARY)).not.toContain("錢包");
  });

  it("「用…稱呼」的說明不算詞", () => {
    expect(avoidWords(GLOSSARY).some((w) => w.includes("「"))).toBe(false);
  });
});

const words = ["商店", "memo"];
const found = (path: string, source: string) => hitsIn(path, source, words).map((h) => [h.line, h.word]);

describe("找出 _Avoid_ 詞", () => {
  it("Go 的字串裡的詞算，識別字和註解裡的不算", () => {
    const source = 'package a\n\nvar 商店 = "便利商店"\n// 商店\nvar r = `\n商店`\n';
    expect(found("a.go", source)).toEqual([
      [3, "商店"],
      [6, "商店"],
    ]);
  });

  it("TS 的字串和 template 裡的詞算，識別字和註解裡的不算", () => {
    const source = 'const 商店 = "商店";\n// 商店\nconst t = `${商店}的商店`;\n';
    expect(found("a.ts", source)).toEqual([
      [1, "商店"],
      [3, "商店"],
    ]);
  });

  it("Markdown 的每一行都算", () => {
    expect(found("a.md", "# 商店\n\n去商店。\n")).toEqual([
      [1, "商店"],
      [3, "商店"],
    ]);
  });

  it("GLOSSARY.md 本身和不檢查的副檔名不算", () => {
    expect(found("GLOSSARY.md", "_Avoid_: 商店\n")).toEqual([]);
    expect(found("a.json", '{"a": "商店"}')).toEqual([]);
  });

  it("英文的詞只算有中文的一行，而且是完整的字", () => {
    expect(found("a.md", "Write a memo.\n用 memo 記下來\n寫 memorandum 和 memo-x\n")).toEqual([[2, "memo"]]);
  });
});

describe("棘輪", () => {
  const scan = (files: Record<string, string>) => scanFiles(Object.keys(files), (f) => files[f], words);
  const before = baselineFrom(scan({ "a.md": "商店\n\n說 memo 的事\n", "b.md": "商店\n" }));

  it("baseline 裡的詞照常通過，換位置不算新的", () => {
    const { added, removed } = compare(before, scan({ "a.md": "說 memo 的事\n\n商店\n", "b.md": "商店\n" }));
    expect(added).toEqual({});
    expect(removed).toEqual({});
  });

  it("新的詞不能加進來，即使同時刪掉 1 處舊的", () => {
    const { added } = compare(before, scan({ "a.md": "商店\n新的商店\n", "b.md": "商店\n", "c.md": "商店\n" }));
    expect(Object.fromEntries(Object.entries(added).map(([f, hits]) => [f, hits.map((h) => h.text)]))).toEqual({
      "a.md": ["新的商店"],
      "c.md": ["商店"],
    });
  });

  it("詞變少時要降低 baseline，更新不會加進新的", () => {
    const after = scan({ "a.md": "商店\n新的商店\n" });
    expect(compare(before, after).removed).toEqual({ "a.md": 1, "b.md": 1 });
    expect(lowered(before, after)).toEqual(baselineFrom(scan({ "a.md": "商店\n" })));
  });

  it("檔案不存在時略過", () => {
    const read = (f: string) => {
      if (f === "a.md") return "商店\n";
      throw Object.assign(new Error("missing"), { code: "ENOENT" });
    };
    expect(Object.keys(scanFiles(["a.md", "gone.md"], read, words))).toEqual(["a.md"]);
  });

  it("baseline 一個檔案一行", () => {
    expect(formatBaseline({ "a.md": ["x", "y"], "b.md": ["z"] })).toBe('{\n  "a.md": ["x","y"],\n  "b.md": ["z"]\n}\n');
    expect(formatBaseline({})).toBe("{}\n");
  });
});
