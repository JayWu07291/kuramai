import { describe, expect, it } from "vitest";
import { stepsFor } from "../scripts/check.ts";

const names = (group?: string) => stepsFor(group).map(([name]) => name);

describe("pnpm check 的步驟", () => {
  it("沒有指定群組時，依序執行全部步驟", () => {
    expect(names()).toEqual(["tsc", "comments", "avoid words", "doc sizes", "privacy", "Vitest", "gofmt", "golangci-lint", "actionlint", "layout tests", "go vet", "go test", "GOOS=windows go build"]);
  });

  it("ts 只執行 TS 的步驟", () => {
    expect(names("ts")).toEqual(["tsc", "comments", "avoid words", "doc sizes", "privacy", "Vitest"]);
  });

  it("go 只執行 Go 的步驟", () => {
    expect(names("go")).toEqual(["gofmt", "golangci-lint", "actionlint", "layout tests", "go vet", "go test", "GOOS=windows go build"]);
  });

  it("不認得的群組時停止", () => {
    expect(() => stepsFor("rust")).toThrow("rust");
    expect(() => stepsFor("toString")).toThrow("toString");
  });
});
