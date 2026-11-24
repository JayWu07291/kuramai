# 舊程式和新程式的比對：移植時漏列的功能（#281）

調查日期：2026-11-22。比對的版本：`main` 的 `ee12ff3`。

## 結論

**找到 28 個漏列的項目。使用者在 2026-11-22 決定全部都做（見「使用者的決定」）。** 初稿列了 43 個（L1–L43）。複查時移出 16 個，改寫 9 個，新增 L44。L2 沒有人明文決定過，但後來的文件寫餘額是加總，所以由使用者決定（見「為什麼漏掉」）。L17 也由使用者決定，因為後來的決定互相不一致。

6 個會讓功能不能用，或讓存的內容、數字出錯：L1、L2、L5、L34、L35、L36。其他是畫面的內容和操作。

#231 另外改了常用品項的排列（C1）和「上次使用的付款帳戶和付款方式」（C2）。它們不是漏列。寫 #231 時沒有讀到舊的規則，也沒有問使用者。使用者決定照舊的做法。

#123 和 #231 的 A 節寫「基線是 PWA 第 1 階段的全部功能」。移出的 16 項中，10 項沒有明文的決定。使用者同意全部 16 項。

#235 發現的 2 個漏列不再重複：交易的標籤已移植，子類別的使用次數在 #280。

## 使用者的決定

2026-11-22，使用者決定下面的項目。「漏列的項目」和端點、資料表、畫面的表保留決定前的內容。

| # | 決定 | 寫在 |
|---|---|---|
| L2、L3 | 帳戶頁外幣帳戶的台幣成本照 ADR-0007，並顯示換匯成本。 | 新開的 #285（排在 #238 之前）、#231 的故事 70 和 L 節、#203 的故事 80 |
| L17 | 首頁和分類頁的圖示用子類別自己的顏色，記帳頁用中性色。修改 `DESIGN.md`。 | 新開的 #286（排在 #242 之前）、#231 的 L 節 |
| C1 | 常用品項依 90 天的使用次數排列。次數相同時，最近用過的在前。 | #237、#231 的術語、故事 47、J、K 節和 Testing Decisions |
| C2 | 上次使用的付款帳戶和付款方式，支出和收入各 1 組。 | #237、#231 的故事 40、J、K 節和 Testing Decisions |
| L13、L14、L35 | 做。 | #236 |
| L11、L12、L36、L42、L44 | 做。 | #237 |
| L1、L5、L9、L10、L15、L34 | 做。 | #238 |
| L20 | 做。 | #239 |
| L39 | 做。 | #240 |
| L14、L22、L23、L25、L37 | 做。 | #241 |
| L7、L8、L25、L26、L40 | 做。 | #242 |
| L6 | 做。 | #280 |
| 移出的 16 項 | 同意全部移出。 | — |

寫進 issue 時，Agent 另外決定下面 9 點。使用者可以推翻：

- #237、#280：畫面快取的 key 不含起算日。含起算日時，隔天離線就讀不到快取。#231 的 H 節寫明這個例外。
- #237：品項使用紀錄加上「上次那筆交易的建立時間」。次數相同時用它排列。「更多」清單的排列也相同。
- #237：全域上次使用的帳戶也封存時，改用第 1 個未封存的付款帳戶。這是舊 Worker 的做法。
- #239：登入沒有過期時，打開 APP 仍是當月。#140 沒有寫何時還原月份。
- #241：期初餘額和開帳日用 `GET /transactions-by-id` 讀，並快取讀到的值。Worker 不改。
- #241：差額的台幣金額用 `Ledger.Assemble` 試算。所以 #241 排在 #238 和 #285 之後。
- #280：打開記帳頁後讀到新的次數時，不重選子類別。
- #285：沒有換匯成本而原幣餘額不是 0 時，顯示分錄的加總。這是舊 PWA 的做法。
- #285：快取算出的換匯成本。離線而且沒有算過時，顯示「—」。

## 範圍和方法

- 舊程式：`worker/src`、`worker/migrations`、`web/src`。新程式：`api/`、`rules/`、`syncer/`、`screen/`、`app/ios/`、`auth/`。
- 決策的來源：ADR；#113 以後的全部 issue 的內文和留言；#169 以後的 PR 的內文和留言（Dependabot 的 4 個只讀標題）；規格和架構審查的 session 紀錄。#112 以前只讀和舊行為有關的 issue。
- 端點數和欄位數用程式列出：端點 21 個（`worker/src/index.ts`），套用全部 migration 後有資料表 10 張、欄位 62 個。
- 調查方法：讀原始碼；在本機的瀏覽器操作舊 PWA；用臨時的 Go 測試（`ui.NewTester`）操作新 APP；在本機 D1 執行 `EXPLAIN QUERY PLAN`。臨時的測試和資料已刪除。APP 沒有在 iPhone 上執行。
- Windows APP 不在清單中。PWA 的功能在 Windows 上屬於 #123 的第 2 項。
- `web/src/dev-check.ts` 是開發用的檢查，不是功能，不在清單中。

標記的意思：

- **已移植**：新程式已經有這個規則或 API。畫面另外標在 PWA 的表。
- **在 #N**：開著的 issue 寫到這個功能。
- **不移植**：有 issue 或 ADR 決定不做，或複查後不是漏列。理由寫在「複查後不是漏列的項目」。
- **漏列**：新程式沒有，或做法不同。開著的 issue 沒有寫到，也沒有 issue 或 ADR 決定不做。
- **未確認**：證據不足。確認方法寫在最後一節。

1 列只有一部分是漏列時，標記寫主要的部分，再寫漏列的編號。

純粹的視覺（字級、間距、粗體、圓角）不逐項列。它們的來源是 `DESIGN.md` 和 #128 的打磨期。

## 漏列的項目

「建議」是給使用者的選擇，不是決定。

- 「併入 #N」：在那張 issue 的內容加上這一點。

### 功能不能用，或數字和規則不同（記帳頁的 L35、L36 也是）

| # | 漏列的項目 | 證據 | 建議 |
|---|---|---|---|
| L1 | **電子支付付外幣時，輸入實際台幣金額的框。** 沒有這個框時，這種交易存不了。 | 舊：`web/src/entry-draft.ts:438` 顯示原幣和台幣 2 個框，`:558` 送出 `homeAmount`。新：規則套件要求它（`rules/entry.go:312`），畫面沒有欄位（`screen/entry.go:262`）。#238 和 #231 的 L 節只寫「兌換的 2 個金額」。臨時測試：不帶 `HomeAmount` 時組裝回 `INVALID_HOME_AMOUNT`。 瀏覽器：舊 PWA 選電子支付和 JPY 時有 2 個金額框。 | 併入 #238 |
| L2 | **帳戶頁外幣帳戶的台幣成本不符合 ADR-0007。** ADR-0007 寫「原幣餘額 × 這個幣別的換匯成本」。ADR-0011 沒有取代這一條。 | 舊：`worker/src/payment-accounts.ts:82`。新：`api/src/settings.ts:31` 加總月彙總，`screen/accounts.go:38` 直接顯示。臨時測試：14,500 TWD 換 50,000 JPY 到現金，8,100 TWD 換 30,000 JPY 到玉山。新程式是 14,500 和 8,100。照 ADR-0007 是 14,125 和 8,475。舊測試 `worker/test/foreign-cash.test.ts:555` 預期 14,125 和 8,475。瀏覽器中的舊 PWA 也顯示這 2 個數字。臨時測試：再從現金付完 50,000 JPY 後，加總是原幣 0、台幣 375。 | **由使用者決定**，推薦照 ADR-0007。支持加總：ADR-0009 寫「帳戶餘額是全部分錄的加總」；#198 決定 3、#205、ADR-0010 寫餘額是月彙總的加總；#203 的故事 80 寫帳戶餘額只有 Worker 1 個來源；#231 的故事 69、70 和 #233 只寫餘額和原幣餘額。它們都比 ADR-0007 晚。支持 ADR-0007：這一條沒有標成被取代，後來的文件都沒有寫要取代它；照加總時，原幣花完的帳戶仍有台幣，這是 ADR-0006 要避免的情況。選 ADR-0007 時，帳戶頁的台幣成本由 APP 用 `rules/ledger.go:179` 的 `FxCost` 算，#203 的故事 80 要寫明這個例外。#238 的驗收寫「帳戶頁的原幣餘額和台幣金額正確」，所以要在 #238 之前決定。開新 issue，和 L3 一起 |
| L3 | **帳戶頁顯示換匯成本。** | 舊：`web/src/pages/AccountsPage.tsx:40`、`web/src/accounts.ts:15`（#1 的故事 37、#44）。新：`screen/accounts.go:14` 沒有這個欄位。#231 的 L 節和 #241 只寫原幣餘額。 瀏覽器：舊 PWA 顯示「換匯成本 0.2825」。 | 開新 issue，和 L2 一起 |
| L5 | **匯率請求的逾時（3 秒）和失敗後的等待（10 分鐘）。** #39 要求匯率服務沒有回應時，不拖慢讀取。 | 舊：`worker/src/fx-rate.ts:5`、`:7`。新：還沒有匯率來源。#231 的 G 節、#238、`docs/agents/testing.md` 的 Rate source 都沒有寫逾時。`syncer/send.go:40` 的 60 秒是整次送出的上限。PR #190 寫逾時和退避都不適用，理由是 Worker 不再抓匯率。它沒有談 APP。 | 併入 #238，只保留「每個匯率請求有自己的逾時」。舊的理由（讀取不被拖慢）已過時：讀取不再補算（ADR-0008），儲存在背景送出（ADR-0027）。10 分鐘的等待不做：補算只在打開和恢復連線時執行（#231 的 F 節），不會每次讀取都重試。逾時仍要有：沒有它時，1 個沒有回應的請求會用完整次送出的 60 秒，可省略的匯率就不能成為待補算 |
| L34 | **同幣別外幣帳戶之間的轉帳。** 例：日圓活存領成現金（JPY）。現在的記帳頁選不到外幣帳戶。 | 舊：`web/src/entry-draft.ts:290`（#44）。新：規則已移植（`rules/entry_rule.go:156`），`screen/entry.go:187` 只列台幣帳戶。#238 只寫外幣的支出、收入和兌換。 瀏覽器：舊 PWA 的轉帳列出 2 個日圓帳戶。 | 併入 #238 |

### 記帳頁

| # | 漏列的項目 | 證據 | 建議 |
|---|---|---|---|
| L6 | 打開記帳頁和切換支出、收入時，預設選最常用的子類別（#72）。 | 舊：`web/src/entry-draft.ts:70`、`:109`、`:201`。新：`screen/entry.go:37` 和 `:74` 只選第一個主類別，子類別是空的。PR #179 的對照表寫「預設子類別」要移植到 #161，#161 沒有寫。 臨時測試：打開記帳頁時，主類別是飲食，子類別是空的。 | 併入 #280 |
| L7 | 在記帳頁直接新增子類別，新增後自動選它。 | 舊：`web/src/pages/EntryPage.tsx:635`、`:815`、`:513`（#1 的故事 63、#30）。新：沒有。#242 只寫分類頁。 | 併入 #242 |
| L8 | 在記帳頁直接新增標籤，新增後自動貼上。 | 舊：`web/src/pages/EntryPage.tsx:266`、`web/src/entry-draft.ts:246`（#1 的故事 18）。新：`app/ios/entry.go:74` 只能選。#242 寫新增標籤，沒有寫在記帳頁。 | 併入 #242：它已經寫管理的位置由它決定，只要加上「記帳頁也可以新增」。離線時停用（#231 的 D 節） |
| L9 | 儲存前顯示外幣換算的台幣金額：「≈ NT$…・估算」和「≈ NT$…・換匯成本」。 | 舊：`web/src/entry-draft.ts:446`、`web/src/fx.ts:7`、`:16`（#1 的故事 23、32）。新：沒有。規則套件有 `rules/ledger.go:179` 的 `FxCost` 可以用。#238 沒有寫。 瀏覽器：舊 PWA 顯示「≈ NT$208・估算」。 | 併入 #238。舊的 2 種文字要照 ADR-0011 改：1 筆付款可以一部分是未補足；外幣收入用市場匯率，不是估算。離線時顯示「上線後計算」（#140） |
| L10 | 兌換時顯示 2 個金額相除的「1 JPY = 0.29 TWD」。修改兌換時，另外顯示這筆的匯兌損益。 | 舊：`web/src/entry-draft.ts:454`、`web/src/fx.ts:24`、`:27`（#1 的故事 31、#77）。新：沒有。#238 只寫 2 個金額。 瀏覽器：舊 PWA 顯示「1 JPY = 0.2 TWD」。 | 併入 #238 |
| L11 | 常用品項不列出和子類別同名的品項。品項不填時存成子類別名，所以沒有這個規則時，「午餐」會出現在午餐的常用品項。 | 舊：`worker/src/suggestions.ts:68` 的 `t.item <> ?2`。新：還沒有。#237 和 #231 的 J、K 節沒有寫。 舊測試 `worker/test/suggestions.test.ts:70`。 | 併入 #237，只限常用品項。「更多」照 #231 的故事 50 列出全部，包含同名的品項 |
| L12 | 常用品項列的第一個晶片是子類別名，點它清除品項。 | 舊：`web/src/pages/EntryPage.tsx:697`。新：還沒有。#237 沒有寫。 | 併入 #237 |
| L13 | 修改交易時，品項等於子類別名就當成沒填。所以改子類別時，品項會跟著換成新的子類別名。 | 舊：`web/src/entry-draft.ts:137`。新：還沒有。#236 寫用 `Decode` 帶入，`Decode` 回傳補過預設值的品項（ADR-0013）。 舊測試 `web/src/entry-draft.test.ts:430`。 | 併入 #236。只改修改表單的行為。存檔時照舊補成子類別名（#199 決定 4），子類別改名後舊交易的品項不變（#203 的故事 47） |
| L14 | 刪除交易和現金盤點前，先確認 1 次。 | 舊：`web/src/components/delete-dialog.tsx:11`（#1 的故事 52）。新：還沒有。#236 和 #241 沒有寫確認。 瀏覽器：舊 PWA 先問「刪除這筆交易？」。 | 併入 #236、#241 |
| L15 | 選幣別時顯示中文名稱，例如「JPY 日圓」。 | 舊：`worker/src/currency.ts:3`、`web/src/pages/EntryPage.tsx:216`。新：`rules/style.go:9` 只有代碼。#238 沒有寫。 | 併入 #238 |
| L35 | 切換支出、收入、轉帳時，清除品項。不清除時，收入會存成支出的品項。 | 舊：`web/src/entry-draft.ts:202`。新：`screen/entry.go:84` 保留品項。 舊測試 `web/src/entry-draft.test.ts:480`。臨時測試：先打「拉麵」再切到收入，收入存成「拉麵」；切到轉帳也是。舊 PWA 的轉帳沒有品項框，新 APP 有。 | 併入 #236 |
| L36 | 改品項、改子類別、選外幣時，丟掉帶入的上次金額。不丟掉時，會存成別的品項的金額。 | 舊：`web/src/entry-draft.ts:166`、`:223`、`:226`、`:228`。新：還沒有。#237 只寫帶入。 | 併入 #237。改品項、改子類別時丟掉。選外幣時丟掉的規則要改：上次的金額現在有自己的幣別（C3），幣別和它不同時才丟掉 |
| L42 | 預設的付款帳戶和付款方式來自整本帳本，所以換裝置和重裝後仍然有。 | 舊：`worker/src/accounts.ts:102`。新：`screen/preferences.go:15` 只存在這台 iPhone。#231 的故事 40 沒有寫存在哪裡，只有 PR #279 寫到。 | 併入 #237：這台沒有紀錄時，用品項使用紀錄回應中的上次使用 |
| L44 | 「上次」看建立時間，不看交易日。補記的舊交易也算上次使用。 | 舊：`worker/src/suggestions.ts:72`、`worker/src/accounts.ts:113`，舊測試 `worker/test/payment.test.ts:122`。新：還沒有。#237 和 #231 的 J 節只寫「來自最新的交易」，沒有寫看哪一個。 | 併入 #237 |

### 首頁和全部畫面

| # | 漏列的項目 | 證據 | 建議 |
|---|---|---|---|
| L17 | **子類別的圖示和顏色。** 首頁列表、記帳頁的子類別、帳戶頁的帳戶都沒有圖示。#242 讓使用者換圖示和顏色，但沒有畫面會顯示它們。 | 舊：`web/src/pages/HomePage.tsx:210`、`web/src/pages/EntryPage.tsx:91`、`web/src/pages/AccountsPage.tsx:16`（#1 的故事 2、47、60）。新：`screen/home.go:25`、`screen/entry.go:35`、`screen/accounts.go:14` 沒有圖示的欄位。#128 的決定 8 和 #231 的 L 節只寫圖示的代碼不改。 記帳頁的子類別在舊 PWA 用中性色，只有首頁和分類頁用自己的顏色（`web/src/pages/EntryPage.tsx:91`）。 | **由使用者決定**：後來的決定互相不一致。#231 的故事 78 和 #242 讓使用者換顏色，`DESIGN.md` 的 Colors 和 #231 的 L 節寫只用主題的顏色。推薦開新 issue，排在 #242 之前，並修改 `DESIGN.md`，讓首頁和分類頁的圖示用自己的顏色，記帳頁用中性色（和舊 PWA 相同） |
| L20 | 重新登入後，首頁回到原本看的月份（#109）。從其他畫面返回時已經保留月份。#140 決定過儲存「上次看的月份」，#231 沒有寫進規格。 | 舊：`web/src/home-month.ts:5`、`web/src/access-login.ts:10`。新：`screen/app.go:89` 把月份改回當月。 臨時測試：看 2026-08 時登入過期，重新登入後是 2026-11。 | 開新 issue，或併入 #239。#140 的「上次看的月份」仍有效：#228 只改了佇列的存放，寫「其他部分不變」。但 #140 用的 `PersistState` 在上游沒有（#227），要改用 `screen/preferences.go` 的檔案。重新登入比舊程式少：舊的 session 是 24 小時（#135），新的 grant 是 336 小時（#167） |

### 帳戶頁

| # | 漏列的項目 | 證據 | 建議 |
|---|---|---|---|
| L37 | 新增付款帳戶時的預設圖示：現金是 `wallet`，銀行是 `landmark`。 | 舊：`worker/src/payment-accounts.ts:121`。新：`rules/settings.go:151` 只檢查收到的圖示。#241 沒有寫。 | 併入 #241 |
| L22 | 帳戶列顯示期初餘額和開帳日，或「還沒設定期初餘額」。 | 舊：`web/src/pages/AccountsPage.tsx:41`。新：`screen/accounts.go:14` 沒有。#241 只寫設定。 | 併入 #241。#231 的 L 節寫帳戶頁有「期初餘額和開帳日」，#241 只寫設定，沒有寫顯示 |
| L23 | 現金盤點在記入之前，先顯示帳上餘額和差額。外幣帳戶另外顯示差額的台幣金額。 | 舊：`web/src/components/cash-count-sheet.tsx:47`、`:117`、`:133`（#1 的故事 43）。新：還沒有畫面。規則套件有 `rules/ledger.go:155` 的 `BookBalance` 可以用。#241 只寫輸入實際金額和盤點日。 瀏覽器：舊 PWA 顯示「帳上餘額 JPY 50,000」和「錢包比帳上少 1,000 JPY，記成 283 元的未記錄的現金支出」。 | 併入 #241 |

### 分類和標籤

| # | 漏列的項目 | 證據 | 建議 |
|---|---|---|---|
| L40 | 分類頁的 4 點：記帳頁的「管理」入口；支出和收入的分頁；系統子類別的說明文字；新增子類別時，預設用主類別的圖示和顏色。 | 舊：`web/src/pages/EntryPage.tsx:593`、`web/src/pages/CategoriesPage.tsx:101`、`:126`、`web/src/components/category-sheet.tsx:69`。新：還沒有。#242 沒有寫。 | 併入 #242 |
| L25 | 新增的付款帳戶、子類別、標籤排在最後。搬移的子類別也排在最後。系統子類別一直排在最後。舊 Worker 自己算順序，新的 `sort_order` 由 APP 決定。新的標籤 id 是 UUID，順序相同時會亂排。 | 舊：`worker/src/categories.ts:109`、`:112`，`worker/src/payment-accounts.ts:118`，`worker/src/tags.ts:13`。新：`rules/settings.go:170`、`:243` 照收到的值寫入。PR #187 寫明沒有移植系統子類別的順序。#160 寫「照舊 TS 移植」。#241、#242 沒有寫。 | 併入 #241、#242 |
| L26 | 子類別的取消封存，和「已封存」的清單。 | 舊：`web/src/pages/CategoriesPage.tsx:136`、`web/src/components/category-sheet.tsx:121`。新：規則套件可以（`rules/settings.go:210`）。`GLOSSARY.md` 的「封存」寫可以取消。#242 和 #231 的故事 77、78 只寫封存。 | 併入 #242 |

### 衝突和提示

| # | 漏列的項目 | 證據 | 建議 |
|---|---|---|---|
| L39 | 「衝突」的畫面標出不同的欄位，這台是刪除時顯示「刪除這筆交易」，並寫還有幾筆要選。 | 舊：`web/src/components/conflict-drawer.tsx:66`、`:76`、`:122`。新：還沒有。#240 只寫並排和二選一。 | 併入 #240 |

## 為什麼漏掉

來源是 issue、PR、舊測試和 session 紀錄。

### L2（台幣成本）經過的步驟

1. PR #179 的對照表以檔案為單位。`foreign-cash.test.ts` 只分給接縫 1，帳戶餘額的讀取在接縫 2。
2. PR #187 寫「外幣帳戶的原幣餘額和換匯成本（#162）」不在這個 PR，並在 `api/src/settings.ts` 的註解寫「換匯成本由 #162 加入」。#162 的內文沒有餘額。
3. PR #189（#162）只移植了這個舊測試的一半。`rules/exchange_test.go` 檢查付款是 283（換匯成本 0.2825），沒有檢查帳戶的台幣成本。Spec 審查列出漏移植的測試，沒有列這一個。
4. #164 的 session 問過使用者 `/balances` 是否維持加總。題目只談開帳日，沒有提到台幣成本。找 bug 的審查讀了 `worker/src/payment-accounts.ts` 的 40–110 行，包含算台幣成本的那一行和它的註解，也對照了新的 `/balances`。它只回報開帳日。
5. 架構審查（2026-11-13）讀了 ADR-0007 和餘額的 SQL，沒有提到這個差別。子 Agent 的報告把新的 `/balances` 的外幣金額當成台幣成本，只說缺原幣餘額。審查給子 Agent 的範圍是 `rules/`、`seed/`、`api/`，並寫明 `worker/`、`web/` 不在範圍。
6. #198 寫「換匯成本不能用加總算出，不在這張 ticket」，沒有開另一張。PR #216 比對的是改前和改後的新程式，結果相同。
7. #231 和 #233 的帳戶頁只寫餘額和原幣餘額。#1 的故事 37 沒有寫進去。
8. PR #265 刪註解時看到第 2 步的註解，寫下「#162 已經關閉，餘額沒有換匯成本」，標成「過時」後刪除，沒有開 issue。

### 其他項目的原因

| 原因 | 項目 | 證據 |
|---|---|---|
| 對照表把 PWA 的測試標成「刪除」或「第二段重寫」，第二段沒有撿回 | L1、L7、L8、L9、L10、L13、L20、L23、L34、L35、L36 | PR #179 的對照表。舊測試在 `web/src/entry-draft.test.ts`、`web/src/fx.test.ts`、`web/src/home-month.test.ts`、`web/src/accounts.test.ts`（L23 的 `cashCountHint`）。 |
| 對照表寫移到某張 issue，那張 issue 沒有寫 | L6、L11 | 對照表把「預設子類別」和 `suggestions.test.ts` 移到 #161。#161 是店家。 |
| 「留給 #N」沒有寫進 #N | L2、L3 | 見上面。 |
| PR 寫了不同的做法，沒有 issue 接手 | L5、L25、L42 | PR #190（退避和逾時不適用）、PR #187（系統子類別的順序沒有移植）、PR #279（存在這台 iPhone）。 |
| 寫 #231 時沒有讀到 | L12、L44、C1、C2 | #231 的 session 只讀了 `worker/src/suggestions.ts` 的前 40 行。排序、同名品項、建立時間在第 57–81 行。它讀了 `web/src/entry-draft.ts` 的 120–175 行（L13 在這裡，沒有寫進規格），沒有讀 `EntryPage.tsx`。 |
| 舊程式沒有畫面的測試，#231 和 issue 也沒有寫 | L14、L15、L17、L22、L26、L37、L39、L40 | #231 沒有引用 #1，也沒有引用 `web/` 或 `worker/` 的路徑。 |

審查主要比對 issue。有些審查也讀了舊程式，仍然沒有擋下，例如：#162 的 Spec 審查和 #164 找 bug 的審查（L2，見上面），以及 #235 的第 3 輪審查（L35）。#235 的審查讀了 `web/src/entry-draft.ts` 的 `case "kind"`，看到切換後品項保留，但寫 PWA 沒有規定這一點。`web/src/entry-draft.ts:202` 會清除品項。

## 複查後不是漏列的項目

2026-11-22 用後來的決策重新檢查 L1–L43。L 的編號不變。

- 讀完的來源：#113–#282 的全部 issue 和 #169–#283 的 PR（Dependabot 的 4 個只讀標題）的內文和留言；ADR-0002、ADR-0006–ADR-0013、ADR-0023、ADR-0026、ADR-0027，和已刪除的 ADR-0019、ADR-0024、ADR-0025（PR #267）；`GLOSSARY.md`、`DESIGN.md`。

下表的 L4、L16、L18、L21、L24、L29、L30、L31、L33、L43 沒有明文的決定，是依右邊的來源判斷。使用者在 2026-11-22 同意全部 16 項。其他 6 項有後來的決定、記錄過的取捨，或所屬的階段。

- **不移植**：後來的決定已經處理它，或舊程式沒有使用它。
- **改過**：後來的規格寫了不同的行為。
- **後面的階段**：它屬於 #123 後面的項目。
- **視覺**：只是畫面的呈現，照範圍的規則不列。

| # | 項目 | 結果 | 來源 |
|---|---|---|---|
| L4 | **新帳本的預設付款帳戶**：現金、郵局、玉山綜存、玉山交割。沒有付款帳戶時不能記帳。 | 不移植 | #160 和 `GLOSSARY.md` 的「主類別」只給主類別預設值。付款帳戶由 #241 新增，#124 的匯入精靈讓使用者對應帳戶。 |
| L16 | 交易日是今天時，前面加「今天」。 | 視覺 | PR #179 的對照表把 `dates.test.ts` 標成刪除（PWA 的日期顯示）。`DESIGN.md` 的日期欄位沒有「今天」。 |
| L18 | 首頁的月支出和月收入甜甜圈圖。 | 視覺 | 3 個數字已移植。#231 的 L 節和 `DESIGN.md` 的 Totals 寫每個數字 1 行。圖表屬於打磨期（#128）。 |
| L19 | 交易的狀態 `status`（pending、cleared、reconciled、void），和首頁「未對帳」的點。舊的點只在有交易已對帳時才顯示。 | 後面的階段 | 舊程式沒有任何程式寫入 `pending` 以外的值，所以點沒有出現過。對帳是 #123 的第 6 項，配對用 #137 的明細。 |
| L21 | 從左緣往右滑，回到上一層（#70）。 | 不移植 | #70 修的是 PWA 的瀏覽紀錄。原生 APP 沒有瀏覽紀錄。手勢是新的操作感，屬於打磨期（#128）。 |
| L24 | 分類頁的子類別依使用次數排列。 | 不移植 | `GLOSSARY.md` 的「子類別」和 #280 只要求記帳頁依使用次數排列。 |
| L27 | 新增同名的標籤時，直接用已有的那一個。新的規則回 `DUPLICATE_NAME`。 | 不移植 | ADR-0023 寫名稱不得重複，由規則套件決定。 |
| L28 | `transactions.source`（mobile、web、statement）。稽核紀錄的操作者可以查裝置。「由對帳單產生」沒有欄位。 | 後面的階段 | 裝置由稽核紀錄的操作者記下（#231 的故事 46）。定期交易的來源由 #136 標記。對帳單的來源屬於 #123 的第 6 項，#137 的明細存 Gmail 信件 ID。 |
| L29 | `accounts.institution`（機構）。舊程式只在 migration 寫入，沒有程式讀它。 | 不移植 | 舊程式沒有程式讀它。 |
| L30 | `tags.created_at`。舊程式只寫入，沒有程式讀它。 | 不移植 | 舊程式沒有程式讀它。 |
| L31 | 封存的時間 `accounts.archived_at`。新程式只存有沒有封存。 | 不移植 | `GLOSSARY.md` 的「封存」沒有寫時間。沒有畫面顯示時間。PR #187 只存有沒有封存。 |
| L32 | 分錄依付款帳戶的索引 `postings_account`，和待補算的索引 `postings_pending_estimate`（#64）。`GET /account-transactions`、`/fx-transactions` 掃描整張 `postings`，`/estimate-transactions` 掃描整張 `transactions`。 | 後面的階段 | PR #190 寫明不加索引的理由。#149 的結案留言寫外幣分錄只有 12 列，不需要分頁或快取。本機 D1 的 `EXPLAIN QUERY PLAN` 也是 SCAN：375 筆交易、746 筆分錄時，1 次 `GET /account-transactions` 讀 3,210 列，`/fx-transactions` 讀 2,420 列，`/estimate-transactions` 讀 1,869 列。匯入 CSV（#123 的第 3 項）之前要再檢查 1 次。 |
| L33 | 沒有這個端點時回 JSON 的 404。新 Worker 回 Hono 預設的純文字。 | 不移植 | ADR-0008：Worker 只給 APP 使用。APP 只呼叫存在的端點。 |
| L38 | 有衝突時，面板自動跳出，而且不能關掉。 | 改過 | #140 和 #231 的故事 102：1 個衝突不擋後面的項目。#240 寫由使用者打開畫面。移到 C15。 |
| L41 | 轉帳預設的轉入帳戶：第一個不是轉出帳戶的付款帳戶。 | 不移植 | 使用者在 #235 同意維持現狀，記在 PR #279。 |
| L43 | 帳戶、子類別、現金盤點存好後的提示，例如「已儲存」「刪除了這筆盤點」。 | 視覺 | #231 的 D 節只要求失敗時顯示錯誤。`DESIGN.md` 寫儲存本身不顯示進度。 |

## 規格改過的行為

這些項目和舊程式不同，但有 issue 或 ADR。它們不是漏列。C1、C2 經使用者決定後改回舊的做法，其他維持不變。

| # | 舊程式 | 新程式 | 來源 |
|---|---|---|---|
| C1 | 常用品項依 90 天的使用次數排列，次數相同時最近用過的在前（`worker/src/suggestions.ts:81`）。 | 依最後使用的交易日由新到舊。 | #231 的 K 節、#237。沒有寫理由。寫 #231 時沒有讀到舊的排列，也沒有問使用者。**使用者在 2026-11-22 決定照舊的做法。** #231 和 #237 已修改。 |
| C2 | 「上次使用的付款帳戶和付款方式」支出和收入各 1 組（`worker/src/accounts.ts:102`、`worker/src/suggestions.ts:57`）。 | 品項使用紀錄的回應只有 1 組。 | #231 的 J 節、#237。比 #231 晚的 PR #279 仍是各 1 組（`screen/preferences.go:15`）。收入沒有付款方式，1 組會混用。**使用者在 2026-11-22 決定照舊的做法。** #231 和 #237 已修改。 |
| C3 | 上次的金額是台幣（`worker/src/suggestions.ts:62`）。 | 原幣。 | #231 的「這份規格自己決定的項目」2。 |
| C4 | 差額 0 的現金盤點不記，修改成 0 時刪除（`worker/src/cash-count.ts:66`、`:121`）。 | 保留，顯示差額 0。 | #203 的故事 46、`GLOSSARY.md` 的「現金盤點」。 |
| C5 | 月彙總含排隊中的交易（`web/src/queued.ts:8`）。 | 不含，顯示「另有 N 筆排隊中」。送出中的交易照樣算入。 | #140、ADR-0027。 |
| C6 | 403 和 408 也自動重試（`web/src/sync/sync.ts:43`）。 | 標成「送出失敗」。 | #140。 |
| C7 | 被拒絕的項目移出佇列，只顯示提示（`web/src/sync/sync.ts:152`、`web/src/offline.ts:26`）。 | 保留，使用者選重試或丟棄。 | #140、#231 的故事 95。 |
| C8 | 帳戶餘額不算開帳日之前的分錄（`worker/src/payment-accounts.ts:49`）。 | 全部都算。 | ADR-0009。 |
| C9 | 子類別不分主類別，一起依次數排列（`web/src/entry-draft.ts:65`）。 | 只排同一個主類別底下的。 | #280。 |
| C10 | 外幣一律 2 位小數（`worker/src/entry-rules.ts:57`）。 | JPY、KRW 沒有小數。 | #231 的故事 54。 |
| C11 | 大類固定 13 個（`worker/src/categories.ts:20`）。 | 主類別可以新增、改名、封存。 | #126、#149。 |
| C12 | 外幣收入用換匯成本，不足時整筆改用市場匯率（`worker/src/fx-cost.ts:54`）。 | 流入來源和未補足。 | ADR-0011。 |
| C13 | 現金盤點的差額在存檔時固定（`worker/src/cash-count.ts:68`）。 | 補記較早的交易後，差額重算（`rules/cash_count.go:86`）。 | #203、`GLOSSARY.md` 的「現金盤點」。 |
| C14 | 修改別台已刪除的交易時，回 404，移出佇列（`worker/src/ledger-write.ts:89`、`web/src/sync/sync.ts:152`）。 | 進入「衝突」。 | #231 的故事 103。 |
| C15 | 有衝突時，面板自動跳出，而且不能關掉（`web/src/components/conflict-drawer.tsx:113`）。 | 使用者打開「衝突」的畫面。後面的項目繼續送。 | #140、#231 的故事 102、#240。原本的編號是 L38。 |

## 舊 Worker 的端點

路徑前面都有 `/api`。證據的行號在 `worker/src/index.ts`。

| 行 | 端點 | 標記 | 新的位置或來源 |
|---|---|---|---|
| 30 | `GET /auth/login` | 不移植 | ADR-0008（Worker 只提供 API）、#231 的 I 節。APP 用 `auth/` 登入。 |
| 31 | `GET /bootstrap`：付款帳戶、主類別和子類別、標籤 | 已移植 | `api/src/index.ts:33`–`:35` |
| 31 | `GET /bootstrap`：子類別的使用次數 | 在 #280 | — |
| 31 | `GET /bootstrap`：預設的付款帳戶和付款方式 | 已移植 | `screen/preferences.go:15`，只存在這台 iPhone，見 L42。 |
| 32 | `GET /accounts/balances`：餘額、原幣餘額 | 已移植 | `api/src/settings.ts:31`。開帳日見 C8。 |
| 32 | `GET /accounts/balances`：台幣成本、換匯成本、期初餘額 | 漏列 | L2、L3、L22 |
| 32、95、104、138 | 讀取時補算 | 在 #238 | ADR-0008：補算移到 APP。 |
| 36 | `GET /accounts/categories` | 已移植 | `api/src/settings.ts:14`。使用次數的排列見 L24。 |
| 37 | `POST /accounts` 付款帳戶 | 已移植 | `rules/settings.go:140`、`api/src/index.ts:40`。畫面在 #241。順序見 L25。 |
| 37 | `POST /accounts` 子類別 | 已移植 | `rules/settings.go:210`。畫面在 #242。順序見 L25。 |
| 46 | `PATCH /accounts/:id` 改名、封存、幣別不能改 | 已移植 | `rules/settings.go:140`、`:210`。畫面在 #241、#242。 |
| 58 | `DELETE /accounts/:id`：一律拒絕，請改用封存 | 已移植 | 主類別在 `rules/settings.go:126`。規則套件沒有刪除付款帳戶和子類別的修改。 |
| 63 | `PUT /accounts/:id/opening-balance` | 已移植 | `rules/opening.go:22`。畫面在 #241。 |
| 69 | `POST /accounts/:id/cash-count` | 已移植 | `rules/cash_count.go:20`。畫面在 #241。差額 0 見 C4。 |
| 69 | `POST /accounts/:id/cash-count` 的 `dryRun` | 漏列 | 計算已移植：`rules/ledger.go:155`。畫面見 L23。 |
| 78 | `GET /accounts/:id/fx-cost` | 不移植 | #138 的讀取：APP 讀 `/fx-transactions`，用 `rules/ledger.go:179` 計算。畫面的用途見 L9。 |
| 91 | `GET /transactions?month=` | 已移植 | `api/src/index.ts:27` |
| 101 | `GET /summary?month=` | 已移植 | `api/src/index.ts:32`、`screen/home.go:75` |
| 109 | `GET /fx` | 不移植 | #149（匯率來源可以直接呼叫時，不做轉發端點）、ADR-0012。畫面的用途見 L9，逾時見 L5。 |
| 118 | `GET /suggestions` | 在 #237 | 漏列的部分：L11、L12、L36、L44。改過的行為：C1–C3。 |
| 123 | `PUT /item-preferences` | 已移植 | `rules/settings.go:265`。畫面在 #237。 |
| 128 | `POST /transactions` | 已移植 | `POST /commit`（`api/src/index.ts:40`）。外幣的畫面在 #238。UUID 的重送由送出編號取代（#165）。 |
| 137 | `GET /transactions/:id` | 已移植 | `api/src/index.ts:31` |
| 141 | `PATCH /transactions/:id` | 已移植 | `EditTransaction`。畫面在 #236。只帶部分欄位的修改由完整的輸入取代（ADR-0013）。 |
| 146 | `PUT /transactions/:id/cash-count` | 已移植 | `EditTransaction` 加 `CashCount`。畫面在 #241。 |
| 151 | `DELETE /transactions/:id` | 已移植 | `DeleteTransaction`。畫面在 #236。 |
| 156 | `POST /tags` | 已移植 | `rules/settings.go:249`。畫面在 #242。同名見 L27，記帳頁見 L8。 |
| 165 | 不存在的端點 | 不移植 | L33 |
| 28 | Access 驗證（全部端點） | 已移植 | `api/src/access.ts` |

## 舊 Worker 的資料表和欄位

| 資料表 | 欄位 | 標記 | 新的位置或來源 |
|---|---|---|---|
| `accounts` | `id` | 已移植 | 付款帳戶、主類別、子類別 3 張表的 `id`（`api/src/tables.ts:57`、`:72`、`:87`）。 |
| `accounts` | `type` | 已移植 | 分成 3 張表，主類別有 `kind`。`equity` 不移植：ADR-0009。 |
| `accounts` | `parent_id` | 已移植 | `subcategories.category_id` |
| `accounts` | `is_group` | 已移植 | 主類別是另一張表。 |
| `accounts` | `is_system` | 已移植 | `subcategories.is_system` |
| `accounts` | `name`、`icon`、`color`、`sort_order` | 已移植 | 同名欄位。付款帳戶的 `color` 在舊程式沒有值。順序的規則見 L25。 |
| `accounts` | `institution` | 不移植 | L29 |
| `accounts` | `currency`、`is_cash` | 已移植 | `payment_accounts` 的同名欄位 |
| `accounts` | `archived_at` | 已移植 | `archived`。時間見 L31。 |
| `transactions` | `id`、`kind`、`date`、`item`、`note`、`payment_method`、`version`、`created_at`、`updated_at`、`deleted_at` | 已移植 | `api/src/tables.ts:130` |
| `transactions` | `status` | 不移植 | L19 |
| `transactions` | `source` | 不移植 | L28 |
| `transactions` | `actual_amount` | 已移植 | `api/src/tables.ts:130`。改成整數（#211）。 |
| `postings` | `id`、`tx_id`、`amount`、`orig_currency`、`orig_amount`、`fx_rate`、`is_estimate` | 已移植 | `api/src/tables.ts:153`。`fx_rate` 改成 × 10^8 的整數（#211），之後改成 float64（#315、ADR-0030）。 |
| `postings` | `account_id` | 已移植 | `payment_account_id` 和 `subcategory_id` |
| `monthly_summary` | `month`、`account_id`、`amount` | 已移植 | `api/migrations/0003_monthly_summary.sql:1`，另加 `orig_amount`（ADR-0010）。 |
| `tags` | `id`、`name`、`sort_order` | 已移植 | `api/src/tables.ts:103`。`name` 的 UNIQUE 改由規則套件檢查（ADR-0023）。 |
| `tags` | `created_at` | 不移植 | L30 |
| `transaction_tags` | `tx_id`、`tag_id` | 已移植 | 交易的 `input` 的 `tagIds`（`rules/entry.go:58`、`:228`）。#235。 |
| `item_preferences` | `category_id`、`item`、`hidden`、`updated_at` | 已移植 | `api/src/tables.ts:110`。`category_id` 改成 `subcategory_id`。 |
| `audit_log` | `id`、`tx_id`、`field`、`old_value`、`new_value`、`reason`、`actor`、`created_at` | 已移植 | `api/src/tables.ts:170` |
| `fx_rates` | `currency`、`date`、`rate`、`fetched_at` | 不移植 | #149（不建立舊的匯率表）、ADR-0012。 |
| `fx_failures` | `currency`、`date`、`failed_at` | 不移植 | #149（不建立匯率失敗表）。失敗後的等待見 L5。 |

預設的資料：主類別、子類別、系統子類別、標籤「非必要」已移植（`api/migrations/0005_default_categories.sql:1`）。付款帳戶不移植，見 L4。

索引：`transactions_date`、`postings_tx`、`audit_log_tx` 已移植。`accounts_parent` 和 `transaction_tags_tag` 的資料表不再存在。`postings_account` 和 `postings_pending_estimate` 見 L32。

## PWA 的畫面

畫面的清單來自 `web/src/App.tsx:24`–`:41`：記帳頁（新增和修改）、帳戶頁、分類頁、設定頁、首頁、衝突。各畫面的面板列在使用它的畫面。

### 首頁（`web/src/pages/HomePage.tsx`）

| 功能 | 舊的行 | 標記 | 新的位置或來源 |
|---|---|---|---|
| 切換月份 | 155–163 | 已移植 | `app/ios/home.go:66` |
| 從其他畫面返回時保留月份 | 102、109 | 已移植 | `screen/app.go:30` |
| 重新登入後保留月份 | 109 | 漏列 | L20 |
| 月支出、月收入、結餘 | 83–96 | 已移植 | `app/ios/home.go:85` |
| 甜甜圈圖 | 63 | 不移植 | L18 |
| 隱藏結餘，並記住 | 32–46 | 已移植 | `screen/app.go:205` |
| 等待送出的筆數 | 171–176 | 在 #239 | 「另有 N 筆排隊中」 |
| 排隊中的交易出現在列表 | 125 | 在 #239 | 月彙總見 C5。 |
| 這個月沒有交易的說明 | 180–190 | 已移植 | `app/ios/home.go:29` |
| 依交易日分組、當天合計 | 192–197 | 已移植 | `screen/home.go:67`、`app/ios/home.go:131` |
| 子類別圖示和顏色、轉帳的圖示 | 207–211 | 漏列 | L17 |
| 品項、正負號、收入和支出的顏色 | 219、237 | 已移植 | `screen/home.go:118` |
| 轉帳的轉出和轉入、原幣金額 | 213–227 | 已移植 | `screen/home.go:141` |
| 「估算」和「—」 | 231–236 | 已移植 | `screen/home.go:162`、`:183` |
| 未對帳的點 | 147、221 | 不移植 | L19 |
| 匯兌損益另外 1 列 | 243–255 | 已移植 | `screen/home.go:155`。點它打開兌換在 #236。 |
| 點交易打開修改 | 137–144 | 在 #236 | — |
| 點現金盤點打開盤點的面板 | 138–141 | 在 #241 | — |
| 離線時擋下盤點的修改 | 139 | 在 #239 | — |
| 還沒送出的新增不能修改 | 142 | 在 #239 | 改成可以修改（#140 的合併）。 |
| 記一筆 | 262–268 | 已移植 | `app/ios/home.go:36` |
| 到帳戶頁、設定頁 | 152、164 | 已移植 | `app/ios/layout.go:177` |
| 讀取失敗和登入過期的提示 | 129、169 | 已移植 | `app/ios/layout.go:122`、`:69` |

### 記帳頁（`web/src/pages/EntryPage.tsx`、`web/src/entry-draft.ts`）

沒有寫檔名的行號在 `EntryPage.tsx`。「draft」表示 `entry-draft.ts`。

| 功能 | 舊的行 | 標記 | 新的位置或來源 |
|---|---|---|---|
| 支出、收入、轉帳 | 565–578 | 已移植 | `app/ios/entry.go:12`。切換時的品項見 L35。 |
| 修改時不能在轉帳和收支之間切換 | 571 | 在 #236 | 規則已移植：`rules/commit.go:517`。 |
| 子類別圖示格 | 630–637 | 已移植 | `app/ios/entry.go:124`。圖示見 L17，排列在 #280（C9）。 |
| 預設選最常用的子類別 | draft 70 | 漏列 | L6 |
| 新增子類別 | 635、815 | 漏列 | L7 |
| 「管理」到分類頁 | 593–599 | 漏列 | L40 |
| 封存的子類別和付款帳戶不出現 | draft 63 | 已移植 | `rules/settings.go:284`、`screen/entry.go:187` |
| 修改時選得到封存的子類別和帳戶 | draft 66 | 在 #236 | — |
| 金額框、算式、錯誤 | 116–137 | 已移植 | `app/ios/entry.go:85`、`rules/calculator.go:144` |
| 計算機鍵盤（含 00、AC、退格、9 位數的上限） | 33–38 | 已移植 | `app/ios/entry.go:220`、`rules/calculator.go:23` |
| 幣別、鎖定、鎖定的原因 | 172–226 | 在 #238 | 規則已移植：`rules/entry_rule.go:110`。 |
| 幣別的中文名稱 | 216 | 漏列 | L15 |
| 外幣支出、外幣收入 | draft 295 | 在 #238 | 規則已移植：`rules/entry_rule.go:124`。 |
| 電子支付付外幣的 2 個金額框 | draft 438 | 漏列 | L1 |
| 儲存前的台幣金額 | draft 446 | 漏列 | L9 |
| 兌換的 2 個金額框 | draft 437 | 在 #238 | — |
| 兌換的「1 JPY = … TWD」、匯兌損益 | draft 454 | 漏列 | L10 |
| 同幣別外幣帳戶之間的轉帳 | draft 290 | 漏列 | L34 |
| 同一個帳戶、不同外幣之間的轉帳被擋下 | 652–655 | 已移植 | `rules/entry_rule.go:156`。改成按「儲存」時顯示。 |
| 品項，沒填時用子類別名 | 682–689 | 已移植 | `app/ios/entry.go:159`、`rules/entry.go:255` |
| 常用品項、「更多」、隱藏、上次的金額 | 692–706、367–407 | 在 #237 | 漏列的部分：L11、L12、L44。 |
| 上次的金額只在按下時採用 | draft 229–236 | 在 #237 | 規則已移植：`rules/calculator.go:182`。丟掉上次的金額見 L36。 |
| 付款帳戶、付款方式、現金帳戶只能用現金 | 283–334 | 已移植 | `app/ios/entry.go:169`、`rules/payment.go:34` |
| 預設上次用的付款帳戶和付款方式 | draft 55 | 已移植 | `screen/entry.go:47`。只存在這台 iPhone，見 L42。 |
| 轉帳預設的轉出帳戶 | draft 73 | 已移植 | `screen/entry.go:61` |
| 轉帳預設的轉入帳戶 | draft 73 | 不移植 | L41 |
| 標籤，可以選多個 | 264 | 已移植 | `app/ios/entry.go:74`、`screen/entry.go:134` |
| 新增標籤 | 266–277 | 漏列 | L8 |
| 備註 | 840–850 | 已移植 | `app/ios/entry.go:73` |
| 交易日、前一天、後一天、日曆 | 725–751、852–866 | 已移植 | `app/ios/entry.go:187` |
| 交易日的「今天」 | 740 | 不移植 | L16 |
| 存檔後立刻回首頁，背景送出 | 531–544 | 已移植 | `screen/outbox.go:35` |
| 離線時存檔 | 538 | 在 #239 | — |
| 修改交易帶入原本的內容 | draft 113–142 | 在 #236 | 品項等於子類別名見 L13。 |
| 刪除交易 | 546–558 | 在 #236 | 確認見 L14。 |
| 網址參數 `amount`、`item`、`account`、`kind`、`method` | draft 98–111 | 在 #244 | — |
| 設定在背景更新，不丟掉輸入 | 446–452 | 已移植 | `screen/entry.go:41` |

### 帳戶頁（`web/src/pages/AccountsPage.tsx`）和現金盤點的面板

| 功能 | 舊的行 | 標記 | 新的位置或來源 |
|---|---|---|---|
| 付款帳戶的清單、已封存的另外 1 區 | 296–313 | 已移植 | `app/ios/layout.go:91` |
| 餘額、原幣餘額 | 46–53 | 已移植 | `screen/accounts.go:38`、`:45` |
| 台幣成本 | 49 | 漏列 | L2：有數字，但算法不符合 ADR-0007。 |
| 換匯成本 | 40 | 漏列 | L3 |
| 期初餘額和開帳日 | 41 | 漏列 | L22 |
| 帳戶的圖示 | 16 | 漏列 | L17 |
| 新增付款帳戶（名稱、種類、幣別） | 60–122 | 在 #241 | 預設圖示見 L37。幣別的中文名稱在舊的這一頁也沒有。 |
| 改名 | 170 | 在 #241 | — |
| 設定期初餘額，外幣要原幣金額和台幣成本 | 128–134、200–236 | 在 #241 | 規則已移植：`rules/opening.go:22`。 |
| 封存、取消封存、至少留 1 個 | 176–183 | 在 #241 | 規則已移植：`rules/settings.go:167`。 |
| 現金盤點 | 242–246 | 在 #241 | 規則已移植：`rules/cash_count.go:20`。 |
| 盤點前的帳上餘額、差額、台幣金額 | `cash-count-sheet.tsx` 47、117 | 漏列 | L23 |
| 修改和刪除盤點 | `cash-count-sheet.tsx` 68–87 | 在 #241 | 確認見 L14。存好後的提示（L43）不移植。 |

### 分類頁（`web/src/pages/CategoriesPage.tsx`）和子類別的面板

| 功能 | 舊的行 | 標記 | 新的位置或來源 |
|---|---|---|---|
| 支出和收入的分頁 | 101 | 漏列 | L40 |
| 主類別和子類別的清單 | 117–134 | 在 #242 | — |
| 依使用次數排列 | 16 | 不移植 | L24 |
| 系統子類別不能封存 | 126 | 在 #242 | 規則已移植：`rules/settings.go:232`。說明文字見 L40。 |
| 新增子類別 | 130 | 在 #242 | 順序見 L25。 |
| 改名、搬移、圖示、顏色 | `category-sheet.tsx` 103–119 | 在 #242 | 規則已移植：`rules/settings.go:210`、`rules/style.go:11`、`:22`。 |
| 新增時預設用主類別的圖示和顏色 | `category-sheet.tsx` 69、80 | 漏列 | L40 |
| 封存 | `category-sheet.tsx` 120 | 在 #242 | — |
| 取消封存、已封存的清單 | 136、`category-sheet.tsx` 121 | 漏列 | L26 |

### 設定頁（`web/src/pages/SettingsPage.tsx`）

| 功能 | 舊的行 | 標記 | 新的位置或來源 |
|---|---|---|---|
| 深淺色的選擇 | 120–140 | 不移植 | #128 的決定 6：深淺色跟隨系統。 |
| 預設主題 | 142–164 | 不移植 | #231 的 Out of Scope（UI 打磨，#128）。 |
| 自訂顏色、重設 | 166–196 | 不移植 | #231 的 Out of Scope（UI 打磨，#128）。 |

### 衝突（`web/src/components/conflict-drawer.tsx`）

| 功能 | 舊的行 | 標記 | 新的位置或來源 |
|---|---|---|---|
| 2 個版本並排，二選一 | 101–104 | 在 #240 | — |
| 自動跳出，不能關掉 | 113 | 不移植 | L38 |
| 標出不同的欄位 | 66 | 漏列 | L39 |
| 這台是刪除時顯示「刪除這筆交易」 | 76 | 漏列 | L39 |
| 還有幾筆要選 | 122 | 漏列 | L39 |

### 離線、登入和安裝

| 功能 | 舊的位置 | 標記 | 新的位置或來源 |
|---|---|---|---|
| 離線佇列、依序送出 | `web/src/sync/sync.ts:135` | 在 #239 | — |
| 退避重試，最長等 60 秒，不放棄 | `web/src/sync/sync.ts:41` | 在 #239 | `syncer/send.go:34` 只重試 3 次（1、2、4 秒）。 |
| 恢復連線時送出 | `web/src/offline.ts:33` | 在 #239 | — |
| 被拒絕時的提示 | `web/src/offline.ts:26` | 已移植 | `app/ios/home.go:43`。見 C7。 |
| 先顯示快取，再更新 | `web/src/sync/sync.ts:207` | 已移植 | `syncer/screens.go:41`（ADR-0027）。 |
| 離線時看得到常用品項 | `web/src/pages/EntryPage.tsx:459` | 在 #237 | 品項使用紀錄進畫面快取。 |
| 離線時打開排隊中的交易 | `web/src/offline.ts:35` | 在 #239 | — |
| Access 登入、過期後重新登入 | `web/src/access-login.ts:24` | 已移植 | `app/ios/layout.go:69`、`auth/` |
| 記錄在哪種裝置上操作 | `web/src/api.ts:34` | 已移植 | `app/ios/main.go:66`。見 L28。 |
| 加到主畫面、離線打開、自動更新 | `web/vite.config.ts:24`–`:46` | 不移植 | ADR-0014：原生 APP，經 SideStore 更新。 |
| 左緣滑動返回 | `web/src/navigation.ts:24` | 不移植 | L21 |
| 狀態列的模糊不蓋住標題 | `web/src/styles.css:135` | 在 #245 | #231 的故事 126。#230 只在原型分支確認過。 |
| 只有輸入框的文字能選取（#78） | `web/src/styles.css:110` | 已移植 | MyGO `v0.10.0` 的文字要呼叫 `Selectable` 才能選取（`docs/ui/text.md`）。`app/ios/` 沒有呼叫它。 |

## 未確認

- APP 沒有在 iPhone 上執行。臨時測試用 `ui.NewTester`，行為和 iPhone 相同與否只能在「測試」APP 確認。
- 舊 PWA 在桌面的 Chrome 執行，沒有在 iPhone 執行。L4、L5、L13、L15 的其他幣別、L21、L24–L26、L36、L37、L39、L41、L43 沒有在瀏覽器操作，證據是原始碼和舊測試。
- 正式和測試環境的 D1 沒有查。L32 的數字來自本機 D1。
