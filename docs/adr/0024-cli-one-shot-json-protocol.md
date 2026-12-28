# CLI 採單次子程序 JSON 協定，寫入預設本機優先

外部呼叫端用單次子程序加 `--json` 操作 `kuramai`。封套用三態 `outcome` 分離本機結果與雲端同步結果。寫入指令預設只寫本機。

## Considered Options

- **長駐 stdio worker（JSON-RPC 或 NDJSON）**：長駐程序省去每次啟動的成本。呼叫端必須另外管理程序存活與請求配對。單次子程序已經滿足本機對帳腳本與未來的 Windows 前端。
- **直接輸出內部套件的型別**：這個做法不需要映射程式碼。內部重構會直接改變對外格式。因此 `cmd/kuramai` 負責映射。對外契約集中在 `cliproto`。
- **只用成功與失敗兩態**：本機寫入成功但上傳失敗時，兩態無法表示本機已經提交。呼叫端重試就會產生重複資料。
- **寫入指令維持自動拉取與上傳**：離線或尚未配對的電腦無法記帳。批次寫入會為每筆交易上傳一份快照。
- **金額用小數或字串**：小數會產生浮點誤差。字串必須由每個呼叫端自行解析。協定沿用 ADR-0006 的千分之一整數。

## Consequences

### 套件與環境

- `cliproto` 只依賴 Go 標準庫。
- `cliproto` 不得匯入本專案的其他套件。
- `version` 與 `help` 免 `--env`。這兩個子指令不操作帳本。
- 其他子指令都要求顯式 `--env`（沿用 ADR-0020）。
- `cliproto.Client` 要求顯式環境。

### 封套

- 傳入 `--json` 時，標準輸出只有一個封套。
- 傳入 `--json` 時，標準錯誤保持空白。
- 封套包含以下頂層欄位：
  - `protocol_version`
  - `outcome`
  - `data`
  - `sync`
  - `error`
- `outcome` 是 `error` 時，封套省略 `data`。
- `data` 以外的欄位一律存在。欄位沒有內容時，值是 `null`。
- `Client` 拒絕缺少必要欄位的封套。
- `outcome` 與 exit code 的對應固定如下：
  - `ok`：exit code `0`。
  - `error`：exit code `1` 到 `4`。錯誤碼決定實際的值。
  - `partial`：exit code `5`（`exitPartial`）。
- 協定不得新增 `6` 以上的 exit code。
- 金額欄位一律是千分之一單位的 `int64`。
- 金額欄位的名稱帶 `_milli` 後綴。

### 部分完成

- 本機寫入已經提交時，後續失敗一律回報 `partial`。
- 遠端不可逆步驟已經生效時，後續失敗也一律回報 `partial`。
- 寫入指令與 `sync` 的同步失敗用頂層錯誤碼 `SYNC_INCOMPLETE`。實際原因寫在 `sync.error`。
- `rotate-key` 與 `snapshots restore` 的後續失敗把實際原因寫在頂層 `error`。
- `cliproto.Client` 把 `partial` 當成結果回傳。此時 Go 的 `error` 是 `nil`。
- 呼叫端必須檢查 `Outcome`。
- 呼叫端取消執行中的子程序時，寫入結果不明。呼叫端必須重新讀取帳本。讀取後，呼叫端再決定是否重送。

### 寫入與同步

- 沒有傳入 `--sync` 時，寫入指令不得連線雲端。這個預設取代 ADR-0012 第 12 行的自動上傳。
- 傳入 `--sync` 時，CLI 依序執行以下步驟：
  1. 執行 `Pull`。
  2. 提交本機寫入。
  3. 執行 `Push`。
- `Pull` 失敗時，CLI 不得寫入本機。
- 寫入指令不補算外幣。只有 `kuramai sync` 補算外幣。

### 錯誤與版本

- 錯誤分成 7 類 `category`。完整清單在 `cliproto/errors.go`。
- 錯誤物件必須帶以下欄位：
  - `category`
  - `code`
  - `message`
- `Client` 拒絕 `category` 不在清單的錯誤物件。
- `auth` 類涵蓋以下問題：
  - 憑證
  - 金鑰
  - 配對
- `sync` 類涵蓋快照與同步狀態問題。
- 沒有專用錯誤碼的同步失敗用 `SYNC_FAILED`。網路中斷是其中一例。
- 呼叫端必須用錯誤的結構化欄位判斷原因。
- 呼叫端不得解析 `message`。
- 同一版協定可以新增欄位與錯誤碼。
- 以下變更必須遞增 `ProtocolVersion`：
  - 移除欄位。
  - 改變欄位意義。
  - 改變封套外形。
  - 新增 `category`。
- `Client` 拒絕不支援的版本。
