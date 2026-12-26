# 開發環境遷至 WSL2，主站改採 TanStack Source 並保留 GitHub Actions 建置

專案開發與 Agent 工作流遷至 WSL2 原生 ext4 檔案系統。公開的 TanStack Source 成為主要 Git forge（`origin`），負責 Linux CI、PR 檢核與 PR Surface 畫面預覽。GitHub（`github` remote）改為輔站，單向接收推送並專責 macOS 與 Windows 建置。專案同步移除 Repomix、`.gitleaks.toml` 與 `.githooks/`，結束 ADR-0020 的 Node 個人同步例外。

## Considered Options

- **啟用 `src github-sync --branches main` 雙向同步**：此模式要求進 `main` 的 PR 於 GitHub 合併。Agent 不得開立 GitHub PR，也不得合併進 release branch。從 GitHub 同步的 PR 在 Source CI 一律降為 `untrusted`。為保留完整的 Source 原生工作流，改採單一主站搭配單向推送至 GitHub。
- **將 `ios.yml` 與 `cli.yml` 一併遷至 TanStack Source CI**：TanStack Source 的 macOS 與 Windows CI fleet 目前未開放。保留 `ios.yml`、`ios-cache.yml` 與 `cli.yml` 於 GitHub Actions，維持真實 macOS 打包與 Windows 隔離驗證 `Sqlitecore.dll`（沿用 ADR-0021）。
- **在 WSL2 ext4 建立 btrfs／XFS 磁碟映像檔支援 `src ws` CoW**：本專案為純 Go 程式庫（9.6 MiB、無 `node_modules`）。ext4 搭配 plain copy 與預設 pool 建立 workspace 實測僅 0.32 秒，關閉僅 0.21 秒。映像檔的 `sudo` 與 `fstab` 維護成本高於收益，維持 plain copy。
- **把專案目錄留在 `/mnt/e` 跨系統共用**：9P 跨系統 I/O 明顯拖慢 Go 建置與測試。WSL2 改用原生 ext4 獨立 clone，Windows 端舊 clone 僅保留唯讀備用供本機 DPAPI 測試。
- **立即啟用 Transcript 上傳、遠端 Listener 與 Software Factory**：帳號目前為 Free 方案（5,000 分鐘公開 repo `small` CI、$0 forge-paid AI）。個人帳本專案重視隱私邊界（ADR-0018）。關閉 Transcript 上傳、不安裝遠端 listener，並暫緩啟用 Factory agents。

## Consequences

- **取代 ADR-0021 的 Linux CI 配置，保留既有的建置與安全契約**：
  - `.source/workflows/ci.ts` 與 `pr-body.ts` 取代 `.github/workflows/ci.yml` 與 `pr-body.yml`，採 `golang:1.27.3-bookworm` 映像與最小 `egress` 白名單。
  - `.source/workflows/screens.ts` 於畫面改動 PR 執行 `TestScreenCheck`，並透過 PR Surface 內嵌預覽截圖（PR 關閉時刪除附檔）。
  - GitHub 端僅保留 `ios.yml`、`ios-cache.yml`、`cli.yml` 與 `dependabot.yml`，並刪除 `.github/actions/code-changed` 與 `restore-go`。
- **更新 ADR-0018、ADR-0019 與 ADR-0020 的實作邊界**：
  - `cmd/check/privacy_guard.go` 擴大掃描 `.source/workflows/*.ts`（含 `runsOn` 與 `vars` 規則）、Linux `/home/<user>` 與 WSL `/mnt/<drive>/` 路徑。
  - `cmd/check/comments.go` 納入 `.ts` 檔案，維持工作流零註解棘輪。
  - `cmd/cloudflare-guard` 支援 `src` 倉庫 slug 略過與 heredoc 白名單，並將 `src pr merge --auto --squash` 與 `src pr merge --auto --merge` 納入自動放行白名單。
  - WSL2 環境不再掛載 `fastsh` MCP。因此 `cmd/cloudflare-guard` 移除 `fastsh` 護欄。此決定取代 ADR-0019 的 `fastsh` 條目。
  - `cmd/cloudflare-guard` 的定位改為防誤操作。此決定取代 ADR-0019 的全詞彙掃描。全詞彙掃描會誤攔只帶專案路徑或倉庫 slug 的無關指令。
  - 護欄只檢查下列位置：
    - 指令位置的程式
    - 執行包裝器啟動的程式
    - `go run` 的目標套件
    - Go 執行旗標
    - 非專案根目錄的切換目錄
  - 護欄不防範刻意規避。以下列方式啟動受控程式時，護欄不要求確認：
    - 變數
    - 改名的執行檔
    - `git` 設定
  - `cmd/cloudflare-guard` 對下列非唯讀或讀密操作要求人工確認：
    - `src secret`（`list` 與 `audit` 以外）
    - `src vault`（`list` 以外）
    - `src env`（`list`、`create` 與非 `--disconnect` 的 `cloudflare` 以外）
    - `src variable`（`list` 與 `get` 以外）
    - `src api` 的非唯讀或機密端點呼叫，以及 `src factory set-key` 與 `src mcp connect`
  - `cmd/check/main.go` 新增 `GOOS=windows go test -c`，驗證 `./sync` 與 `./cmd/kuramai` 的 Windows 專用測試檔。
  - 刪除下列 Repomix 檔案：
    - `repomix.config.json`
    - `.repomixignore`
    - `.gitleaks.toml`
    - `scripts/sync-repomix.mjs`
    - `.githooks/`
- **Agent 與 Wayfinder 切換為 `src` CLI**：`AGENTS.md`、`CODING_STANDARDS.md` 與 `docs/agents/issue-tracker.md` 改用 `src` 指令。TanStack Source 無原生 sub-issue 與 `blocked_by` API，Wayfinder 改以內文開頭的 `Part of #<map>` 與 `Blocked by: #<n>` 維護相依關係。
- 開發分支需實機測試 SideStore 時，先推分支至 `github` remote，經使用者確認後再觸發 GitHub Actions `ios.yml -f publish=true`（沿用 ADR-0016、ADR-0018）。
