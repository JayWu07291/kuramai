package ledger

import (
	"context"
	"strings"

	"github.com/JayWu07291/kuramai/ledger/view"
)

func (s *Store) HasUserTransactions(ctx context.Context) (bool, error) {
	v, err := s.read(ctx, `SELECT EXISTS (SELECT 1 FROM transactions
WHERE deleted_at IS NULL AND kind IN ('expense', 'income', 'transfer', 'cash_count'))`)
	return flag(v), err
}

func (s *Store) ExportTransactions(ctx context.Context) ([]view.ExportRow, error) {
	var out []view.ExportRow
	err := s.reading(func(q querier) error {
		txs, err := loadViews(ctx, q, "t.deleted_at IS NULL", "t.date, t.created_at, t.id")
		if err != nil {
			return err
		}
		for _, tx := range txs {
			r := tx.Row
			label := tx.AccountName
			if r.ToAccountID != nil {
				label += " -> " + tx.ToAccountName
			}
			note := ""
			if r.Note != nil {
				note = *r.Note
			}
			out = append(out, view.ExportRow{
				Date: r.Date, Kind: r.Kind, CategoryName: tx.CategoryName, SubcategoryName: tx.SubcategoryName,
				MerchantName: tx.MerchantName, Item: r.Item, TWDAmount: r.SubcatAmount, OrigAmount: r.OrigAmount,
				OrigCurrency: r.OrigCurrency, AccountLabel: label, Tags: strings.Join(tx.TagNames, ", "), Note: note,
			})
		}
		return nil
	})
	return out, err
}
