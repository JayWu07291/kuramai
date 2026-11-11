/**
 * 新 Worker 的 2 個環境（#148、#139）。`cloudflare.config.ts`、`scripts/deploy.ts` 和 `.claude/hooks/cloudflare-guard.ts` 共用這份資料。
 *
 * 環境名稱就是 `cf` 的 `--mode`，也是 Worker、D1、Access 應用程式的名稱。
 * 不叫 `test`：Vitest 用 `test` 當自己的 mode，`cloudflare.config.ts` 把它當成本機。
 *
 * 這些值都不是祕密。ACCESS_AUD 和 ACCESS_ALLOWED_EMAILS 是各 Worker 的 secret：AUD 要等 Access 應用程式建立後才有，email 不放進 repo。
 */
const ACCESS_TEAM_DOMAIN = "rina-sakura-daisuki.cloudflareaccess.com";

export const ENVIRONMENTS = {
  /** 正式環境：「正式」APP 連到這裡。 */
  kuramai: {
    url: "https://kuramai.azabu-mai.workers.dev",
    d1Id: "b46688d8-2cac-4f37-a996-2a08d1d2c225",
    accessTeamDomain: ACCESS_TEAM_DOMAIN,
  },
  /** 測試環境：「測試」APP 連到這裡，只放假資料。 */
  "kuramai-test": {
    url: "https://kuramai-test.azabu-mai.workers.dev",
    d1Id: "c8dc0e06-a0cc-4ab7-b2bc-2c00cbd32a9f",
    accessTeamDomain: ACCESS_TEAM_DOMAIN,
  },
} as const;

export type EnvironmentName = keyof typeof ENVIRONMENTS;

export const PRODUCTION: EnvironmentName = "kuramai";
export const TEST: EnvironmentName = "kuramai-test";

export function isEnvironmentName(name: string): name is EnvironmentName {
  return Object.hasOwn(ENVIRONMENTS, name);
}
