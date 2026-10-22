# Ledger 設計方向（DESIGN.md 方案）

這裡有五份給 Ledger 用的 [DESIGN.md](https://github.com/google-labs-code/design.md)，每一份都是一個完整的設計方向，依 Google Labs 的 DESIGN.md 格式寫成：YAML 寫 token（顏色、字級、圓角、間距、組件），內文寫設計理由和 Do's and Don'ts。每份最後都附了一張「對應 Ledger 主題變數」的表，選定之後可以直接換掉 `web/src/styles.css` 的值。

參考來源是 [VoltAgent/awesome-design-md](https://github.com/VoltAgent/awesome-design-md) 收錄的全部 84 份 DESIGN.md。

## 五個方案

| 方案 | 主要模式 | 強調色 | 形狀 | 一句話 | 主要參考 |
|---|---|---|---|---|---|
| [01 夜市金](01-night-market-gold/DESIGN.md) | 深色 | 金黃 `#fcd535`，深色字 | 中等圓角（8～16px） | Ledger 現在的配色進化版：三層表面更分明、黃色更純 | Binance、Spotify、ClickHouse、1win |
| [02 帳本紙](02-ledger-paper/DESIGN.md) | 淺色（暖炭灰深色） | 藍黑墨水 `#1f3a5f` | 小圓角（6～14px） | 一本紙本帳簿：米白紙、細格線、支出朱紅、收入松綠 | Claude、Cursor、Intercom、Oura、Mastercard、Warp |
| [03 深海銀行](03-deep-bank/DESIGN.md) | 深色 | 鈷藍紫 `#5b62f0`，白字 | 膠囊和大圓角（12～28px） | 像數位銀行 App：月結餘大卡片、九個大類各有鮮豔顏色 | Revolut、Mercury、Coinbase、Stripe、Linear |
| [04 薄荷清新](04-fresh-mint/DESIGN.md) | 淺色 | 萊姆綠 `#9fe870`，深綠字 | 全部膠囊和大圓角（16～32px） | 明亮友善的生活 App，記帳沒有壓力 | Wise、NerdWallet、Supabase、Starbucks |
| [05 原生 iOS](05-native-ios/DESIGN.md) | 跟著系統 | 系統藍 `#007aff` | iOS 標準（10～16px） | 加到主畫面後看不出是網頁：分組清單、分段控制項、sheet | Apple、Uber、Spotify、Airbnb |

### 怎麼選

- **想維持現在的感覺、只是更精緻** → 01 夜市金
- **想要最有個性、最有「記帳」感** → 02 帳本紙
- **想要看起來像正式的銀行 App、看花費分布** → 03 深海銀行
- **主要白天用、想讓記帳變輕鬆** → 04 薄荷清新
- **最在意在 iPhone 上的原生感、學習成本最低** → 05 原生 iOS

也可以混搭，例如「01 的深色配色＋05 的分組清單版面」，或「02 的淺色＋01 的深色」當成 #19 的兩套預設主題。

### 對比檢查

每份方案的主要文字、次要文字、金額色和主要按鈕的文字，在主要模式和另一個模式下都檢查過 WCAG 對比，內文都在 4.5:1 以上。唯一的例外是 05 原生 iOS：系統藍上的白字約 4:1，和 iOS 本身一樣，方案內文已註明只用在大字上，或改用較深的藍。

## 從 84 份 DESIGN.md 看到的共通規則

這五份方案都遵守了這些規則，因為它們在幾乎所有參考裡都成立：

1. **只有一個強調色，只給主要動作。** Binance、Wise、Apple、Coinbase、Uber、Oura、Cursor、Claude 都明文寫「不要加第二個品牌色」。對 Ledger 來說，就是 OK 和＋記一筆。
2. **層次靠表面色，不靠陰影。** 大多數系統只有零到一層陰影，深度用「底色 → 卡片 → 更高一層」的亮度差表示（Spotify、Linear、Wise、Oura、Cursor）。
3. **數字用等寬字。** 金融類的 Binance、Coinbase 都規定所有數字用等寬（或專用的數字字型），金額才能對齊。
4. **品牌色不兼任狀態色。** Wise 不把品牌綠當「成功」，Binance 的漲跌紅綠只出現在數字上、不填滿卡片。對應到 Ledger：支出紅、收入綠只用在金額文字。
5. **輔助色只給圖示和資料。** Revolut、Oura、Cursor 都把多彩的輔助色限制在插圖、圖示、圖表裡，不拿來做按鈕。對應到 Ledger：小類顏色只出現在小類圖示和統計圖。

## 84 份參考的分布

| 類型 | 數量（約） | 例子 | 對 Ledger 的參考價值 |
|---|---|---|---|
| 金融、加密貨幣 | 9 | Binance、Coinbase、Revolut、Wise、Mercury、Stripe、NerdWallet、Mastercard、Kraken | **最高**：金額、交易、信任感 |
| 消費型 App | 8 | Spotify、Uber、Airbnb、Starbucks、Pinterest、Nike、Oura、Apple | **高**：手機上的手感和清單 |
| 暖米白編輯風 | 9 | Claude、Cursor、Intercom、Lovable、Mastercard、Oura、PostHog、Replicate、Zapier | 中：帳本紙方案的來源 |
| 深色開發者工具 | 15 以上 | Linear、Raycast、Vercel、Resend、Warp、Supabase、Sentry、VoltAgent | 中：深色層次的做法 |
| 汽車、精品、媒體 | 15 以上 | BMW、Ferrari、Tesla、Bugatti、The Verge、Wired | 低：多是大圖行銷頁 |
| 企業軟體 | 10 以上 | IBM、SAP、Oracle、HP、Slack、Notion | 低：偏桌面、高密度 |

這些 DESIGN.md 大多是分析品牌的**行銷網站**，不是 App 本身；方案裡只借用配色、層次、形狀和規則，沒有照搬大標題和主視覺這類網頁元素。
