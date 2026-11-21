# 本機腳本用 Node 寫，在 Windows 上照樣能跑

`scripts/` 的腳本用 Node 直接執行的 TS 寫，不寫成 `package.json` 的一行指令。使用者在 Windows 上開發，CI 跑在 ubuntu。pnpm 在 Windows 用 `cmd` 執行 script，`GOOS=windows go build` 和 `$(gofmt -l …)` 在 `cmd` 不能用。

## Consequences

Windows 上的限制和腳本的做法：

- **`pnpm` 是 `pnpm.cmd`**：腳本經過 shell 才找得到它。#250 追蹤去掉 shell 的做法。
- **行內 JSON 會壞**：經過 `npx` 的行內 JSON 在 Windows 上會壞掉。`scripts/reset-db.ts` 把 SQL 寫成 JSON 檔，再用 `--body @檔案` 傳給 `cf d1 query`。
- **停止 `cf dev` 必須停整棵程序樹**：只停 `cf` 時，`cf-wrangler.js` 和 `workerd.exe` 繼續執行，port 和 `api/.wrangler/state` 都被占用。腳本用 Node 直接執行 `node_modules/cf/bin/cf`，不經過 pnpm 和 shell，才拿得到程序樹的根。停止時，腳本用 `taskkill /T /F` 停整棵樹。Windows 以外，`cf dev` 自成一個程序群組，腳本對整個群組送訊號。
- **`cf dev` 開著時，Windows 鎖住本機 D1 的檔案**：本機重設前，使用者必須先停掉 `pnpm api:dev`。
- **Windows 沒有系統的時區資料庫**：`cmd/seed` import `time/tzdata`，把 `Asia/Taipei` 內建在執行檔裡。
