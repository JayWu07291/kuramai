import { describe, expect, it } from "vitest";
import { readCfJson } from "../scripts/run.ts";

const API_ERROR = `
┌ APIError
│ [7500] no such table: no_such_table_xyz: SQLITE_ERROR
│ 400 Bad Request · HTTP /accounts/0/d1/database/0/query
└
`;

describe("讀 cf 的 JSON 輸出", () => {
  it("回傳 stdout 解析出的 JSON", () => {
    expect(readCfJson({ status: 0, stdout: '{"bookmark":"00000085-0000"}', stderr: "" })).toEqual({ bookmark: "00000085-0000" });
  });

  it("exit code 是 0、stderr 有 API 錯誤時停止", () => {
    expect(() => readCfJson({ status: 0, stdout: "[]", stderr: API_ERROR })).toThrow("[7500]");
  });

  it.each([
    ["Cloudflare API 的回應", '{"success":false,"errors":[{"code":7500,"message":"no such table"}],"result":null}'],
    ["D1 的某個語句", '[{"results":[],"success":true},{"results":[],"success":false}]'],
  ])("exit code 是 0、stdout 的 %s 寫著失敗時停止", (_, stdout) => {
    expect(() => readCfJson({ status: 0, stdout, stderr: "" })).toThrow("API 錯誤");
  });

  it("API 錯誤的錯誤碼在允許的清單裡時，回傳 undefined", () => {
    const stderr = "┌ APIError\n│ [10007] This Worker does not exist on your account.\n│ 404 Not Found\n└\n";
    expect(readCfJson({ status: 1, stdout: "", stderr }, [10007])).toBeUndefined();
  });

  it("API 錯誤的錯誤碼不在允許的清單裡時停止", () => {
    expect(() => readCfJson({ status: 1, stdout: "", stderr: API_ERROR }, [10007])).toThrow("[7500]");
  });

  it("允許的錯誤碼和不允許的錯誤碼一起出現時停止", () => {
    const stderr = `┌ APIError\n│ [10007] This Worker does not exist on your account.\n│ [7500] internal error\n└\n`;
    expect(() => readCfJson({ status: 1, stdout: "", stderr }, [10007])).toThrow("[7500]");
  });

  it("exit code 不是 0 時停止，就算 stdout 是 JSON", () => {
    expect(() => readCfJson({ status: 1, stdout: "[]", stderr: "" })).toThrow("exit code 1");
  });

  it("exit code 是 0、stdout 不是 JSON 時停止，訊息附上輸出", () => {
    expect(() => readCfJson({ status: 0, stdout: "Deployed kuramai-test", stderr: "" })).toThrow(/不是 JSON[\s\S]*Deployed kuramai-test/);
  });
});
