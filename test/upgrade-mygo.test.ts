import { describe, expect, it } from "vitest";
import { buildUpgradePlan, parseUpgradeArgs } from "../scripts/upgrade-mygo.ts";

describe("scripts/upgrade-mygo.ts 參數解析與升級步驟", () => {
  it("接受正式版與 prerelease 版本號與旗標", () => {
    expect(parseUpgradeArgs(["v1.0.0-beta.1"])).toEqual({ version: "v1.0.0-beta.1", dryRun: false, lang: "en" });
    expect(parseUpgradeArgs(["v1.2.3", "--lang", "zh", "--dry-run"])).toEqual({ version: "v1.2.3", dryRun: true, lang: "zh" });
    expect(parseUpgradeArgs(["--lang=zh", "v1.0.0"])).toEqual({ version: "v1.0.0", dryRun: false, lang: "zh" });
  });

  it("拒絕缺少版本、不合法版本與未知語言", () => {
    expect(() => parseUpgradeArgs([])).toThrow();
    expect(() => parseUpgradeArgs(["1.0.0"])).toThrow();
    expect(() => parseUpgradeArgs(["v1.0.0", "--lang", "jp"])).toThrow();
    expect(() => parseUpgradeArgs(["v1.0.0", "--unknown"])).toThrow();
  });

  it("產生冪等且含 go get、-tool、tidy、install-skills 與 warmup 的完整步驟", () => {
    const steps = buildUpgradePlan({ version: "v1.0.0-beta.1", lang: "en" });
    expect(steps.map((s) => [s.cmd, ...s.args])).toEqual([
      ["go", "get", "github.com/egoist/mygo@v1.0.0-beta.1"],
      ["go", "get", "-tool", "github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.1"],
      ["go", "mod", "tidy"],
      ["go", "tool", "mygo", "install-skills"],
      ["go", "run", "./cmd/mygodocs", "warmup", "--rebuild", "--lang", "en"],
    ]);
  });
});
