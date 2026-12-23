# iPhone 採上游 MyGO 原生 APP 與 SideStore 側載

iPhone 端使用 MyGO 原生 APP，直接跟隨上游 `github.com/egoist/mygo` 正式 release，不維護個人 fork 亦不保留本機 patch。Windows 端採 Go CLI（ADR-0020）。簽章安裝採免費 Apple ID 搭配 SideStore 側載與每週捷徑自動續簽。

## Considered Options

- **手機 PWA（React＋Tailwind）**：專案必須維護 Go 與 TypeScript 兩份業務規則，且受限於 iOS Safari 狀態列與離線行為。
- **MyGO WASM 網頁版**：實機測試出現注音輸入異常與畫面延遲留白。
- **使用第三方 fork 或維護 `app/mygo-fixes.patch`**：第三方 fork 無穩定 release。MyGO `v1.0.0-beta.13` 實機驗證 3 項舊 patch（含計算機重疊觸控）均無留存必要，已全數移除（PR `#484`）。
- **付費 Apple Developer Program（99 USD／年）**：此方案違反本專案完全免費原則。

## Consequences

- 免費 Apple ID 同時最多安裝 3 個側載 APP，且 7 天未續簽會打不開。
- 設定檔保留 `urlSchemes`（預設 `kuramai-test`，正式 tag 由 `ios.yml` 改為 `kuramai`）供 iOS「捷徑」開頁帶入欄位。
- `app/ios/icons.go` 的 `categoryIcons` 刻意沿用最早的 Lucide 鍵名（如 `"train-front"` 與 `"egg-fried"`）。即使多次更換底層圖示庫，系統仍沿用既有帳本資料。
- `go.mod` 釘選上游 MyGO 版本，只收經 `TestGoModAndMyGOPinning` 核准的暫時 `replace`。
