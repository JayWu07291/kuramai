# Cloudflare 防護 hook 只放行明確指向測試環境的指令

`scripts/cloudflare-guard/rules.ts` 只對明確指向測試環境的 Cloudflare 指令回 `"allow"`，可能碰到正式環境的指令一律回 `"ask"`。`"allow"` 會略過一般的權限提示，所以放行的條件必須比要問的條件嚴。下面是規則背後不明顯的原因。（#148 決定 11、#208）

- **正式環境優先**：指令同時有測試環境和正式環境的字時，hook 當成正式環境。
- **D1 的 ID 從本機非追蹤檔讀取**：實際的正式和測試 D1 ID 存在 git 不追蹤的 `api/.environments.local.json`（ADR-0036）。檔案不存在或損壞時，hook 只認得環境名稱，任何遠端 D1 UUID 一律回 `"ask"`。
- **D1 的 ID 不分寫法**：`cf` 也收去掉連字號的 32 個十六進位字元，大小寫也可以不同。比對前，hook 把字轉成小寫並去掉連字號。
- **`cf d1` 看 ID，不看 `--mode`**：`--mode` 只決定 `cf` 讀哪份設定。`cf d1` 操作的是參數中的 ID。所以 hook 把測試 D1 以外的 ID 都當成正式環境。
- **Wrangler 一律回 `"ask"`**：測試環境只用 `cf`。Wrangler 不讀 `api/cloudflare.config.ts` 的 `--mode`，所以 hook 從指令看不出 Wrangler 指向哪個環境。
- **`cf zero-trust` 寫了測試環境也回 `"ask"`**：Access 的應用程式、policy 和 service token 在 2 個環境共用的帳號。指令中的名稱看不出影響哪個環境的登入。hook 用 `zero-trust` 之後第 1 個認得的動詞判斷。參數剛好叫 `list` 或 `get` 時，hook 不得把寫入的指令當成唯讀。hook 認不得動詞時，回 `"ask"`。
- **引號裡的字串也當成指令**：`bash -lc "…"`、`pwsh -Command "…"`、`kero send x "…"` 都把指令放在引號裡。hook 不列舉外層的程式。引號裡的指令只能把結果變成 `"ask"`，不擋外層的 `"allow"`，例如 `--sql "SELECT 1"`。
- **heredoc 內文和訊息參數不當成指令**：commit 訊息、issue 內文和 `cat > f <<'EOF'` 寫的檔案常寫到 Cloudflare 指令，但不執行它們。11/19 到 11/21 的 17 個 session 中，hook 問了 26 次，其中 24 次是這類文字或讀取腳本的指令。使用者因此不看原因就許可。所以 hook 略過這 2 種文字：`cat > f`、`git commit -F -`、`gh … --body-file -` 讀的 heredoc 內文，以及 `--message`、`--title`、`--body`、`--notes` 的引號值和 `git commit` 中 `-m` 的引號值。`cf` 的 `-m` 是 `--mode`，所以 hook 只在 `git commit` 中略過 `-m`。略過的條件用白名單，不用黑名單：只列出確定不執行內文的寫法。heredoc 的 delimiter 也必須有引號（`<<'EOF'`）：沒有引號時，shell 執行內文中的 `$(…)` 和反引號。黑名單的版本在 review 中找到 18 種漏掉正式環境指令的寫法，例如 `bash<<EOF`、`eval "$(cat <<EOF …)"`、先寫 `x.sh` 再執行。指令中另外有 shell、`eval`、`source`、`xargs` 或直譯器時，hook 照樣判斷全部的 heredoc 內文。訊息參數的值有 `$(` 或反引號時，hook 也照樣判斷，因為 shell 會執行它。
- **部署和重設腳本要被執行才算**：`cat scripts/deploy.ts` 只讀檔案。腳本是指令本身（`./scripts/deploy.ts`），或前面有 `node`、`tsx`、`bun`、`deno`、`ts-node`、`vite-node` 時，hook 才把 `deploy.ts` 和 `reset-db.ts` 當成雲端操作。
- **串接的指令每一段都必須放行**：測試環境的指令串了其他指令時，hook 交給一般的權限規則。
- **`pnpm deploy:prod` 和 Cloudflare MCP 的 `execute` 一律回 `"ask"`**：正式部署只用 `pnpm deploy:prod`。MCP 的 `execute` 能呼叫任何 Cloudflare API，看不出指向哪個環境。
- **`--dry-run` 交給一般的權限規則**：它只在本機建置和檢查，不上傳。
- **`reset-db.ts local` 交給一般的權限規則**：只寫 `local` 時，重設腳本只碰本機 D1。
- **讀不懂輸入時回 `"ask"`**：Claude Code 或 Antigravity 從 stdin 送來工具呼叫的 JSON。JSON 解析失敗時，hook 回 `"ask"`。
- **`kuramai` 指令另有唯讀白名單**：CLI 連到正式環境的子指令，只有確定唯讀的白名單交給一般的權限規則，其他的（包含 hook 認不得的）回 `"ask"`。理由見 ADR-0035。
