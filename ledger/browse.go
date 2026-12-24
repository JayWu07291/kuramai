package ledger

import (
	"context"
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
