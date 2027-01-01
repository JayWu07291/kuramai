package ledger

import (
	"context"
	"strings"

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

const merchantUsesSQL = `SELECT merchant_id, COUNT(*),
  MAX(CASE WHEN kind IN ('expense', 'income') THEN created_at || char(0) || id END),
  subcategory_id, account_id, payment_method, item
FROM transactions
WHERE deleted_at IS NULL AND merchant_id IS NOT NULL
GROUP BY merchant_id`

func (s *Store) ItemUsage(ctx context.Context, subcategoryID string) (rules.ItemUsage, error) {
	var out rules.ItemUsage
	err := s.reading(func(q querier) error {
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
	err := s.reading(func(q querier) (err error) {
		out, err = usesOf(ctx, q, `SELECT subcategory_id, COUNT(*), MAX(created_at) FROM transactions
WHERE deleted_at IS NULL AND kind IN ('expense', 'income') GROUP BY 1`)
		return err
	})
	return out, err
}

func merchantUses(ctx context.Context, q querier) (rules.Uses, map[string]rules.Prefill, error) {
	uses := rules.Uses{Counts: map[string]int{}, LastCreatedAt: map[string]string{}}
	last := map[string]rules.Prefill{}
	rows, err := q.Query(ctx, merchantUsesSQL)
	if err != nil {
		return uses, last, err
	}
	for _, v := range rows.Values {
		id := text(v[0])
		uses.Counts[id] = int(integer(v[1]))
		if v[2] == nil {
			continue
		}
		createdAt, _, _ := strings.Cut(text(v[2]), "\x00")
		uses.LastCreatedAt[id] = createdAt
		last[id] = rules.Prefill{
			SubcategoryID: text(v[3]), PaymentAccountID: text(v[4]), PaymentMethod: rules.PaymentMethod(text(v[5])), Item: text(v[6]),
		}
	}
	return uses, last, nil
}

func (s *Store) MerchantTagUses(ctx context.Context) (rules.MerchantTagUses, error) {
	var out rules.MerchantTagUses
	err := s.reading(func(q querier) (err error) {
		if out.Merchants, out.MerchantLast, err = merchantUses(ctx, q); err != nil {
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
	err := s.reading(func(q querier) (err error) {
		out, err = loadRecurringRules(ctx, q)
		return err
	})
	return out, err
}
