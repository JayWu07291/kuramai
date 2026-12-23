# 檢查與工具鏈採純 Go，CLI 強制顯式環境且種子走 `rules/`

本機品質檢查與維護工具只用 Go 標準庫撰寫，不依賴 Node 工具鏈或 Unix shell 語法。`cmd/kuramai` 採 Go 撰寫，每個子指令都必須顯式指定 `--env prod` 或 `--env test`。`cmd/seed` 採 Go 撰寫，只收本機模式與測試環境，並必須經由 `rules/` 寫入 SQLite。

## Considered Options

- **保留 Node／pnpm／Vitest 雙語工具鏈（舊架構）**：工具測試耗時 5,905 ms（純 Go 只需 823 至 1,679 ms）。CI 拆雙 job 達 85 秒（單一 Go job 50 秒內），185 檔掃描也由 810 ms 降至 434 ms。
- **Agent hook 改用預編譯執行檔**：熱執行只需 18 ms（`go run` 平均 347 ms）。但在新 worktree 或改規則未重編時會觸發 fail-closed 或跑舊規則，改直接 `go run` 維持最新。
- **CLI 設預設環境或讀環境變數**：預設值容易把測試操作打進正式帳本。它也讓防護 hook 無法只看指令判別環境。
- **種子資料直接寫 SQL 跳過 `rules/`**：直接寫 SQL 會漏測格式驗證與寫入鎖門，並產生兩份重複規則。

## Consequences

- `cmd/kuramai` 與 `cmd/seed` 共用本專案既有 Go 模組（如 MyGO SQLite 插件）。
- 只用 Go 標準庫撰寫的 3 類工具包含：
  - `cmd/check` 品質檢查工具
  - Agent 防護與回覆檢查 hook
  - 依賴升級工具
- 需要 `Asia/Taipei` 的 Go 執行檔（`cmd/kuramai` 與 `cmd/seed`）必須 `import _ "time/tzdata"`，防止 Windows 缺少時區資料庫。
- `cmd/seed` 不得對正式環境執行。測試環境的 R2 重設先上傳高序號快照再清理舊檔，維持序號單調遞增（ADR-0003）。
- `scripts/sync-repomix.mjs` 是刻意保留的本機個人同步例外，用於將程式打包同步至個人雲端。只有 `.githooks/post-merge` 與 `.githooks/pre-push` 會呼叫這個 Node 腳本與釘選版 Repomix，它不納入 CI 或 `cmd/check`。
