import { bindings, defineConfig } from "cf/config";
import { ENVIRONMENTS, isEnvironmentName } from "./environments.ts";

/**
 * 本機 D1 的 ID：`cf d1 migrations apply --local` 只收 UUID 格式的 ID，`cf dev` 依這個 ID 找本機的資料庫。
 */
const LOCAL_D1_ID = "6b0c64a0-3f4e-4c2a-9a51-7d3e2f8b1c90";

/** 只在本機用的 mode：`cf dev` 和本機 D1 的 script 用 `development`（不能叫 `local`：`cf` 保留給 `.env.local`），Vitest 用自己的 `test`。 */
const LOCAL_MODES = new Set(["development", "test"]);

/** 每個環境都一樣的部分；名稱同時是 Worker 和 D1 的名稱。本機不設 ACCESS_TEAM_DOMAIN，由 `.dev.vars` 提供。 */
function worker(name: string, d1Id: string, accessTeamDomain?: string) {
  return {
    worker: {
      name,
      compatibilityDate: "2026-10-01",
      entrypoint: "./src/index.ts",
      env: {
        DB: bindings.d1({ name, id: d1Id }),
        ACCESS_TEAM_DOMAIN: accessTeamDomain !== undefined && bindings.text(accessTeamDomain),
      },
    },
  };
}

/**
 * `--mode` 決定環境：`kuramai`（正式）、`kuramai-test`（測試）、`development`（本機）。
 * 沒寫 `--mode` 時直接失敗，`cf deploy` 才不會用本機的設定部署到不明的地方。
 */
export default defineConfig(({ mode }) => {
  if (mode !== undefined && isEnvironmentName(mode)) {
    const env = ENVIRONMENTS[mode];
    return worker(mode, env.d1Id, env.accessTeamDomain);
  }
  if (mode !== undefined && LOCAL_MODES.has(mode)) return worker("kuramai-local", LOCAL_D1_ID);
  throw new Error(`cloudflare.config.ts 不認得 --mode ${mode ?? "（沒寫）"}。請用 kuramai、kuramai-test 或 development。`);
});
