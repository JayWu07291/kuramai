import { bindings, defineConfig } from "cf/config";

/**
 * 本機 D1 的 ID：`cf d1 migrations apply --local` 只收 UUID 格式的 ID，`cf dev` 依這個 ID 找本機的資料庫。
 * 正式和測試的 D1 由 #167 建立，屆時換成各環境真的 ID。
 */
const LOCAL_D1_ID = "6b0c64a0-3f4e-4c2a-9a51-7d3e2f8b1c90";

export default defineConfig({
  worker: {
    name: "kuramai",
    compatibilityDate: "2026-10-01",
    entrypoint: "./src/index.ts",
    env: {
      DB: bindings.d1({ name: "kuramai", id: LOCAL_D1_ID }),
    },
  },
});
