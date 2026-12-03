import { lstatSync, readlinkSync } from "node:fs";
import { join } from "node:path";

export const SKILLS = ".agents/skills";
export const LINK = ".claude/skills";
export const TARGET = "../.agents/skills";

export function skillLinkProblems(root: string): string[] {
  const link = join(root, LINK);
  let isLink: boolean;
  try {
    isLink = lstatSync(link).isSymbolicLink();
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") return [`${LINK} 不存在`];
    throw err;
  }
  if (!isLink) return [`${LINK} 不是 symlink`];
  const target = readlinkSync(link).replaceAll("\\", "/");
  return target === TARGET ? [] : [`${LINK} 指向 ${target}，應該指向 ${TARGET}`];
}
