package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"
	_ "time/tzdata"

	"github.com/JayWu07291/kuramai/seed"
)

func main() {
	out := flag.String("out", "", "寫入送出的 JSON 檔案")
	today := flag.String("today", "", "最後一天（YYYY-MM-DD），空字串表示今天")
	flag.Parse()
	if err := run(*out, *today); err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}

func run(out, today string) error {
	if out == "" {
		return fmt.Errorf("要用 -out 指定寫入的檔案")
	}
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
	reqs, err := seed.Build(now, seed.DefaultSettings())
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
	var txs int
	for _, r := range reqs {
		txs += len(r.Rows.InsertTransactions) + len(r.Rows.UpdateTransactions)
	}
	fmt.Printf("種子資料：%d 個送出（%d KB），交易列 %d\n", len(reqs), len(body)/1024, txs)
	return nil
}
