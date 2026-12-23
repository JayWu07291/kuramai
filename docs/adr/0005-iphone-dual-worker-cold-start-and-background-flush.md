# iPhone 採雙 Worker、兩段式冷啟動與退背景寫入保護

iPhone 端將執行佇列拆為 `dbWorker`（本機 SQLite 串行）與 `netWorker`（R2 同步與匯率非同步）。冷啟動採兩段式載入：先讀本機 SQLite 立即顯示畫面，`netWorker` 再同步帳本。帶離場動畫計時器的刪除與封存動作，必須用 `pendingWrite` 追蹤並在退背景前強制送出。

## Considered Options

- **單一 FIFO goroutine 排隊本機與網路工作**：背景 `pushNow()` 或抓匯率會阻塞本機記帳與查詢操作。
- **冷啟動等 `syncPipeline` 完成才首讀本機 DB**：弱網時同步逾時最長 60 秒，App 會卡在載入畫面，違背 Local-First 目標。
- **每次同步或換頁都全量重讀 9 支以上 SQL**：未改 SQLite 的同步與頁面切換改用局部刷新，不全量重讀。

## Consequences

- `dbWorker` 與 `netWorker` 併發後，`Pull()` 下載途中可能與本機 `Commit` 競態。系統必須搭配 `VerifyAndSwap` 的 `expectedVersion` 鎖內檢查（ADR-0003）。
- 動畫期間切背景時，`flush()` 先觸發所有未完成的 `pendingWrite`。此舉防止 650 至 800 ms 的刪除或封存操作靜默遺失。
