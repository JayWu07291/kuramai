# D1 為唯一主資料，PWA 與 API 由同一個 Worker 提供，登入交給 Cloudflare Access

> **部分被 [ADR-0008](0008-calculation-in-app-ledger-version.md) 取代**：「PWA 與 API 由同一個 Worker 提供」改成計算移到 APP、Worker 只當 API。D1 為唯一主資料、登入交給 Cloudflare Access、`monthly_summary`、Hono 直接寫 SQL 不變。

使用者沒有 Mac，所以不能做原生 iOS App；系統必須完全免費、不能休眠，iPhone 和 Windows 都要能新增和修改交易。因此決定以 Cloudflare D1 作為唯一的主資料，由同一個 Worker 同時提供 PWA 靜態檔和 API（同一個網域，避開 Access 跨網域 cookie 的問題），網址使用 `workers.dev`，登入由 Cloudflare Access 搭配 Google 帳號處理。資料只有 D1 一份，所以不會有同步衝突；本機的 `E:\KuramaiData\` 只放分析用的匯出副本。

## Considered Options

- 原生 iOS App：沒有 Mac，無法建置。
- Supabase：7 天沒用就會暫停專案。
- Airtable：免費方案有 1000 筆上限。
- PWA 直接透過 Graph 寫入 OneDrive：要註冊 Azure 應用程式，SPA 的憑證 24 小時就會過期。
- Oracle Cloud 永久免費主機：要綁信用卡，也要自己維護主機。
- Google Apps Script 後端：回應太慢。
- 純 Beancount：學習成本高，而且手機看報表時電腦必須開著。
- 用 MyGO（Go）的網頁版做前端：canvas 渲染在 iOS 上打中文有風險，WASM 也太大。

## Consequences

- D1 的讀取額度是依掃描的列數計算，所以儀表板要讀 `monthly_summary` 彙總表，大量分析一律跑在本機的匯出副本上。
- D1 免費方案的 Time Travel 只保留 7 天，超過 7 天就只能靠每週加密備份到 OneDrive 的那一份。
- Worker 使用 Hono 並直接寫 SQL，不用 ORM，讓 D1 和本機 DuckDB 分析共用同一套資料表結構和 SQL。
