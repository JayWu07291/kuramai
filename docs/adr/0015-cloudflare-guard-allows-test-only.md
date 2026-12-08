# 防護 hook 攔截非唯讀雲端與正式 CLI 操作

純 Go 實作的防護 hook（`cmd/cloudflare-guard/`，ADR-0041）攔截可能修改 Cloudflare／R2 資源或正式帳本的操作，並一律回 `"ask"`。確定安全的唯讀查詢與測試 CLI 操作交給一般的權限規則。下面是規則背後不明顯的原因。（#148 決定 11、#208、#411）

- **正式環境優先**：指令同時有測試環境和正式環境的字時，hook 當成正式環境。
- **外部 Cloudflare／R2 CLI 非唯讀一律回 `"ask"`**：對 `cf`、`wrangler`、`aws s3`、`aws s3api`、`rclone` 以及目標含 `r2.cloudflarestorage.com` 的 `curl`，非唯讀操作一律回 `"ask"`，不設外部 CLI 測試自動放行例外。`--dry-run` 或 `--help`/`-h` 交給一般的權限規則。
- **Cloudflare MCP 工具分流**：`.mcp.json` 的 Cloudflare MCP 唯讀工具（`docs`、`search`、`whoami`）交給一般的權限規則；`execute` 與其他非唯讀工具一律回 `"ask"`，因為 `execute` 能呼叫任何 Cloudflare API，看不出指向哪個環境。
- **引號裡的字串也當成指令**：`bash -lc "…"`、`pwsh -Command "…"`、`kero send x "…"` 都把指令放在引號裡。hook 不列舉外層的程式。引號裡的指令只要命中風險條件，就把結果變成 `"ask"`。
- **heredoc 內文和訊息參數不當成指令**：commit 訊息、issue 內文和 `cat > f <<'EOF'` 寫的檔案常寫到雲端或 CLI 指令，但不執行它們。11/19 到 11/21 的 17 個 session 中，hook 問了 26 次，其中 24 次是這類文字或讀取腳本的指令。使用者因此不看原因就許可。所以 hook 略過這 2 種文字：`cat > f`、`git commit -F -`、`gh … --body-file -` 讀的 heredoc 內文，以及 `--message`、`--title`、`--body`、`--notes` 的引號值和 `git commit` 中 `-m` 的引號值。略過的條件用白名單，不用黑名單：只列出確定不執行內文的寫法。heredoc 的 delimiter 也必須有引號（`<<'EOF'`）：沒有引號時，shell 執行內文中的 `$(…)` 和反引號。指令中另外有 shell、`eval`、`source`、`xargs` 或直譯器時，hook 照樣判斷全部的 heredoc 內文。訊息參數的值有 `$(` 或反引號時，hook 也照樣判斷，因為 shell 會執行它。
- **串接的指令逐段檢查**：複合指令中只要有任一段命中 `"ask"`，整條指令回 `"ask"`。
- **讀不懂輸入時回 `"ask"`**：Claude Code 或 Antigravity 從 stdin 送來工具呼叫的 JSON。JSON 解析失敗或必要欄位缺失時，hook 回 `"ask"`（fail-closed）。
- **`kuramai` CLI 強制顯式 `--env` 與正式唯讀白名單**：`kuramai` 每個子指令都必須顯式寫 `--env prod` 或 `--env test`（無預設值，不讀環境變數，ADR-0041）。hook 將缺少 `--env test` 或同時出現 `prod` 與 `test` 的 `kuramai` 指令一律當作正式環境判斷。正式環境只將純本機唯讀查詢與帶 `--sync` 的唯讀查詢（只從 R2 拉取、絕不補算與上傳，ADR-0031、ADR-0039）納入唯讀白名單交給一般權限規則；`kuramai sync`、寫入型指令、還原歷史快照、`init`、`pair`、`rotate-key` 與 hook 認不得的子指令一律回 `"ask"`（ADR-0040）。明確指向 `--env test` 且未串接其他雲端寫入指令的單段 `kuramai` 指令交給一般權限規則，不由 hook 強制自動放行。
