# 帳本採樂觀標記檢查、記憶體世代與三層分工

`ledger` 在每輪組合查詢前後核對 `ReadStamp`，確保整份結果來自同一版帳本。`ReadStamp` 包含 3 個欄位：
- 程序內的 `StoreID`
- 記憶體內的 `Generation`
- `ledger_version`

`ledger` 負責讀取一致性。`screen` 負責畫面時效。平台負責排程。

## Considered Options

- **用 MyGO 的 `TransactionFunc` 包住整批查詢**：`mygo@v1.0.0-beta.13` 的 `TransactionFunc` 使用 `BEGIN IMMEDIATE`。這種交易一開始就占用寫入鎖，會阻塞其他連線的寫入。MyGO 插件也拒絕在使用者 SQL 中手動執行 `BEGIN DEFERRED`（ADR-0001）。因此組合讀取改採樂觀標記檢查，不在多條查詢期間持有寫入鎖。
- **只比對 `ledger_version`，不設記憶體內的 `Generation`**：同步還原或 `VerifyAndSwap` 可以換入同版號或較低版號的快照。同版號快照從 6 筆交易換成 5 筆時，只比對 `ledger_version` 會誤判為同一版帳本。另設記憶體內的 `Generation`，在 `VerifyAndSwap` 替換檔案並重開成功時遞增，就能辨識每次替換。
- **只靠 `(Generation, Version)` 排序，不記 `StoreID`**：重新開啟帳本時，新實例的 `Generation` 從 1 重新計算。不比對 `StoreID` 時，舊實例較高的 `Generation` 會支配新實例的結果。加入 `StoreID` 後，更換實例會使舊標記立即失效。
- **把版本衝突重試分散在 `ledger` 與各平台**：雙層重試會放大單次查詢次數，也會使各平台行為不一致。`ledger` 統一管理最多 4 輪的限制，一次完成與逐次執行共用同一套規則。

## Consequences

- `ledger` 在每輪查詢前後讀取 `Generation` 與 `ledger_version`。任一項改變時，`ledger` 捨棄整輪資料與該輪錯誤，且不得寫入帳本。
- 單次讀取請求最多執行 4 輪，含首次與 3 次重試。呼叫端取消請求時，`ledger` 立即停止重試。
- 同一個 `Store` 內比對 `ReadStamp` 時，優先比對 `Generation`，其次比對 `Version`。一般寫入只遞增 `Version`。`VerifyAndSwap` 替換檔案並重開成功時，立即遞增 `Generation`。重開成功後的尾端版本查詢失敗時，`Generation` 已經遞增，不再回復舊值。重開前失敗或重開失敗時，`VerifyAndSwap` 不遞增 `Generation`。
- `ReadStamp` 只在同一個程序與同一個 `Store` 實例內有效。不同程序不得用 `ReadStamp` 排序。跨程序直接替換資料庫檔案的協調另議。
- 三層職責分界如下：
  - `ledger`：提供純 Go 的一致性組合查詢與 4 輪衝突上限，不依賴外部層（沿用 ADR-0001、ADR-0003、ADR-0020）：
    - UI
    - 平台排程
    - 同步狀態檔
  - `screen`：依 `ReadStamp` 與操作序號判斷畫面時效，保護以下 3 類操作：
    - 盤點
    - 賣出
    - 表單輸入
  - 平台（iPhone 與未來桌面端）：把逐次重試排到 `dbWorker` 尾端讓寫入先行，並呈現同步狀態與定期交易觸發時機（沿用 ADR-0005、ADR-0011、ADR-0016）。
