package ledger

import (
	"context"
	"strings"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

const itemUsageSQL = `WITH used AS (
  SELECT item, date, created_at, orig_amount, orig_currency, account_id, payment_method,
    ROW_NUMBER() OVER (PARTITION BY item ORDER BY created_at DESC, id DESC) AS recency,
    MAX(date) OVER (PARTITION BY item) AS last_date,
    COUNT(*) OVER (PARTITION BY item) AS uses
  FROM transactions
  WHERE deleted_at IS NULL AND kind IN ('expense', 'income') AND item != '' AND subcategory_id = ?
)
SELECT item, last_date, uses, created_at, orig_amount, orig_currency, account_id, payment_method
FROM used WHERE recency = 1 ORDER BY item`

const lastPaymentSQL = `SELECT account_id, payment_method FROM transactions
WHERE deleted_at IS NULL AND kind = ? ORDER BY created_at DESC, id DESC LIMIT 1`

func (s *Store) ItemUsage(ctx context.Context, subcategoryID string) (rules.ItemUsage, error) {
	var out rules.ItemUsage
	err := s.reading(ctx, func(q querier) error {
		rows, err := q.Query(ctx, itemUsageSQL, subcategoryID)
		if err != nil {
			return err
		}
		for _, v := range rows.Values {
			u := rules.ItemUse{
				Item: text(v[0]), LastDate: optText(v[1]), Count: int(integer(v[2])), LastCreatedAt: optText(v[3]),
				LastAmount: optInteger(v[4]), LastCurrency: optText(v[5]), LastPaymentAccountID: optText(v[6]),
			}
			if v[7] != nil {
				m := rules.PaymentMethod(text(v[7]))
				u.LastPaymentMethod = &m
			}
			out.Items = append(out.Items, u)
		}
		for _, kind := range []rules.Kind{rules.KindExpense, rules.KindIncome} {
			rows, err := q.Query(ctx, lastPaymentSQL, string(kind))
			if err != nil {
				return err
			}
			if len(rows.Values) == 0 {
				continue
			}
			last := &rules.LastPayment{PaymentAccountID: text(rows.Values[0][0])}
			if kind == rules.KindExpense {
				last.PaymentMethod = rules.PaymentMethod(text(rows.Values[0][1]))
				out.LastPayment.Expense = last
			} else {
				out.LastPayment.Income = last
			}
		}
		return nil
	})
	return out, err
}

func usesOf(ctx context.Context, q querier, sql string) (rules.Uses, error) {
	u := rules.Uses{Counts: map[string]int{}, LastCreatedAt: map[string]string{}}
	rows, err := q.Query(ctx, sql)
	if err != nil {
		return u, err
	}
	for _, v := range rows.Values {
		u.Counts[text(v[0])] = int(integer(v[1]))
		u.LastCreatedAt[text(v[0])] = text(v[2])
	}
	return u, nil
}

func (s *Store) SubcategoryUses(ctx context.Context) (rules.Uses, error) {
	var out rules.Uses
	err := s.reading(ctx, func(q querier) (err error) {
		out, err = usesOf(ctx, q, `SELECT subcategory_id, COUNT(*), MAX(created_at) FROM transactions
WHERE deleted_at IS NULL AND kind IN ('expense', 'income') GROUP BY 1`)
		return err
	})
	return out, err
}

func (s *Store) MerchantTagUses(ctx context.Context) (rules.MerchantTagUses, error) {
	var out rules.MerchantTagUses
	err := s.reading(ctx, func(q querier) (err error) {
		if out.Merchants, err = usesOf(ctx, q, `SELECT merchant_id, COUNT(*), MAX(created_at) FROM transactions
WHERE deleted_at IS NULL AND merchant_id IS NOT NULL GROUP BY 1`); err != nil {
			return err
		}
		out.Tags, err = usesOf(ctx, q, `SELECT tt.tag_id, COUNT(*), MAX(t.created_at) FROM tx_tags tt JOIN transactions t ON t.id = tt.tx_id
WHERE t.deleted_at IS NULL GROUP BY 1`)
		return err
	})
	return out, err
}

func (s *Store) RecurringList(ctx context.Context) ([]rules.RecurringRule, error) {
	var out []rules.RecurringRule
	err := s.reading(ctx, func(q querier) (err error) {
		out, err = loadRecurringRules(ctx, q)
		return err
	})
	return out, err
}

func (s *Store) HasUserTransactions(ctx context.Context) (bool, error) {
	v, err := s.read(ctx, `SELECT EXISTS (SELECT 1 FROM transactions
WHERE deleted_at IS NULL AND kind IN ('expense', 'income', 'transfer', 'cash_count'))`)
	return flag(v), err
}

func (s *Store) ExportTransactions(ctx context.Context) ([]view.ExportRow, error) {
	var out []view.ExportRow
	err := s.reading(ctx, func(q querier) error {
		txs, err := views(ctx, q, "t.deleted_at IS NULL", "t.date, t.created_at, t.rowid")
		for _, tx := range txs {
			r := tx.Row
			label := tx.AccountName
			if r.ToAccountID != nil {
				label += " -> " + tx.ToAccountName
			}
			out = append(out, view.ExportRow{
				Date: r.Date, Kind: r.Kind, CategoryName: tx.CategoryName, SubcategoryName: tx.SubcategoryName,
				MerchantName: tx.MerchantName, Item: r.Item, TWDAmount: homeAmountOf(r), OrigAmount: r.OrigAmount,
				OrigCurrency: r.OrigCurrency, AccountLabel: label, Tags: strings.Join(tx.TagNames, ", "), Note: deref(r.Note),
			})
		}
		return err
	})
	return out, err
}

func homeAmountOf(r rules.TransactionRow) int64 {
	switch {
	case r.Kind == rules.KindExpense || r.Kind == rules.KindIncome || r.Kind == rules.KindCashCount:
		return r.SubcatAmount
	case r.OrigCurrency == rules.HomeCurrency:
		return r.OrigAmount
	case r.ToOrigCurrency != nil && *r.ToOrigCurrency == rules.HomeCurrency:
		return *r.ToOrigAmount
	}
	return 0
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
