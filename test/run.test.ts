import { describe, expect, it } from "vitest";
import { pnpm, run } from "../scripts/run.ts";

describe("scripts 執行指令", () => {
  it("run 原樣傳出含空白和引號的參數", () => {
    const arg = `a b "c" 'd'`;
    const out = run(process.execPath, ["-e", "process.stdout.write(process.argv[1])", arg], { capture: true });
    expect(out).toBe(`a b "c" 'd'`);
  });

  it.each(["a b", "x&y", "x|y", '"q"', "$(id)", ""])("pnpm 不把 %j 交給 shell", (arg) => {
    expect(() => pnpm(["exec", arg])).toThrow(/不能有空白或 shell 符號/);
  });

  it("pnpm 執行固定的字詞", () => {
    expect(pnpm(["--version"], { capture: true }).trim()).toMatch(/^\d+\.\d+\.\d+/);
  });
});
