# PWA 用 React 和 shadcn/ui（Base UI 版），不自己刻 UI 組件

> **被 [ADR-0014](0014-mygo-native-apps-upstream-sidestore.md) 取代**：iPhone 和 Windows 改用 MyGO 原生 APP。這份 ADR 只適用於 PWA，改版上線時和 PWA 一起刪除。

規格原本選了 Preact，畫面也是手寫 CSS。這樣每張有畫面的 ticket 都要重新做按鈕、分頁、底部面板這些基本組件，而且大部分主流組件庫都是為 React 寫的，用在 Preact 上要靠 `preact/compat`，偶爾會出相容性問題。因此決定把 PWA 換成 React，並以 shadcn/ui 作為 UI 組件來源：底層用 Base UI，樣式用 Tailwind CSS，從記帳頁或其他畫面往上滑出的底部面板一律用 shadcn/ui 的 Drawer。圖示原本沿用 Lucide，後來改用 Remix Icon（`@remixicon/react`），見下方 Consequences。

決定時參考了 2025～2026 年 Reddit（r/reactjs、r/webdev）的討論。shadcn/ui 和 Mantine 是討論度最高的兩個；shadcn/ui 的組件原始碼直接放在專案裡，記帳頁這種手機風格的版面可以直接改，不會被組件庫的預設樣式綁住。

## Considered Options

- **維持 Preact，經過 `preact/compat` 使用組件庫**：Preact 只小幾十 KB，對記帳 App 感覺不出差別，卻要承擔相容性風險，出問題時也很難查到答案。
- **Mantine**：組件最齊、文件好，社群評價和 shadcn/ui 不相上下；但偏桌面風格，和 Tailwind 搭配不順，要做成手機 App 的手感得一直和預設樣式對抗。
- **antd-mobile**：行動裝置專用，記帳頁需要的組件幾乎都有，也內建繁中語系；但外觀偏阿里巴巴風格，社群比 shadcn/ui 小很多。
- **Konsta UI**：在 iPhone 上最像原生 App；但組件少，沒有日期選擇器，社群也小。
- **Ionic**、**MUI**：太重，社群近年的評價也偏負面。
- **shadcn/ui 的 Radix 版**：Base UI 在 2025 年 12 月發布 1.0，定位是 Radix 的後繼者，由 MUI 的團隊長期維護，所以選 Base UI 版。

## Consequences

- 前端要加裝 Tailwind CSS，並用 shadcn CLI 把組件加進專案；之後新增組件也一律用 CLI，不手刻同功能的組件。
- 現有首頁和記帳頁的手寫 CSS 要改成 shadcn/ui 和 Tailwind。
- Drawer 的底層原本預期是 `vaul`，它從 2025 年 10 月之後就沒有再更新。實際導入時（#18），shadcn/ui 的 Base UI 版 Drawer 已經改用 Base UI 自己的 Drawer，不再依賴 `vaul`，這個風險因此消失。
- 計算機、子類別圖示格這類記帳 App 特有的版面，仍然要用 shadcn/ui 的按鈕、分頁等組件組合出來，但不再從零手寫基本組件。
- 圖示從 Lucide 改成 Remix Icon（`@remixicon/react`，`components.json` 的 `iconLibrary` 是 `remixicon`）。Lucide 幾乎是 shadcn/ui 和 AI 生成介面的預設，用了容易和其他 App 長得一樣；shadcn/ui 官方支援的另外四套（Phosphor、Tabler、Hugeicons、Remix）在設計比較稿上並排之後，選了造型較方正、厚實的 Remix。Remix Icon 從 v4 起改用自己的 Remix Icon License 1.0，只禁止把圖示當成獨立商品販售，個人 App 不受影響。
- 帳戶 `icon` 欄位裡的值仍是最早用 Lucide 命名的代號（例如 `train-front`），不改資料，由前端 `web/src/icons.tsx` 對應到 Remix 圖示。之後新增子類別圖示時，在那張對照表加一筆即可。
