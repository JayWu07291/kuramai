import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { describe, expect, it } from "vitest";
import { ROOT } from "../scripts/run.ts";
import { COPY, SOURCE, skillDiffs } from "../scripts/skills.ts";

function repoWith(files: Record<string, string>): string {
  const root = mkdtempSync(join(tmpdir(), "skills-"));
  for (const [path, text] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), text);
  }
  return root;
}

describe("skill 的 2 份副本", () => {
  it("2 份相同時沒有差異", () => {
    const root = repoWith({ [`${SOURCE}/a/SKILL.md`]: "x", [`${COPY}/a/SKILL.md`]: "x" });
    expect(skillDiffs(root)).toEqual([]);
  });

  it("內容不同時列出那個檔案", () => {
    const root = repoWith({ [`${SOURCE}/a/SKILL.md`]: "new", [`${COPY}/a/SKILL.md`]: "old" });
    expect(skillDiffs(root)).toEqual([`${COPY}/a/SKILL.md 和 ${SOURCE}/a/SKILL.md 不同`]);
  });

  it("少了副本或多了副本時都列出", () => {
    const root = repoWith({ [`${SOURCE}/a/SKILL.md`]: "x", [`${COPY}/b/SKILL.md`]: "y" });
    expect(skillDiffs(root)).toEqual([`${SOURCE}/a/SKILL.md 在 ${COPY} 沒有副本`, `${COPY}/b/SKILL.md 在 ${SOURCE} 沒有原檔`]);
  });

  it("這個 repo 的 2 份相同", () => {
    expect(skillDiffs(ROOT)).toEqual([]);
  });
});
