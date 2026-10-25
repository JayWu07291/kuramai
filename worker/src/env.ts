export type Bindings = {
  DB: D1Database;
  ASSETS: Fetcher;
  /** Access 團隊網域，例如 `ledger.cloudflareaccess.com`。 */
  ACCESS_TEAM_DOMAIN?: string;
  /** Access 應用程式的 Application Audience (AUD) Tag。 */
  ACCESS_AUD?: string;
  /** 可以使用的 Google 帳號，逗號分隔。 */
  ACCESS_ALLOWED_EMAILS?: string;
  /** 只放在本機的 `.dev.vars`：設成 `true` 時，從 localhost 來的請求不用 Access 登入。 */
  ACCESS_DEV_BYPASS?: string;
};
