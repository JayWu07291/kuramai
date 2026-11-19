import type { D1Migration } from "cloudflare:test";
import type { Bindings } from "../src/env";

declare global {
  namespace Cloudflare {
    interface Env extends Bindings {
      TEST_MIGRATIONS: D1Migration[];
    }
  }
}

declare module "vitest" {
  export interface ProvidedContext {
    /** 種子資料的送出的 JSON 陣列：vitest.config.ts 執行 `go run ./cmd/seed` 產生。 */
    seedCommits: string;
  }
}
