# 帳本主資料存於本機 SQLite 並採 MyGO 插件

每台裝置的帳本主資料存成單一本機 SQLite 檔案，以 MyGO 的 `plugins/sqlite` 開啟。所有業務規則集中在單一純 Go `rules/` 套件，不依賴外部系統狀態。讀取用 SQL 即時篩選加總與 `LIKE` 搜尋，不建 `monthly_summary` 預先彙總表。

## Considered Options

- **雲端 D1 與 Cloudflare Worker（舊架構）**：Workers Free 的 Go Worker 無法常態低於 10 ms CPU 上限（標準 Go `/hello` 中位數 10.5 ms，150 次中 37 次 `exceededCpu`）。改用 TS Worker 搭配 Go `rules/` 則必須維護雙層同步與快取，且離線讀寫受限。
- **純 Go SQLite（`ncruces/go-sqlite3` 與 `modernc.org/sqlite`）**：`ncruces/go-sqlite3` 使 Windows 執行檔大 7.23 MB，查詢慢 1.5 至 1.8 倍，且未在 iPhone 實機驗證。`modernc.org/sqlite` 亦使空程式大 4.7 MB。
- **SQLite FTS5 `trigram` 全文索引**：搜尋 3 字耗時 0.10 ms，但 2 字中文（如「便當」）回傳 0 筆。30,000 筆下 `LIKE` 實測只需 5.34 至 10.25 ms。
- **不設版本鎖門，假設單裝置無併發**：雙程序競態實測顯示，無鎖讀算寫 50 次會無聲遺失 17 筆更新。系統必須保留 Trigger CAS 守門。

## Consequences

- 寫入時用 `BEFORE INSERT` Trigger 比對 `ledger_meta` 版本號做原子 CAS 守門。
- `rules/` 不得直接存取以下 4 種外部狀態，呼叫方必須以參數傳入：
  - 檔案系統與環境變數
  - 網路請求
  - 資料庫連線
  - 系統時間
- 以下純本機資料必須另存獨立檔案，不得寫入主帳本 `.db`：
  - 對象暱稱對照表（ADR-0015）
  - 本機對帳狀態檔與銀行轉接器設定（ADR-0014）
  - UI 偏好設定
  - 本機同步游標
- MyGO 插件的 `Execute` 單次只收 1 句 SQL，且不得執行多語句交易或附加指令（錯誤碼 23）。備份前必須先在獨佔鎖內完成 WAL checkpoint（ADR-0003）。
- iOS 開啟帳本目錄時，必須對整個資料夾呼叫 `ExcludeFromBackup`。此舉防止未加密的帳本相關檔案上傳 iCloud Backup。
- CLI 發行包必須隨附 `Sqlitecore.dll`，否則移離建置時的 `GOMODCACHE` 會載入失敗。
