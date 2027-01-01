package ledger

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

const (
	dailyBucketLimit = 62
	earliestDate     = "0001-01-01"
)

var categorySwatches = []int{1, 4, 2, 6, 3, 10, 7, 9, 5, 8}

type span struct{ start, end string }

func monthStart(anchor string) (time.Time, error) {
	return time.Parse("2006-01", anchor)
}

func monthSpan(month string) (span, error) {
	first, err := monthStart(month)
	if err != nil {
		return span{}, fmt.Errorf("月份 %q 要是 YYYY-MM", month)
	}
	return months(first, 1), nil
}

func months(first time.Time, n int) span {
	return span{first.Format(time.DateOnly), first.AddDate(0, n, -1).Format(time.DateOnly)}
}

func periodOf(q view.StatsQuery) (span, *span, error) {
	switch q.Period {
	case view.PeriodMonth, view.PeriodSixMonth:
		first, err := monthStart(q.Anchor)
		if err != nil {
			return span{}, nil, fmt.Errorf("統計月份 %q 要是 YYYY-MM", q.Anchor)
		}
		n := 1
		if q.Period == view.PeriodSixMonth {
			n = 6
		}
		start := first.AddDate(0, 1-n, 0)
		current, prev := months(start, n), months(start.AddDate(0, -n, 0), n)
		if q.Period == view.PeriodSixMonth {
			if current.end < earliestDate {
				return span{}, nil, fmt.Errorf("統計月份 %q 不得早於 0001-01", q.Anchor)
			}
			current.start = max(current.start, earliestDate)
		}
		return current, &prev, nil
	case view.PeriodYear:
		first, err := time.Parse("2006", q.Anchor)
		if err != nil {
			return span{}, nil, fmt.Errorf("統計年份 %q 要是 YYYY", q.Anchor)
		}
		prev := months(first.AddDate(-1, 0, 0), 12)
		return months(first, 12), &prev, nil
	case view.PeriodCustom:
		start, err1 := time.Parse(time.DateOnly, q.StartDate)
		end, err2 := time.Parse(time.DateOnly, q.EndDate)
		if err1 != nil || err2 != nil || end.Before(start) {
			return span{}, nil, fmt.Errorf("自訂期間 %q 到 %q 要是兩個 YYYY-MM-DD 且開始日不晚於結束日", q.StartDate, q.EndDate)
		}
		return span{q.StartDate, q.EndDate}, nil, nil
	}
	return span{}, nil, fmt.Errorf("不認得的統計期間 %q", q.Period)
}

func kindsOf(tab string) ([]any, error) {
	switch tab {
	case view.TabExpense, view.TabIncome:
		return []any{tab}, nil
	case view.TabBalance:
		return []any{string(rules.KindExpense), string(rules.KindIncome)}, nil
	}
	return nil, fmt.Errorf("不認得的統計分頁 %q", tab)
}

const statsWhere = "t.deleted_at IS NULL AND t.date BETWEEN ? AND ? AND s.kind IN (?, ?)"

const statsFrom = " FROM transactions t JOIN subcategories s ON s.id = t.subcategory_id WHERE " + statsWhere

func statsArgs(p span, kinds []any) []any {
	args := []any{p.start, p.end}
	args = append(args, kinds...)
	if len(kinds) == 1 {
		args = append(args, kinds[0])
	}
	return args
}

func totalOf(ctx context.Context, q querier, tab string, p span) (int64, error) {
	kinds, err := kindsOf(tab)
	if err != nil {
		return 0, err
	}
	sum := "t.subcat_amount"
	if tab == view.TabBalance {
		sum = signedSQL
	}
	v, err := scalar(ctx, q, "SELECT COALESCE(SUM("+sum+"), 0)"+statsFrom, statsArgs(p, kinds)...)
	return integer(v), err
}

func (s *Store) Stats(ctx context.Context, sq view.StatsQuery) (view.StatsData, error) {
	var out view.StatsData
	p, prev, err := periodOf(sq)
	if err != nil {
		return out, err
	}
	err = s.reading(func(q querier) error {
		if out.Total, err = totalOf(ctx, q, sq.Tab, p); err != nil {
			return err
		}
		if prev != nil {
			total, err := totalOf(ctx, q, sq.Tab, *prev)
			if err != nil {
				return err
			}
			out.PrevTotal = &total
		}
		if sq.Tab == view.TabBalance {
			out.BalanceLine, err = balanceLine(ctx, q, p)
			return err
		}
		if out.Categories, err = categoryStats(ctx, q, sq.Tab, p); err != nil {
			return err
		}
		out.Merchants, err = merchantStats(ctx, q, sq.Tab, p)
		return err
	})
	return out, err
}

func categoryStats(ctx context.Context, q querier, tab string, p span) ([]view.CategoryStat, error) {
	cats, err := q.Query(ctx, "SELECT id, name FROM categories WHERE kind = ? ORDER BY sort_order, rowid", tab)
	if err != nil {
		return nil, err
	}
	place := map[string]int{}
	var out []view.CategoryStat
	for i, v := range cats.Values {
		place[text(v[0])] = i
		out = append(out, view.CategoryStat{CategoryID: text(v[0]), Name: text(v[1]), Swatch: categorySwatches[i%len(categorySwatches)]})
	}
	rows, err := q.Query(ctx, "SELECT s.category_id, s.id, s.name, s.icon, s.swatch, SUM(t.subcat_amount), COUNT(*)"+statsFrom+
		" GROUP BY s.id ORDER BY 6 DESC, s.sort_order, s.rowid", statsArgs(p, []any{tab})...)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, v := range rows.Values {
		i, ok := place[text(v[0])]
		if !ok {
			return nil, fmt.Errorf("子類別 %s 的主類別 %s 不存在", text(v[1]), text(v[0]))
		}
		c := &out[i]
		used[c.CategoryID] = true
		c.Amount += integer(v[5])
		c.Count += int(integer(v[6]))
		c.Subcategories = append(c.Subcategories, view.SubcategoryStat{
			SubcategoryID: text(v[1]), Name: text(v[2]), Icon: text(v[3]), Swatch: int(integer(v[4])), Amount: integer(v[5]), Count: int(integer(v[6])),
		})
	}
	out = slices.DeleteFunc(out, func(c view.CategoryStat) bool { return !used[c.CategoryID] })
	slices.SortStableFunc(out, func(a, b view.CategoryStat) int { return cmp.Compare(b.Amount, a.Amount) })
	return out, nil
}

func merchantStats(ctx context.Context, q querier, tab string, p span) ([]view.MerchantStat, error) {
	rows, err := q.Query(ctx, "SELECT t.merchant_id, m.name, COUNT(*), SUM(t.subcat_amount)"+
		" FROM transactions t JOIN subcategories s ON s.id = t.subcategory_id JOIN merchants m ON m.id = t.merchant_id"+
		" WHERE "+statsWhere+" GROUP BY 1 ORDER BY 4 DESC, 2", statsArgs(p, []any{tab})...)
	if err != nil {
		return nil, err
	}
	out := []view.MerchantStat{}
	for _, v := range rows.Values {
		out = append(out, view.MerchantStat{MerchantID: text(v[0]), Name: text(v[1]), Count: int(integer(v[2])), Amount: integer(v[3])})
	}
	return out, nil
}

func bucketLen(start, end time.Time) int {
	if daysBetween(start, end)+1 <= dailyBucketLimit {
		return len(time.DateOnly)
	}
	return len("2006-01")
}

func daysBetween(from, to time.Time) int {
	return int(to.Sub(from).Hours() / 24)
}

func balanceLine(ctx context.Context, q querier, p span) ([]view.BalancePoint, error) {
	start, err := time.Parse(time.DateOnly, p.start)
	if err != nil {
		return nil, fmt.Errorf("結餘圖的開始日：%w", err)
	}
	end, err := time.Parse(time.DateOnly, p.end)
	if err != nil {
		return nil, fmt.Errorf("結餘圖的結束日：%w", err)
	}
	n := bucketLen(start, end)
	rows, err := q.Query(ctx, fmt.Sprintf(`SELECT substr(t.date, 1, %d),
  COALESCE(SUM(CASE s.kind WHEN 'income' THEN t.subcat_amount END), 0),
  COALESCE(SUM(CASE s.kind WHEN 'expense' THEN t.subcat_amount END), 0)`, n)+statsFrom+" GROUP BY 1",
		statsArgs(p, []any{string(rules.KindExpense), string(rules.KindIncome)})...)
	if err != nil {
		return nil, err
	}
	sums := map[string][2]int64{}
	for _, v := range rows.Values {
		sums[text(v[0])] = [2]int64{integer(v[1]), integer(v[2])}
	}
	var out []view.BalancePoint
	for d := start; !d.After(end); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := d.Format(time.DateOnly)[:n]
		inc, exp := sums[key][0], sums[key][1]
		out = append(out, view.BalancePoint{Bucket: key, Income: inc, Expense: exp, Net: inc - exp})
		if n == len(time.DateOnly) {
			d = d.AddDate(0, 0, 1)
		} else {
			d = time.Date(d.Year(), d.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		}
	}
	return out, nil
}

func (s *Store) FirstTransactionDate(ctx context.Context) (string, error) {
	var out string
	err := s.reading(func(q querier) error {
		v, err := scalar(ctx, q, "SELECT COALESCE(MIN(date), '') FROM transactions WHERE deleted_at IS NULL AND kind != ?", string(rules.KindOpeningBalance))
		out = text(v)
		return err
	})
	return out, err
}

func (s *Store) StatsDrillDown(ctx context.Context, f view.StatsDrillFilter) ([]view.TransactionView, error) {
	p, _, err := periodOf(f.Query)
	if err != nil {
		return nil, err
	}
	kinds, err := kindsOf(f.Query.Tab)
	if err != nil {
		return nil, err
	}
	conds := []string{statsWhere}
	args := statsArgs(p, kinds)
	for _, c := range []struct{ sql, value string }{
		{"s.category_id = ?1", f.CategoryID}, {"t.subcategory_id = ?1", f.SubcategoryID}, {"t.merchant_id = ?1", f.MerchantID},
		{"substr(t.date, 1, length(?1)) = ?1", f.BalanceBucket},
	} {
		if c.value != "" {
			conds = append(conds, strings.ReplaceAll(c.sql, "?1", fmt.Sprintf("?%d", len(args)+1)))
			args = append(args, c.value)
		}
	}
	where := strings.Join(conds, " AND ")
	order := "t.subcat_amount DESC, " + newestFirst
	if f.Query.Tab == view.TabBalance {
		order = newestFirst
	}
	var out []view.TransactionView
	err = s.reading(func(q querier) error {
		txs, err := loadViews(ctx, q, where, order, args...)
		if err != nil {
			return err
		}
		out = viewsOf(txs)
		return nil
	})
	return out, err
}

func (s *Store) BudgetStatus(ctx context.Context, month, today string, set rules.Settings) (view.BudgetStatus, error) {
	var out view.BudgetStatus
	err := s.reading(func(q querier) error {
		var err error
		out, err = budgetStatus(ctx, q, month, today, set)
		return err
	})
	return out, err
}

func budgetStatus(ctx context.Context, q querier, month, today string, set rules.Settings) (view.BudgetStatus, error) {
	out := view.BudgetStatus{Month: month}
	first, err := monthStart(month)
	if err != nil {
		return out, fmt.Errorf("預算月份 %q 要是 YYYY-MM", month)
	}
	p := months(first, 1)
	rows, err := q.Query(ctx, "SELECT s.category_id, SUM(t.subcat_amount)"+statsFrom+" GROUP BY 1", statsArgs(p, []any{string(rules.KindExpense)})...)
	if err != nil {
		return out, err
	}
	spent := map[string]int64{}
	var total int64
	for _, v := range rows.Values {
		spent[text(v[0])] = integer(v[1])
		total += integer(v[1])
	}
	u := rules.BudgetUsageOf(set.Budget.Total, total, month, today)
	out.TotalLimit, out.TotalSpent, out.Remaining, out.DailyAvailable, out.AlertLevel = u.Limit, u.Spent, u.Remaining, u.DailyAvailable, u.AlertLevel
	cats := slices.Clone(set.Categories)
	slices.SortStableFunc(cats, func(a, b rules.Category) int { return cmp.Compare(a.SortOrder, b.SortOrder) })
	for _, c := range cats {
		limit, ok := set.Budget.ByCategory[c.ID]
		if !ok {
			continue
		}
		st := view.CategoryBudgetStatus{CategoryID: c.ID, Name: c.Name, Limit: limit, Spent: spent[c.ID]}
		if limit != 0 {
			st.Percent = float64(st.Spent) / float64(limit)
		}
		out.ByCategory = append(out.ByCategory, st)
	}
	return out, nil
}
