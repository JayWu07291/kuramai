# 本機主資料用 MyGO 的 SQLite 插件

系統必須完全免費，且不得休眠。iPhone、Windows 與 CLI `kuramai` 必須都能新增與修改交易。每台裝置的帳本主資料存成 1 個本機 SQLite 檔案，使用 MyGO 的 `plugins/sqlite`。純本機資料另存獨立檔案，包含匯款對象真實姓名對照表（ADR-0003）、UI 偏好與本機同步游標。本決定取代 ADR-0001、ADR-0008、ADR-0010、ADR-0023 與 ADR-0027。

## Considered Options

- **純 Go SQLite（`ncruces/go-sqlite3`、`modernc.org/sqlite`）**：新增外部相依套件。實測 `ncruces/go-sqlite3` 執行檔增 7.23 MB、查詢慢 1.5 至 1.8 倍，且未在 iPhone 實機驗證。
- **檔案加記憶體重算**：寫入不遺失、損毀復原與搜尋都必須自己實作。
- **SQLite 當投影、檔案當主資料**：必須維護 2 份資料與重建邏輯。

## Consequences

- **雙端路徑與環境隔離**：
  - iPhone 帳本放在 `Library`（`mygo.PathUserData`），必須設定 `NSURLIsExcludedFromBackupKey` 排除於 iCloud Backup 之外。
  - Windows PC 的 CLI 帳本放在 `%LOCALAPPDATA%\kuramai\`，正式與測試分檔存放（`prod.db`、`test.db`）。
  - CLI 每個子指令必須顯式指定 `--env prod|test`，不設預設值也不讀環境變數（ADR-0041）。
- **單一規則與寫入鎖門**：
  - 寫入前由 Go `rules/` 套件驗證並算出結果，再由單次 SQLite `Transaction` 原子提交。
  - `Transaction` 第 1 句必須透過 `BEFORE INSERT` Trigger 比對整本帳本版本號。
  - 版本不符時以 `RAISE(ABORT)` 整批回滾，由呼叫端重讀、重算並重試。
- **即時查詢與搜尋**：
  - 統計、月曆、帳上餘額與搜尋用 SQL 即時篩選與加總，不存衍生彙總表。
  - 搜尋用 SQL `LIKE`（支援 1 至 2 字中文子字串，30,000 筆實測 5 至 10 ms），暫不建 FTS5 索引。
- **延續自既有 ADR 的畫面與時鐘不變式**：
  - 交易引用缺漏的子類別時，畫面不得顯示該月局部月支出（ADR-0027）。
  - 「今天」一律採台灣時間（固定 UTC+8，不依賴裝置時區資料），由種子資料與匯率模組共用（ADR-0027）。
  - 按儲存後本機立即提交並回到首頁，不等網路（ADR-0027、ADR-0039）。
  - 離線時可以記帳；需要市場匯率的交易於連網後補算（ADR-0031）。
- **接受的代價**：
  - CLI 必須以 zip 隨附 `Sqlitecore.dll` 發布（ADR-0021）。
  - 本機 SQLite 不做資料庫層加密；iPhone 仰賴 iOS 資料保護，PC 實體防護交由作業系統磁碟加密。
  - 插件不得使用 `VACUUM INTO` 與 `ATTACH`；快照必須分頁 `Query` 匯出，或在獨佔讀寫鎖（`RWMutex.Lock()`）內執行 `PRAGMA wal_checkpoint(TRUNCATE)` 並斷言 `busy == 0 && log == checkpointed` 後複製檔案（ADR-0039）。
