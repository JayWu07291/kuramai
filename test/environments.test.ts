import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { loadEnvironment, loadEnvironments, tryLoadEnvironments } from "../api/environments.ts";

const dirs: string[] = [];

function tempFile(name: string, content?: string): string {
  const dir = mkdtempSync(join(tmpdir(), "kuramai-env-"));
  dirs.push(dir);
  const file = join(dir, name);
  if (content !== undefined) writeFileSync(file, content, "utf8");
  return file;
}

afterEach(() => {
  for (const dir of dirs.splice(0)) rmSync(dir, { recursive: true, force: true });
});

describe("api/environments.ts 讀取本機環境設定", () => {
  it("檔案完整時讀出正式和測試環境", () => {
    const file = tempFile(
      ".environments.local.json",
      JSON.stringify({
        accessTeamDomain: "team.cloudflareaccess.com",
        kuramai: { url: "https://kuramai.example.com", d1Id: "11111111-1111-4111-8111-111111111111" },
        "kuramai-test": { url: "https://kuramai-test.example.com", d1Id: "22222222-2222-4222-8222-222222222222" },
      }),
    );
    expect(loadEnvironment("kuramai", file)).toEqual({
      url: "https://kuramai.example.com",
      d1Id: "11111111-1111-4111-8111-111111111111",
      accessTeamDomain: "team.cloudflareaccess.com",
    });
    expect(tryLoadEnvironments(file)?.["kuramai-test"].d1Id).toBe("22222222-2222-4222-8222-222222222222");
  });

  it("找不到檔案時 loadEnvironments 報錯並提示建立方式，tryLoadEnvironments 回傳 undefined", () => {
    const missing = tempFile("missing.json");
    expect(() => loadEnvironments(missing)).toThrow(/environments\.example\.json/);
    expect(tryLoadEnvironments(missing)).toBeUndefined();
  });

  it("缺欄位或 JSON 損壞時 loadEnvironments 報錯，tryLoadEnvironments 回傳 undefined", () => {
    const broken = tempFile("broken.json", "{");
    expect(() => loadEnvironments(broken)).toThrow();
    expect(tryLoadEnvironments(broken)).toBeUndefined();

    const incomplete = tempFile("incomplete.json", JSON.stringify({ accessTeamDomain: "team.cloudflareaccess.com" }));
    expect(() => loadEnvironments(incomplete)).toThrow(/kuramai\.url/);
    expect(tryLoadEnvironments(incomplete)).toBeUndefined();
  });
});
