import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";

export const SOURCE = ".agents/skills";
export const COPY = ".claude/skills";

function filesUnder(dir: string): string[] {
  if (!existsSync(dir)) return [];
  return readdirSync(dir, { recursive: true, withFileTypes: true })
    .filter((entry) => entry.isFile())
    .map((entry) => relative(dir, join(entry.parentPath, entry.name)).replaceAll("\\", "/"))
    .sort();
}

export function skillDiffs(root: string): string[] {
  const source = join(root, SOURCE);
  const copy = join(root, COPY);
  const paths = [...new Set([...filesUnder(source), ...filesUnder(copy)])].sort();
  return paths.flatMap((path) => {
    const a = join(source, path);
    const b = join(copy, path);
    if (!existsSync(a)) return [`${COPY}/${path} 在 ${SOURCE} 沒有原檔`];
    if (!existsSync(b)) return [`${SOURCE}/${path} 在 ${COPY} 沒有副本`];
    return readFileSync(a).equals(readFileSync(b)) ? [] : [`${COPY}/${path} 和 ${SOURCE}/${path} 不同`];
  });
}
