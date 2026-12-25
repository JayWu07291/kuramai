package ledger

import (
	"context"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/ledger/view"
)

const viewFrom = ` FROM transactions t
LEFT JOIN subcategories s ON s.id = t.subcategory_id
LEFT JOIN categories c ON c.id = s.category_id
LEFT JOIN payment_accounts a ON a.id = t.account_id
LEFT JOIN payment_accounts ta ON ta.id = t.to_account_id
LEFT JOIN merchants m ON m.id = t.merchant_id`

const signedSQL = "CASE s.kind WHEN 'income' THEN t.subcat_amount WHEN 'expense' THEN -t.subcat_amount ELSE 0 END"

var viewColumns = func() string {
	var cols []string
	for c := range strings.SplitSeq(txColumns, ", ") {
		cols = append(cols, "t."+c)
	}
	return strings.Join(cols, ", ") + ", s.category_id, c.name, s.name, s.icon, s.swatch, a.name, ta.name, m.name, " + signedSQL
}()

func (s *Store) reading(fn func(q querier) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.conn()
	if err != nil {
		return err
	}
	var q querier = db
	if s.wrapQuerier != nil {
		q = s.wrapQuerier(db)
	}
	return fn(q)
}

type txView struct {
	view.TransactionView
	net int64
}

func viewsOf(txs []txView) []view.TransactionView {
	out := make([]view.TransactionView, len(txs))
	for i, tx := range txs {
		out[i] = tx.TransactionView
	}
	return out
}

func loadViews(ctx context.Context, q querier, where, order string, args ...any) ([]txView, error) {
	rows, err := q.Query(ctx, "SELECT "+viewColumns+viewFrom+" WHERE "+where+" ORDER BY "+order, args...)
	if err != nil {
		return nil, err
	}
	out := make([]txView, len(rows.Values))
	index := map[string]int{}
	var ids []any
	for i, v := range rows.Values {
		n := len(v) - 9
		out[i].net = integer(v[n+8])
		out[i].TransactionView = view.TransactionView{
			Row: scanTx(v[:n]), CategoryID: text(v[n]), CategoryName: text(v[n+1]), SubcategoryName: text(v[n+2]),
			SubcategoryIcon: text(v[n+3]), Swatch: int(integer(v[n+4])), AccountName: text(v[n+5]), ToAccountName: text(v[n+6]),
			MerchantName: text(v[n+7]),
		}
		index[out[i].Row.ID] = i
		ids = append(ids, out[i].Row.ID)
	}
	for chunk := range slices.Chunk(ids, 500) {
		tags, err := q.Query(ctx, "SELECT tt.tx_id, tt.tag_id, g.name FROM tx_tags tt JOIN tags g ON g.id = tt.tag_id WHERE tt.tx_id IN ("+placeholders(len(chunk))+") ORDER BY tt.rowid", chunk...)
		if err != nil {
			return nil, err
		}
		for _, v := range tags.Values {
			tv := &out[index[text(v[0])]]
			tv.Row.TagIDs = append(tv.Row.TagIDs, text(v[1]))
			tv.TagNames = append(tv.TagNames, text(v[2]))
		}
	}
	return out, nil
}

const (
	newestFirst          = "t.date DESC, t.created_at DESC, t.id DESC"
	liveNonOpeningWhere  = "t.deleted_at IS NULL AND t.kind != 'opening_balance'"
	monthNonOpeningWhere = liveNonOpeningWhere + " AND t.date BETWEEN ? AND ?"
)

func (s *Store) HomeMonth(ctx context.Context, month string) (view.HomeMonthData, error) {
	var out view.HomeMonthData
	err := s.reading(func(q querier) error {
		var err error
		out, err = homeMonth(ctx, q, month)
		return err
	})
	return out, err
}

func homeMonth(ctx context.Context, q querier, month string) (view.HomeMonthData, error) {
	out := view.HomeMonthData{Month: month}
	p, err := monthSpan(month)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT
  COALESCE(SUM(CASE s.kind WHEN 'expense' THEN t.subcat_amount END), 0),
  COALESCE(SUM(CASE s.kind WHEN 'income' THEN t.subcat_amount END), 0),
  COUNT(CASE WHEN s.id IS NULL THEN 1 END)
FROM transactions t LEFT JOIN subcategories s ON s.id = t.subcategory_id
WHERE t.deleted_at IS NULL AND t.subcategory_id IS NOT NULL AND t.date BETWEEN ? AND ?`, p.start, p.end)
	if err != nil {
		return out, err
	}
	v := rows.Values[0]
	out.Expense, out.Income, out.MissingSub = integer(v[0]), integer(v[1]), integer(v[2]) > 0
	out.Net = out.Income - out.Expense
	txs, err := loadViews(ctx, q, monthNonOpeningWhere, newestFirst, p.start, p.end)
	if err != nil {
		return out, err
	}
	out.Days = byDay(txs)
	return out, nil
}

func byDay(txs []txView) []view.DayGroup {
	var out []view.DayGroup
	for _, tx := range txs {
		if len(out) == 0 || out[len(out)-1].Date != tx.Row.Date {
			out = append(out, view.DayGroup{Date: tx.Row.Date})
		}
		d := &out[len(out)-1]
		d.Transactions = append(d.Transactions, tx.TransactionView)
		d.NetAmount += tx.net
	}
	return out
}
