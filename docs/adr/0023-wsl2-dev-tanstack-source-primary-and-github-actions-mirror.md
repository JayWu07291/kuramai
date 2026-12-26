# 開發環境採 WSL2，主站用 TanStack Source 並保留 GitHub Actions 建置

專案開發與 Agent 工作流在 WSL2 原生 ext4 檔案系統執行。公開的 TanStack Source 作為主要 Git forge（`origin`），負責 Linux CI 與 PR 檢核。GitHub（`github` remote）作為輔站，單向接收推送並專責 macOS 與 Windows 建置。

## Considered Options

- **啟用 `src github-sync --branches main` 雙向同步**：此模式要求進 `main` 的 PR 於 GitHub 合併。Agent 不得開立 GitHub PR，也不得合併進 release branch。從 GitHub 同步的 PR 在 Source CI 一律降為 `untrusted`。為保留完整的 Source 原生工作流，改採單一主站搭配單向推送至 GitHub。
- **將 `ios.yml` 與 `cli.yml` 一併遷至 TanStack Source CI**：TanStack Source 的 macOS 與 Windows CI fleet 目前未開放。保留 `ios.yml` 與 `cli.yml` 於 GitHub Actions，維持真實 macOS 打包與 Windows 隔離驗證 `Sqlitecore.dll`（ADR-0021）。
- **在 WSL2 ext4 建立 btrfs／XFS 磁碟映像檔支援 `src ws` CoW**：本專案為純 Go 程式庫。ext4 搭配 plain copy 建立 workspace 實測僅 0.32 秒。映像檔的 `sudo` 與 `fstab` 維護成本高於收益，維持 plain copy。
- **把專案目錄留在 `/mnt/e` 跨系統共用**：9P 跨系統 I/O 明顯拖慢 Go 建置與測試。WSL2 改用原生 ext4 獨立 clone。Windows 端舊 clone 僅保留唯讀備用，供本機 DPAPI 測試。
- **啟用遠端代理或工作階段上傳功能**：帳號目前為 Free 方案。個人帳本專案重視隱私邊界（ADR-0018）。專案關閉下列 3 項功能，改為全本機操作：
  - Transcript 上傳
  - 遠端 listener
  - Software Factory

## Consequences

- `.source/workflows/` 負責下列 3 項 Linux 工作流：
  - CI 測試與檢核
  - PR 內文檢查
  - 畫面截圖預覽
- GitHub Actions 執行 macOS 與 Windows 建置。
- TanStack Source 無原生 sub-issue 與 `blocked_by` API。Wayfinder 改以 issue 內文開頭的 `Part of #<map>` 與 `Blocked by: #<n>` 維護相依關係。
- 開發分支需要實機測試 SideStore 時，先推分支至 `github` remote。經使用者確認後再觸發 GitHub Actions `ios.yml -f publish=true`（ADR-0016、ADR-0018）。
