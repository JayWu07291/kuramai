# iPhone 和 Windows 都用 MyGO 原生 APP，iPhone 用 SideStore 側載

iPhone 和 Windows 都用 MyGO 原生 APP。APP 依賴上游 `egoist/mygo` 的 release，不用 fork。MyGO 不自動升級。iPhone 用免費 Apple ID 加 SideStore 側載，不付費。（#131、#228、#229、#232）

理由：

- 規則套件是 Go（ADR-0037）。原生 APP 直接 import 它，規則只有 1 份。
- iPhone 原生 APP 的輸入、捲動和登入，在上游後端上實測通過（#230）。
- 上游有正式 release。fork 已經刪除自己的手機後端，和上游相同（#227）。
- 沒有 Mac 也能建置：GitHub Actions 的 macOS runner 用假簽章建置 `.ipa`，SideStore 安裝時重新簽章（#229）。

## Considered Options

- **手機用網頁 APP**：規則要在 Go 和 TS 各寫 1 份。
- **手機用 WASM 版**：#131 不採用，改用 iPhone 原生 APP（#133 的實測）。
- **依賴 `daodao97/mygo` fork**：fork 沒有 release 和 tag，方向由 fork 作者自己的 APP 決定。kuramai 只用到 fork 的 `sharedstore`，可以自己寫。
- **付費 Apple Developer Program（每年 99 USD）**：使用者不付費。#142 確認續簽後，#144 選了免費 Apple ID 加 SideStore。

## Consequences

- `go.mod` 直接 `require` 上游的 release tag，不提交 `replace`。CLI 用 `tool` 釘住同一版。Dependabot 不升級 MyGO 的版本。升級時另開 issue。
- 上游的不足先在專案的程式碼中繞過。2026-12-17 專案於 MyGO `v1.0.0-beta.13` 檢查本機 patch。實機驗證確認移除後不影響手感。專案移除 `app/mygo-fixes.patch`。建置直接使用上游 release。
- 畫面的外觀照 Design System「Kuramai iPhone」：自己的主題和自己做的元件。每個元件必須 MyGO 做得出來；不確定時，實作前用 `ui.Tester.Image()` 確認（#346、#355）。
- 「正式」和「測試」是 2 個 APP，bundle ID 固定。SideStore 在 bundle ID 後面加上 `.` 和 team ID，所以程式不得寫死 bundle ID。
- 免費 Apple ID 同時只能裝 3 個 APP：SideStore、「正式」、「測試」。iPhone 不再側載其他 APP。
- APP 名稱的 Info.plist 值必須是 ASCII：SideStore 拿它當 App ID 的名稱。中文名稱用 `zh-Hant.lproj` 在地化。
- 新版經 R2 上的 SideStore source 發布。使用者在 SideStore 按「更新」。
- Repo 公開後，`.github/workflows/ios.yml` 不得硬編碼任何私有 R2 設定、公開 R2 bucket 名稱、R2 公開網址和 Cloudflare account ID；上傳 SideStore source 使用的公開 R2 設定由 GitHub Secrets 注入（ADR-0036）。`ios.yml` 只以 `-ldflags` 注入非機密的 `main.channel`（`prod`／`test`）與 `main.buildNumber`，絕不內嵌私有同步設定（ADR-0040）；保留 `urlSchemes`（`kuramai`／`kuramai-test`）僅供 iOS「用捷徑記一筆」使用，並於解包 `.ipa` 時驗證 `NSCameraUsageDescription`、`CFBundleURLTypes`、Swift 原生模組與無私有字串（ADR-0021）。
