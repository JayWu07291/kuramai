# 單寫入者搭配 R2 不可變序號加密快照與 Bucket Lock

多裝置同步採單一寫入者搭配 Cloudflare R2 不可變序號加密快照（`snapshots/<補零序號>.enc`），上傳用 `PutObject` 搭 `If-None-Match: *` 做原子 CAS。正式私有 bucket 啟用 30 天 Bucket Lock，測試私有 bucket 獨立且不設 Lock。私有備份不得共用公開發布用的 R2 bucket。

## Considered Options

- **OpLog＋HLC 自動合併或舊版單筆版本衝突畫面**：單人使用極少並發寫入。舊衝突與佇列機制約佔 4,000 行程式，維護成本遠大於收益。
- **可覆寫的 `latest.enc` 指標檔**：覆寫操作與 30 天 Bucket Lock 衝突（回傳 `409 ObjectLockedByBucketPolicy`）。失竊裝置也可以覆寫破壞既有備份。
- **R2 Lifecycle 自動過期清舊快照**：使用者超過 30 天未記帳時，Lifecycle 會刪掉唯一最新快照。現行改在同步上傳成功後以 24 小時節流執行 best-effort 清理，刪除滿 31 天且超出最近 30 份的舊快照。
- **分頁查詢匯出 JSON 快照**：30,000 筆還原耗時至少 527 ms 且記憶體峰值達 138 MB。整檔 `.db`（10.11 MB）經 gzip 縮至 3.84 MB、加密約 1 ms，10 GB 免費額度可以存約 2,663 份。
- **R2 備份不加密（舊 D1 時代做法）**：本機主資料與第三方物件儲存分離後，快照必須端對端加密（ADR-0004）。

## Consequences

- 製作快照前必須在獨佔鎖內執行 `wal_checkpoint(TRUNCATE)`，並斷言 `busy == 0 && log == checkpointed`。複製完成後立即釋放鎖。
- `Pull()` 下載途中若本機發生 `Commit`，`VerifyAndSwap` 在 `Store.mu.Lock()` 內比對 `expectedVersion`。版本不符時中止替換並轉入 `StatusDiverged`，防止 TOCTOU 覆寫剛記好的交易。
- 帳本維持未變更的初始狀態（`ledger_version == 0`）時，`Push()` 不得上傳空快照。雲端尚無快照且使用者首次寫入帳本後，`Push()` 才上傳 `seq=1`。
- 24 小時節流（`CleanupPending`）減少每次記帳重複呼叫 `ListObjectsV2` 與 `DeleteObject`。iOS 退背景時跳過清理，防止耗盡 `beginBackgroundTask`（約 30 秒）。
- 清理的 `DeleteObject` 遇 `403` 或任何錯誤皆屬 best-effort，不得誤判為憑證失效。
- 替換前備份命名為 `*.swap.*.bak`（保留最新 3 份），與 CLI 匯入備份 `*.import.*.bak` 隔離，防止輪轉誤刪匯入備份。
- Cloudflare Pricing 頁面未明寫 Bucket Lock 是否免費亦未列費，實際帳單狀態標記為未確認。使用者仍必須定期用 CLI 手動匯出至 Cloudflare 以外。
