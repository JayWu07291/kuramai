# Agent 護欄 Hook 採白名單略過並只要求確認

純 Go 護欄 `cmd/cloudflare-guard` 攔截所有 Agent 的雲端與命令列呼叫。遇非唯讀雲端操作或正式環境寫入風險時，核心規則要求人工確認。確定安全的操作交回宿主權限規則，解析失敗一律 fail-closed 要求確認。

## Considered Options

- **對 `--env test` 自動強制放行（舊做法）**：此舉會繞過宿主環境既有權限控管。Claude hook 改回 `"ask"` 或空決策。Antigravity adapter 依協定回 `"force_ask"` 或通過 `"allow"`，只特例核准 `gh pr merge --auto --merge`。
- **黑名單略過 heredoc 或不限定引號**：審查在黑名單版找出 18 種繞過（如 `bash<<EOF` 與 `eval`）。未加引號的 `<<EOF` 會展開 `$(...)` 與反引號。因此護欄只用白名單略過加引號 delimiter 的特定寫文字 heredoc。指令含 shell 或直譯器時，護欄檢查全段。
- **全域略過 `-m` 或任何名為 `kuramai` 的目錄**：其他 CLI（如 `cf`）以 `-m` 表示 `--mode`，且 `cd .../cmd/kuramai && go run .` 會執行 CLI。因此 `-m` 只在 `git commit` 略過，`cd` 與 `git -C` 只比對精確的 `CLAUDE_PROJECT_DIR`（未設時不略過）。ADR-0023 取代此條目的 `kuramai` 全詞彙掃描。護欄改為只檢查指令位置。
- **只守 Shell、不納入 `fastsh` MCP**：Agent 會經由 `fastsh` MCP 執行 shell 與 CLI 指令，漏守會形成完整繞過破口。ADR-0023 取代此條目。WSL2 環境不再掛載 `fastsh` MCP。

## Consequences

- 護欄掛載於以下 2 個呼叫入口：
  - Shell（Bash 與 PowerShell）
  - Cloudflare MCP
- 核心規則對以下 3 類指令要求人工確認：
  - 非唯讀雲端與 R2 操作
  - 正式環境 `kuramai` 非唯讀子指令
  - 未帶 `--env test` 的寫入指令
- heredoc 白名單只涵蓋以下 4 種純文字寫入前綴：
  - `cat >`
  - `cat >>`
  - `git commit -F -`
  - `gh ... --body-file -`
- 含反引號或行尾 `\` 接字的指令會整條放棄略過，寧可偶爾多問一次也不漏攔。ADR-0023 取代此條目。護欄的定位改為防誤操作。
- 重放 10 個 session 顯示，215 次誤攔在加入 `CLAUDE_PROJECT_DIR` 略過後降至 25 次，且 0 次真實寫入漏攔。
