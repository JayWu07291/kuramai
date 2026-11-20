# 平滑圓角用 figma-squircle 算路徑、clip-path 裁切

> **被 [ADR-0014](0014-mygo-native-apps-upstream-sidestore.md) 取代**：iPhone 和 Windows 改用 MyGO 原生 APP。這份 ADR 只適用於 PWA，改版上線時和 PWA 一起刪除。

使用者希望介面的圓角和 iOS 一樣平滑（squircle），而且主要在 iPhone 上用。CSS 已經有標準寫法 `corner-shape: squircle`，Chrome 和 Edge 從 139 版開始支援；但 iOS 上所有瀏覽器都用 WebKit，WebKit 目前只在 Safari Technology Preview 有實驗性支援，正式版還不支援，也沒有公布時程。因此決定用 `figma-squircle` 依元素的實際尺寸算出平滑路徑（平滑度 0.6，接近 iOS），再用 `clip-path: path()` 裁切，iPhone 上現在就看得到平滑圓角。

## Considered Options

- **只用 `corner-shape: squircle`，再加大一般圓角當備案**：只要一行 CSS，Safari 支援後 iPhone 會自動變成平滑圓角；但在那之前，主要使用的 iPhone 上只看得到一般圓角。
- **CSS Houdini 的 paint worklet**：Safari 不支援，iPhone 一樣看不到。
- **SVG 底圖或 mask-image**：一樣要依尺寸產生路徑，效果和 clip-path 差不多，又多一層圖片處理。

## Consequences

- 每個要平滑圓角的元素，都用 `ResizeObserver` 量尺寸，尺寸一變就重算路徑。
- `clip-path` 會把元素外面的東西裁掉，CSS 的 `border`、`outline` 和 shadcn/ui 的 focus ring 都看不到。所以選中框、聚焦框、虛線框要改用 SVG 沿同一條路徑畫，線畫成兩倍粗，被裁掉一半後剛好是想要的粗細。
- shadcn/ui 的按鈕會把沒有寫 `size-*` 的 SVG 縮成 16px，畫框用的 SVG 要加 `size-full`。
- 平滑圓角不用陰影來表現層次，這點和 02 帳本紙「層次靠底色、不靠陰影」的規則一致。
- 等 WebKit 正式支援 `corner-shape` 後，可以改回純 CSS，拿掉 `figma-squircle` 和量尺寸的程式。
