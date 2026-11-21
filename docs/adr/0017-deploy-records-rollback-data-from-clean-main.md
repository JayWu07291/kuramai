# 部署腳本先記下回復資料，正式環境只從乾淨的 main 部署

`scripts/deploy.ts` 部署新 Worker（`api/`）到 1 個環境。部署前，腳本記下回復用的資料：目前的 Worker 版本 ID 和 D1 Time Travel 的 bookmark。部署後，腳本印出回復指令。正式環境只能從乾淨、和 `origin/main` 相同的 `main` 部署。（#146 決定 6、7，#148 決定 4、5）

理由：

- 2026-10-26 的事故：從其他 checkout 部署，把沒審查的改動送上了正式環境。
- 回復需要部署前的版本 ID 和 bookmark。讀不到版本 ID 時，腳本停止，不在沒有回復資料的情況下部署。只有 Worker 還不存在（API 錯誤 10007）時，腳本繼續部署。

## Consequences

- 舊 Worker 的 `wrangler.jsonc` 只有 1 個 D1 binding `DB`，而且必須寫 `database_id`（`test/wrangler-config.test.ts`）。`wrangler d1 create` 問要不要改設定時，答 yes 會另外加一個 remote binding（#17）。DB 沒有 ID 時，部署只能沿用上一次的綁定。remote binding 會讓本機測試連到正式環境，再被 Access 擋下。
