import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// Dependabot 不會升級 packageManager，只會升級 devDependencies 的 pnpm（#152）。
// 它開的升級 PR 會在這裡失敗：在那張 PR 把 packageManager 改成同一個版本。
const pkg = JSON.parse(readFileSync("package.json", "utf8")) as {
  packageManager?: string;
  devDependencies?: Record<string, string>;
};

describe("package.json 的 pnpm 版本", () => {
  it("devDependencies 的 pnpm 釘確切版本", () => {
    expect(pkg.devDependencies?.pnpm).toMatch(/^\d+\.\d+\.\d+$/);
  });

  it("packageManager 和 devDependencies 的 pnpm 是同一個版本", () => {
    expect(pkg.packageManager).toBe(`pnpm@${pkg.devDependencies?.pnpm}`);
  });
});
