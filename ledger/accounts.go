package ledger

import (
	"context"
	"fmt"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

const summariesSQL = `SELECT p.id, p.name, p.kind, p.currency, p.settlement_account_id, p.icon, p.sort_order, p.archived,
  (SELECT COALESCE(SUM(l.delta), 0) FROM v_account_ledger l WHERE l.payment_account_id = p.id),
  (SELECT MIN(o.date) FROM v_account_ledger o WHERE o.payment_account_id = p.id AND o.kind = 'opening_balance')
FROM payment_accounts p`

func summaries(ctx context.Context, q querier, where string, args ...any) ([]view.AccountSummary, error) {
	rows, err := q.Query(ctx, summariesSQL+" "+where+" ORDER BY p.sort_order, p.rowid", args...)
	if err != nil {
		return nil, err
	}
	out := make([]view.AccountSummary, len(rows.Values))
	for i, v := range rows.Values {
		out[i] = view.AccountSummary{
			Account: rules.PaymentAccount{
				ID: text(v[0]), Name: text(v[1]), Kind: rules.AccountKind(text(v[2])), Currency: text(v[3]),
				SettlementAccountID: text(v[4]), Icon: text(v[5]), SortOrder: int(integer(v[6])), Archived: flag(v[7]),
			},
			Balance: integer(v[8]), OpeningDate: text(v[9]),
		}
	}
	return out, nil
}

func (s *Store) Accounts(ctx context.Context) (view.AccountsData, error) {
	var out view.AccountsData
	err := s.reading(func(q querier) error {
		list, err := summaries(ctx, q, "")
		if err != nil {
			return err
		}
		for _, a := range list {
			switch acc := a.Account; {
			case acc.Archived:
				out.Archived = append(out.Archived, a)
			case acc.Kind == rules.AccountICCard:
				out.ICCard = append(out.ICCard, a)
			case acc.Kind == rules.AccountInvestment:
				out.Investment = append(out.Investment, a)
			case acc.Currency != rules.HomeCurrency:
				out.Foreign = append(out.Foreign, a)
			default:
				out.CashAndBank = append(out.CashAndBank, a)
			}
		}
		return nil
	})
	return out, err
}

func (s *Store) AccountDetail(ctx context.Context, accountID string) (view.AccountDetailData, error) {
	var out view.AccountDetailData
	err := s.reading(func(q querier) error {
		list, err := summaries(ctx, q, "WHERE p.id = ?", accountID)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return fmt.Errorf("找不到付款帳戶 %s", accountID)
		}
		out.Summary = list[0]
		opening, err := loadViews(ctx, q, "t.id IN (SELECT tx_id FROM v_account_ledger WHERE payment_account_id = ? AND kind = 'opening_balance')", "t.id", accountID)
		if err != nil {
			return err
		}
		if len(opening) == 1 {
			out.OpeningRow = &opening[0].TransactionView
		}
		nets, err := q.Query(ctx, `SELECT substr(date, 1, 7), SUM(delta) FROM v_account_ledger
WHERE payment_account_id = ? AND kind != 'opening_balance' GROUP BY 1 ORDER BY 1 DESC`, accountID)
		if err != nil {
			return err
		}
		txs, err := loadViews(ctx, q, `t.id IN (SELECT tx_id FROM v_account_ledger WHERE payment_account_id = ? AND kind != 'opening_balance')`, newestFirst, accountID)
		if err != nil {
			return err
		}
		byMonth := make(map[string][]view.TransactionView, len(nets.Values))
		for _, tx := range txs {
			m := tx.Row.Date[:7]
			byMonth[m] = append(byMonth[m], tx.TransactionView)
		}
		for _, v := range nets.Values {
			m := text(v[0])
			out.MonthGroups = append(out.MonthGroups, view.AccountMonthGroup{
				Month:        m,
				MonthNet:     integer(v[1]),
				Transactions: byMonth[m],
			})
		}
		return nil
	})
	return out, err
}

const afterEveryCreatedAt = "9999"

func (s *Store) CountBookBalance(ctx context.Context, accountID, date, txID string) (int64, error) {
	var book int64
	err := s.reading(func(q querier) error {
		self := rules.TxPositionAt(date, rules.KindCashCount, afterEveryCreatedAt, txID)
		if txID != "" {
			created, err := q.Query(ctx, "SELECT created_at FROM transactions WHERE id = ?", txID)
			if err != nil {
				return err
			}
			if len(created.Values) > 0 {
				self.CreatedAt = text(created.Values[0][0])
			}
		}
		rows, err := q.Query(ctx, `SELECT kind, date, created_at, tx_id, delta, actual_amount FROM v_account_ledger
WHERE payment_account_id = ? AND tx_id != ? AND date <= ?`, accountID, txID, date)
		if err != nil {
			return err
		}
		book = bookFromLastCount(rows.Values, self)
		return nil
	})
	return book, err
}

func bookFromLastCount(values [][]any, at rules.TxPosition) int64 {
	type entry struct {
		pos    rules.TxPosition
		delta  int64
		actual *int64
	}
	var before []entry
	for _, v := range values {
		kind := rules.Kind(text(v[0]))
		e := entry{pos: rules.TxPositionAt(text(v[1]), kind, text(v[2]), text(v[3])), delta: integer(v[4])}
		if kind == rules.KindCashCount && v[5] != nil {
			actual := integer(v[5])
			e.actual = &actual
		}
		if e.pos.Before(at) {
			before = append(before, e)
		}
	}
	last := -1
	for i, e := range before {
		if e.actual != nil && (last < 0 || e.pos.Compare(before[last].pos) > 0) {
			last = i
		}
	}
	var book int64
	if last >= 0 {
		book = *before[last].actual
	}
	for i, e := range before {
		if last < 0 || (i != last && e.pos.Compare(before[last].pos) > 0) {
			book += e.delta
		}
	}
	return book
}

func (s *Store) AccountBalanceAt(ctx context.Context, accountID, date, excludeTxID string) (int64, error) {
	v, err := s.read(ctx, `SELECT COALESCE(SUM(delta), 0) FROM v_account_ledger
WHERE payment_account_id = ? AND date <= ? AND tx_id != ?`, accountID, date, excludeTxID)
	return integer(v), err
}
