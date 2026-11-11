/**
 * 新 Worker 的 2 個環境（#148、#139）。`cloudflare.config.ts`、`scripts/deploy-prod.ts` 和 `.claude/hooks/cloudflare-guard.ts` 共用這份資料。
 *
 * 環境名稱就是 `cf` 的 `--mode`，也是 Worker、D1、Access 應用程式的名稱。
 * 不叫 `test`：Vitest 用 `test` 當自己的 mode，`cloudflare.config.ts` 把它當成本機。
 *
 * 這些值都不是祕密：AUD 只用來驗證 JWT，團隊網域是公開的登入頁。允許的 email 是 Worker 的 secret，不放這裡。
 */
const ACCESS_TEAM_DOMAIN = "rina-sakura-daisuki.cloudflareaccess.com";

export const ENVIRONMENTS = {
  /** 正式環境：「正式」APP 連到這裡。 */
  kuramai: {
    url: "https://kuramai.azabu-mai.workers.dev",
    d1Id: "00000000-0000-4000-8000-000000000001",
    accessTeamDomain: ACCESS_TEAM_DOMAIN,
    accessAud: "",
  },
  /** 測試環境：「測試」APP 連到這裡，只放假資料。 */
  "kuramai-test": {
    url: "https://kuramai-test.azabu-mai.workers.dev",
    d1Id: "00000000-0000-4000-8000-000000000002",
    accessTeamDomain: ACCESS_TEAM_DOMAIN,
    accessAud: "",
  },
} as const;

export type EnvironmentName = keyof typeof ENVIRONMENTS;

export const PRODUCTION: EnvironmentName = "kuramai";
export const TEST: EnvironmentName = "kuramai-test";

export function isEnvironmentName(name: string): name is EnvironmentName {
  return Object.hasOwn(ENVIRONMENTS, name);
}
