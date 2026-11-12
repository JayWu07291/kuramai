// seed 產生種子資料的 SQL 檔案（#168）：go run ./cmd/seed -dir <目錄>。
// 由重設指令（scripts/reset-db.ts）呼叫，在 repo 根目錄執行。資料由規則套件算出，見 seed 套件。
// 檔名是 0001_seed.sql、0002_seed.sql……：重設指令把目錄當成另一個 migrations 目錄，依檔名順序套用。
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"
	// Windows 沒有系統的時區資料庫，Asia/Taipei 要內建在執行檔裡。
	_ "time/tzdata"

	"github.com/JayWu07291/kuramai/seed"
)

func main() {
	defaults := flag.String("defaults", "api/migrations/0005_default_categories.sql", "預設主類別、子類別的 migration")
	dir := flag.String("dir", "", "寫入 SQL 檔案的目錄（要已經存在）")
	today := flag.String("today", "", "最後一天（YYYY-MM-DD），空字串表示今天")
	flag.Parse()
	if err := run(*defaults, *dir, *today); err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}

func run(defaultsPath, dir, today string) error {
	if dir == "" {
		return fmt.Errorf("要用 -dir 指定寫入的目錄")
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
	commit, err := seed.Build(now, d)
	if err != nil {
		return err
	}
	files := seed.SQLFiles(commit)
	for i, sql := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%04d_seed.sql", i+1)), []byte(sql), 0o644); err != nil {
			return err
		}
	}
	r := commit.Rows
	fmt.Printf("種子資料（%d 個檔案）：交易 %d、分錄 %d、稽核紀錄 %d、月彙總 %d、店家 %d、付款帳戶 %d、主類別 %d 列\n",
		len(files), len(r.Transactions), len(r.Postings), len(r.AuditLog), len(r.MonthlySummary), len(r.Merchants), len(r.PaymentAccounts), len(r.Categories))
	return nil
}
