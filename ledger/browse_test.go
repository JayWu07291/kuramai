package ledger

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

func TestCalendarMonthGivesTheNetOfEachDay(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("a", "2026-11-02", "cash", 120*k, at(1)),
		spend("b", "2026-11-02", "cash", 30*k, at(2)),
		earn("c", "2026-11-03", "esun", 500*k, at(3)),
		rules.NewTransaction{TxID: "move", CreatedAt: at(4), Entry: rules.Transfer{Date: "2026-11-04", FromAccountID: "esun", ToAccountID: "cash", Amount: 10 * k}},
		spend("d", "2026-12-01", "cash", 1*k, at(5)),
	)
	got, err := s.CalendarMonth(bg, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"2026-11-02": -150 * k, "2026-11-03": 500 * k, "2026-11-04": 0}
	if len(got.DayNet) != len(want) {
		t.Fatalf("每日淨額 %v，要 %v", got.DayNet, want)
	}
	for d, n := range want {
		if got.DayNet[d] != n {
			t.Errorf("%s 淨額 %d，要 %d", d, got.DayNet[d], n)
		}
	}
}

func searchIDs(t *testing.T, s *Store, query string) []string {
	t.Helper()
	got, err := s.Search(bg, query, 0)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, tx := range got {
		ids = append(ids, tx.Row.ID)
	}
	return ids
}

func TestSearchMatchesEveryNamedFieldOnceAndEscapesWildcards(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf", Name: "鼎泰豐"}},
	)
	mustCommit(t, s, at(2), rules.Rates{},
		rules.NewTransaction{TxID: "item", CreatedAt: at(2), Entry: rules.Expense{Date: "2026-11-02", Item: "100% 果汁", SubcategoryID: "drinks", PaymentAccountID: "cash", Amount: 50 * k, Currency: "TWD"}},
		rules.NewTransaction{TxID: "note", CreatedAt: at(3), Entry: rules.Expense{Date: "2026-11-03", Note: "a_b 備註", SubcategoryID: "lunch", PaymentAccountID: "cash", Amount: 50 * k, Currency: "TWD"}},
		rules.NewTransaction{TxID: "shop", CreatedAt: at(4), Entry: rules.Expense{Date: "2026-11-04", MerchantID: "dtf", SubcategoryID: "dinner", PaymentAccountID: "cash", Amount: 50 * k, Currency: "TWD", TagIDs: []string{"trip", "non-essential"}}},
		rules.NewTransaction{TxID: "move", CreatedAt: at(5), Entry: rules.Transfer{Date: "2026-11-05", FromAccountID: "cash", ToAccountID: "esun", Amount: 10 * k}},
	)
	cases := map[string][]string{
		"果汁":   {"item"},
		"%":    {"item"},
		"_":    {"note"},
		"鼎泰":   {"shop"},
		"旅":    {"shop"},
		"非必要":  {"shop"},
		"晚餐":   {"shop"},
		"玉山":   {"move"},
		"現金":   {"move", "shop", "note", "item"},
		"":     {},
		"沒有這個": {},
	}
	for query, want := range cases {
		if got := searchIDs(t, s, query); !equalStrings(got, want) {
			t.Errorf("搜尋 %q 得到 %v，要 %v", query, got, want)
		}
	}
}

func TestStreakCountsOnlyManualExpensesIncomesAndTransfers(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("a", "2026-11-03", "cash", 10*k, at(1)),
		earn("b", "2026-11-04", "esun", 10*k, at(2)),
		rules.NewTransaction{TxID: "c", CreatedAt: at(3), Entry: rules.Transfer{Date: "2026-11-05", FromAccountID: "esun", ToAccountID: "cash", Amount: 10 * k}},
		count("gap-count", "2026-11-02", "cash", 990*k, at(4)),
	)
	cases := []struct {
		today string
		want  streakWant
	}{
		{"2026-11-05", streakWant{3, true}},
		{"2026-11-06", streakWant{3, false}},
		{"2026-11-07", streakWant{0, false}},
		{"2026-11-02", streakWant{0, false}},
	}
	for _, c := range cases {
		got, err := s.Streak(bg, c.today)
		if err != nil {
			t.Fatal(err)
		}
		if got.Days != c.want.days || got.RecordedToday != c.want.today {
			t.Errorf("%s 的連續記帳 %+v，要 %+v", c.today, got, c.want)
		}
	}
}

type streakWant struct {
	days  int
	today bool
}

func TestStreakSegmentsByDateAndStopsAtFirstGap(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	var changes []rules.Change
	seq := 1
	addDay := func(date string) {
		changes = append(changes, spend(fmt.Sprintf("tx-%03d", seq), date, "cash", 10*k, at(seq)))
		seq++
	}
	addDay("2026-11-02")
	addDay("2026-11-03")
	start45 := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for i := range 45 {
		addDay(start45.AddDate(0, 0, i).Format(time.DateOnly))
	}
	addDay("2027-01-23")
	addDay("2027-02-01")
	addDay("2027-02-03")
	addDay("2028-02-28")
	addDay("2028-02-29")
	addDay("2028-03-01")
	mustCommit(t, s, at(seq), rules.Rates{}, changes...)
	mustCommit(t, s, at(seq+1), rules.Rates{}, rules.DeleteTransaction{TxID: "tx-002"})

	cases := []struct {
		name      string
		today     string
		want      streakWant
		wantCalls int
	}{
		{"跨月跨年連續 45 天（含本日）", "2027-01-23", streakWant{45, true}, 2},
		{"跨月跨年連續 45 天（本日未記）", "2027-01-24", streakWant{45, false}, 2},
		{"僅本日有記、前一日斷鏈", "2027-02-03", streakWant{1, true}, 1},
		{"完全斷鏈停在首段", "2027-02-10", streakWant{0, false}, 1},
		{"閏年二月底跨三月", "2028-03-01", streakWant{3, true}, 1},
		{"閏年二月底跨三月（本日未記）", "2028-03-02", streakWant{3, false}, 1},
		{"僅 1 天且早於首段", "2026-11-03", streakWant{1, false}, 1},
	}

	assertSegmented := func(phase string) {
		for _, c := range cases {
			rec := &recordingQuerier{inner: s.db}
			got, err := streak(bg, rec, c.today)
			if err != nil {
				t.Fatalf("%s %s 失敗：%v", phase, c.name, err)
			}
			if got.Days != c.want.days || got.RecordedToday != c.want.today {
				t.Errorf("%s %s 得到 %+v，要 %+v", phase, c.name, got, c.want)
			}
			if len(rec.transactionQueries) != c.wantCalls {
				t.Errorf("%s %s 查詢 %d 次，要 %d 次", phase, c.name, len(rec.transactionQueries), c.wantCalls)
			}
			for i, q := range rec.transactionQueries {
				if !strings.Contains(q.sql, "date BETWEEN") {
					t.Errorf("%s %s[%d] 未使用分段日期區間：%s", phase, c.name, i, q.sql)
				}
				details := queryPlanDetails(t, s, q.sql, q.args...)
				joined := strings.Join(details, " | ")
				if strings.Contains(joined, "SCAN") {
					t.Errorf("%s %s[%d] 含 SCAN：%s", phase, c.name, i, joined)
				}
				if !strings.Contains(joined, "USING INDEX idx_tx_live_date (date>") {
					t.Errorf("%s %s[%d] 未使用 idx_tx_live_date 日期範圍：%s", phase, c.name, i, joined)
				}
			}
		}
	}

	assertSegmented("ANALYZE 前")
	if _, err := s.db.Execute(bg, "ANALYZE"); err != nil {
		t.Fatal(err)
	}
	assertSegmented("ANALYZE 後")
}

func TestRecentTransactionsListsNewestFirstWithOptionalMonthAndLimit(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("nov1", "2026-11-02", "cash", 50*k, at(1)),
		spend("nov2", "2026-11-05", "cash", 80*k, at(2)),
		spend("dec1", "2026-12-01", "cash", 90*k, at(3)),
		spend("del", "2026-12-02", "cash", 10*k, at(4)),
	)
	mustCommit(t, s, at(5), rules.Rates{}, rules.DeleteTransaction{TxID: "del"})

	recent, err := s.RecentTransactions(bg, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, tx := range recent {
		got = append(got, tx.Row.ID)
	}
	if !equalStrings(got, []string{"dec1", "nov2"}) {
		t.Errorf("全部最近 2 筆得到 %v，要 [dec1 nov2]", got)
	}

	nov, err := s.RecentTransactions(bg, "2026-11", 50)
	if err != nil {
		t.Fatal(err)
	}
	gotNov := []string{}
	for _, tx := range nov {
		gotNov = append(gotNov, tx.Row.ID)
	}
	if !equalStrings(gotNov, []string{"nov2", "nov1"}) {
		t.Errorf("2026-11 得到 %v，要 [nov2 nov1]", gotNov)
	}
}

func TestSearchWithNoLimitReturnsEveryMatch(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	var changes []rules.Change
	for i := range defaultSearchLimit + 5 {
		changes = append(changes, spend(fmt.Sprint("lunch-", i), "2026-11-02", "cash", 1*k, at(i+1)))
	}
	mustCommit(t, s, at(1), rules.Rates{}, changes...)
	got, err := s.Search(bg, "午餐", NoLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != defaultSearchLimit+5 {
		t.Errorf("不限筆數的搜尋有 %d 筆，要 %d 筆", len(got), defaultSearchLimit+5)
	}
}
