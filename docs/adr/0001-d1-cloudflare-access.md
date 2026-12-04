# D1 為唯一主資料，登入交給 Cloudflare Access

系統必須完全免費，不能休眠。iPhone 和 Windows 都要能新增和修改交易。因此決定用 Cloudflare D1 當唯一的主資料。Worker 的網址用 `workers.dev`。登入由 Cloudflare Access 搭配 Google 帳號處理。資料只有 D1 一份。本機的 `E:\KuramaiData\` 只放分析用的匯出副本。

## Considered Options

- Supabase：7 天沒用時，專案會暫停。
- Airtable：免費方案有 1000 筆的上限。
- 直接透過 Graph 寫入 OneDrive：要註冊 Azure 應用程式。
- Oracle Cloud 永久免費主機：要綁信用卡，也要自己維護主機。
- Google Apps Script 後端：回應太慢。
- 純 Beancount：學習成本高。手機看報表時，電腦必須開著。

## Consequences

- D1 的讀取額度依掃描的列數計算。所以畫面讀 `monthly_summary` 彙總表，大量分析一律在本機的匯出副本上執行。
- D1 免費方案的 Time Travel 只保留 7 天。超過 7 天時，只能用每週加密備份到 OneDrive 的那一份。
- Worker 用 Hono，直接寫 SQL，不用 ORM。D1 和本機 DuckDB 分析用同一套資料表結構和 SQL。
- 計算在哪裡執行、Worker 做什麼，由 ADR-0008 決定。
