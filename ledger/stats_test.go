package ledger

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

func expense(id, date, sub, merchant string, amount int64, minute int) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, CreatedAt: at(minute), Entry: rules.Expense{
		Date: date, SubcategoryID: sub, MerchantID: merchant, PaymentAccountID: "cash", Amount: amount, Currency: "TWD",
	}}
}

func statsStore(t *testing.T) *Store {
	t.Helper()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf", Name: "鼎泰豐"}},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "seven", Name: "7-11"}},
	)
	mustCommit(t, s, at(2), rules.Rates{},
		expense("l1", "2026-11-02", "lunch", "dtf", 300*k, 2),
		expense("l2", "2026-11-03", "lunch", "seven", 50*k, 3),
		expense("d1", "2026-11-03", "drinks", "seven", 40*k, 4),
		expense("t1", "2026-11-04", "taxi", "", 200*k, 5),
		earn("p1", "2026-11-05", "esun", 1000*k, at(6)),
		expense("dec", "2026-12-01", "lunch", "", 70*k, 7),
		earn("p2", "2026-12-05", "esun", 2000*k, at(8)),
	)
	return s
}

func TestExpenseStatsGroupCategoriesSubcategoriesAndMerchantsByAmount(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	got, err := s.Stats(bg, view.StatsQuery{Tab: "expense", Period: view.PeriodMonth, Anchor: "2026-12"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 70*k || got.PrevTotal == nil || *got.PrevTotal != 590*k {
		t.Fatalf("12 月支出 %d、前期 %v，要 70 與 590", got.Total/k, got.PrevTotal)
	}
	nov, err := s.Stats(bg, view.StatsQuery{Tab: "expense", Period: view.PeriodMonth, Anchor: "2026-11"})
	if err != nil {
		t.Fatal(err)
	}
	if len(nov.Categories) != 2 {
		t.Fatalf("11 月主類別 %+v，要飲食與交通", nov.Categories)
	}
	food, transport := nov.Categories[0], nov.Categories[1]
	if food.CategoryID != "food" || food.Amount != 390*k || food.Swatch != 1 || transport.CategoryID != "transport" || transport.Amount != 200*k || transport.Swatch != 6 {
		t.Errorf("主類別 %+v、%+v，要飲食 390（色票 1）與交通 200（色票 6）", food, transport)
	}
	if subs := food.Subcategories; len(subs) != 2 || subs[0].SubcategoryID != "lunch" || subs[0].Amount != 350*k || subs[1].SubcategoryID != "drinks" || subs[0].Swatch != 1 {
		t.Errorf("飲食的子類別 %+v，要午餐 350 在飲料 40 之前", subs)
	}
	want := []view.MerchantStat{{MerchantID: "dtf", Name: "鼎泰豐", Count: 1, Amount: 300 * k}, {MerchantID: "seven", Name: "7-11", Count: 2, Amount: 90 * k}}
	if len(nov.Merchants) != 2 || nov.Merchants[0] != want[0] || nov.Merchants[1] != want[1] {
		t.Errorf("店家統計 %+v，要 %+v", nov.Merchants, want)
	}
}

func TestSixMonthYearAndCustomPeriods(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	six, err := s.Stats(bg, view.StatsQuery{Tab: "income", Period: view.PeriodSixMonth, Anchor: "2027-05"})
	if err != nil {
		t.Fatal(err)
	}
	if six.Total != 2000*k || six.PrevTotal == nil || *six.PrevTotal != 1000*k {
		t.Errorf("近 6 個月（2026-12..2027-05）收入 %d、前期 %v，要 2000 與 1000", six.Total/k, six.PrevTotal)
	}
	year, err := s.Stats(bg, view.StatsQuery{Tab: "income", Period: view.PeriodYear, Anchor: "2026"})
	if err != nil || year.Total != 3000*k || year.PrevTotal == nil || *year.PrevTotal != 0 {
		t.Errorf("2026 年收入 %+v（%v），要 3000 與前期 0", year, err)
	}
	custom, err := s.Stats(bg, view.StatsQuery{Tab: "expense", Period: view.PeriodCustom, StartDate: "2026-11-03", EndDate: "2026-11-04"})
	if err != nil || custom.Total != 290*k || custom.PrevTotal != nil {
		t.Errorf("自訂期間支出 %+v（%v），要 290 且不比較前期", custom, err)
	}
	if _, err := s.Stats(bg, view.StatsQuery{Tab: "expense", Period: view.PeriodCustom, StartDate: "2026-11-05", EndDate: "2026-11-04"}); err == nil {
		t.Error("開始日晚於結束日要回錯誤")
	}
}

func TestBalanceStatsBucketByDayUpTo62DaysAndByMonthBeyond(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	daily, err := s.Stats(bg, view.StatsQuery{Tab: "balance", Period: view.PeriodCustom, StartDate: "2026-11-02", EndDate: "2027-01-02"})
	if err != nil {
		t.Fatal(err)
	}
	if daily.Total != 2340*k || len(daily.BalanceLine) != 62 {
		t.Fatalf("62 天結餘 %d、%d 桶，要 2340 與 62 個按日分桶", daily.Total/k, len(daily.BalanceLine))
	}
	if p := daily.BalanceLine[1]; p != (view.BalancePoint{Bucket: "2026-11-03", Expense: 90 * k, Net: -90 * k}) {
		t.Errorf("11/3 的結餘桶 %+v", p)
	}
	monthly, err := s.Stats(bg, view.StatsQuery{Tab: "balance", Period: view.PeriodCustom, StartDate: "2026-11-01", EndDate: "2027-01-02"})
	if err != nil {
		t.Fatal(err)
	}
	want := []view.BalancePoint{
		{Bucket: "2026-11", Income: 1000 * k, Expense: 590 * k, Net: 410 * k},
		{Bucket: "2026-12", Income: 2000 * k, Expense: 70 * k, Net: 1930 * k},
		{Bucket: "2027-01"},
	}
	if len(monthly.BalanceLine) != 3 || monthly.BalanceLine[0] != want[0] || monthly.BalanceLine[1] != want[1] || monthly.BalanceLine[2] != want[2] {
		t.Errorf("63 天結餘 %+v，要按月分桶 %+v", monthly.BalanceLine, want)
	}
}

func drillIDs(t *testing.T, s *Store, f view.StatsDrillFilter) []string {
	t.Helper()
	got, err := s.StatsDrillDown(bg, f)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, tx := range got {
		ids = append(ids, tx.Row.ID)
	}
	return ids
}

func TestStatsDrillDownNarrowsByCategorySubcategoryMerchantAndBucket(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	nov := view.StatsQuery{Tab: "expense", Period: view.PeriodMonth, Anchor: "2026-11"}
	cases := []struct {
		name string
		f    view.StatsDrillFilter
		want []string
	}{
		{"主類別", view.StatsDrillFilter{Query: nov, CategoryID: "food"}, []string{"l1", "l2", "d1"}},
		{"子類別", view.StatsDrillFilter{Query: nov, CategoryID: "food", SubcategoryID: "lunch"}, []string{"l1", "l2"}},
		{"店家", view.StatsDrillFilter{Query: nov, MerchantID: "seven"}, []string{"l2", "d1"}},
		{"日桶", view.StatsDrillFilter{Query: view.StatsQuery{Tab: "balance", Period: view.PeriodMonth, Anchor: "2026-11"}, BalanceBucket: "2026-11-03"}, []string{"d1", "l2"}},
		{"月桶", view.StatsDrillFilter{Query: view.StatsQuery{Tab: "balance", Period: view.PeriodYear, Anchor: "2026"}, BalanceBucket: "2026-12"}, []string{"p2", "dec"}},
	}
	for _, c := range cases {
		if got := drillIDs(t, s, c.f); !equalStrings(got, c.want) {
			t.Errorf("%s鑽取 %v，要 %v", c.name, got, c.want)
		}
	}
}

func TestBudgetStatusUsesTodayForTheDailyAllowance(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	mustCommit(t, s, at(9), rules.Rates{}, rules.SaveBudget{Budget: rules.Budget{Total: 3000 * k, ByCategory: map[string]int64{"food": 400 * k, "transport": 100 * k}}})
	set, err := s.Settings(bg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.BudgetStatus(bg, "2026-11", "2026-11-11", set)
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalLimit != 3000*k || got.TotalSpent != 590*k || got.Remaining != 2410*k || got.DailyAvailable != 2410*k/20 || got.AlertLevel != 0 {
		t.Errorf("總預算 %+v，要上限 3000、已用 590、剩 2410、每日 120.5、無提醒", got)
	}
	want := []view.CategoryBudgetStatus{
		{CategoryID: "food", Name: "飲食", Limit: 400 * k, Spent: 390 * k, Percent: 390.0 / 400},
		{CategoryID: "transport", Name: "交通", Limit: 100 * k, Spent: 200 * k, Percent: 2},
	}
	if len(got.ByCategory) != 2 || got.ByCategory[0] != want[0] || got.ByCategory[1] != want[1] {
		t.Errorf("主類別預算 %+v，要 %+v", got.ByCategory, want)
	}
	past, _ := s.BudgetStatus(bg, "2026-11", "2026-12-01", set)
	future, _ := s.BudgetStatus(bg, "2027-01", "2026-12-01", set)
	if past.DailyAvailable != 0 || future.DailyAvailable != 3000*k/31 {
		t.Errorf("過去月每日 %d、未來月每日 %d，要 0 與 3000/31", past.DailyAvailable, future.DailyAvailable)
	}
}

func TestBudgetStatusUsesCallerSettingsWithoutQueryingSettingsTables(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	mustCommit(t, s, at(9), rules.Rates{}, rules.SaveBudget{Budget: rules.Budget{Total: 3000 * k, ByCategory: map[string]int64{"food": 400 * k}}})
	set, err := s.Settings(bg)
	if err != nil {
		t.Fatal(err)
	}
	set.Budget = rules.Budget{Total: 5000 * k, ByCategory: map[string]int64{"transport": 300 * k}}

	rec := &recordingQuerier{inner: s.db}
	got, err := budgetStatus(bg, rec, "2026-11", "2026-11-11", set)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.allQueries) != 1 {
		t.Fatalf("BudgetStatus 執行了 %d 條查詢，要只查 1 條交易加總", len(rec.allQueries))
	}
	sql := rec.allQueries[0].sql
	for _, table := range []string{"payment_accounts", "FROM categories", "FROM subcategories", "FROM tags", "FROM merchants", "recurring_rules", "budgets"} {
		if strings.Contains(sql, table) {
			t.Errorf("BudgetStatus 不應查詢設定表 %q：%s", table, sql)
		}
	}
	if got.TotalLimit != 5000*k || got.TotalSpent != 590*k || got.Remaining != 4410*k || got.DailyAvailable != 4410*k/20 {
		t.Errorf("總預算未採用呼叫端設定：%+v", got)
	}
	want := []view.CategoryBudgetStatus{{CategoryID: "transport", Name: "交通", Limit: 300 * k, Spent: 200 * k, Percent: 200.0 / 300}}
	if len(got.ByCategory) != 1 || got.ByCategory[0] != want[0] {
		t.Errorf("主類別預算未採用呼叫端設定：%+v，要 %+v", got.ByCategory, want)
	}
}

type cancelAfterQuery struct {
	querier
	cancel context.CancelFunc
}

func (q cancelAfterQuery) Query(ctx context.Context, sql string, args ...any) (sqlite.Rows, error) {
	defer q.cancel()
	return q.querier.Query(ctx, sql, args...)
}

func TestBalanceLineStopsAtTheEdgesOfTheCalendar(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	ctx, cancel := context.WithTimeout(bg, 10*time.Second)
	t.Cleanup(cancel)
	for name, tc := range map[string]struct {
		query       view.StatsQuery
		count       int
		first, last string
	}{
		"最後一天":       {view.StatsQuery{Period: view.PeriodCustom, StartDate: "9999-12-31", EndDate: "9999-12-31"}, 1, "9999-12-31", "9999-12-31"},
		"最後兩個月":      {view.StatsQuery{Period: view.PeriodCustom, StartDate: "9999-10-01", EndDate: "9999-12-31"}, 3, "9999-10", "9999-12"},
		"最後一個月":      {view.StatsQuery{Period: view.PeriodMonth, Anchor: "9999-12"}, 31, "9999-12-01", "9999-12-31"},
		"最後 6 個月":    {view.StatsQuery{Period: view.PeriodSixMonth, Anchor: "9999-12"}, 6, "9999-07", "9999-12"},
		"最後一年":       {view.StatsQuery{Period: view.PeriodYear, Anchor: "9999"}, 12, "9999-01", "9999-12"},
		"第一個月往前不足":   {view.StatsQuery{Period: view.PeriodSixMonth, Anchor: "0001-01"}, 31, "0001-01-01", "0001-01-31"},
		"第 5 個月往前不足": {view.StatsQuery{Period: view.PeriodSixMonth, Anchor: "0001-05"}, 5, "0001-01", "0001-05"},
		"剛好 6 個月":    {view.StatsQuery{Period: view.PeriodSixMonth, Anchor: "0001-06"}, 6, "0001-01", "0001-06"},
	} {
		t.Run(name, func(t *testing.T) {
			tc.query.Tab = view.TabBalance
			got, err := s.Stats(ctx, tc.query)
			if err != nil {
				t.Fatal(err)
			}
			line := got.BalanceLine
			if len(line) != tc.count || line[0].Bucket != tc.first || line[len(line)-1].Bucket != tc.last {
				t.Fatalf("結餘圖有 %d 點 %+v，要 %d 點，從 %s 到 %s", len(line), line, tc.count, tc.first, tc.last)
			}
			for i := 1; i < len(line); i++ {
				if line[i].Bucket <= line[i-1].Bucket {
					t.Errorf("第 %d 點 %s 沒有接在 %s 之後", i, line[i].Bucket, line[i-1].Bucket)
				}
			}
		})
	}
	if _, err := s.Stats(ctx, view.StatsQuery{Tab: view.TabBalance, Period: view.PeriodSixMonth, Anchor: "0000-12"}); err == nil {
		t.Error("6 個月期間早於 0001-01 要回錯誤")
	}
}

func TestBalanceLineStopsOnBadSpansAndCancellation(t *testing.T) {
	t.Parallel()
	s := statsStore(t)
	for _, p := range []span{{"-001-12-01", "2026-11-30"}, {"2026-11-01", "10000-01-01"}} {
		if line, err := balanceLine(bg, s.db, p); err == nil {
			t.Errorf("%+v 得到 %d 點，要回錯誤", p, len(line))
		}
	}
	ctx, cancel := context.WithCancel(bg)
	line, err := balanceLine(ctx, cancelAfterQuery{s.db, cancel}, span{"2026-01-01", "2026-12-31"})
	if !errors.Is(err, context.Canceled) || line != nil {
		t.Errorf("取消後得到 %d 點、%v，要 context.Canceled", len(line), err)
	}
}
