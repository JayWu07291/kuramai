# 單一寫入者透過 R2 不可變加密快照同步，正式環境啟用 30 天 Bucket Lock

日常只有 1 支 iPhone 寫入。PC CLI 只用於初次匯入、唯讀查詢，或確認無未同步修改時寫入。兩端幾乎隨時連網。因此同步採「單一寫入者＋不可變加密序號快照（Cloudflare R2）」，不做多裝置離線自動合併，也不加 HLC 或單筆同步序號。本決定取代 ADR-0001、ADR-0008 與 ADR-0032。

## Considered Options

- **多裝置離線自動合併（OpLog＋HLC＋合併重放）**：增加分散式合併、跨紀錄規則違規與定期交易跨裝置確定性 ID 的複雜度，對單一寫入者過重。
- **可覆寫的 `latest.enc` 指標檔**：與 R2 Bucket Lock 衝突，失竊裝置仍可以覆寫最新狀態。
- **R2 Lifecycle 自動過期**：長期未記帳時可能刪掉唯一最新快照。

## Consequences

- **快照格式與原子 CAS**：
  - 快照在獨佔讀寫鎖（`RWMutex.Lock()`）內執行 `PRAGMA wal_checkpoint(TRUNCATE)` 並斷言 `busy == 0 && log == checkpointed` 後讀取 `.db` 檔（複製後即釋放鎖），再經 `gzip` 與 `AES-256-GCM` 加密。
  - 純本機檔案不得上傳。
  - 上傳至不可變序號鍵 `snapshots/<補零序號>.enc`，用 `PutObject` 搭 `If-None-Match: *` 保證原子 CAS。
  - 拉取以 `ListObjectsV2`（含分頁）取得最大序號。
  - 還原前先在暫存檔驗證 GCM 標籤、`PRAGMA integrity_check` 與 `PRAGMA user_version`（版本過高時拒絕覆寫並提示更新），再原子替換本機 `.db`。
- **30 天防破壞與清理**：
  - 正式私有 bucket 的 `snapshots/` 啟用 30 天 R2 Bucket Lock（無額外功能費），阻擋失竊裝置刪除或覆寫最近 30 天歷史。
  - 不設 R2 Lifecycle；客戶端在上傳成功後以 best-effort 刪除「已過 30 天鎖定期（採 `> 31 天` 保守緩衝）且超出最近 30 份」的舊快照，永遠保留最新快照；清理 `DeleteObject` 收到 `403` 或任何錯誤不影響上傳結果，亦不觸發憑證失效狀態。
  - 私有同步 bucket 不得與 iOS 發布公開 R2 bucket 共用；使用者另以 CLI 手動匯出至 Cloudflare 以外備份（承接 ADR-0001）。
  - 測試環境使用獨立 bucket（不設 Bucket Lock，便於重設清空）與獨立 token。
- **雙端同步時機**：
  - iPhone 在啟動與切回前景（`OnDidBecomeActive`）自動拉取檢查。
  - iPhone 本機寫入後防抖自動上傳，並以小型 Swift 原生模組呼叫 `UIApplication.shared.beginBackgroundTask` 保護進行中的上傳；另提供手動「立即同步」。
  - PC CLI 寫入型指令於執行前自動拉取、寫入後自動上傳。
  - PC CLI 唯讀查詢預設讀本機，可以加 `--sync` 先拉取，但不得補算或上傳；另提供 `kuramai sync` 與歷史快照還原指令。
- **接受的代價**：
  - 版本分歧（上傳收到 `412`／`409`，或首次配對雙邊皆有資料）時無法自動合併。
  - 分歧時由使用者二選一：改用雲端版本（本機舊檔先留暫存備份），或以本機版本強制上傳為下一序號。
  - iPhone 必須維護 1 個小型 Swift 原生模組呼叫 `beginBackgroundTask`。
