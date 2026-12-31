# CLI 採單次子程序 JSON 協定（v2），完整覆蓋 Windows GUI 且寫入預設本機優先

外部呼叫端（含 Windows GUI 與本機腳本）100% 透過單次子程序加 `--json` 操作 `kuramai`，不直接存取 SQLite。封套採 `ProtocolVersion = 2` 與三態 `outcome` 分離本機結果與雲端同步結果；子指令全面統一為單數資源導向語法，涵蓋完整帳本讀寫、畫面組合查詢、原子批次提交、規則中繼資料與手動對帳能力。寫入指令預設只寫本機。

## Considered Options

- **長駐 stdio worker（JSON-RPC 或 NDJSON）**：長駐程序省去每次啟動的成本。呼叫端必須另外管理程序存活與請求配對。單次子程序搭配組合查詢已滿足 Windows GUI 與本機腳本。
- **保留 `ProtocolVersion = 1` 並混用頂層動詞（`list`）與複數資源（`categories`）**：目前尚無外部 Windows GUI 依賴 v1。趁動工前一次升為 v2 並統一單數資源語法，避免未來 GUI 長期背負雙套命名。
- **只提供細粒度單筆 CRUD，由 Windows GUI 多次呼叫拼裝畫面**：單次子程序下，開啟單一畫面連續啟動多次子程序會拉高延遲，跨次呼叫亦難保證來自同一 `ledger_version`。另提供對應 `ledger` 組合查詢的 `view` 指令，讓 GUI 開頁 1 次呼叫即可取得一致結果。
- **直接輸出內部套件的型別**：這個做法不需要映射程式碼。內部重構會直接改變對外格式。因此 `cmd/kuramai` 負責映射。對外契約集中在 `cliproto`。
- **只用成功與失敗兩態**：本機寫入成功但上傳失敗時，兩態無法表示本機已經提交。呼叫端重試就會產生重複資料。
- **寫入指令維持自動拉取與上傳**：離線或尚未配對的電腦無法記帳。批次寫入會為每筆交易上傳一份快照。
- **金額用小數或字串**：小數會產生浮點誤差。每個呼叫端都必須自行解析字串。協定沿用 ADR-0006 的千分之一整數。

## Consequences

### 套件、版本與環境

- `cliproto` 只依賴 Go 標準庫，不得匯入本專案的其他套件。
- `ProtocolVersion` 為 `2`。
- `version`、`help` 與不讀取帳本的靜態 `meta` 免 `--env`；其他操作帳本或本機環境資料的子指令一律要求顯式 `--env prod` 或 `--env test`（沿用 ADR-0020）。
- `cliproto.Client` 要求顯式環境。

### 資源導向子指令與完整能力範圍

- 全面統一單數資源導向語法，確保實作 Windows GUI 時無需回頭修改 CLI：
  - **交易與餘額基準**：`tx`（`get`、`list`、`search`、多條件篩選、`add`、`edit`、`delete`、`cash-count`、`opening-balance`）；新增交易支援呼叫端指定 `id` 作為冪等防重送鍵。
  - **帳戶與分類設定**：`account`（`list`、`detail`、`balance`、`add`、`edit`、`archive`、`unarchive`）、`category`、`subcategory`、`merchant`、`tag`、`budget`、`recurring`（`list`、`add`、`edit`、`stop`、`resume`、`generate`）。
  - **原子批次寫入**：`batch apply`（搭配 `--input` 與 `--expected-version` 一次提交多筆異動，只遞增 1 次 `ledger_version` 並只上傳 1 份 R2 快照）。
  - **畫面組合查詢**：`view`（`home`、`overview`、`calendar`、`stats`、`stats-drill`、`prefill`），單次子程序回傳同一 `ledger_version` 下的完整畫面資料。
  - **規則中繼資料與匯率**：`meta`（輸出支援幣別、圖示清單、色票數、各帳戶允許付款方式等 `rules/` 常數）、`rate`（查詢市場匯率與批次補算待補算交易）。
  - **本機手動對帳**：`reconcile`（`start`、`show`、`resolve`、`refresh`、`commit`、`abort`、`nickname`、`profile`，見 ADR-0014、ADR-0015）。
  - **同步與維運**：`init`、`pair`（含 `show` 顯示配對碼與 `join` 匯入配對字串）、`rotate-key`、`sync`、`snapshot`（`list`、`restore`）、`status`、`backup`（含選用加密本機對帳／暱稱打包）、`export`、`import`。

### 封套

- 傳入 `--json` 時，標準輸出只有一個封套，標準錯誤保持空白。
- 封套包含以下頂層欄位：
  - `protocol_version`
  - `outcome`
  - `data`
  - `sync`
  - `error`
- `outcome` 是 `error` 時，封套省略 `data`。`data` 以外的欄位一律存在，無內容時值為 `null`。
- `Client` 拒絕缺少必要欄位的封套。
- `outcome` 與 exit code 的對應固定如下：
  - `ok`：exit code `0`。
  - `error`：exit code `1` 到 `4`，由錯誤碼決定。
  - `partial`：exit code `5`（`exitPartial`）。
- 協定不得新增 `6` 以上的 exit code。
- 金額欄位一律是千分之一單位的 `int64`，欄位名稱帶 `_milli` 後綴。

### 部分完成

- 本機寫入已經提交時，後續失敗一律回報 `partial`。
- 遠端不可逆步驟已經生效時，後續失敗也一律回報 `partial`。
- 寫入指令與 `sync` 的同步失敗用頂層錯誤碼 `SYNC_INCOMPLETE`，實際原因寫在 `sync.error`。
- `rotate-key` 與 `snapshot restore` 的後續失敗把實際原因寫在頂層 `error`。
- `cliproto.Client` 把 `partial` 當成結果回傳，此時 Go 的 `error` 是 `nil`，呼叫端必須檢查 `Outcome`。
- 呼叫端取消執行中的子程序時，寫入結果不明；呼叫端必須重新讀取帳本，或於建立交易時透過既有指定 `id` 確認結果後再決定是否重送。

### 寫入、匯率與同步

- 沒有傳入 `--sync` 時，寫入指令不得連線 R2 同步。這個預設取代 ADR-0012 的自動上傳。
- 新增或修改外幣交易（含連帶外幣盤點重算）預設比照 iOS 連網查詢市場匯率，並提供 `--offline`（跳過查詢，可選匯率改標待補算）與 `--rate` 顯式指定匯率。
- 傳入 `--sync` 時，CLI 寫入指令依序執行 `Pull`、提交本機寫入、`Push`；`Pull` 失敗時不得寫入本機。
- 一般寫入指令不批次補算歷史待補算交易；`kuramai sync` 依序執行 `Pull`、補產生到期定期交易（ADR-0011）、批次補算外幣、`Push` 與節流清理舊快照（`CleanupIfDue`，ADR-0003），與 iOS 行為一致。

### 錯誤與版本

- 錯誤分成 7 類 `category`，完整清單在 `cliproto/errors.go`。
- 錯誤物件必須帶 `category`、`code` 與 `message`。`Client` 拒絕 `category` 不在清單的錯誤物件。
- `auth` 類涵蓋憑證、金鑰與配對問題；`sync` 類涵蓋快照與同步狀態問題；沒有專用錯誤碼的同步失敗用 `SYNC_FAILED`。
- 呼叫端必須用錯誤的結構化欄位判斷原因，不得解析 `message`。
- 同一版協定可以新增欄位與錯誤碼；移除欄位、改變欄位意義、改變封套外形或新增 `category` 必須遞增 `ProtocolVersion`。`Client` 拒絕不支援的版本。
