package seed

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
)

// rowsPerStatement 是一個 INSERT 最多放的列數：稽核紀錄一列約 200 bytes，一個語句約 10 KB。
const rowsPerStatement = 50

// maxFileBytes 是一個檔案的上限。`cf d1 migrations apply` 把 1 個檔案當成 1 次查詢送出，
// D1 一次查詢最多 100,000 bytes，超過時回 SQLITE_TOOBIG。留一些餘裕給檔頭的註解。
const maxFileBytes = 90_000

// header 是每個檔案的第一行。
const header = "-- 種子資料：go run ./cmd/seed 產生，不要手改（#168）。\n"

// SQLFiles 把送出的列寫成 SQL 檔案，依順序套用到剛套用完 migration 的 D1：和 Worker 寫入送出的結果相同（api/src/commit.ts），
// 帳本版本號是 1（寫入算 1 次送出）。主類別、子類別、標籤已經由 0005 寫入，所以依 id upsert；其他資料表是空的，直接新增。
// 每個檔案最多 maxFileBytes，只在語句的結尾切開。
func SQLFiles(c rules.Commit) []string {
	var files []string
	b := strings.Builder{}
	for _, stmt := range statements(c) {
		if b.Len() > 0 && b.Len()+len(stmt) > maxFileBytes {
			files = append(files, b.String())
			b.Reset()
		}
		if b.Len() == 0 {
			b.WriteString(header)
		}
		b.WriteString(stmt)
	}
	return append(files, b.String())
}

// statements 是寫入送出的列的語句，每個以 ";\n" 結尾。外鍵參照的列（付款帳戶、子類別、店家）先寫。
func statements(c rules.Commit) []string {
	var s []string
	r := c.Rows
	insert(&s, "payment_accounts (id, name, currency, is_cash, icon, sort_order, archived)", "", each(r.PaymentAccounts, func(a rules.PaymentAccountRow) []any {
		return []any{a.ID, a.Name, a.Currency, a.IsCash, a.Icon, a.SortOrder, a.Archived}
	}))
	insert(&s, "categories (id, kind, name, icon, color, sort_order, archived)",
		"ON CONFLICT (id) DO UPDATE SET kind = excluded.kind, name = excluded.name, icon = excluded.icon, color = excluded.color, sort_order = excluded.sort_order, archived = excluded.archived",
		each(r.Categories, func(c rules.CategoryRow) []any {
			return []any{c.ID, string(c.Kind), c.Name, c.Icon, c.Color, c.SortOrder, c.Archived}
		}))
	insert(&s, "subcategories (id, category_id, name, icon, color, sort_order, is_system, archived)",
		"ON CONFLICT (id) DO UPDATE SET category_id = excluded.category_id, name = excluded.name, icon = excluded.icon, color = excluded.color, sort_order = excluded.sort_order, is_system = excluded.is_system, archived = excluded.archived",
		each(r.Subcategories, func(sub rules.SubcategoryRow) []any {
			return []any{sub.ID, sub.CategoryID, sub.Name, sub.Icon, sub.Color, sub.SortOrder, sub.IsSystem, sub.Archived}
		}))
	insert(&s, "tags (id, name, sort_order)", "ON CONFLICT (id) DO UPDATE SET name = excluded.name, sort_order = excluded.sort_order",
		each(r.Tags, func(t rules.TagRow) []any { return []any{t.ID, t.Name, t.SortOrder} }))
	insert(&s, "item_preferences (subcategory_id, item, hidden, updated_at)", "", each(r.ItemPreferences, func(p rules.ItemPreferenceRow) []any {
		return []any{p.SubcategoryID, p.Item, p.Hidden, p.UpdatedAt}
	}))
	insert(&s, "merchants (id, name, last_subcategory_id, last_payment_account_id, last_item)", "", each(r.Merchants, func(m rules.MerchantRow) []any {
		return []any{m.ID, m.Name, m.LastSubcategoryID, m.LastPaymentAccountID, m.LastItem}
	}))
	insert(&s, "transactions (id, kind, date, item, note, payment_method, created_at, updated_at, deleted_at, merchant_id, actual_amount)", "",
		each(r.Transactions, func(t rules.TransactionRow) []any {
			var method *string
			if t.PaymentMethod != nil {
				m := string(*t.PaymentMethod)
				method = &m
			}
			return []any{t.ID, t.Kind, t.Date, t.Item, t.Note, method, t.CreatedAt, t.UpdatedAt, t.DeletedAt, t.MerchantID, t.ActualAmount}
		}))
	insert(&s, "postings (tx_id, payment_account_id, subcategory_id, amount, orig_currency, orig_amount, fx_rate, is_estimate)", "",
		each(r.Postings, func(p rules.PostingRow) []any {
			return []any{p.TxID, p.PaymentAccountID, p.SubcategoryID, p.Amount, p.OrigCurrency, p.OrigAmount, p.FxRate, p.IsEstimate}
		}))
	insert(&s, "audit_log (tx_id, field, old_value, new_value, reason, actor, created_at)", "", each(r.AuditLog, func(a rules.AuditRow) []any {
		return []any{a.TxID, a.Field, a.OldValue, a.NewValue, a.Reason, a.Actor, a.CreatedAt}
	}))
	insert(&s, "monthly_summary (month, payment_account_id, subcategory_id, amount)", "", each(r.MonthlySummary, func(m rules.MonthlySummaryRow) []any {
		return []any{m.Month, m.PaymentAccountID, m.SubcategoryID, m.Amount}
	}))
	return append(s, "UPDATE ledger SET version = 1 WHERE id = 1;\n")
}

func each[T any](rows []T, values func(T) []any) [][]any {
	out := make([][]any, len(rows))
	for i, r := range rows {
		out[i] = values(r)
	}
	return out
}

// insert 寫多列 INSERT，每 rowsPerStatement 列一個語句。conflict 是 upsert 的 ON CONFLICT 子句，空字串表示一般的新增。
func insert(s *[]string, head, conflict string, rows [][]any) {
	for start := 0; start < len(rows); start += rowsPerStatement {
		chunk := rows[start:min(start+rowsPerStatement, len(rows))]
		b := &strings.Builder{}
		fmt.Fprintf(b, "INSERT INTO %s VALUES\n", head)
		for i, row := range chunk {
			literals := make([]string, len(row))
			for j, v := range row {
				literals[j] = literal(v)
			}
			sep := ",\n"
			if i == len(chunk)-1 {
				sep = "\n"
			}
			fmt.Fprintf(b, "  (%s)%s", strings.Join(literals, ", "), sep)
		}
		if conflict != "" {
			fmt.Fprintf(b, "  %s\n", conflict)
		}
		b.WriteString(";\n")
		*s = append(*s, b.String())
	}
}

// literal 是 SQL 的值：nil 指標是 NULL，布林是 0／1，字串用單引號並把單引號重複一次。
func literal(v any) string {
	switch v := v.(type) {
	case string:
		return "'" + strings.ReplaceAll(v, "'", "''") + "'"
	case *string:
		if v == nil {
			return "NULL"
		}
		return literal(*v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case *int64:
		if v == nil {
			return "NULL"
		}
		return literal(*v)
	case *float64:
		if v == nil {
			return "NULL"
		}
		return strconv.FormatFloat(*v, 'g', -1, 64)
	case bool:
		if v {
			return "1"
		}
		return "0"
	}
	panic(fmt.Sprintf("SQL 不支援 %T", v))
}
