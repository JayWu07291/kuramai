# CLI 採單次子程序 JSON 協定，寫入預設本機優先

外部呼叫端用單次子程序加 `--json` 操作 `kuramai`。CLI 在標準輸出印出單一 JSON 封套，並保持標準錯誤空白。對外契約集中在純 Go 標準庫套件 `cliproto`。封套用三態 `outcome` 分離本機結果與雲端同步結果，防止呼叫端把已提交的寫入當成失敗而重複送出。

## Considered Options

- **長駐 stdio worker（JSON-RPC 或 NDJSON）**：長駐程序可以省去每次啟動的成本，但必須另外管理程序存活、請求配對與帳本檔案的占用時間。現有呼叫端是本機對帳腳本與未來的 Windows 前端，單次子程序已經足夠。
- **直接輸出 `ledger/view`、`rules` 與 `sync` 的型別**：這個做法不需要映射程式碼，但內部重構會直接改變對外格式。因此 `cmd/kuramai` 負責映射，`cliproto` 不得匯入任何領域套件、`screen`、`app` 或 `mygo`。
- **只用成功與失敗兩態**：本機寫入成功但上傳失敗時，兩態無法表示本機已經提交。呼叫端重試就會產生重複資料。
- **寫入指令維持自動拉取與上傳**：這個做法讓離線、尚未配對與同步狀態不明的電腦無法記帳，批次寫入也會為每筆交易上傳一份快照。
- **金額用小數或字串**：小數會產生浮點誤差，字串必須由每個呼叫端自行解析。協定沿用 ADR-0006 的千分之一整數。

## Consequences

- 封套包含 `protocol_version`、`outcome`、`data`、`sync` 與 `error`。`outcome` 是 `error` 時，封套省略 `data`。`sync` 或 `error` 沒有內容時，值是 `null`。
- `outcome` 與 exit code 的對應固定如下，不再新增 `6` 以上的 exit code：
  - `ok`：exit code `0`。
  - `error`：exit code `1` 到 `4`，由錯誤碼決定。
  - `partial`：exit code `5`（`exitPartial`）。
- 本機寫入已經提交，或遠端不可逆步驟已經生效時，後續失敗一律回報 `partial`。寫入後的同步失敗用頂層錯誤碼 `SYNC_INCOMPLETE`，實際原因寫在 `sync.error`。
- `cliproto.Client` 把 `partial` 當成結果回傳，不當成 Go 的 `error`。呼叫端必須檢查 `Outcome`。
- 寫入指令預設只寫本機。傳入 `--sync` 時，CLI 依序執行 `Pull`、本機提交與 `Push`。`Pull` 失敗時，CLI 不得寫入本機。寫入指令不補算外幣，補算只由 `kuramai sync` 執行。
- 錯誤分成 7 類 `category`。`auth` 涵蓋憑證、配對與金鑰，`sync` 涵蓋快照與同步狀態。沒有專用錯誤碼的同步失敗（例如網路中斷）用 `SYNC_FAILED`。
- 呼叫端只可以用 `category`、`code` 與 `details` 判斷錯誤，不得解析 `message`。
- 金額欄位一律是千分之一單位的 `int64`，名稱帶 `_milli` 後綴。
- 同一版協定可以新增欄位與錯誤碼。移除欄位、改變欄位意義或改變封套外形時，必須遞增 `ProtocolVersion`。`Client` 拒絕不支援的版本。
- 呼叫端取消執行中的子程序時，寫入結果不明。呼叫端必須重新讀取帳本，再決定是否重送。
- `cliproto.Client` 與 CLI 都要求顯式環境（沿用 ADR-0020）。
