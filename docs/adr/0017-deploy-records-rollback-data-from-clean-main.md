---
status: deprecated
---

> 本決定已廢棄：Worker 部署腳本已移除，iOS 與 CLI 改由 CI tag workflow（ADR-0021）發布。

# 部署腳本先記下回復資料，正式環境只從乾淨的 main 部署

`scripts/deploy.ts` 部署 Worker（`api/`）到 1 個環境。部署前，腳本記下回復用的資料：目前的 Worker 版本 ID 和 D1 Time Travel 的 bookmark。部署後，腳本印出回復指令。正式環境的部署必須從乾淨、和 `origin/main` 相同的 `main` 執行。（#146 決定 6、7，#148 決定 4、5）

理由：

- 2026-10-26 的事故：從其他 checkout 部署，把沒審查的改動送上了正式環境。
- 回復需要部署前的版本 ID 和 bookmark。讀不到版本 ID 時，腳本停止，不在沒有回復資料的情況下部署。只有 Worker 還不存在（API 錯誤 10007）時，腳本繼續部署。
