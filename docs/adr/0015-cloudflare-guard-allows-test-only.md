# Cloudflare 防護 hook 只放行明確指向測試環境的指令

`.claude/hooks/cloudflare-guard.ts` 只放行明確指向測試環境的 Cloudflare 指令。可能碰到正式環境的指令一律回 `"ask"`。和 Cloudflare 無關的指令交給一般的權限規則。`"allow"` 會略過一般的權限提示，所以放行的條件必須比擋下的條件嚴。（#148 決定 11、#208）

判斷規則和指令清單在 `docs/agents/cloudflare-cli.md` 的 Hook 節。下面是規則背後不明顯的原因。

- **正式環境優先**：指令同時有測試環境和正式環境的字時，當成正式環境。正式環境的字包含舊 Worker 的 `ledger`。
- **D1 的 ID 不分寫法**：`cf` 也收去掉連字號的 32 個十六進位字元，大小寫也可以不同。比對前，hook 把字轉成小寫並去掉連字號。
- **`cf d1` 看 ID，不看 `--mode`**：`--mode` 只決定 `cf` 讀哪份設定。`cf d1` 操作的是參數中的 ID。所以測試 D1 以外的 ID 都當成正式環境。
- **Wrangler 一律要問**：測試環境只用 `cf`。`wrangler.jsonc` 沒有 `--env` 指定的環境時，Wrangler 沿用正式的 `ledger` 設定。
- **`cf zero-trust` 寫了測試環境也要問**：Access 的應用程式、policy 和 service token 在 2 個環境共用的帳號。指令中的名稱看不出影響哪個環境的登入。hook 找 `zero-trust` 之後第一個認得的動詞。參數剛好叫 `list` 或 `get` 時，hook 不得把寫入的指令當成唯讀。認不得動詞時要問。
- **引號裡的字串也當成指令**：`bash -lc "…"`、`pwsh -Command "…"`、`kero send x "…"` 都把指令放在引號裡。hook 不列舉外層的程式。引號裡的指令只能把結果變成 `"ask"`，不擋外層的 `"allow"`，例如 `--sql "SELECT 1"`。
- **串接的指令每一段都要放行**：測試環境的指令串了其他指令時，交給一般的權限規則。
- **`pnpm deploy:prod` 和 Cloudflare MCP 的 `execute` 一律要問**：正式部署只用 `pnpm deploy:prod`。MCP 的 `execute` 能呼叫任何 Cloudflare API，看不出指向哪個環境。
- **`--dry-run` 交給一般的權限規則**：它只在本機建置和檢查，不上傳。
- **`reset-db.ts local` 交給一般的權限規則**：只寫 `local` 時，重設腳本只碰本機 D1。
- **讀不懂輸入時要問**：Claude Code 從 stdin 送來工具呼叫的 JSON。JSON 解析失敗時，hook 回 `"ask"`。

## Considered Options

- **列出要擋的正式環境指令**：沒寫環境的指令會被放行。`cf` 沒寫 `--mode` 時讀預設設定，碰到的環境看不出來。
