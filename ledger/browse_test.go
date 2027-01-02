package ledger

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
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

func filterStore(t *testing.T) *Store {
	t.Helper()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf", Name: "鼎泰豐"}},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "seven", Name: "7-11"}},
	)
	rates := rules.Rates{
		Market:      map[string]map[string]rules.Rate{"JPY": {"2026-11-11": 0.2}},
		Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2026-11-10"}},
	}
	mustCommit(t, s, at(2), rates,
		rules.NewTransaction{TxID: "lunch-dtf", CreatedAt: at(1), Entry: rules.Expense{Date: "2026-11-02", SubcategoryID: "lunch", MerchantID: "dtf", PaymentAccountID: "cash", Amount: 300 * k, Currency: "TWD", TagIDs: []string{"trip", "non-essential"}}},
		rules.NewTransaction{TxID: "lunch-seven", CreatedAt: at(2), Entry: rules.Expense{Date: "2026-11-03", SubcategoryID: "lunch", MerchantID: "seven", PaymentAccountID: "cash", Amount: 80 * k, Currency: "TWD"}},
		rules.NewTransaction{TxID: "drinks-dtf", CreatedAt: at(3), Entry: rules.Expense{Date: "2026-11-03", SubcategoryID: "drinks", MerchantID: "dtf", PaymentAccountID: "cash", Amount: 60 * k, Currency: "TWD", TagIDs: []string{"trip"}}},
		rules.NewTransaction{TxID: "atm", CreatedAt: at(4), Entry: rules.Transfer{Date: "2026-11-04", FromAccountID: "esun", ToAccountID: "cash", Amount: 10 * k}},
		earn("pay", "2026-11-05", "esun", 500*k, at(5)),
		rules.NewTransaction{TxID: "jp-pending", CreatedAt: at(6), Entry: rules.Expense{Date: "2026-11-10", SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 2000 * k, Currency: "JPY"}},
		rules.NewTransaction{TxID: "jp-estimate", CreatedAt: at(7), Entry: rules.Expense{Date: "2026-11-11", SubcategoryID: "taxi", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 1000 * k, Currency: "JPY", TagIDs: []string{"trip"}}},
		rules.NewTransaction{TxID: "lunch-dec", CreatedAt: at(8), Entry: rules.Expense{Date: "2026-12-01", SubcategoryID: "lunch", MerchantID: "dtf", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 90 * k, Currency: "TWD", TagIDs: []string{"trip"}}},
		spend("gone", "2026-12-02", "cash", 10*k, at(9)),
	)
	mustCommit(t, s, at(10), rules.Rates{}, rules.DeleteTransaction{TxID: "gone"})
	return s
}

func filteredIDs(t *testing.T, s *Store, f view.TxFilter) []string {
	t.Helper()
	txs, err := s.FilteredTransactions(bg, f)
	if err != nil {
		t.Fatalf("篩選 %+v：%v", f, err)
	}
	ids := make([]string, len(txs))
	for i, tx := range txs {
		ids[i] = tx.Row.ID
	}
	return ids
}

type filterCase struct {
	name string
	set  func(*view.TxFilter)
	want []string
}

var yes, no = true, false

var newestLiveIDs = []string{"lunch-dec", "jp-estimate", "jp-pending", "pay", "atm", "drinks-dtf", "lunch-seven", "lunch-dtf"}

var filterCases = []filterCase{
	{"月份", func(f *view.TxFilter) { f.Month = "2026-11" }, newestLiveIDs[1:]},
	{"開始日含當天", func(f *view.TxFilter) { f.DateFrom = "2026-11-04" }, []string{"lunch-dec", "jp-estimate", "jp-pending", "pay", "atm"}},
	{"結束日含當天", func(f *view.TxFilter) { f.DateTo = "2026-11-10" }, []string{"jp-pending", "pay", "atm", "drinks-dtf", "lunch-seven", "lunch-dtf"}},
	{"種類", func(f *view.TxFilter) { f.Kind = rules.KindExpense }, []string{"lunch-dec", "jp-estimate", "jp-pending", "drinks-dtf", "lunch-seven", "lunch-dtf"}},
	{"付款帳戶含轉入", func(f *view.TxFilter) { f.AccountID = "cash" }, []string{"atm", "drinks-dtf", "lunch-seven", "lunch-dtf"}},
	{"主類別", func(f *view.TxFilter) { f.CategoryID = "food" }, []string{"lunch-dec", "jp-pending", "drinks-dtf", "lunch-seven", "lunch-dtf"}},
	{"子類別", func(f *view.TxFilter) { f.SubcategoryID = "lunch" }, []string{"lunch-dec", "lunch-seven", "lunch-dtf"}},
	{"店家", func(f *view.TxFilter) { f.MerchantID = "dtf" }, []string{"lunch-dec", "drinks-dtf", "lunch-dtf"}},
	{"標籤", func(f *view.TxFilter) { f.TagID = "trip" }, []string{"lunch-dec", "jp-estimate", "drinks-dtf", "lunch-dtf"}},
	{"不是待補算", func(f *view.TxFilter) { f.PendingFill = &no }, []string{"lunch-dec", "jp-estimate", "pay", "atm", "drinks-dtf", "lunch-seven", "lunch-dtf"}},
	{"是估算金額", func(f *view.TxFilter) { f.IsEstimate = &yes }, []string{"jp-estimate", "jp-pending"}},
}

func TestFilteredTransactionsMatchesEachFieldNewestFirst(t *testing.T) {
	t.Parallel()
	s := filterStore(t)
	cases := append([]filterCase{
		{"沒有條件", func(*view.TxFilter) {}, newestLiveIDs},
		{"待補算", func(f *view.TxFilter) { f.PendingFill = &yes }, []string{"jp-pending"}},
		{"不是估算金額", func(f *view.TxFilter) { f.IsEstimate = &no }, []string{"lunch-dec", "pay", "atm", "drinks-dtf", "lunch-seven", "lunch-dtf"}},
		{"付款帳戶含轉出", func(f *view.TxFilter) { f.AccountID = "esun" }, []string{"lunch-dec", "jp-estimate", "jp-pending", "pay", "atm"}},
		{"轉帳", func(f *view.TxFilter) { f.Kind = rules.KindTransfer }, []string{"atm"}},
		{"不存在的標籤", func(f *view.TxFilter) { f.TagID = "' OR 1=1 --" }, []string{}},
	}, filterCases...)
	for _, c := range cases {
		var f view.TxFilter
		c.set(&f)
		if got := filteredIDs(t, s, f); !slices.Equal(got, c.want) {
			t.Errorf("%s 得到 %v，要 %v", c.name, got, c.want)
		}
	}
}

func TestFilteredTransactionsIntersectsEveryCombinationOfFields(t *testing.T) {
	t.Parallel()
	s := filterStore(t)
	for mask := range 1 << len(filterCases) {
		var f view.TxFilter
		var names []string
		want := slices.Clone(newestLiveIDs)
		for i, c := range filterCases {
			if mask&(1<<i) == 0 {
				continue
			}
			c.set(&f)
			names = append(names, c.name)
			want = slices.DeleteFunc(want, func(id string) bool { return !slices.Contains(c.want, id) })
		}
		if got := filteredIDs(t, s, f); !slices.Equal(got, want) {
			t.Fatalf("%v 得到 %v，要 %v", names, got, want)
		}
	}
}

func TestFilteredTransactionsIntersectsMerchantAndTagWhenMerchantHasUntaggedEntries(t *testing.T) {
	t.Parallel()
	s := filterStore(t)
	mustCommit(t, s, at(11), rules.Rates{},
		rules.NewTransaction{TxID: "plain-dtf", CreatedAt: at(11), Entry: rules.Expense{Date: "2026-12-03", SubcategoryID: "lunch", MerchantID: "dtf", PaymentAccountID: "cash", Amount: 50 * k, Currency: "TWD"}},
	)
	if got, want := filteredIDs(t, s, view.TxFilter{MerchantID: "dtf"}), []string{"plain-dtf", "lunch-dec", "drinks-dtf", "lunch-dtf"}; !slices.Equal(got, want) {
		t.Errorf("只篩店家得到 %v，要 %v", got, want)
	}
	if got, want := filteredIDs(t, s, view.TxFilter{MerchantID: "dtf", TagID: "trip"}), []string{"lunch-dec", "drinks-dtf", "lunch-dtf"}; !slices.Equal(got, want) {
		t.Errorf("同時篩店家與標籤得到 %v，要 %v", got, want)
	}
}

func TestFilteredTransactionsIncludesOpeningBalancesOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	s := filterStore(t)
	opening := []string{rules.OpeningTxID("esun"), rules.OpeningTxID("cash-jpy"), rules.OpeningTxID("cash"), rules.OpeningTxID("broker")}
	cases := []struct {
		name string
		f    view.TxFilter
		want []string
	}{
		{"全部", view.TxFilter{IncludeOpening: true}, append(slices.Clone(newestLiveIDs), opening...)},
		{"只看期初餘額", view.TxFilter{IncludeOpening: true, Kind: rules.KindOpeningBalance}, opening},
		{"期初餘額要另外打開", view.TxFilter{Kind: rules.KindOpeningBalance}, []string{}},
		{"付款帳戶的期初餘額", view.TxFilter{IncludeOpening: true, AccountID: "broker"}, opening[3:]},
	}
	for _, c := range cases {
		if got := filteredIDs(t, s, c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s 得到 %v，要 %v", c.name, got, c.want)
		}
	}
}

func TestFilteredTransactionsPagesWithoutGapsOrRepeats(t *testing.T) {
	t.Parallel()
	s := filterStore(t)
	var paged []string
	for offset := 0; offset <= len(newestLiveIDs)+3; offset += 3 {
		paged = append(paged, filteredIDs(t, s, view.TxFilter{Limit: 3, Offset: offset})...)
	}
	if !slices.Equal(paged, newestLiveIDs) {
		t.Errorf("每頁 3 筆合起來是 %v，要 %v", paged, newestLiveIDs)
	}
	if got, want := filteredIDs(t, s, view.TxFilter{TagID: "trip", Limit: 2, Offset: 1}), []string{"jp-estimate", "drinks-dtf"}; !slices.Equal(got, want) {
		t.Errorf("篩選後的第 2 到 3 筆是 %v，要 %v", got, want)
	}
	if got := filteredIDs(t, s, view.TxFilter{Limit: NoLimit, Offset: 6}); !slices.Equal(got, newestLiveIDs[6:]) {
		t.Errorf("不限筆數並略過 6 筆得到 %v，要 %v", got, newestLiveIDs[6:])
	}
}

func TestFilteredTransactionsDefaultLimitAndTagsAcrossChunks(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	const total = 1001
	var changes []rules.Change
	for i := range total {
		changes = append(changes, rules.NewTransaction{TxID: fmt.Sprintf("tx-%04d", i), CreatedAt: at(1), Entry: rules.Expense{
			Date: "2026-11-02", SubcategoryID: "lunch", PaymentAccountID: "cash", Amount: k, Currency: "TWD", TagIDs: []string{"non-essential"},
		}})
	}
	mustCommit(t, s, at(1), rules.Rates{}, changes...)
	if got := filteredIDs(t, s, view.TxFilter{}); len(got) != defaultSearchLimit || got[0] != "tx-1000" {
		t.Errorf("預設得到 %d 筆，要 %d 筆", len(got), defaultSearchLimit)
	}
	all, err := s.FilteredTransactions(bg, view.TxFilter{Limit: NoLimit})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != total {
		t.Fatalf("不限筆數得到 %d 筆，要 %d 筆", len(all), total)
	}
	for i, tx := range all {
		if want := fmt.Sprintf("tx-%04d", total-1-i); tx.Row.ID != want || !slices.Equal(tx.TagNames, []string{"非必要"}) {
			t.Fatalf("第 %d 筆是 %s、標籤 %v，要 %s 與非必要", i, tx.Row.ID, tx.TagNames, want)
		}
	}
}

func TestFilteredTransactionsRejectsMalformedBounds(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	for _, f := range []view.TxFilter{
		{Month: "2026-13"},
		{DateFrom: "2026/11/01"},
		{DateTo: "2026-02-30"},
		{DateFrom: "2026-11-03", DateTo: "2026-11-02"},
		{Limit: NoLimit - 1},
		{Offset: -1},
	} {
		if got, err := s.FilteredTransactions(bg, f); err == nil {
			t.Errorf("篩選 %+v 得到 %d 筆，要錯誤", f, len(got))
		}
	}
}

func TestTransactionGivesOneLiveTransactionWithNamesAndTags(t *testing.T) {
	t.Parallel()
	s := filterStore(t)
	got, stamp, err := s.ReadTransaction(bg, "lunch-dtf")
	if err != nil {
		t.Fatal(err)
	}
	if got.Row.ID != "lunch-dtf" || got.Row.SubcatAmount != 300*k || got.CategoryID != "food" || got.SubcategoryName != "午餐" ||
		got.AccountName != "現金" || got.MerchantName != "鼎泰豐" || !slices.Equal(got.TagNames, []string{"旅行", "非必要"}) || !slices.Equal(got.Row.TagIDs, []string{"trip", "non-essential"}) {
		t.Errorf("單筆交易 %+v", got)
	}
	if v, _ := s.LedgerVersion(bg); stamp.Version != v {
		t.Errorf("標記版號 %d，要 %d", stamp.Version, v)
	}
	if got, err := s.Transaction(bg, rules.OpeningTxID("cash")); err != nil || got.Row.Kind != rules.KindOpeningBalance {
		t.Errorf("期初餘額得到 %+v（%v）", got.Row, err)
	}
	for _, id := range []string{"gone", "missing", ""} {
		got, stamp, err := s.ReadTransaction(bg, id)
		if !errors.Is(err, view.ErrNotFound) || got.Row.ID != "" || !stamp.IsZero() {
			t.Errorf("交易 %q 得到 %+v、%+v（%v），要 ErrNotFound", id, got.Row, stamp, err)
		}
	}
}
