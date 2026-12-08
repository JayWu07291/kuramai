# CI 用 GitHub-hosted runner，依賴只自動升級 Go module

Public Repo 不得掛載本機的 self-hosted runner：外部 fork 或設定變動可能在本機執行任意程式（ADR-0036）。因此 `.github/workflows/ci.yml` 和 `.github/workflows/pr-body.yml` 一律執行在 GitHub-hosted 的 `ubuntu-latest` 上。CI 在 PR 上檢查，並在 `push` 到 `main` 時更新 Go（含 `~/.cache/mygo/natives`）與 golangci-lint 的 cache。Dependabot 只開 Go module 的升級 PR，MyGO 不自動升級（ADR-0014）。原因：自動升級帶進的新版本，常要人審查後才裝得起來。（#125、#155、#228、#229、#232、#411）

## Considered Options

- **維持本機 WSL 的 self-hosted runner**：執行速度快，但不適合 Public Repo。即使 Issue 和 PR 設為僅合作者，本機執行外部程式的風險仍不可接受。
- **PR 的 `ci.yml` 新增 `macos-latest` 編譯 Swift 模組**：`macos-latest` 費率為 Linux 10 倍，且 `beginBackgroundTask` 模組極小幾乎不變動；改動 Swift 模組時手動觸發 `ios.yml` 驗證即可。
- **`cli.yml` 用 `ubuntu-latest` 交叉編譯**：無法在 CI 實測無 module cache 下載入同目錄 `Sqlitecore.dll`。

## Consequences

- `ci.yml` 合併為單一 `check` job（維持 GitHub Ruleset 必檢名稱 `check`），只改文件的 PR 仍執行 Go 版 `doc-sizes` 與 `privacy-guard`；程式碼變動時執行 `go run ./cmd/check`（ADR-0041）。`.github/actions/restore-go` 納入 `~/.cache/mygo/natives`，沿用 PR 只讀、`push` 到 `main` 存檔且 key 綁 `go.sum` 的策略。
- `pr-body.yml` 維持 `closes-issue` job 名稱，改用 Go 執行 `privacy-guard --stdin PR`。
- CI 下載 golangci-lint 的官方執行檔，不用 `go tool` 從原始碼編譯。原因：快取只有同一個 PR 讀得到，每個新的 PR 都要重新編譯約 2 分鐘。版本從 `tools/go.mod` 讀，所以 CI 和本機是同一版。
- 新增獨立的 `.github/workflows/cli.yml`：`cli-v*` tag 發布 GitHub Release `kuramai-windows-amd64.zip`（含 `kuramai.exe`、`Sqlitecore.dll`、`SHA256SUMS.txt`），`workflow_dispatch` 產出試編 Artifact 不發 Release；於 `windows-latest` 以 `-trimpath` 建置、依 pinned MyGO `mygo-plugin.json` 下載並驗證 `Sqlitecore.dll` SHA-256，並在移開 module cache 的解壓目錄執行 DLL 載入冒煙測試。
- `ios.yml` 的 `defaults.run` 必須明寫 `shell: bash`（讓 GitHub Actions 加上 `pipefail`，使 `mygo build | tee` 失敗時 step 必須失敗，#229）。`ios.yml` 只注入非機密的 `main.channel` 與 `main.buildNumber`，解包 `.ipa` 時檢查 `CFBundleURLTypes`（供捷徑記帳）、`NSCameraUsageDescription`、Swift 原生模組與無私有字串（ADR-0014、ADR-0036）。
- 公開 workflow 的執行輸出對所有人可見。Cloudflare account ID、公開 R2 bucket 名稱、R2 公開網址與 R2 憑證都必須放在 GitHub Secrets，不得放進 Repository Variables（ADR-0036）。
- `dependabot.yml` 僅保留 `gomod`（`/` 與 `/tools`），對 MyGO 的 `ignore` 只列 `update-types`，不 ignore 整個套件：
  - 原因：GitHub 的文件說，ignore 整個套件時，安全更新也不開 PR。
  - 列出 `update-types` 時安全更新會不會開 PR：文件沒有寫明，#232 也沒有確認。
  - Dependabot alerts 不受 `ignore` 影響。
