// Package sqlitecheck 是 #397 的丟棄用驗證：開資料庫、建表、Transaction 寫入 1 批、Query 讀出，並試插件的限制。
package sqlitecheck

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
)

// Run 在 dir 裡做驗證，回傳每一步的結果。
func Run(ctx context.Context, dir string) (string, error) {
	var b strings.Builder
	path := filepath.Join(dir, "spike.db")
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		return b.String(), fmt.Errorf("open: %w", err)
	}
	defer db.Close()
	fmt.Fprintf(&b, "open %s: ok\n", path)

	if _, err := db.Execute(ctx, "DROP TABLE IF EXISTS tx"); err != nil {
		return b.String(), fmt.Errorf("drop: %w", err)
	}
	if _, err := db.Execute(ctx, "CREATE TABLE tx (id INTEGER PRIMARY KEY, note TEXT NOT NULL, amount INTEGER NOT NULL)"); err != nil {
		return b.String(), fmt.Errorf("create: %w", err)
	}
	b.WriteString("create: ok\n")

	batch := []sqlite.Statement{
		{SQL: "INSERT INTO tx(note, amount) VALUES (?, ?)", Args: []any{"午餐", -120}},
		{SQL: "INSERT INTO tx(note, amount) VALUES (?, ?)", Args: []any{"薪水", 50000}},
		{SQL: "INSERT INTO tx(note, amount) VALUES (?, ?)", Args: []any{"咖啡", -65}},
	}
	if _, err := db.Transaction(ctx, batch); err != nil {
		return b.String(), fmt.Errorf("transaction: %w", err)
	}
	b.WriteString("transaction 3 rows: ok\n")

	rows, err := db.Query(ctx, "SELECT count(*), sum(amount), sqlite_version() FROM tx")
	if err != nil {
		return b.String(), fmt.Errorf("query: %w", err)
	}
	fmt.Fprintf(&b, "query: %v\n", rows.Values)

	// 限制
	probe := func(name, sql string) {
		_, err := db.Execute(ctx, sql)
		fmt.Fprintf(&b, "limit %s: err=%v\n", name, err)
	}
	probe("two statements", "INSERT INTO tx(note, amount) VALUES ('a', 1); INSERT INTO tx(note, amount) VALUES ('b', 2)")
	probe("BEGIN", "BEGIN")
	probe("VACUUM INTO", "VACUUM INTO '"+filepath.Join(dir, "copy.db")+"'")
	probe("ATTACH", "ATTACH '"+filepath.Join(dir, "other.db")+"' AS o")
	probe("VACUUM", "VACUUM")
	probe("PRAGMA journal_mode=WAL", "PRAGMA journal_mode=WAL")
	_, err = db.Query(ctx, "SELECT * FROM tx WHERE note MATCH 'x'")
	fmt.Fprintf(&b, "probe bad sql: err=%v\n", err)
	return b.String(), nil
}
