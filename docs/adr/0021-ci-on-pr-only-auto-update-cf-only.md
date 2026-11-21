# CI 只在 PR 上跑，依賴只自動升級 cf

CI 只在 PR 上跑：`main` 只透過 PR 合併，合併後不再跑 1 次。Dependabot 只開 `cf` 和 Go module 的升級 PR，其他依賴由人升級。原因：自動升級帶進的新版本，常要人審查後才裝得起來。（#125、#155、#228、#229、#232）

## Consequences

- CI 下載 golangci-lint 的官方執行檔，不用 `go tool` 從原始碼編譯。
  - 原因：快取只有同一個 PR 讀得到。每個新的 PR 都要重新編譯，約 2 分鐘。
  - 版本從 `tools/go.mod` 讀，所以 CI 和本機是同一版。Dependabot 升級 `tools/go.mod`。
- PR body 的檢查（`pr-body.yml`）和 CI 分開。原因：改 PR body 也會重跑這個檢查。
- `ios.yml` 的 `defaults.run` 必須明寫 `shell: bash`。原因：明寫時，GitHub Actions 才加上 `pipefail`。`mygo build | tee` 失敗時，step 必須失敗（#229）。
- `cf` 的升級常帶進新版的 `workerd`。`pnpm-workspace.yaml` 的 `allowBuilds` 指定版本，所以 `pnpm install` 失敗。審查那個 PR 後，把新版本加進 `allowBuilds`。
- Dependabot 不改 `packageManager`。升級 pnpm 時，在 repo 執行 `pnpm self-update <版本>`。這個指令一起改 `package.json` 和 `pnpm-lock.yaml`。
- MyGO 不自動升級（ADR-0014）。`dependabot.yml` 的 `ignore` 只列 `update-types`，不 ignore 整個套件。
  - 原因：GitHub 的文件說，ignore 整個套件時，安全更新也不開 PR。
  - 列出 `update-types` 時安全更新會不會開 PR：文件沒有寫明，#232 也沒有確認。
  - Dependabot alerts 不受 `ignore` 影響。
