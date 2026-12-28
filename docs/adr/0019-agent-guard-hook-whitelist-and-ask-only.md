# Agent 護欄採防誤操作定位、白名單略過並只要求確認

純 Go 護欄 `cmd/cloudflare-guard` 攔截 Agent 的雲端與命令列呼叫。遇非唯讀雲端操作或正式環境寫入風險時，護欄要求人工確認。確定安全的操作交回宿主權限規則。

## Considered Options

- **對 `--env test` 自動強制放行（舊做法）**：此舉會繞過宿主環境既有權限控管。Claude hook 改回 `"ask"` 或空決策。Antigravity adapter 依協定回 `"force_ask"` 或 `"allow"`，只特例核准自動合併白名單指令。
- **全詞彙掃描對抗刻意規避（舊做法）**：專案目錄與 CLI 同名為 `kuramai`。全詞彙掃描會誤攔只帶專案路徑或倉庫 slug 的無關指令。護欄改採防誤操作定位，只檢查實際執行的程式與常見執行包裝器。
- **用正規式只略過特定寫文字指令的 heredoc（舊做法）**：同一段指令含有直譯器時，護欄會檢查 heredoc 內文。這個做法會誤攔提到 `kuramai` 的文件與測試檔。現在 lexer 略過所有加引號 delimiter 的 heredoc 內文。
- **連同未加引號的 heredoc 一起略過**：未加引號的 `<<EOF` 會展開 `$(...)` 與反引號。因此護欄仍檢查這種 heredoc 的內文。
- **檢查切換目錄與 Go 執行旗標（舊做法）**：切換目錄不會修改資料。這項檢查會誤攔 `cd cmd/kuramai; cat main.go`。追蹤 `GOFLAGS` 與 `-toolexec` 只能防範刻意規避。因此護欄移除這兩項檢查。

## Consequences

- 護欄掛載於以下 2 個呼叫入口：
  - Shell（Bash 與 PowerShell）
  - Cloudflare MCP
- 核心規則對以下 2 類操作要求人工確認：
  - 非唯讀雲端與 R2 操作
  - 沒有 `--env test` 的 `kuramai` 非唯讀子指令
- `go run` 的目標套件是 `kuramai` 時，護欄套用相同的 `kuramai` 規則。
- 護欄不防範刻意規避。以下列方式啟動受控程式時，護欄不要求確認：
  - 變數
  - 改名的執行檔
  - `git` 設定
  - 加引號 heredoc 的內文，包括交給 shell 執行的內文
  - 切換到 `cmd/kuramai` 後執行 `go run .`
  - `GOFLAGS`、`-exec`、`-toolexec` 與 `-vettool`
  - `wrappers` 清單以外的執行包裝器，例如 `npx` 與 `nohup`
