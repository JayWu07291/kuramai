/**
 * 新 Worker 的 2 個環境（#148、#139）。`cloudflare.config.ts` 和 `.claude/hooks/cloudflare-guard.ts` 共用這份資料。
 *
 * 環境名稱就是 `cf` 的 `--mode`，也是 Worker、D1、Access 應用程式的名稱。
 * 不叫 `test`：Vitest 用 `test` 當自己的 mode，會讀到測試環境的設定。
 */
export const ENVIRONMENTS = {
  /** 正式環境：「正式」APP 連到這裡。 */
  kuramai: {
    d1Id: "00000000-0000-4000-8000-000000000001",
  },
  /** 測試環境：「測試」APP 連到這裡，只放假資料。 */
  "kuramai-test": {
    d1Id: "00000000-0000-4000-8000-000000000002",
  },
} as const;

export type EnvironmentName = keyof typeof ENVIRONMENTS;

export const PRODUCTION: EnvironmentName = "kuramai";
export const TEST: EnvironmentName = "kuramai-test";
