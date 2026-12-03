import { mkdirSync, mkdtempSync, symlinkSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { describe, expect, it } from "vitest";
import { ROOT } from "../scripts/run.ts";
import { LINK, SKILLS, TARGET, skillLinkProblems } from "../scripts/skills.ts";

function repo(): string {
  const root = mkdtempSync(join(tmpdir(), "skills-"));
  mkdirSync(join(root, SKILLS, "a"), { recursive: true });
  mkdirSync(dirname(join(root, LINK)), { recursive: true });
  return root;
}

describe(".claude/skills 是指向 .agents/skills 的 symlink", () => {
  it("symlink 指向 ../.agents/skills 時沒有問題", () => {
    const root = repo();
    symlinkSync(TARGET, join(root, LINK), "dir");
    expect(skillLinkProblems(root)).toEqual([]);
  });

  it("是一般資料夾時列出問題", () => {
    const root = repo();
    mkdirSync(join(root, LINK, "a"), { recursive: true });
    expect(skillLinkProblems(root)).toEqual([`${LINK} 不是 symlink`]);
  });

  it("指向別的地方時列出問題和實際的目標", () => {
    const root = repo();
    mkdirSync(join(root, "other"));
    symlinkSync("../other", join(root, LINK), "dir");
    expect(skillLinkProblems(root)).toEqual([`${LINK} 指向 ../other，應該指向 ${TARGET}`]);
  });

  it("不存在時列出問題", () => {
    expect(skillLinkProblems(repo())).toEqual([`${LINK} 不存在`]);
  });

  it("這個 repo 的 .claude/skills 指向 .agents/skills", () => {
    expect(skillLinkProblems(ROOT)).toEqual([]);
  });
});
