# 防護 hook 攔截非唯讀雲端與正式 CLI 操作

純 Go 實作的防護 hook（`cmd/cloudflare-guard/`，ADR-0041）攔截可能修改 Cloudflare／R2 資源或正式帳本的操作，並一律回 `"ask"`。確定安全的唯讀查詢與測試 CLI 操作交給一般的權限規則。下面是規則背後不明顯的原因。（#148 決定 11、#208、#411）

- **正式環境優先**：指令同時有測試環境和正式環境的字時，hook 當成正式環境。
- **外部 Cloudflare／R2 CLI 非唯讀一律回 `"ask"`**：對 `cf`、`wrangler`、`aws s3`、`aws s3api`、`rclone` 以及目標含 `r2.cloudflarestorage.com` 的 `curl`，非唯讀操作一律回 `"ask"`，不設外部 CLI 測試自動放行例外。`--dry-run` 或 `--help`/`-h` 交給一般的權限規則。
- **Cloudflare MCP 工具分流**：`.mcp.json` 的 Cloudflare MCP 唯讀工具（`docs`、`search`、`whoami`）交給一般的權限規則；`execute` 與其他非唯讀工具一律回 `"ask"`，因為 `execute` 能呼叫任何 Cloudflare API，看不出指向哪個環境。
- **引號裡的字串也當成指令**：`bash -lc "…"`、`pwsh -Command "…"`、`kero send x "…"` 都把指令放在引號裡。hook 不列舉外層的程式。引號裡的指令只要命中風險條件，就把結果變成 `"ask"`。
- **heredoc 內文和訊息參數不當成指令**：commit 訊息、issue 內文和 `cat > f <<'EOF'` 寫的檔案常寫到雲端或 CLI 指令，但不執行它們。11/19 到 11/21 的 17 個 session 中，hook 問了 26 次，其中 24 次是這類文字或讀取腳本的指令。使用者因此不看原因就許可。所以 hook 略過這 2 種文字：`cat > f`、`git commit -F -`、`gh … --body-file -` 讀的 heredoc 內文，以及 `--message`、`--title`、`--body`、`--notes` 的引號值和 `git commit` 中 `-m` 的引號值。略過的條件用白名單，不用黑名單：只列出確定不執行內文的寫法。heredoc 的 delimiter 也必須有引號（`<<'EOF'`）：沒有引號時，shell 執行內文中的 `$(…)` 和反引號。指令中另外有 shell、`eval`、`source`、`xargs` 或直譯器時，hook 照樣判斷全部的 heredoc 內文。訊息參數的值有 `$(` 或反引號時，hook 也照樣判斷，因為 shell 會執行它。
- **串接的指令逐段檢查**：複合指令中只要有任一段命中 `"ask"`，整條指令回 `"ask"`。
- **repo 根目錄和 repo 名稱不當成 kuramai CLI**：repo 根目錄和 repo 名稱都含 `kuramai`，例如 `cd E:/…/kuramai`、`gh -R JayWu07291/kuramai`。重放 10 個 session 時，hook 問了 215 次，全部是這類誤擋。所以 hook 判斷每段指令前，先略過以下的值。
  - 段首程式是 `cd` 或 `pushd`，而且第 1 個目錄等於 Claude Code 傳入的 `CLAUDE_PROJECT_DIR` 時，略過這個目錄。前面的 `-L`、`-P`、`--` 跳過。比較前去掉頭尾的引號，並忽略大小寫、結尾斜線、`\` 與 `/` 的差別，`/e/…` 視同 `E:/…`。
  - 段首程式是 `git` 時，略過子指令前面每個等於 `CLAUDE_PROJECT_DIR` 的 `-C` 目錄，包含 `-C…` 黏在一起的寫法。子指令前面只能有這種 `-C`、`--no-pager` 和 `-P`。有其他旗標，或有不等於 `CLAUDE_PROJECT_DIR` 的 `-C` 目錄時，不略過任何值。
  - 段首程式是 `gh`，而且子指令是 `issue`、`pr`、`repo`、`run`、`search`、`label`、`release`、`workflow` 其中之一時，略過每個 `-R`、`--repo` 或 `--repo=` 與它的 `owner/repo` 值。子指令分大小寫，`owner/repo` 比對前去掉頭尾的引號。
  - 找段首程式時，跳過開頭的 `NAME=value`。`NAME=value` 本身照樣判斷。
  - 值含 `$`、反引號、括號、`<`、`>`、`;`、`|`、`&`、`!`、`{`、`}` 時，不略過。同一段的其他字照樣逐字判斷。
  - 指令去掉 heredoc 內文、訊息參數和單引號字串後，如果仍含反引號，或行尾的 `\` 把前後 2 個字接在一起，整條指令都不略過任何值。原因是 hook 切段時，這 2 種寫法會把根目錄切成單獨的字，但 bash 會把前後接成另一個路徑，例如 ``cd <repo 根目錄>`printf /cmd/kuramai` ``。
  - 原因：`cd <repo 根目錄> && X` 和 `git -C <repo 根目錄> X` 的判斷等於 `X` 本身的判斷，而原本的判斷不看工作目錄。`owner/repo` 不會被執行。所以這些例外不放行原本會問的指令。只比對 repo 根目錄，不比對「最後一層叫 kuramai」：`cd …/cmd/kuramai && go run .` 會執行 kuramai CLI，而相對路徑、第 2 個 `cd`、`CDPATH` 和 glob 都看不出最後的工作目錄。
  - 沒有 `CLAUDE_PROJECT_DIR` 時，例如 Antigravity，`cd` 和 `git -C` 都不略過。
  - 曾改用「段首程式在白名單就略過後面的字」。3 輪審查都找到繞過，例如 `git bisect run`、`echo … | sh`、`$(…)`，所以不採用。（#437）
- **讀不懂輸入時回 `"ask"`**：Claude Code 或 Antigravity 從 stdin 送來工具呼叫的 JSON。JSON 解析失敗或必要欄位缺失時，hook 回 `"ask"`（fail-closed）。
- **`kuramai` CLI 強制顯式 `--env` 與正式唯讀白名單**：`kuramai` 每個子指令都必須顯式寫 `--env prod` 或 `--env test`（無預設值，不讀環境變數，ADR-0041）。hook 將缺少 `--env test` 或同時出現 `prod` 與 `test` 的 `kuramai` 指令一律當作正式環境判斷。正式環境只將純本機唯讀查詢與帶 `--sync` 的唯讀查詢（只從 R2 拉取、絕不補算與上傳，ADR-0031、ADR-0039）納入唯讀白名單交給一般權限規則；`kuramai sync`、寫入型指令、還原歷史快照、`init`、`pair`、`rotate-key` 與 hook 認不得的子指令一律回 `"ask"`（ADR-0040）。明確指向 `--env test` 且未串接其他雲端寫入指令的單段 `kuramai` 指令交給一般權限規則，不由 hook 強制自動放行。
