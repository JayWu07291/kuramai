import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { describe, expect, it } from "vitest";
import { docSizeProblems, forbiddenInstructionFiles, isAgentDoc } from "../scripts/doc-sizes.ts";

function importsFrom(file: string, seen = new Set<string>()): string[] {
  if (seen.has(file)) return [];
  seen.add(file);
  const specifiers = [...readFileSync(file, "utf8").matchAll(/^import [^;]*? from "([^"]+)";/gm)].map((m) => m[1]);
  return specifiers.flatMap((s) => (s.startsWith(".") ? importsFrom(join(dirname(file), s), seen) : [s]));
}

describe("CI 在 pnpm install 前執行 doc-sizes.ts", () => {
  it("doc-sizes.ts 和它 import 的腳本只用 node 內建的模組", () => {
    expect(importsFrom("scripts/doc-sizes.ts").filter((s) => !s.startsWith("node:"))).toEqual([]);
  });
});

describe("哪些檔案是指引", () => {
  it("issue 列出的指引檔都算：AGENTS.md、CODING_STANDARDS.md、docs/agents/*.md 和 runner 的 README", () => {
    for (const path of ["AGENTS.md", "CODING_STANDARDS.md", "docs/agents/workflow.md", ".github/runner/README.md"]) {
      expect(isAgentDoc(path), path).toBe(true);
    }
  });

  it("其他文件、docs/agents/ 的子資料夾和 worktree 裡的副本不是指引", () => {
    for (const path of ["README.md", "DESIGN.md", "GLOSSARY.md", "docs/iphone.md", "docs/agents/sub/a.md", "docs/agents/a.txt", ".claude/worktrees/x/AGENTS.md", "api/AGENTS.md"]) {
      expect(isAgentDoc(path), path).toBe(false);
    }
  });
});

describe("指引的大小基準", () => {
  it("檔案比基準大時失敗，訊息寫出檔案、基準、現在的大小和規則的位置", () => {
    const problems = docSizeProblems({ "docs/agents/workflow.md": 9840 }, { "docs/agents/workflow.md": 9900 });
    expect(problems).toHaveLength(1);
    expect(problems[0]).toContain("docs/agents/workflow.md");
    expect(problems[0]).toContain("9840");
    expect(problems[0]).toContain("9900");
    expect(problems[0]).toContain("CODING_STANDARDS.md");
  });

  it("檔案比基準小時失敗，要求調低基準", () => {
    const problems = docSizeProblems({ "AGENTS.md": 4364 }, { "AGENTS.md": 4000 });
    expect(problems).toHaveLength(1);
    expect(problems[0]).toContain("4364");
    expect(problems[0]).toContain("4000");
    expect(problems[0]).toContain("調低");
  });

  it("新的指引檔沒有基準時失敗，要求加上基準", () => {
    const problems = docSizeProblems({}, { "docs/agents/new.md": 120 });
    expect(problems).toHaveLength(1);
    expect(problems[0]).toContain("docs/agents/new.md");
    expect(problems[0]).toContain("120");
    expect(problems[0]).toContain("加上");
  });

  it("基準中的檔案已不存在時失敗，要求刪除那一筆", () => {
    const problems = docSizeProblems({ "docs/agents/old.md": 500 }, {});
    expect(problems).toHaveLength(1);
    expect(problems[0]).toContain("docs/agents/old.md");
    expect(problems[0]).toContain("500");
    expect(problems[0]).toContain("刪除");
  });

  it("AGENTS.md 超過 24,000 bytes 時失敗，就算基準也調高了", () => {
    const problems = docSizeProblems({ "AGENTS.md": 24001 }, { "AGENTS.md": 24001 });
    expect(problems).toHaveLength(1);
    expect(problems[0]).toContain("AGENTS.md");
    expect(problems[0]).toContain("24000");
    expect(problems[0]).toContain("24001");
    expect(problems[0]).toContain("Antigravity");
  });

  it("AGENTS.md 剛好 24,000 bytes 時通過", () => {
    expect(docSizeProblems({ "AGENTS.md": 24000 }, { "AGENTS.md": 24000 })).toEqual([]);
  });

  it("大小和基準相同時通過", () => {
    expect(docSizeProblems({ "AGENTS.md": 4364 }, { "AGENTS.md": 4364 })).toEqual([]);
  });
});

describe("禁止 CLAUDE.md 與子目錄 AGENTS.md", () => {
  it("擋下根目錄與子目錄的 CLAUDE.md 及子目錄的 AGENTS.md", () => {
    const problems = forbiddenInstructionFiles([
      "AGENTS.md",
      "CLAUDE.md",
      "api/CLAUDE.md",
      "api/AGENTS.md",
      ".claude/worktrees/x/AGENTS.md",
      ".claude/worktrees/x/CLAUDE.md",
    ]);
    expect(problems).toHaveLength(3);
    expect(problems.some((p) => p.startsWith("CLAUDE.md："))).toBe(true);
    expect(problems.some((p) => p.startsWith("api/CLAUDE.md："))).toBe(true);
    expect(problems.some((p) => p.startsWith("api/AGENTS.md："))).toBe(true);
  });

  it("只有根目錄 AGENTS.md 時通過", () => {
    expect(forbiddenInstructionFiles(["AGENTS.md", "docs/agents/workflow.md"])).toEqual([]);
  });
});
