import { bindings, defineConfig } from "cf/config";
import { LOCAL_D1_ID, isEnvironmentName, loadEnvironment } from "./environments.ts";

const LOCAL_MODES = new Set(["development", "test"]);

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

export default defineConfig(({ mode }) => {
  if (mode !== undefined && isEnvironmentName(mode)) {
    const env = loadEnvironment(mode);
    return worker(mode, env.d1Id, env.accessTeamDomain);
  }
  if (mode !== undefined && LOCAL_MODES.has(mode)) return worker("kuramai-local", LOCAL_D1_ID);
  throw new Error(`cloudflare.config.ts 不認得 --mode ${mode ?? "（沒寫）"}。請用 kuramai、kuramai-test 或 development。`);
});
