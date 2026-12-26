package ledger

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

func earn(id, date, account string, amount int64, created time.Time) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, CreatedAt: created, Entry: rules.Income{
		Date: date, SubcategoryID: "salary", PaymentAccountID: account, Amount: amount, Currency: "TWD",
	}}
}

func TestHomeMonthSumsExpenseAndIncomeBySubcategoryKindIncludingCashCountsAndGains(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("lunch-1", "2026-11-02", "cash", 120*k, at(1)),
		earn("pay", "2026-11-03", "esun", 5000*k, at(2)),
		spend("next", "2026-12-01", "esun", 1*k, at(3)),
	)
	mustCommit(t, s, at(4), rules.Rates{}, count("count", "2026-11-04", "cash", 800*k, at(4)))
	mustCommit(t, s, at(5), rules.Rates{}, rules.NewTransaction{TxID: "sell", CreatedAt: at(5), Entry: rules.Transfer{
		Date: "2026-11-05", FromAccountID: "broker", ToAccountID: "esun", Amount: 400 * k, ToAmount: 450 * k,
	}})
	got, err := s.HomeMonth(bg, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if got.Expense != 200*k || got.Income != 5050*k || got.Net != 4850*k || got.MissingSub {
		t.Errorf("月彙總 支出 %d、收入 %d、結餘 %d、缺子類別 %v，要 200、5050、4850、false", got.Expense/k, got.Income/k, got.Net/k, got.MissingSub)
	}
	var days []string
	for _, d := range got.Days {
		days = append(days, d.Date)
	}
	if want := []string{"2026-11-05", "2026-11-04", "2026-11-03", "2026-11-02"}; !equalStrings(days, want) {
		t.Errorf("交易日分組 %v，要 %v（新到舊、不含期初餘額）", days, want)
	}
	if got.Days[3].NetAmount != -120*k || got.Days[2].NetAmount != 5000*k || got.Days[0].NetAmount != 50*k {
		t.Errorf("每日淨額 %d、%d、%d，要 -120、5000、50", got.Days[3].NetAmount/k, got.Days[2].NetAmount/k, got.Days[0].NetAmount/k)
	}
	lunch := got.Days[3].Transactions[0]
	if lunch.Row.ID != "lunch-1" || lunch.SubcategoryName != "午餐" || lunch.CategoryName != "飲食" || lunch.AccountName != "現金" || lunch.Swatch != 1 {
		t.Errorf("交易列 %+v 沒有帶出子類別、主類別、帳戶名稱與色票", lunch)
	}
}

func TestHomeMonthReportsAMissingSubcategory(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{}, spend("a", "2026-11-02", "cash", 120*k, at(1)))
	if _, err := s.db.Execute(bg, "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Execute(bg, "UPDATE transactions SET subcategory_id = 'gone' WHERE id = 'a'"); err != nil {
		t.Fatal(err)
	}
	got, err := s.HomeMonth(bg, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if !got.MissingSub {
		t.Error("交易引用不存在的子類別，MissingSub 要是 true")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type recordedQuery struct {
	sql  string
	args []any
}

type recordingQuerier struct {
	inner              querier
	allQueries         []recordedQuery
	transactionQueries []recordedQuery
}

func (r *recordingQuerier) Query(ctx context.Context, sql string, args ...any) (sqlite.Rows, error) {
	q := recordedQuery{sql: sql, args: args}
	r.allQueries = append(r.allQueries, q)
	if strings.Contains(sql, "FROM transactions") {
		r.transactionQueries = append(r.transactionQueries, q)
	}
	return r.inner.Query(ctx, sql, args...)
}

func queryPlanDetails(t *testing.T, s *Store, sql string, args ...any) []string {
	t.Helper()
	rows, err := s.db.Query(bg, "EXPLAIN QUERY PLAN "+sql, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN 失敗：%v\nSQL: %s", err, sql)
	}
	var out []string
	for _, v := range rows.Values {
		out = append(out, text(v[3]))
	}
	return out
}

func TestMonthQueriesUseDateIndexRangeBeforeAndAfterAnalyze(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	var changes []rules.Change
	seq := 1
	for _, ym := range []string{"2026-11", "2026-12", "2027-01", "2027-02", "2027-03", "2027-04"} {
		for d := 1; d <= 10; d++ {
			date := fmt.Sprintf("%s-%02d", ym, d)
			changes = append(changes, spend(fmt.Sprintf("tx-%s-%02d", ym, d), date, "cash", 100*k, at(seq)))
			seq++
		}
	}
	mustCommit(t, s, at(seq), rules.Rates{}, changes...)

	capture := func(name string, wantCount int, fn func(q querier) error) []recordedQuery {
		t.Helper()
		rec := &recordingQuerier{inner: s.db}
		if err := fn(rec); err != nil {
			t.Fatalf("%s 失敗：%v", name, err)
		}
		if len(rec.transactionQueries) != wantCount {
			t.Fatalf("%s 捕捉到 %d 條 transactions 查詢，要 %d 條", name, len(rec.transactionQueries), wantCount)
		}
		return rec.transactionQueries
	}

	cases := []struct {
		name      string
		wantCount int
		run       func(q querier) error
	}{
		{"HomeMonth", 2, func(q querier) error { _, err := homeMonth(bg, q, "2027-02"); return err }},
		{"CalendarMonth", 1, func(q querier) error { _, err := calendarMonth(bg, q, "2027-02"); return err }},
		{"RecentTransactions", 1, func(q querier) error { _, err := recentTransactions(bg, q, "2027-02", 20); return err }},
	}

	assertPlans := func(phase string) {
		for _, tc := range cases {
			for i, q := range capture(tc.name, tc.wantCount, tc.run) {
				details := queryPlanDetails(t, s, q.sql, q.args...)
				joined := strings.Join(details, " | ")
				if strings.Contains(joined, "SCAN") {
					t.Errorf("%s %s[%d] 含 SCAN：%s", phase, tc.name, i, joined)
				}
				if !strings.Contains(joined, "USING INDEX idx_tx_live_date (date>") {
					t.Errorf("%s %s[%d] 未使用 idx_tx_live_date 日期範圍：%s", phase, tc.name, i, joined)
				}
			}
		}
	}

	assertPlans("ANALYZE 前")
	if _, err := s.db.Execute(bg, "ANALYZE"); err != nil {
		t.Fatal(err)
	}
	assertPlans("ANALYZE 後")
}

func TestMonthQueriesRejectInvalidMonthAndRespectMonthBoundaries(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("jan31", "2028-01-31", "cash", 10*k, at(1)),
		spend("feb01", "2028-02-01", "cash", 20*k, at(2)),
		spend("feb29", "2028-02-29", "cash", 30*k, at(3)),
		spend("mar01", "2028-03-01", "cash", 40*k, at(4)),
	)
	home, err := s.HomeMonth(bg, "2028-02")
	if err != nil {
		t.Fatal(err)
	}
	if home.Expense != 50*k || len(home.Days) != 2 {
		t.Errorf("2028-02 HomeMonth 支出 %d、%d 天，要 50、2 天", home.Expense/k, len(home.Days))
	}
	cal, err := s.CalendarMonth(bg, "2028-02")
	if err != nil {
		t.Fatal(err)
	}
	if len(cal.DayNet) != 2 || cal.DayNet["2028-02-01"] != -20*k || cal.DayNet["2028-02-29"] != -30*k {
		t.Errorf("2028-02 CalendarMonth 得到 %v", cal.DayNet)
	}
	recent, err := s.RecentTransactions(bg, "2028-02", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 || recent[0].Row.ID != "feb29" || recent[1].Row.ID != "feb01" {
		t.Errorf("2028-02 RecentTransactions 得到 %+v", recent)
	}
	if _, err := s.HomeMonth(bg, "2028-2"); err == nil {
		t.Error("HomeMonth 無效月份應回傳錯誤")
	}
	if _, err := s.CalendarMonth(bg, "bad"); err == nil {
		t.Error("CalendarMonth 無效月份應回傳錯誤")
	}
	if _, err := s.RecentTransactions(bg, "bad", 10); err == nil {
		t.Error("RecentTransactions 無效月份應回傳錯誤")
	}
}
