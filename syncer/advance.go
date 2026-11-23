package syncer

import (
	"cmp"
	"encoding/json"
	"net/url"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
)

func changedBy(c rules.Commit, before, after rules.Ledger) func(path string, body json.RawMessage) (json.RawMessage, error) {
	moves := movesOf(c, before, after)
	return func(path string, body json.RawMessage) (json.RawMessage, error) {
		u, err := url.Parse(path)
		if err != nil {
			return nil, err
		}
		month := u.Query().Get("month")
		version, err := json.Marshal(after.Version())
		if err != nil {
			return nil, err
		}
		fields := map[string]json.RawMessage{}
		if err := json.Unmarshal(body, &fields); err != nil {
			return nil, err
		}
		switch u.Path {
		case transactionsPath:
			err = rewrite(fields, "transactions", func(txs []rules.StoredTransaction) []rules.StoredTransaction {
				return monthAfter(txs, month, c, after)
			})
		case monthlySummaryPath:
			err = rewrite(fields, "monthly_summary", func(cells []SummaryCell) []SummaryCell {
				return summaryAfter(cells, month, moves)
			})
		case balancesPath:
			err = rewrite(fields, "balances", func(balances []AccountBalance) []AccountBalance {
				return balancesAfter(balances, moves)
			})
		case paymentAccountsPath:
			err = upsertRows(fields, "payment_accounts", c.Rows.PaymentAccounts, func(r rules.PaymentAccountRow) string { return r.ID })
		case categoriesPath:
			if err = upsertRows(fields, "categories", c.Rows.Categories, func(r rules.CategoryRow) string { return r.ID }); err == nil {
				err = upsertRows(fields, "subcategories", c.Rows.Subcategories, func(r rules.SubcategoryRow) string { return r.ID })
			}
		case merchantsPath:
			err = upsertRows(fields, "merchants", c.Rows.Merchants, func(r rules.MerchantRow) string { return r.ID })
		case tagsPath:
			err = upsertRows(fields, "tags", c.Rows.Tags, func(r rules.TagRow) string { return r.ID })
		case fxCostsPath:
			err = rewritePools(fields, after)
		case openingsPath:
			err = rewriteOpenings(fields, c, after)
		case itemUsagePath:
			err = rewrite(fields, "items", func(items []rules.ItemUse) []rules.ItemUse {
				return itemsAfter(items, u.Query().Get("subcategory"), c.Rows.ItemPreferences)
			})
		}
		if err != nil {
			return nil, err
		}
		fields["ledgerVersion"] = version
		return json.Marshal(fields)
	}
}

func rewrite[T any](fields map[string]json.RawMessage, name string, change func([]T) []T) error {
	var rows []T
	if err := json.Unmarshal(fields[name], &rows); err != nil {
		return err
	}
	var err error
	fields[name], err = json.Marshal(change(rows))
	return err
}

func upsertRows[T any](fields map[string]json.RawMessage, name string, changed []T, id func(T) string) error {
	return rewrite(fields, name, func(rows []T) []T {
		for _, row := range changed {
			if i := slices.IndexFunc(rows, func(r T) bool { return id(r) == id(row) }); i >= 0 {
				rows[i] = row
			} else {
				rows = append(rows, row)
			}
		}
		return rows
	})
}

func monthAfter(txs []rules.StoredTransaction, month string, c rules.Commit, after rules.Ledger) []rules.StoredTransaction {
	for _, row := range c.Rows.Transactions {
		txs = slices.DeleteFunc(txs, func(t rules.StoredTransaction) bool { return t.ID == row.ID })
		if t, ok := after.Transaction(row.ID); ok && t.DeletedAt == nil && monthOf(t.Date) == month {
			txs = append(txs, t)
		}
	}
	slices.SortStableFunc(txs, func(a, b rules.StoredTransaction) int {
		return cmp.Or(cmp.Compare(b.Date, a.Date), cmp.Compare(b.CreatedAt, a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return txs
}

func monthOf(date string) string { return date[:len("2006-01")] }

type move struct {
	month string
	SummaryCell
}

func movesOf(c rules.Commit, before, after rules.Ledger) []move {
	currency := map[string]string{}
	for _, a := range after.Settings().PaymentAccounts {
		currency[a.ID] = a.Currency
	}
	var moves []move
	add := func(t rules.StoredTransaction, ok bool, sign int64) {
		if !ok || t.DeletedAt != nil {
			return
		}
		for _, p := range t.Postings {
			m := move{monthOf(t.Date), SummaryCell{PaymentAccountID: p.PaymentAccountID, SubcategoryID: p.SubcategoryID, Amount: sign * p.Amount}}
			if p.PaymentAccountID != nil && currency[*p.PaymentAccountID] != rules.HomeCurrency {
				var orig int64
				if p.OrigAmount != nil && p.OrigCurrency != nil && *p.OrigCurrency == currency[*p.PaymentAccountID] {
					orig = sign * *p.OrigAmount
				}
				m.OrigAmount = &orig
			}
			moves = append(moves, m)
		}
	}
	for _, row := range c.Rows.Transactions {
		old, existed := before.Transaction(row.ID)
		add(old, existed, -1)
		now, exists := after.Transaction(row.ID)
		add(now, exists, 1)
	}
	return moves
}

func summaryAfter(cells []SummaryCell, month string, moves []move) []SummaryCell {
	for _, m := range moves {
		if m.month != month {
			continue
		}
		i := slices.IndexFunc(cells, func(c SummaryCell) bool {
			return same(c.PaymentAccountID, m.PaymentAccountID) && same(c.SubcategoryID, m.SubcategoryID)
		})
		if i < 0 {
			cells = append(cells, m.SummaryCell)
			continue
		}
		cells[i].Amount += m.Amount
		cells[i].OrigAmount = sum(cells[i].OrigAmount, m.OrigAmount)
	}
	return cells
}

func balancesAfter(balances []AccountBalance, moves []move) []AccountBalance {
	for _, m := range moves {
		if m.PaymentAccountID == nil {
			continue
		}
		i := slices.IndexFunc(balances, func(b AccountBalance) bool { return b.PaymentAccountID == *m.PaymentAccountID })
		if i < 0 {
			continue
		}
		balances[i].Amount += m.Amount
		balances[i].OrigAmount = sum(balances[i].OrigAmount, m.OrigAmount)
	}
	return balances
}

func same(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func sum(a, b *int64) *int64 {
	if a == nil || b == nil {
		return cmp.Or(a, b)
	}
	total := *a + *b
	return &total
}
