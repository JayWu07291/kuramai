package ledger

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
)

const defaultSearchLimit = 100

const NoLimit = -1

func (s *Store) CalendarMonth(ctx context.Context, month string) (view.CalendarMonthData, error) {
	var out view.CalendarMonthData
	err := s.reading(func(q querier) error {
		var err error
		out, err = calendarMonth(ctx, q, month)
		return err
	})
	return out, err
}

func calendarMonth(ctx context.Context, q querier, month string) (view.CalendarMonthData, error) {
	out := view.CalendarMonthData{Month: month, DayNet: map[string]int64{}}
	p, err := monthSpan(month)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, "SELECT t.date, COALESCE(SUM("+signedSQL+"), 0)"+`
FROM transactions t LEFT JOIN subcategories s ON s.id = t.subcategory_id
WHERE `+monthNonOpeningWhere+`
GROUP BY t.date`, p.start, p.end)
	if err != nil {
		return out, err
	}
	for _, v := range rows.Values {
		out.DayNet[text(v[0])] = integer(v[1])
	}
	return out, nil
}

func likePattern(query string) string {
	r := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)
	return "%" + r.Replace(query) + "%"
}

const searchWhere = `t.deleted_at IS NULL AND t.kind != 'opening_balance' AND (
  t.item LIKE ?1 ESCAPE '\' OR t.note LIKE ?1 ESCAPE '\' OR m.name LIKE ?1 ESCAPE '\' OR s.name LIKE ?1 ESCAPE '\'
  OR a.name LIKE ?1 ESCAPE '\' OR ta.name LIKE ?1 ESCAPE '\'
  OR EXISTS (SELECT 1 FROM tx_tags tt JOIN tags g ON g.id = tt.tag_id WHERE tt.tx_id = t.id AND g.name LIKE ?1 ESCAPE '\'))`

func (s *Store) Search(ctx context.Context, query string, limit int) ([]view.TransactionView, error) {
	if query == "" {
		return []view.TransactionView{}, nil
	}
	if limit == 0 {
		limit = defaultSearchLimit
	}
	var out []view.TransactionView
	err := s.reading(func(q querier) error {
		txs, err := loadViews(ctx, q, searchWhere, newestFirst+" LIMIT ?2", likePattern(query), int64(limit))
		if err != nil {
			return err
		}
		out = viewsOf(txs)
		return nil
	})
	return out, err
}

func (s *Store) RecentTransactions(ctx context.Context, month string, limit int) ([]view.TransactionView, error) {
	var out []view.TransactionView
	err := s.reading(func(q querier) error {
		var err error
		out, err = recentTransactions(ctx, q, month, limit)
		return err
	})
	return out, err
}

func recentTransactions(ctx context.Context, q querier, month string, limit int) ([]view.TransactionView, error) {
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	where := liveNonOpeningWhere
	args := []any{}
	if month != "" {
		p, err := monthSpan(month)
		if err != nil {
			return nil, err
		}
		where = monthNonOpeningWhere
		args = append(args, p.start, p.end)
	}
	args = append(args, int64(limit))
	txs, err := loadViews(ctx, q, where, newestFirst+" LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	return viewsOf(txs), nil
}

func (s *Store) Transaction(ctx context.Context, id string) (view.TransactionView, error) {
	var out view.TransactionView
	err := s.reading(func(q querier) error {
		txs, err := loadViews(ctx, q, "t.id = ? AND t.deleted_at IS NULL", "t.id", id)
		if err != nil {
			return err
		}
		if len(txs) == 0 {
			return fmt.Errorf("找不到交易 %s：%w", id, view.ErrNotFound)
		}
		out = txs[0].TransactionView
		return nil
	})
	return out, err
}

func (s *Store) FilteredTransactions(ctx context.Context, f view.TxFilter) ([]view.TransactionView, error) {
	var out []view.TransactionView
	err := s.reading(func(q querier) error {
		var err error
		out, err = filteredTransactions(ctx, q, f)
		return err
	})
	return out, err
}

func filteredTransactions(ctx context.Context, q querier, f view.TxFilter) ([]view.TransactionView, error) {
	where, args, err := filterWhere(f)
	if err != nil {
		return nil, err
	}
	if f.Limit < NoLimit || f.Offset < 0 {
		return nil, fmt.Errorf("筆數上限 %d 不得小於 %d，略過筆數 %d 不得是負數", f.Limit, NoLimit, f.Offset)
	}
	limit := f.Limit
	if limit == 0 {
		limit = defaultSearchLimit
	}
	args = append(args, int64(limit), int64(f.Offset))
	txs, err := loadViews(ctx, q, where, newestFirst+" LIMIT ? OFFSET ?", args...)
	if err != nil {
		return nil, err
	}
	return viewsOf(txs), nil
}

func filterWhere(f view.TxFilter) (string, []any, error) {
	conds := []string{liveNonOpeningWhere}
	if f.IncludeOpening {
		conds = []string{"t.deleted_at IS NULL"}
	}
	var args []any
	add := func(cond string, values ...any) {
		conds = append(conds, cond)
		args = append(args, values...)
	}
	if f.Month != "" {
		p, err := monthSpan(f.Month)
		if err != nil {
			return "", nil, err
		}
		add("t.date BETWEEN ? AND ?", p.start, p.end)
	}
	for _, bound := range []struct{ cond, date string }{{"t.date >= ?", f.DateFrom}, {"t.date <= ?", f.DateTo}} {
		if bound.date == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, bound.date); err != nil {
			return "", nil, fmt.Errorf("交易日 %q 要是 YYYY-MM-DD", bound.date)
		}
		add(bound.cond, bound.date)
	}
	if f.DateFrom != "" && f.DateTo != "" && f.DateFrom > f.DateTo {
		return "", nil, fmt.Errorf("開始日 %s 不得晚於結束日 %s", f.DateFrom, f.DateTo)
	}
	if f.AccountID != "" {
		add("(t.account_id = ? OR t.to_account_id = ?)", f.AccountID, f.AccountID)
	}
	for _, match := range []struct{ cond, value string }{
		{"t.kind = ?", string(f.Kind)},
		{"s.category_id = ?", f.CategoryID},
		{"t.subcategory_id = ?", f.SubcategoryID},
		{"t.merchant_id = ?", f.MerchantID},
		{"EXISTS (SELECT 1 FROM tx_tags tt WHERE tt.tx_id = t.id AND tt.tag_id = ?)", f.TagID},
	} {
		if match.value != "" {
			add(match.cond, match.value)
		}
	}
	if f.PendingFill != nil {
		add("t.pending_fill = ?", boolValue(*f.PendingFill))
	}
	if f.IsEstimate != nil {
		add("t.is_estimate = ?", boolValue(*f.IsEstimate))
	}
	return strings.Join(conds, " AND "), args, nil
}

func (s *Store) Streak(ctx context.Context, today string) (view.StreakInfo, error) {
	var out view.StreakInfo
	err := s.reading(func(q querier) error {
		var err error
		out, err = streak(ctx, q, today)
		return err
	})
	return out, err
}

const streakBatchDays = 32

func streak(ctx context.Context, q querier, today string) (view.StreakInfo, error) {
	day, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return view.StreakInfo{}, err
	}
	var out view.StreakInfo
	want := day
	first := true
	for end := day; ; {
		start := end.AddDate(0, 0, -(streakBatchDays - 1))
		startStr, endStr := start.Format(time.DateOnly), end.Format(time.DateOnly)
		rows, err := q.Query(ctx, `SELECT DISTINCT date FROM transactions
WHERE deleted_at IS NULL AND recurring_id IS NULL AND kind IN ('expense', 'income', 'transfer') AND date BETWEEN ? AND ?
ORDER BY date DESC`, startStr, endStr)
		if err != nil {
			return view.StreakInfo{}, err
		}
		if len(rows.Values) == 0 {
			return out, nil
		}
		for _, v := range rows.Values {
			d := text(v[0])
			if first {
				first = false
				if d == today {
					out.RecordedToday = true
				} else {
					want = day.AddDate(0, 0, -1)
				}
			}
			if d != want.Format(time.DateOnly) {
				return out, nil
			}
			out.Days++
			want = want.AddDate(0, 0, -1)
		}
		if want.Format(time.DateOnly) >= startStr {
			return out, nil
		}
		end = start.AddDate(0, 0, -1)
	}
}
