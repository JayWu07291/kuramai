# CI 用 GitHub-hosted runner，依賴只自動升級 cf 和 Go module

Public Repo 不得掛載本機的 self-hosted runner：外部 fork 或設定變動可能在本機執行任意程式（ADR-0036）。因此 `.github/workflows/ci.yml` 和 `.github/workflows/pr-body.yml` 一律執行在 GitHub-hosted 的 `ubuntu-latest` 上。CI 在 PR 上檢查，並在 `push` 到 `main` 時更新 Go 與 golangci-lint 的 cache。Dependabot 只開 `cf` 和 Go module 的升級 PR，其他 npm 依賴和 pnpm 由人升級，MyGO 不自動升級（ADR-0014）。原因：自動升級帶進的新版本，常要人審查後才裝得起來。（#125、#155、#228、#229、#232）

## Considered Options

- **維持本機 WSL 的 self-hosted runner**：執行速度快，但不適合 Public Repo。即使 Issue 和 PR 設為僅合作者，本機執行外部程式的風險仍不可接受。

## Consequences

- `ci.yml` 拆成 `ts` 和 `go` 2 個並行 job，由 `check` job 彙總結果。只改文件的 PR 仍檢查 Agent 指引的大小。
- CI 下載 golangci-lint 的官方執行檔，不用 `go tool` 從原始碼編譯。原因：快取只有同一個 PR 讀得到，每個新的 PR 都要重新編譯約 2 分鐘。版本從 `tools/go.mod` 讀，所以 CI 和本機是同一版。
- `ios.yml` 的 `defaults.run` 必須明寫 `shell: bash`。原因：明寫時，GitHub Actions 才加上 `pipefail`。`mygo build | tee` 失敗時，step 必須失敗（#229）。
- 公開 workflow 的執行輸出對所有人可見。Cloudflare account ID、R2 bucket 名稱、R2 公開網址和 Worker 網址都必須放在 GitHub Secrets，不得放進 Repository Variables（ADR-0036）。
- `pnpm-workspace.yaml` 的 `allowBuilds` 指定版本。`cf` 的升級帶進不在清單中的 `workerd` 時，`pnpm install` 失敗。審查那個 PR 後，把新版本加進 `allowBuilds`。
- Dependabot 不改 `packageManager`。升級 pnpm 時，在 repo 執行 `pnpm self-update <版本>`。這個指令一起改 `package.json` 和 `pnpm-lock.yaml`。
- `dependabot.yml` 對 MyGO 的 `ignore` 只列 `update-types`，不 ignore 整個套件。
  - 原因：GitHub 的文件說，ignore 整個套件時，安全更新也不開 PR。
  - 列出 `update-types` 時安全更新會不會開 PR：文件沒有寫明，#232 也沒有確認。
  - Dependabot alerts 不受 `ignore` 影響。
