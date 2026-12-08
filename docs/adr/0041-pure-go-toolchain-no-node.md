# 本機檢查工具與 Agent hook 全面改用純 Go，移除 Node 與 pnpm

移除 Worker、D1 與 Access 後，repo 不再需要 TypeScript 執行期。為了消除雙語工具鏈、縮短本機與 CI 檢查時間，並維持 Windows 與 Ubuntu 一致運作，我們全面移除 Node、pnpm、Vitest、`scripts/` 與 `test/`。本機檢查、升級腳本、repo 不變式測試與 Agent hook 全數改寫為僅依賴 Go 標準庫的純 Go 程式。本決定取代 ADR-0016，並承接 ADR-0035 的 CLI 環境切換規則。防護 hook、CI 與隱私檢查細則分別維護於 ADR-0015、ADR-0021 與 ADR-0036。

## Considered Options

- **保留裸 Node 24 跑 hook 與檢查腳本**：維持雙語工具鏈。實測工具測試需 5.9 秒，且 CI 需拆成雙 job（85 秒）。
- **純 Go hook 採本機預編譯執行檔**：熱執行雖僅 18 ms，但開新 worktree 或改規則未重編時，會觸發 fail-closed 或執行舊版。

## Consequences

- **統一純 Go 入口**：
  - 完成檢查入口改為 `go run ./cmd/check`，涵蓋 `privacy-guard`（ADR-0036）、`avoid-words`、`comments`、`doc-sizes` 與 `go test ./...`。
  - 原 repo 不變式、`skills` symlink 與 `golangci` 規則測試改寫為 Go 測試。
  - `upgrade-mygo` 同步改寫為純 Go；實測工具測試由 5.9 秒降至 0.8 至 1.7 秒。
- **Agent hook 執行方式**：`.claude/settings.json` 與 `.agents/hooks.json` 直接以 `go run` 執行純 Go `cloudflare-guard`（ADR-0015）與 `reply-language` hook，不維護本機預編譯檔。
- **Swift 註解檢查**：`comments` 檢查納入 `.swift` 檔案，並排除 MyGO 產生的 `*.mygo.swift` 與 `// Code generated ... DO NOT EDIT.` 標記。
- **Windows 相容與時區內建**：
  - 本機工具不得依賴 Unix 專屬 shell 語法（承接 ADR-0016）。
  - 需要 `Asia/Taipei` 的 Go 執行檔（`kuramai` CLI 與種子工具）必須 `import _ "time/tzdata"`（承接 ADR-0016）。
- **CLI 顯式環境切換**：`kuramai` 每個子指令必須顯式指定 `--env prod` 或 `--env test`，不得設預設值，也不得讀環境變數（承接 ADR-0035）。
- **接受的代價**：`go run` 執行 hook 每次約 347 ms，比 Node（約 91 ms）多約 256 ms。
