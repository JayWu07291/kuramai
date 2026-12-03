import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { loadTestAccessHeaders } from "../scripts/reset-db.ts";

const dirs: string[] = [];
afterEach(() => {
  for (const dir of dirs.splice(0)) rmSync(dir, { recursive: true, force: true });
});

function tempVars(content?: string): string {
  const dir = mkdtempSync(join(tmpdir(), "kuramai-reset-test-"));
  dirs.push(dir);
  const file = join(dir, ".reset.vars");
  if (content !== undefined) writeFileSync(file, content, "utf8");
  return file;
}

describe("reset-db 的測試環境認證", () => {
  it("環境變數有完整的 ID 和 Secret 時直接使用，不需要 .reset.vars", () => {
    const missing = tempVars();
    expect(
      loadTestAccessHeaders({ ACCESS_CLIENT_ID: "env-id.access", ACCESS_CLIENT_SECRET: "env-secret" }, missing),
    ).toEqual({
      "CF-Access-Client-Id": "env-id.access",
      "CF-Access-Client-Secret": "env-secret",
    });
  });

  it("環境變數優先於 .reset.vars", () => {
    const file = tempVars("ACCESS_CLIENT_ID=file-id.access\nACCESS_CLIENT_SECRET=file-secret\n");
    expect(
      loadTestAccessHeaders({ ACCESS_CLIENT_ID: "env-id.access", ACCESS_CLIENT_SECRET: "env-secret" }, file),
    ).toEqual({
      "CF-Access-Client-Id": "env-id.access",
      "CF-Access-Client-Secret": "env-secret",
    });
  });

  it("環境變數只給其中 1 個時直接失敗，不混用 .reset.vars", () => {
    const file = tempVars("ACCESS_CLIENT_ID=file-id.access\nACCESS_CLIENT_SECRET=file-secret\n");
    expect(() => loadTestAccessHeaders({ ACCESS_CLIENT_ID: "env-id.access" }, file)).toThrow(/ACCESS_CLIENT_ID.*ACCESS_CLIENT_SECRET/);
    expect(() => loadTestAccessHeaders({ ACCESS_CLIENT_SECRET: "env-secret" }, file)).toThrow(/ACCESS_CLIENT_ID.*ACCESS_CLIENT_SECRET/);
  });

  it("環境變數都沒設時回退讀取 .reset.vars", () => {
    const file = tempVars("ACCESS_CLIENT_ID=file-id.access\nACCESS_CLIENT_SECRET=file-secret\n");
    expect(loadTestAccessHeaders({}, file)).toEqual({
      "CF-Access-Client-Id": "file-id.access",
      "CF-Access-Client-Secret": "file-secret",
    });
  });

  it("環境變數只有空白時視為未設定並回退讀取 .reset.vars", () => {
    const file = tempVars("ACCESS_CLIENT_ID=file-id.access\nACCESS_CLIENT_SECRET=file-secret\n");
    expect(loadTestAccessHeaders({ ACCESS_CLIENT_ID: "  ", ACCESS_CLIENT_SECRET: "" }, file)).toEqual({
      "CF-Access-Client-Id": "file-id.access",
      "CF-Access-Client-Secret": "file-secret",
    });
  });

  it(".reset.vars 缺欄位或只含空白時失敗", () => {
    const missingSecret = tempVars("ACCESS_CLIENT_ID=file-id.access\n");
    expect(() => loadTestAccessHeaders({}, missingSecret)).toThrow(/ACCESS_CLIENT_ID 和 ACCESS_CLIENT_SECRET/);

    const blankSecret = tempVars("ACCESS_CLIENT_ID=file-id.access\nACCESS_CLIENT_SECRET=   \n");
    expect(() => loadTestAccessHeaders({}, blankSecret)).toThrow(/ACCESS_CLIENT_ID 和 ACCESS_CLIENT_SECRET/);
  });

  it("環境變數和 .reset.vars 都沒有時提示 2 種設定方式", () => {
    const missing = tempVars();
    expect(() => loadTestAccessHeaders({}, missing)).toThrow(/op run/);
    expect(() => loadTestAccessHeaders({}, missing)).toThrow(missing);
  });
});
