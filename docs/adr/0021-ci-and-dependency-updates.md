# CI 和依賴升級的設定

CI 只在 PR 上跑。依賴只升級釘住版本的工具，其他依賴由人升級。原因：`main` 只透過 PR 合併；自動升級帶進的新版本，常要人審查後才裝得起來。（#125、#155、#228、#229、#232）

## CI（`.github/workflows/ci.yml`）

- CI 只在 PR 上跑。合併後，CI 不在 `main` 上再跑 1 次。
- 同一個 PR 推了新的 commit 時，CI 取消還在跑的舊 run。
- ruleset 要求 `check`，所以 job 每次都跑。
  - 改動全是文件時，job 跳過 `pnpm check`，並回報成功。
  - 規則只列出可以跳過的檔案。新增的程式碼不用加進路徑清單（#155）。
- `pnpm/action-setup` 不寫 version。它讀 `package.json` 的 `packageManager`。
- Go 的版本讀 `go.mod`。快取依 `go.sum`，只放 `go vet`、`go test`、`go build` 的編譯結果。同一個 PR 再推時，CI 讀得到快取。
- CI 下載 golangci-lint 的官方執行檔，不用 `go tool` 從原始碼編譯。
  - 原因：快取只有同一個 PR 讀得到。每個新的 PR 都要重新編譯，約 2 分鐘。
  - 版本從 `tools/go.mod` 讀。CI 和本機的 `go tool` 是同一版。

## PR body 的檢查（`.github/workflows/pr-body.yml`）

- 這個檢查和跑測試的 CI 分開。
- 原因：改 PR body 也會重跑這個檢查。

## iOS 的建置（`.github/workflows/ios.yml`）

- `defaults.run` 必須明寫 `shell: bash`。
  - 原因：明寫時，GitHub Actions 才加上 `pipefail`（#229）。
  - `mygo build | tee` 失敗時，step 必須失敗。
- 「正式」和「測試」的差別全在「決定『正式』或『測試』」這個 step（#231 N 節的表）。之後的 step 只讀這個 step 寫的環境變數。
- 每個 build 的 `.ipa` 用自己的檔名。所以 SideStore 和快取不會拿到舊檔。
- SideStore source 的每個 APP 只留最新的 1 個版本。

## 依賴升級（`.github/dependabot.yml`）

- npm 只升級 `cf`。`cf` 釘確切版本（#125）。其他 npm 依賴不開升級 PR。
- `cf` 的升級常帶進新版的 `workerd`。
  - `pnpm-workspace.yaml` 的 `allowBuilds` 指定 build script 的版本。新的版本不在清單裡時，`pnpm install` 失敗。
  - 審查那個 PR 後，把新版本加進 `allowBuilds`。
- Dependabot 不改 `packageManager`，所以 pnpm 不自動升級。
  - 升級時，在 repo 執行 `pnpm self-update <版本>`。
  - 這個指令一起改 `package.json` 的 `packageManager` 和 `pnpm-lock.yaml`。
- Go 的升級有 2 個目錄：根目錄（規則套件和 APP），和 `tools/`（golangci-lint 的版本，#155）。
- golangci-lint 的版本只寫在 `tools/go.mod` 的 `tool` 指令。Dependabot 升級它。
  - `.golangci.yml` 的 `version: "2"` 是設定檔格式的版本，不是工具的版本。
  - 規則組用預設的 `standard`：errcheck、govet、ineffassign、staticcheck、unused。
- MyGO 不自動升級（#228 決定 3）。升級時另開 issue，確認本機 patch 和假簽章的建置。
  - `ignore` 只列 `update-types`，不 ignore 整個套件。
  - 原因：GitHub 的文件說，ignore 整個套件時，版本更新和安全更新都不開 PR。
  - 列出 `update-types` 時，安全更新會不會照常開 PR：文件沒有寫明。#232 也沒有確認。
  - Dependabot alerts 不受 `ignore` 影響。安全通報照常出現。

## TypeScript 的設定

- 根目錄的 `tsconfig.json` 只給 shadcn CLI 解析 `@/` 別名。型別檢查用 `tsc -p worker` 和 `tsc -p web`。
- `scripts/tsconfig.json` 管 Node 直接執行的 TS（`scripts/`、`.claude/hooks/`）。
  - Node 只去掉型別，不編譯。
  - 所以 import 必須寫 `.ts` 副檔名。
  - 程式碼不得用要編譯的語法，例如 enum（`erasableSyntaxOnly` 擋下的全部語法）。
