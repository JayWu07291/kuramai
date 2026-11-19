// seed 產生種子資料的送出（#168、#208）：go run ./cmd/seed -out <檔案>。
// 由重設指令（scripts/reset-db.ts）和接縫 2 的種子資料測試呼叫，在 repo 根目錄執行。資料由規則套件算出，見 seed 套件。
// 檔案是送出的 JSON 陣列，依序送到 `POST /api/commit`：第 i 個（0 開始）的 ledgerVersion 是 i。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"
	// Windows 沒有系統的時區資料庫，Asia/Taipei 要內建在執行檔裡。
	_ "time/tzdata"

	"github.com/JayWu07291/kuramai/seed"
)

func main() {
	defaults := flag.String("defaults", "api/migrations/0005_default_categories.sql", "預設主類別、子類別的 migration")
	out := flag.String("out", "", "寫入送出的 JSON 檔案")
	today := flag.String("today", "", "最後一天（YYYY-MM-DD），空字串表示今天")
	flag.Parse()
	if err := run(*defaults, *out, *today); err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}

func run(defaultsPath, out, today string) error {
	if out == "" {
		return fmt.Errorf("要用 -out 指定寫入的檔案")
	}
	// 「今天」是台灣的日期，和 APP 相同，不看這台電腦的時區。
	taipei, err := time.LoadLocation("Asia/Taipei")
	if err != nil {
		return err
	}
	now := time.Now().In(taipei)
	if today != "" {
		day, err := time.ParseInLocation(time.DateOnly, today, taipei)
		if err != nil {
			return fmt.Errorf("-today 要是 YYYY-MM-DD：%w", err)
		}
		now = day.Add(12 * time.Hour)
	}
	data, err := os.ReadFile(defaultsPath)
	if err != nil {
		return err
	}
	d, err := seed.ParseDefaults(string(data))
	if err != nil {
		return err
	}
	reqs, err := seed.Build(now, d)
	if err != nil {
		return err
	}
	body, err := json.Marshal(reqs)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, body, 0o644); err != nil {
		return err
	}
	var txs, postings, audits int
	for _, r := range reqs {
		txs += len(r.Rows.Transactions)
		postings += len(r.Rows.Postings)
		audits += len(r.Rows.AuditLog)
	}
	fmt.Printf("種子資料：%d 個送出（%d KB），交易列 %d、分錄 %d、稽核紀錄 %d（含修改和連帶交易重送的列）\n",
		len(reqs), len(body)/1024, txs, postings, audits)
	return nil
}
