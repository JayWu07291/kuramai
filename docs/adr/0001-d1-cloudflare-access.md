---
status: superseded by ADR-0037, ADR-0039, ADR-0040
---

> 本決定已由 ADR-0037、ADR-0039 與 ADR-0040 取代；保留條款已搬遷至 ADR-0037（免費、不休眠、三端可讀寫）與 ADR-0039（私有備份不得共用公開 R2 bucket、CLI 手動匯出至 Cloudflare 以外）。

# D1 為唯一主資料，登入交給 Cloudflare Access

系統必須完全免費，不得休眠。iPhone、Windows 和 CLI `kuramai` 都必須能新增和修改交易。因此決定用 Cloudflare D1 當唯一的主資料。Worker 的網址用 `workers.dev`。登入由 Cloudflare Access 搭配 OAuth 帳號處理。資料只有 D1 1 份。本機只放 CLI 匯出的備份和分析用的副本。

## Considered Options

- Supabase：7 天沒用時，專案會暫停。
- Airtable：免費方案有 1000 筆的上限。
- 直接透過 Graph 寫入 OneDrive：要註冊 Azure 應用程式。
- Oracle Cloud 永久免費主機：要綁信用卡，也要自己維護主機。
- Google Apps Script 後端：回應太慢。
- 純 Beancount：學習成本高。手機看報表時，電腦必須開著。

## Consequences

- D1 的讀取額度依掃描的列數計算。所以畫面讀 `monthly_summary` 彙總表，大量分析一律在本機的匯出副本上執行。
- D1 免費方案的 Time Travel 只保留 7 天。更早的資料靠每日備份。Worker 用 Cron Trigger 每天把完整匯出的 JSON 寫到 1 個私有 R2 bucket。R2 保留最近 30 份。備份不加密，因為它和 D1 在同一個 Cloudflare 帳號裡，加密不會多擋住任何人。備份不得使用 iOS 發布用的公開 R2 bucket。使用者另外用 CLI 手動匯出，複製到 Cloudflare 以外的地方。還原只可以還原到空的 D1，經過 Worker。（#343、#353）
- Repo 公開後，實際的 Worker 網址、Access team domain 和 D1 ID 放在 git 不追蹤的 `api/.environments.local.json`，不寫進公開程式庫（ADR-0036）。`api/src/access.ts` 在 Worker 內自行驗證 Access JWT 簽章、issuer、audience 與允許清單。接受的代價：`workers.dev` 網址外流時，仍可能消耗 Workers Free 方案的請求額度。
- Worker 用 Hono，直接寫 SQL，不用 ORM。D1 和本機 DuckDB 分析用同一套資料表結構和 SQL。
- 計算在哪裡執行、Worker 做什麼，由 ADR-0008 決定。
