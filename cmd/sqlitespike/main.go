// sqlitespike 是 #397 的丟棄用 CLI：不啟動 mygo.App，直接呼叫 sqlite.Open。
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/JayWu07291/kuramai/spike/sqlitecheck"
)

func main() {
	dir, err := os.MkdirTemp("", "sqlitespike")
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	out, err := sqlitecheck.Run(context.Background(), dir)
	fmt.Print(out)
	if err != nil {
		fmt.Println("FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("PASS")
}
