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

/**
 * 本機 D1 的 ID：`cf d1 migrations apply --local` 只收 UUID 格式的 ID，`cf dev` 依這個 ID 找本機的資料庫。
 * `api/package.json` 的本機 D1 script 也寫這個值。
 */
export const LOCAL_D1_ID = "6b0c64a0-3f4e-4c2a-9a51-7d3e2f8b1c90";

export const PRODUCTION: EnvironmentName = "kuramai";
export const TEST: EnvironmentName = "kuramai-test";

export function isEnvironmentName(name: string): name is EnvironmentName {
  return Object.hasOwn(ENVIRONMENTS, name);
}
