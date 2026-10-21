# 交接文件：個人記帳系統（Cloudflare D1 + PWA）

> 用途：把「技術選型討論」移到正式開發對話。下一個 Agent 讀完這份文件就能接手開發。
> 日期：2026-10-21。目前狀態：**只有設計，還沒寫任何程式碼，也還沒決定專案資料夾**。

## 1. 使用者需求（原始目標）
- 記帳要分**支出和收入**，並且有分類。
- **iPhone 和 Windows 都能新增和修改**，資料要同步。
- 能做各種數據分析，**可以讓 Claude Code 這類 Agent 做 AI 分析**。
- **定期抓取 Gmail 裡銀行和郵局寄來的每月對帳單**，用腳本擷取必要欄位、**去除敏感資料**，再和記帳紀錄比對。**以對帳單金額為準更新支出**，例如網購第一時間顯示的扣款金額和實際扣款可能不同。

## 2. 硬性限制
- 沒有 Mac，所以不能做原生 iOS App。
- 不使用現成的記帳 App，例如 Moze、CWMoney，也不用自架的 Firefly III、Actual 等。
- 不想在手機上填 Excel 表格，也覺得 iOS 捷徑的輸入介面不夠流暢。
- **完全免費**，不能有試用期限或休眠機制，最好也不用綁信用卡。
- 雲端硬碟用 **OneDrive**，不用 iCloud Drive。
- Excel 不是必要的，使用者原本只是想不到其他能同步的東西。

## 3. 決定的技術方案：Cloudflare D1 + PWA，再借用專業記帳的做法

### 架構
```
iPhone PWA ─┐
電腦 PWA    ├─▶ Cloudflare Access ─▶ Worker（同時提供 PWA 靜態檔和 API）─▶ D1（唯一的主資料）
Apple Pay   ┘                                   ▲
捷徑觸發（選用，開啟 PWA 網址並帶入金額和商店）    │ 同步 API（用 Access 服務憑證）
                                                ▼
                   Windows 工作排程器 + Python：Gmail 擷取 → 去敏 → 對帳 → 每日匯出
                                                ▼
                   OneDrive/記帳/：ledger.sqlite + csv/ +（選用）.beancount
                                                ▼
                   Claude Code + DuckDB 分析本機副本
```

### 為什麼這樣選（之前評估過的結論）
- D1 免費方案：**每個資料庫最多 500MB**（帳號總共 5GB），每天 500 萬列讀取、10 萬列寫入，**不會休眠**，註冊不用信用卡。估計每年約 6MB，可以用幾十年。
  - 注意讀取額度是按**掃描的列數**計算，所以要建索引（日期、帳戶），儀表板讀 `monthly_summary` 彙總表，大量分析一律跑在本機匯出的副本上。
  - 收據照片等檔案不要放 D1，未來改放 R2。
- PWA 放在 Worker 的靜態資源裡，和 API **同一個網域**，避免 Cloudflare Access 跨網域 cookie 的問題。
- 由 Cloudflare Access（50 人以內免費）負責登入，**不用處理微軟或 Azure 的應用程式註冊**，也不會遇到 SPA 憑證 24 小時就過期的問題。
- 資料只存在 D1 一份，**不會有同步衝突**。電腦關機時手機也能照常記帳。

### 借用的專業做法
- **複式記帳的資料模型**（參考 Beancount），但介面上只要選「分類」和「付款方式」。
- **信用卡費要記成轉帳**（資產 → 負債），不能當成支出，否則信用卡和銀行對帳單會重複計算。
- **餘額斷言**：對帳單的期末餘額要和系統計算的餘額一致。
- **原始資料層不修改**：對帳單明細只新增、不修改，修正只寫到交易表，並保留稽核紀錄。
- 本機用 DuckDB 或 SQLite 分析；可以選擇匯出成 Beancount 格式，方便之後換平台，不被綁住。

### 被排除的方案（不要再重新提案）
原生 iOS App（沒有 Mac）、現成或自架的記帳 App、Excel 輸入表單、iOS 捷徑當主要輸入介面、Power Automate（HTTP 觸發要付費）、iCloud、Supabase（7 天沒用會暫停）、Airtable（1000 筆上限）、Oracle Cloud 永久免費主機（要綁卡，也要自己維護）、PWA 直接寫 OneDrive 的 Graph 方案（要註冊 Azure，憑證 24 小時過期）、Google Apps Script 後端（速度慢）、純 Beancount 路線（學習成本高，而且手機看報表要靠電腦開著）。
LINE 機器人是**之後可以加的選項**，可以掛在同一個 Worker 上，用規則解析才能維持免費。

## 4. D1 資料表結構草案
| 資料表 | 主要欄位和規則 |
|---|---|
| `accounts` | 類型：asset / liability / income / expense / equity；`parent_id`、機構、卡號末四碼、幣別、是否封存。分類也是帳戶 |
| `transactions` | `id`（由用戶端產生的 UUID，用來保證重送不重複）、日期、商店、備註、`status`（pending / cleared / reconciled / void）、`source`（mobile / web / statement）、`version`、`created_at` / `updated_at` / `deleted_at` |
| `postings` | `tx_id`、`account_id`、`amount`（**整數，單位為分**）、幣別、外幣原始金額、匯率。**同一筆交易的分錄加總必須等於 0** |
| `raw_statements` / `raw_statement_lines` | 對帳單去敏後的明細：交易日、入帳日、金額、幣別、商店、卡號末四碼；`line_hash` 設為 UNIQUE；**不能修改** |
| `matches` | 交易和明細的對應：比對類型（exact / amount_adjusted / created_from_statement）、信心分數、決定者（auto / user / agent） |
| `balance_assertions` | 帳戶、日期、對帳單餘額、系統計算的餘額、狀態 |
| `audit_log` | 交易 ID、欄位、舊值、新值、原因、操作者、時間 |
| `payee_rules` | 商店名稱規則 → 分類帳戶 |
| `monthly_summary` | 月份 × 帳戶的彙總，作為儀表板的快取 |
| `budgets`（選用） | 月份 × 分類的預算 |

## 5. 流程規格
1. **記帳**：在 PWA 輸入金額、選分類、選付款方式（預設上次用的）→ 先存 IndexedDB → `POST /api/tx` → 寫入一筆交易和兩筆分錄，狀態為 pending。沒網路時先排隊，連線後重送。
2. **修改**：請求帶上 `version` 做樂觀鎖；版本衝突時讓使用者選要保留哪一版；每次修改都寫入 `audit_log`。
3. **對帳**（Windows 每天排程）：
   - 用 Gmail API（`gmail.readonly`）依寄件者和主旨篩選，記錄已處理的 message ID。
   - **在記憶體中**解密 PDF（`pikepdf`），密碼存在 Windows 認證管理員（`keyring`），**原始 PDF 不寫入硬碟**。
   - 用各銀行的解析器（`pdfplumber`）擷取明細，去敏時拿掉完整帳號、身分證字號、地址和餘額，期末餘額只用於斷言。
   - 比對規則：完全相符是「金額相同且日期在 ±5 天內」；金額修正是「商店和日期接近、金額差在 ±10% 內」，舊值留在稽核紀錄；只有對帳單有的就新增一筆待分類；只有帳本有的標成未入帳；判斷不出來的放進 PWA 的「待確認」頁。商店名稱用 `rapidfuzz` 模糊比對。
   - 自動辨識「信用卡費」明細並轉成轉帳；退款記成負數；分期付款另外處理。
   - 執行餘額斷言，跳出 Windows 通知（例如修正 N 筆、新增 N 筆、待確認 N 筆）。
4. **匯出和分析**：每天把 D1 匯出成 `OneDrive/記帳/ledger.sqlite` 和 `csv/`；`analysis/CLAUDE.md` 要寫清楚資料表結構和常用 SQL，讓 Agent 讀得懂。

## 6. 建議的專案結構
```
ledger/
├─ worker/   src/index.ts、migrations/0001_init.sql、public/（PWA：index.html、app.js、sw.js、manifest）、wrangler.toml
├─ pipeline/ gmail_fetch.py、parsers/<bank>.py、redact.py、reconcile.py、export.py
└─ analysis/ CLAUDE.md、queries/*.sql
```

## 7. 開發階段
1. **D1 資料表結構、Worker API、PWA 記帳畫面**：PWA 要有大顆數字鍵盤、分類圖示格、最近紀錄、可離線，加到主畫面就能用。
2. **PWA 報表頁、每日匯出、analysis/CLAUDE.md**。
3. **Gmail 擷取和對帳引擎**：一家一家銀行加進來。

## 8. 開始前要問使用者的事
- **正式專案要放在哪個資料夾？** 現在的 session 在 app 建立的臨時資料夾。使用者最近用過的資料夾在 `E:\OneDrive\文件\大學\...` 底下，但**不要猜**，請直接問，或用 `request_directory` 讓使用者選。程式碼不建議放在 OneDrive 同步資料夾裡（`node_modules` 會一直被同步）。
- 常用的**支出和收入分類**，以及**付款帳戶**（例如郵局、哪幾張信用卡、現金）。
- 有哪些對帳單來源：寄件者和主旨格式（遮掉個資）、是 PDF 附件還是信件內文、PDF 有沒有密碼。
- 是否要在 GitHub 建立私有 repo（使用者的電腦已經登入 `gh`）。
- Cloudflare 帳號還沒建立；Gmail API 的 Google Cloud 專案也還沒建立。

## 9. 安全與隱私規則
- Agent **不能代替使用者輸入**銀行密碼、PDF 密碼或 API 憑證；這些由使用者自己設定（存在 keyring 或 `wrangler secret`）。
- 交給 Claude 分析的只有去敏後的資料。不要把憑證或個資寫進 repo 或交接文件。

## 10. 環境備註
- 作業系統：Windows 11；可以用 PowerShell 和 Git Bash。Python 預設使用 conda 環境 `dl`，建議為本專案另外建一個環境。
- 本機已安裝 agent-reach skill（GitHub 搜尋、網頁讀取），需要查資料時可以用。
- 之前在 GitHub 調查過的參考專案：`mayswind/ezbookkeeping`（有 MCP 和 Agent Skill 的設計可以參考）、`beancount/beancount` + `beancount/fava`、`vanto/beanquery-mcp`、`deb-sig/double-entry-generator`（對帳單匯入規則的設計可以參考）、`TedLin1993/all-set-tw`（台灣銀行和電子發票的整合可以參考）。

## 11. 建議使用的 Skills
- `domain-modeling`：先建立 GLOSSARY.md（帳戶、分錄、對帳、斷言等術語）和 ADR，記錄第 3 節的決策。
- `codebase-design`：設計 Worker API 和對帳引擎的模組邊界。
- `prototype`：第 1 階段先做 PWA 輸入介面的可點擊原型，讓使用者在 iPhone 上試用。
- `tdd`：對帳引擎、去敏、分錄平衡檢查都很適合先寫測試再實作。
- `wizard`：帶使用者設定 Cloudflare 帳號、Access、Gmail API OAuth、keyring 密碼等只有本人能做的步驟。
- `run`：啟動並驗證 PWA 或 Worker（`wrangler dev`）。
- `agent-reach`：需要查 Cloudflare、Gmail API 或銀行對帳單格式等資料時使用。
- `code-review` / `security-review`：每個階段完成後檢查，特別是去敏和權限的部分。
