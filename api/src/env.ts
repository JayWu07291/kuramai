export type Bindings = {
  DB: D1Database;
  /** Access 團隊網域，例如 `kuramai.cloudflareaccess.com`。 */
  ACCESS_TEAM_DOMAIN?: string;
  /** 這個環境的 Access 應用程式的 Application Audience (AUD) Tag。正式和測試環境各自不同。 */
  ACCESS_AUD?: string;
  /** 可以使用的 Google 帳號，逗號分隔。 */
  ACCESS_ALLOWED_EMAILS?: string;
  /**
   * 重設指令的 service token 的 Client ID（#208）：JWT 沒有 email 時，common_name 要等於它。
   * 只有 kuramai-test 設這個秘密資料；沒有設定時，沒有 email 的 JWT 一律回 403。
   */
  ACCESS_SERVICE_CLIENT_ID?: string;
  /** 只放在本機的 `.dev.vars`：設成 `true` 時，從 localhost 來的請求不用 Access 登入。 */
  ACCESS_DEV_BYPASS?: string;
};
