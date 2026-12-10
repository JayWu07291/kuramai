package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

const budgetTotalKey = "__total__"

const txColumns = "id, kind, date, item, subcategory_id, account_id, to_account_id, merchant_id, note, payment_method, " +
	"orig_currency, orig_amount, to_orig_currency, to_orig_amount, account_delta, to_account_delta, subcat_amount, " +
	"market_rate, is_estimate, pending_fill, actual_amount, recurring_id, scheduled_date, created_at, updated_at, deleted_at"

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (sqlite.Rows, error)
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func optText(v any) *string {
	if v == nil {
		return nil
	}
	s := text(v)
	return &s
}

func integer(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return 0
}

func optInteger(v any) *int64 {
	if v == nil {
		return nil
	}
	n := integer(v)
	return &n
}

func flag(v any) bool { return integer(v) != 0 }

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableInt(n int) any {
	if n == 0 {
		return nil
	}
	return int64(n)
}

func ptrValue[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func boolValue(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func jsonList[T any](list []T) (string, error) {
	if len(list) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(list)
	return string(b), err
}

func listOf[T any](v any) ([]T, error) {
	var out []T
	if err := json.Unmarshal([]byte(text(v)), &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func scalar(ctx context.Context, q querier, sql string, args ...any) (any, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return nil, fmt.Errorf("查詢沒有結果：%s", sql)
	}
	return rows.Values[0][0], nil
}

func loadSettings(ctx context.Context, q querier) (rules.Settings, error) {
	var s rules.Settings
	rows, err := q.Query(ctx, "SELECT id, name, kind, currency, settlement_account_id, icon, sort_order, archived FROM payment_accounts ORDER BY rowid")
	if err != nil {
		return s, err
	}
	for _, v := range rows.Values {
		s.PaymentAccounts = append(s.PaymentAccounts, rules.PaymentAccount{
			ID: text(v[0]), Name: text(v[1]), Kind: rules.AccountKind(text(v[2])), Currency: text(v[3]),
			SettlementAccountID: text(v[4]), Icon: text(v[5]), SortOrder: int(integer(v[6])), Archived: flag(v[7]),
		})
	}
	if rows, err = q.Query(ctx, "SELECT id, kind, name, icon, sort_order, archived FROM categories ORDER BY rowid"); err != nil {
		return s, err
	}
	for _, v := range rows.Values {
		s.Categories = append(s.Categories, rules.Category{
			ID: text(v[0]), Kind: rules.Kind(text(v[1])), Name: text(v[2]), Icon: text(v[3]), SortOrder: int(integer(v[4])), Archived: flag(v[5]),
		})
	}
	if rows, err = q.Query(ctx, "SELECT id, category_id, kind, name, icon, swatch, sort_order, is_system, archived FROM subcategories ORDER BY rowid"); err != nil {
		return s, err
	}
	for _, v := range rows.Values {
		s.Subcategories = append(s.Subcategories, rules.Subcategory{
			ID: text(v[0]), CategoryID: text(v[1]), Kind: rules.Kind(text(v[2])), Name: text(v[3]), Icon: text(v[4]),
			Swatch: int(integer(v[5])), SortOrder: int(integer(v[6])), IsSystem: flag(v[7]), Archived: flag(v[8]),
		})
	}
	if rows, err = q.Query(ctx, "SELECT id, name FROM tags ORDER BY rowid"); err != nil {
		return s, err
	}
	for _, v := range rows.Values {
		s.Tags = append(s.Tags, rules.Tag{ID: text(v[0]), Name: text(v[1])})
	}
	if rows, err = q.Query(ctx, "SELECT id, name, last_subcategory_id, last_payment_account_id, last_item FROM merchants ORDER BY rowid"); err != nil {
		return s, err
	}
	for _, v := range rows.Values {
		s.Merchants = append(s.Merchants, rules.Merchant{
			ID: text(v[0]), Name: text(v[1]),
			Last: rules.Prefill{SubcategoryID: text(v[2]), PaymentAccountID: text(v[3]), Item: text(v[4])},
		})
	}
	if s.RecurringRules, err = loadRecurringRules(ctx, q); err != nil {
		return s, err
	}
	if rows, err = q.Query(ctx, "SELECT category_id, amount FROM budgets ORDER BY category_id"); err != nil {
		return s, err
	}
	for _, v := range rows.Values {
		if id := text(v[0]); id == budgetTotalKey {
			s.Budget.Total = integer(v[1])
		} else {
			if s.Budget.ByCategory == nil {
				s.Budget.ByCategory = map[string]int64{}
			}
			s.Budget.ByCategory[id] = integer(v[1])
		}
	}
	return s, nil
}

func loadRecurringRules(ctx context.Context, q querier) ([]rules.RecurringRule, error) {
	rows, err := q.Query(ctx, `SELECT id, kind, subcategory_id, account_id, to_account_id, payment_method, merchant_id, item, amount, currency,
  tag_ids_json, note, freq, interval_n, weekdays_json, month_days_json, year_month, year_day, start_date, end_kind,
  end_date, end_count, stopped, resumed_from, last_generated, generated_count
FROM recurring_rules ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	var out []rules.RecurringRule
	for _, v := range rows.Values {
		r := rules.RecurringRule{
			ID: text(v[0]), Kind: rules.Kind(text(v[1])), SubcategoryID: text(v[2]), AccountID: text(v[3]), ToAccountID: text(v[4]),
			PaymentMethod: rules.PaymentMethod(text(v[5])), MerchantID: text(v[6]), Item: text(v[7]), Amount: integer(v[8]), Currency: text(v[9]),
			Note: text(v[11]), Freq: rules.RecurringFreq(text(v[12])), Interval: int(integer(v[13])),
			YearMonth: int(integer(v[16])), YearDay: int(integer(v[17])), StartDate: text(v[18]), EndKind: rules.RecurringEndKind(text(v[19])),
			EndDate: text(v[20]), EndCount: int(integer(v[21])), Stopped: flag(v[22]), ResumedFrom: text(v[23]), LastGenerated: text(v[24]),
			GeneratedCount: int(integer(v[25])),
		}
		if r.TagIDs, err = listOf[string](v[10]); err != nil {
			return nil, fmt.Errorf("定期交易 %s 的標籤：%w", r.ID, err)
		}
		if r.Weekdays, err = listOf[int](v[14]); err != nil {
			return nil, fmt.Errorf("定期交易 %s 的星期：%w", r.ID, err)
		}
		if r.MonthDays, err = listOf[int](v[15]); err != nil {
			return nil, fmt.Errorf("定期交易 %s 的日期：%w", r.ID, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func settingsStatements(r rules.Rows) ([]sqlite.Statement, error) {
	var out []sqlite.Statement
	add := func(sql string, args ...any) { out = append(out, sqlite.Statement{SQL: sql, Args: args}) }
	for _, a := range r.PaymentAccounts {
		add(`INSERT INTO payment_accounts (id, name, kind, currency, settlement_account_id, icon, sort_order, archived)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET name = excluded.name, kind = excluded.kind, currency = excluded.currency,
  settlement_account_id = excluded.settlement_account_id, icon = excluded.icon, sort_order = excluded.sort_order, archived = excluded.archived`,
			a.ID, a.Name, string(a.Kind), a.Currency, nullable(a.SettlementAccountID), nullable(a.Icon), int64(a.SortOrder), boolValue(a.Archived))
	}
	for _, c := range r.Categories {
		add(`INSERT INTO categories (id, kind, name, icon, sort_order, archived) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET kind = excluded.kind, name = excluded.name, icon = excluded.icon, sort_order = excluded.sort_order, archived = excluded.archived`,
			c.ID, string(c.Kind), c.Name, nullable(c.Icon), int64(c.SortOrder), boolValue(c.Archived))
	}
	for _, s := range r.Subcategories {
		add(`INSERT INTO subcategories (id, category_id, kind, name, icon, swatch, sort_order, is_system, archived) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET category_id = excluded.category_id, kind = excluded.kind, name = excluded.name, icon = excluded.icon,
  swatch = excluded.swatch, sort_order = excluded.sort_order, is_system = excluded.is_system, archived = excluded.archived`,
			s.ID, s.CategoryID, string(s.Kind), s.Name, nullable(s.Icon), int64(s.Swatch), int64(s.SortOrder), boolValue(s.IsSystem), boolValue(s.Archived))
	}
	for _, t := range r.Tags {
		add("INSERT INTO tags (id, name) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET name = excluded.name", t.ID, t.Name)
	}
	for _, m := range r.Merchants {
		add(`INSERT INTO merchants (id, name, last_subcategory_id, last_payment_account_id, last_item) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET name = excluded.name, last_subcategory_id = excluded.last_subcategory_id,
  last_payment_account_id = excluded.last_payment_account_id, last_item = excluded.last_item`,
			m.ID, m.Name, nullable(m.Last.SubcategoryID), nullable(m.Last.PaymentAccountID), nullable(m.Last.Item))
	}
	for _, rule := range r.RecurringRules {
		args, err := recurringArgs(rule)
		if err != nil {
			return nil, err
		}
		add(`INSERT INTO recurring_rules (id, kind, subcategory_id, account_id, to_account_id, payment_method, merchant_id, item, amount, currency,
  tag_ids_json, note, freq, interval_n, weekdays_json, month_days_json, year_month, year_day, start_date, end_kind,
  end_date, end_count, stopped, resumed_from, last_generated, generated_count)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET kind = excluded.kind, subcategory_id = excluded.subcategory_id, account_id = excluded.account_id,
  to_account_id = excluded.to_account_id, payment_method = excluded.payment_method, merchant_id = excluded.merchant_id,
  item = excluded.item, amount = excluded.amount, currency = excluded.currency, tag_ids_json = excluded.tag_ids_json,
  note = excluded.note, freq = excluded.freq, interval_n = excluded.interval_n, weekdays_json = excluded.weekdays_json,
  month_days_json = excluded.month_days_json, year_month = excluded.year_month, year_day = excluded.year_day,
  start_date = excluded.start_date, end_kind = excluded.end_kind, end_date = excluded.end_date, end_count = excluded.end_count,
  stopped = excluded.stopped, resumed_from = excluded.resumed_from, last_generated = excluded.last_generated,
  generated_count = excluded.generated_count`, args...)
	}
	if b := r.Budget; b != nil {
		add("DELETE FROM budgets")
		if b.Total > 0 {
			add("INSERT INTO budgets (category_id, amount) VALUES (?, ?)", budgetTotalKey, b.Total)
		}
		for _, id := range slices.Sorted(maps.Keys(b.ByCategory)) {
			if amount := b.ByCategory[id]; amount > 0 {
				add("INSERT INTO budgets (category_id, amount) VALUES (?, ?)", id, amount)
			}
		}
	}
	return out, nil
}

func recurringArgs(r rules.RecurringRule) ([]any, error) {
	tags, err := jsonList(r.TagIDs)
	if err != nil {
		return nil, err
	}
	weekdays, err := jsonList(r.Weekdays)
	if err != nil {
		return nil, err
	}
	monthDays, err := jsonList(r.MonthDays)
	if err != nil {
		return nil, err
	}
	return []any{
		r.ID, string(r.Kind), nullable(r.SubcategoryID), r.AccountID, nullable(r.ToAccountID), nullable(string(r.PaymentMethod)),
		nullable(r.MerchantID), r.Item, r.Amount, r.Currency, tags, nullable(r.Note), string(r.Freq), int64(r.Interval),
		weekdays, monthDays, nullableInt(r.YearMonth), nullableInt(r.YearDay), r.StartDate, string(r.EndKind),
		nullable(r.EndDate), nullableInt(r.EndCount), boolValue(r.Stopped), nullable(r.ResumedFrom), nullable(r.LastGenerated),
		int64(r.GeneratedCount),
	}, nil
}

func txArgs(r rules.TransactionRow) []any {
	var rate any
	if r.MarketRate != nil {
		rate = float64(*r.MarketRate)
	}
	var method any
	if r.PaymentMethod != nil {
		method = string(*r.PaymentMethod)
	}
	return []any{
		r.ID, string(r.Kind), r.Date, r.Item, ptrValue(r.SubcategoryID), r.AccountID, ptrValue(r.ToAccountID), ptrValue(r.MerchantID),
		ptrValue(r.Note), method, r.OrigCurrency, r.OrigAmount, ptrValue(r.ToOrigCurrency), ptrValue(r.ToOrigAmount),
		r.AccountDelta, ptrValue(r.ToAccountDelta), r.SubcatAmount, rate, boolValue(r.IsEstimate), boolValue(r.PendingFill),
		ptrValue(r.ActualAmount), ptrValue(r.RecurringID), ptrValue(r.ScheduledDate), r.CreatedAt, r.UpdatedAt, ptrValue(r.DeletedAt),
	}
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

var (
	insertTxSQL = "INSERT INTO transactions (" + txColumns + ") VALUES (" + placeholders(26) + ")"
	updateTxSQL = "INSERT INTO transactions (" + txColumns + ") VALUES (" + placeholders(26) + ") ON CONFLICT(id) DO UPDATE SET " + updateSet()
)

func updateSet() string {
	var parts []string
	for c := range strings.SplitSeq(txColumns, ", ") {
		if c != "id" {
			parts = append(parts, c+" = excluded."+c)
		}
	}
	return strings.Join(parts, ", ")
}

func rowStatements(r rules.Rows) []sqlite.Statement {
	var out []sqlite.Statement
	for _, row := range r.InsertTransactions {
		out = append(out, sqlite.Statement{SQL: insertTxSQL, Args: txArgs(row)})
	}
	for _, row := range r.UpdateTransactions {
		out = append(out, sqlite.Statement{SQL: updateTxSQL, Args: txArgs(row)})
	}
	for _, id := range slices.Sorted(maps.Keys(r.TxTags)) {
		out = append(out, sqlite.Statement{SQL: "DELETE FROM tx_tags WHERE tx_id = ?", Args: []any{id}})
		for _, tag := range r.TxTags[id] {
			out = append(out, sqlite.Statement{SQL: "INSERT INTO tx_tags (tx_id, tag_id) VALUES (?, ?)", Args: []any{id, tag}})
		}
	}
	return out
}

func scanTx(v []any) rules.TransactionRow {
	r := rules.TransactionRow{
		ID: text(v[0]), Kind: rules.Kind(text(v[1])), Date: text(v[2]), Item: text(v[3]), SubcategoryID: optText(v[4]),
		AccountID: text(v[5]), ToAccountID: optText(v[6]), MerchantID: optText(v[7]), Note: optText(v[8]),
		OrigCurrency: text(v[10]), OrigAmount: integer(v[11]), ToOrigCurrency: optText(v[12]), ToOrigAmount: optInteger(v[13]),
		AccountDelta: integer(v[14]), ToAccountDelta: optInteger(v[15]), SubcatAmount: integer(v[16]),
		IsEstimate: flag(v[18]), PendingFill: flag(v[19]), ActualAmount: optInteger(v[20]), RecurringID: optText(v[21]),
		ScheduledDate: optText(v[22]), CreatedAt: text(v[23]), UpdatedAt: text(v[24]), DeletedAt: optText(v[25]),
	}
	if v[9] != nil {
		m := rules.PaymentMethod(text(v[9]))
		r.PaymentMethod = &m
	}
	if f, ok := v[17].(float64); ok {
		rate := rules.Rate(f)
		r.MarketRate = &rate
	} else if v[17] != nil {
		rate := rules.Rate(integer(v[17]))
		r.MarketRate = &rate
	}
	return r
}

func loadTxs(ctx context.Context, q querier, where string, args ...any) ([]rules.TransactionRow, error) {
	rows, err := q.Query(ctx, "SELECT "+txColumns+" FROM transactions WHERE "+where+" ORDER BY date, created_at, id", args...)
	if err != nil {
		return nil, err
	}
	out := make([]rules.TransactionRow, len(rows.Values))
	index := map[string]int{}
	for i, v := range rows.Values {
		out[i] = scanTx(v)
		index[out[i].ID] = i
	}
	if len(out) == 0 {
		return out, nil
	}
	tags, err := q.Query(ctx, "SELECT tx_id, tag_id FROM tx_tags WHERE tx_id IN (SELECT id FROM transactions WHERE "+where+") ORDER BY rowid", args...)
	if err != nil {
		return nil, err
	}
	for _, v := range tags.Values {
		if i, ok := index[text(v[0])]; ok {
			out[i].TagIDs = append(out[i].TagIDs, text(v[1]))
		}
	}
	return out, nil
}
