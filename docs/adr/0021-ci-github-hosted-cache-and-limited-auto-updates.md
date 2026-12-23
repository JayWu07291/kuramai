# CI 採 GitHub-hosted 與內容尋址快取，Dependabot 忽略 MyGO

所有 CI workflow 依驗證需求分配至對應的 GitHub-hosted runner，並在 `push` 到 `main` 時更新共用快取。`ci.yml` 直接下載官方 `golangci-lint`（依 `tools/go.mod` 驗 SHA-256），`ios.yml` 搭配純 Go 的 `cmd/ioscache` 快取原生工具輸出。Dependabot 只更新 `/` 與 `/tools` 的 Go module，忽略 `github.com/egoist/mygo`。

## Considered Options

- **在 PR 的 `ci.yml` 加入 `macos-latest` 編譯 Swift 模組**：macOS runner 費率為 Linux 的 10 倍，且專案原生 Swift 模組極小，不值得每 PR 執行。
- **在 `ubuntu-latest` 交叉編譯 Windows CLI**：交叉編譯無法在移離 `GOMODCACHE` 的真實 Windows 環境驗證 `Sqlitecore.dll` 載入。
- **每 PR 用 `go tool` 從頭編譯 `golangci-lint`**：每次會多耗約 2 分鐘。
- **不自建 `cmd/ioscache`，只靠 Xcode 預設快取**：`ios.yml` 原本總耗時超過 5 分 13 秒。加入 `cmd/ioscache` 與 `ios-cache.yml` 後，總耗時縮短至約 51 秒（PR `#483`）。
- **讓 Dependabot 自動升級 MyGO**：MyGO 屬主框架且偶有破壞性變動，必須人工實機驗證後升級（ADR-0016）。

## Consequences

- 各 workflow 的 runner 配置為：
  - `ci.yml` 與 `pr-body.yml`：`ubuntu-latest`
  - `cli.yml`：`windows-latest`（於隔離目錄實測載入 `Sqlitecore.dll`）
  - `ios.yml`：macOS runner（啟用 `shell: bash` 開啟 `pipefail`）
- `cmd/ioscache` 以 SHA-256 `manifest.json` 驗證並快取以下 4 支原生工具輸出：
  - `xcodebuild`
  - `swiftc`
  - `actool`
  - `xcrun`
- `ios.yml` 只注入非機密的 `main.channel` 與 `main.buildNumber`。解包 `.ipa` 時必須驗證以下 4 項：
  - `CFBundleURLTypes`
  - `NSCameraUsageDescription`
  - Swift 原生模組存在
  - 無私有字串（ADR-0018）
- `push` 到 `main` 時同步快取 `~/.cache/mygo/natives`。
- Dependabot 以 `update-types` 忽略 MyGO 時，安全更新 PR 是否仍觸發未曾實測（標記為未確認），但 Dependabot alerts 不受影響。
