package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
	"github.com/egoist/mygo/plugins/sqlite"
)

const viewVersion = 3

var viewCommands = map[string][]string{
	"home":        {"--month", "2026-11"},
	"overview":    {"--month", "2026-11"},
	"calendar":    {"--month", "2026-11"},
	"stats":       {"--tab", "expense", "--period", "month", "--anchor", "2026-11"},
	"stats-drill": {"--tab", "expense", "--period", "month", "--anchor", "2026-11"},
	"prefill":     {"--subcategory", "electronics"},
}

func viewArgs(name string, extra ...string) []string {
	return slices.Concat([]string{"view", name}, viewCommands[name], extra)
}

func newViewHarness(t *testing.T) *writeHarness {
	t.Helper()
	h := newWriteHarness(t)
	h.seedTransactions(t)
	bankTx := func(id, date, subcategoryID string, amount int64) rules.Change {
		return rules.NewTransaction{TxID: id, CreatedAt: h.now, Entry: rules.Expense{
			Date: date, SubcategoryID: subcategoryID, PaymentAccountID: "bank", PaymentMethod: rules.MethodCard, Amount: amount, Currency: "TWD",
		}}
	}
	h.commit(t, "test",
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "stock", Name: "證券", Kind: rules.AccountInvestment, Currency: "TWD", Icon: "trending-up", SettlementAccountID: "bank"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("stock"), CreatedAt: h.now, Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "stock", Amount: 1000000}},
	)
	h.commit(t, "test",
		rules.NewTransaction{TxID: "sale", CreatedAt: h.now, Entry: rules.Transfer{Date: "2026-11-08", FromAccountID: "stock", ToAccountID: "bank", Amount: 900000, ToAmount: 950000}},
		rules.NewTransaction{TxID: "salary", CreatedAt: h.now, Entry: rules.Income{Date: "2026-10-05", SubcategoryID: "salary", PaymentAccountID: "bank", Amount: 30000000, Currency: "TWD"}},
		bankTx("october", "2026-10-20", "lunch", 200000),
		bankTx("before-same-day", "2025-11-12", "lunch", 50000),
		bankTx("after-same-day", "2025-11-13", "lunch", 70000),
		rules.SaveBudget{Budget: rules.Budget{Total: 2000000, ByCategory: map[string]int64{"shopping": 700000}}},
	)
	return h
}

func nilSlices(v reflect.Value, path string) []string {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		return nilSlices(v.Elem(), path)
	case reflect.Struct:
		var out []string
		for i := range v.NumField() {
			out = append(out, nilSlices(v.Field(i), path+"."+v.Type().Field(i).Name)...)
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return []string{path}
		}
		var out []string
		for i := range v.Len() {
			out = append(out, nilSlices(v.Index(i), fmt.Sprintf("%s[%d]", path, i))...)
		}
		return out
	}
	return nil
}

func sameData(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		gotRaw, _ := json.Marshal(got)
		wantRaw, _ := json.Marshal(want)
		t.Errorf("%s = %s\n要 %s", what, gotRaw, wantRaw)
	}
}

func TestViewsNeverReturnNullLists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	check := func(t *testing.T, name string, data any) {
		t.Helper()
		if missing := nilSlices(reflect.ValueOf(data), name); len(missing) != 0 {
			t.Errorf("這些清單是 null：%v", missing)
		}
	}
	for name, newLedger := range map[string]func(*testing.T) *writeHarness{"空帳本": newWriteHarness, "有交易": newViewHarness} {
		t.Run(name, func(t *testing.T) {
			h := newLedger(t)
			c := h.client(t)
			check(t, "home", must[cliproto.ViewHomeResult](t)(c.ViewHome(ctx, cliproto.ViewHomeRequest{Month: "2026-11"})))
			check(t, "overview", must[cliproto.ViewOverviewResult](t)(c.ViewOverview(ctx, cliproto.ViewOverviewRequest{Month: "2026-11"})))
			check(t, "calendar", must[cliproto.ViewCalendarResult](t)(c.ViewCalendar(ctx, cliproto.ViewCalendarRequest{Month: "2026-11"})))
			for _, tab := range []cliproto.StatsTab{cliproto.StatsTabExpense, cliproto.StatsTabIncome, cliproto.StatsTabBalance} {
				q := cliproto.StatsQuery{Tab: tab, Period: cliproto.StatsPeriodMonth, Anchor: "2026-11"}
				check(t, "stats "+string(tab), must[cliproto.ViewStatsResult](t)(c.ViewStats(ctx, cliproto.ViewStatsRequest{StatsQuery: q, BudgetMonth: "2026-11"})))
				check(t, "stats-drill "+string(tab), must[cliproto.ViewStatsDrillResult](t)(c.ViewStatsDrill(ctx, cliproto.ViewStatsDrillRequest{StatsDrillFilter: cliproto.StatsDrillFilter{StatsQuery: q}})))
			}
			for _, sub := range []string{"", "lunch"} {
				check(t, "prefill "+sub, must[cliproto.ViewPrefillResult](t)(c.ViewPrefill(ctx, cliproto.ViewPrefillRequest{SubcategoryID: sub})))
			}
		})
	}
}

func TestViewOverviewEqualsTheSingleCommands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newViewHarness(t)
	h.pair(t)
	c := h.client(t)
	got := must[cliproto.ViewOverviewResult](t)(c.ViewOverview(ctx, cliproto.ViewOverviewRequest{Month: "2026-11"}))
	if got.LedgerVersion != viewVersion || got.Month != "2026-11" || got.Today != "2026-11-12" {
		t.Errorf("表頭 = %+v", got)
	}
	sameData(t, "categories", got.Settings.Categories, must[cliproto.CategoryListResult](t)(c.CategoryList(ctx, cliproto.CategoryListRequest{})).Categories)
	sameData(t, "recurring", got.Settings.Recurring, must[cliproto.RecurringListResult](t)(c.RecurringList(ctx, cliproto.RecurringListRequest{})).Recurring)
	sameData(t, "merchant_uses", got.Uses.MerchantUses, must[cliproto.MerchantListResult](t)(c.MerchantList(ctx, cliproto.MerchantListRequest{})).Merchants)
	sameData(t, "tag_uses", got.Uses.TagUses, must[cliproto.TagListResult](t)(c.TagList(ctx, cliproto.TagListRequest{})).Tags)
	sameData(t, "accounts", *got.Accounts, must[cliproto.AccountListResult](t)(c.AccountList(ctx, cliproto.AccountListRequest{})).AccountGroups)
	sameData(t, "budget", *got.Budget, must[cliproto.BudgetGetResult](t)(c.BudgetGet(ctx, cliproto.BudgetGetRequest{Month: "2026-11"})).BudgetStatus)
	sameData(t, "sync_status", *got.SyncStatus, must[cliproto.StatusResult](t)(c.Status(ctx, cliproto.StatusRequest{})))
	if got.SyncStatus.PendingChanges == nil || *got.SyncStatus.PendingChanges != viewVersion || !*got.SyncStatus.Paired {
		t.Errorf("sync_status = %+v", got.SyncStatus)
	}
	sameData(t, "merchants", got.Settings.Merchants, []cliproto.NamedRef{{ID: "bic", Name: "BicCamera"}})
	sameData(t, "tags", got.Settings.Tags, []cliproto.NamedRef{{ID: "non-essential", Name: "非必要"}, {ID: "trip", Name: "旅行"}, {ID: "gift", Name: "禮物"}})
	sameData(t, "預算設定", got.Settings.Budget, cliproto.Budget{TotalMilli: new(int64(2000000)), Categories: []cliproto.CategoryBudget{{CategoryID: "shopping", LimitMilli: 700000}}})
	if len(got.Settings.Accounts) != 4 || *got.Accounts.Investment[0].OpeningDate != "2026-11-01" || got.Accounts.Investment[0].BalanceMilli != 100000 {
		t.Errorf("accounts = %+v，investment = %+v", got.Settings.Accounts, got.Accounts.Investment)
	}
	uses := got.Uses.SubcategoryUses
	if top := uses[:2]; top[0].ID != "lunch" || top[0].UseCount != 3 || top[1].ID != "electronics" || top[1].UseCount != 3 {
		t.Errorf("最常用的子類別 = %+v", top)
	}
	if slices.ContainsFunc(uses, func(u cliproto.UsedItem) bool { return u.ID == "snacks" || u.ID == "books" || u.ID == "fx-gain-loss" }) {
		t.Errorf("封存的子類別和系統子類別不得出現在記帳頁清單：%+v", uses)
	}

	home := must[cliproto.ViewHomeResult](t)(c.ViewHome(ctx, cliproto.ViewHomeRequest{Month: "2026-11"}))
	sameData(t, "首頁", home, cliproto.ViewHomeResult{LedgerVersion: viewVersion, Month: "2026-11", Today: "2026-11-12", Home: got.Home, Budget: got.Budget, Streak: got.Streak})
	if home.Home.ExpenseMilli != 935000 || home.Home.IncomeMilli != 50000 || home.Home.NetMilli != -885000 || home.Home.MissingSubcategory {
		t.Errorf("月收支 = %+v", home.Home)
	}
	var listed []cliproto.Transaction
	var net int64
	for _, d := range home.Home.Days {
		listed = append(listed, d.Transactions...)
		net += d.NetMilli
	}
	sameData(t, "每日交易", listed, must[cliproto.TxListResult](t)(c.TxList(ctx, cliproto.TxListRequest{Month: "2026-11"})).Transactions)
	if net != home.Home.NetMilli {
		t.Errorf("每日淨額合計 = %d", net)
	}
}

func TestViewHomeStreakFollowsToday(t *testing.T) {
	t.Parallel()
	h := newViewHarness(t)
	for today, want := range map[string]cliproto.Streak{
		"2026-11-06": {Days: 3, RecordedToday: true},
		"2026-11-07": {Days: 3},
		"2026-11-12": {},
	} {
		got := must[cliproto.ViewHomeResult](t)(h.client(t).ViewHome(context.Background(), cliproto.ViewHomeRequest{Month: "2026-11", Today: today}))
		if got.Today != today || *got.Streak != want {
			t.Errorf("%s = %+v，要 %+v", today, got.Streak, want)
		}
	}
}

func TestViewCalendarListsEachDay(t *testing.T) {
	t.Parallel()
	h := newViewHarness(t)
	wantJSON(t, h.data(t, "view", "calendar", "--month", "2026-11"), `{"ledger_version":3,"month":"2026-11","net_milli":-885000,"days":[
{"date":"2026-11-02","net_milli":-100000},{"date":"2026-11-03","net_milli":-100500},{"date":"2026-11-04","net_milli":0},
{"date":"2026-11-05","net_milli":-635000},{"date":"2026-11-06","net_milli":0},{"date":"2026-11-07","net_milli":-99500},{"date":"2026-11-08","net_milli":50000}]}`)
	wantJSON(t, h.data(t, "view", "calendar", "--month", "2020-02"), `{"ledger_version":3,"month":"2020-02","net_milli":0,"days":[]}`)
}

func TestViewStatsCoversEveryTabAndPeriod(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newViewHarness(t)
	c := h.client(t)
	type totals struct{ expense, income int64 }
	for _, period := range []struct {
		name     string
		query    cliproto.StatsQuery
		total    totals
		previous *cliproto.StatsQuery
		before   totals
		whole    *totals
		points   int
	}{
		{"單月", cliproto.StatsQuery{Period: "month", Anchor: "2026-11"}, totals{935000, 50000},
			&cliproto.StatsQuery{Period: "month", Anchor: "2026-10"}, totals{200000, 30000000}, &totals{200000, 30000000}, 30},
		{"6 個月", cliproto.StatsQuery{Period: "six_month", Anchor: "2026-11"}, totals{1135000, 30050000},
			&cliproto.StatsQuery{Period: "six_month", Anchor: "2026-05"}, totals{}, &totals{}, 6},
		{"今年", cliproto.StatsQuery{Period: "year", Anchor: "2026"}, totals{1135000, 30050000},
			&cliproto.StatsQuery{Period: "custom", StartDate: "2025-01-01", EndDate: "2025-11-12"}, totals{50000, 0}, &totals{120000, 0}, 12},
		{"去年", cliproto.StatsQuery{Period: "year", Anchor: "2025"}, totals{120000, 0},
			&cliproto.StatsQuery{Period: "year", Anchor: "2024"}, totals{}, &totals{}, 12},
		{"自訂", cliproto.StatsQuery{Period: "custom", StartDate: "2026-10-01", EndDate: "2026-11-05"}, totals{1035500, 30000000}, nil, totals{}, nil, 36},
	} {
		for tab, pick := range map[cliproto.StatsTab]func(totals) int64{
			"expense": func(v totals) int64 { return v.expense },
			"income":  func(v totals) int64 { return v.income },
			"balance": func(v totals) int64 { return v.income - v.expense },
		} {
			t.Run(period.name+" "+string(tab), func(t *testing.T) {
				q := period.query
				q.Tab = tab
				got := must[cliproto.ViewStatsResult](t)(c.ViewStats(ctx, cliproto.ViewStatsRequest{StatsQuery: q}))
				if got.LedgerVersion != viewVersion || got.Query != q || got.Today != "2026-11-12" || *got.FirstTransactionDate != "2025-11-12" || got.ThisMonthBudget.Month != "2026-11" {
					t.Errorf("表頭 = %+v", got)
				}
				if got.Current.TotalMilli != pick(period.total) {
					t.Errorf("本期 = %d，要 %d", got.Current.TotalMilli, pick(period.total))
				}
				if period.previous == nil {
					if got.PreviousQuery != nil || got.Previous != nil || got.Current.PrevTotalMilli != nil {
						t.Errorf("自訂期間不得有前期：%+v", got)
					}
				} else {
					want := *period.previous
					want.Tab = tab
					if *got.PreviousQuery != want || got.Previous.TotalMilli != pick(period.before) || *got.Current.PrevTotalMilli != pick(*period.whole) {
						t.Errorf("前期 = %+v %+v，prev_total = %d", got.PreviousQuery, got.Previous, *got.Current.PrevTotalMilli)
					}
				}
				if wantBudget := tab == "expense" && q.Period == "month"; (got.Budget != nil) != wantBudget || (got.BudgetSpent != nil) != wantBudget {
					t.Errorf("budget = %+v，budget_spent = %+v", got.Budget, got.BudgetSpent)
				}
				if tab == "balance" {
					if len(got.Current.BalanceLine) != period.points || len(got.Current.Categories) != 0 {
						t.Errorf("結餘圖有 %d 點，要 %d", len(got.Current.BalanceLine), period.points)
					}
				} else if len(got.Current.BalanceLine) != 0 {
					t.Errorf("balance_line = %+v", got.Current.BalanceLine)
				}

				drill := must[cliproto.ViewStatsDrillResult](t)(c.ViewStatsDrill(ctx, cliproto.ViewStatsDrillRequest{StatsDrillFilter: cliproto.StatsDrillFilter{StatsQuery: q}}))
				if drill.LedgerVersion != viewVersion || drill.TotalMilli != got.Current.TotalMilli || drill.Count != len(drill.Transactions) {
					t.Errorf("統計底下的交易 = %d 筆 %d，統計是 %d", drill.Count, drill.TotalMilli, got.Current.TotalMilli)
				}
			})
		}
	}
}

func TestViewStatsMapsEveryBreakdown(t *testing.T) {
	t.Parallel()
	h := newViewHarness(t)
	got := must[cliproto.ViewStatsResult](t)(h.client(t).ViewStats(context.Background(), cliproto.ViewStatsRequest{
		StatsQuery: cliproto.StatsQuery{Tab: "expense", Period: "month", Anchor: "2026-11"}, Today: "2026-11-30",
	}))
	sameData(t, "主類別", got.Current.Categories[0], cliproto.CategoryStat{CategoryID: "shopping", Name: "消費", Swatch: 4, AmountMilli: 635000, Count: 3,
		Subcategories: []cliproto.SubcategoryStat{{SubcategoryID: "electronics", Name: "3C", Icon: "laptop", Swatch: 2, AmountMilli: 635000, Count: 3}}})
	sameData(t, "店家", got.Current.Merchants, []cliproto.MerchantStat{{MerchantID: "bic", Name: "BicCamera", AmountMilli: 420000, Count: 1}})
	sameData(t, "預算", *got.Budget, cliproto.BudgetStatus{Month: "2026-11", TotalLimitMilli: 2000000, TotalSpentMilli: 935000, RemainingMilli: 1065000, DailyAvailableMilli: 1065000,
		Categories: []cliproto.CategoryBudgetStatus{{CategoryID: "shopping", Name: "消費", LimitMilli: 700000, SpentMilli: 635000, UsedRatio: 635.0 / 700}}})
	sameData(t, "預算月份的支出", got.BudgetSpent, got.Current)

	other := must[cliproto.ViewStatsResult](t)(h.client(t).ViewStats(context.Background(), cliproto.ViewStatsRequest{
		StatsQuery: cliproto.StatsQuery{Tab: "balance", Period: "custom", StartDate: "2026-11-05", EndDate: "2026-11-08"}, BudgetMonth: "2026-10",
	}))
	if other.Budget.Month != "2026-10" || other.Budget.TotalSpentMilli != 200000 || other.BudgetSpent.TotalMilli != 200000 {
		t.Errorf("--budget-month = %+v %+v", other.Budget, other.BudgetSpent)
	}
	sameData(t, "結餘圖", other.Current.BalanceLine, []cliproto.BalancePoint{
		{Bucket: "2026-11-05", ExpenseMilli: 635000, NetMilli: -635000}, {Bucket: "2026-11-06"},
		{Bucket: "2026-11-07", ExpenseMilli: 99500, NetMilli: -99500}, {Bucket: "2026-11-08", IncomeMilli: 50000, NetMilli: 50000},
	})
}

func TestViewStatsReportsReadErrorsInsteadOfZeros(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newViewHarness(t)
	db, err := sqlite.Open(ctx, filepath.Join(h.dir, "test.db"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, pragmaErr := db.Query(ctx, "PRAGMA foreign_keys = OFF")
	_, err = db.Query(ctx, "UPDATE categories SET kind = 'income' WHERE id = 'shopping'")
	if err := errors.Join(pragmaErr, err, db.Close()); err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]cliproto.ViewStatsRequest{
		"統計本身": {StatsQuery: cliproto.StatsQuery{Tab: "expense", Period: "six_month", Anchor: "2026-11"}},
		"前期":   {StatsQuery: cliproto.StatsQuery{Tab: "expense", Period: "month", Anchor: "2026-12"}},
		"預算月份": {StatsQuery: cliproto.StatsQuery{Tab: "income", Period: "year", Anchor: "2020"}, BudgetMonth: "2026-11"},
	} {
		if _, err := h.client(t).ViewStats(ctx, q); err == nil {
			t.Errorf("%s讀取失敗時仍回報成功", name)
		} else {
			h.wantCommandError(t, err, cliproto.CodeInternal, 1)
		}
	}
}

func TestPreviousYearStopsOnTheSameDay(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for today, end := range map[string]string{"2024-02-29": "2023-02-28", "2024-03-01": "2023-03-01", "2024-12-31": "2023-12-31"} {
		got := must[cliproto.ViewStatsResult](t)(h.client(t).ViewStats(context.Background(), cliproto.ViewStatsRequest{
			StatsQuery: cliproto.StatsQuery{Tab: "expense", Period: "year", Anchor: "2024"}, Today: today,
		}))
		if got.PreviousQuery == nil || got.PreviousQuery.StartDate != "2023-01-01" || got.PreviousQuery.EndDate != end || got.FirstTransactionDate != nil {
			t.Errorf("%s 的前期 = %+v，要到 %s", today, got.PreviousQuery, end)
		}
	}
	for _, q := range [][]string{{"--period", "year", "--anchor", "0000"}, {"--period", "month", "--anchor", "0000-01"}} {
		if data := h.data(t, append([]string{"view", "stats", "--tab", "expense"}, q...)...); !strings.Contains(data, `"previous":null`) {
			t.Errorf("%v = %s", q, data)
		}
	}
}

func TestViewStatsDrillFilters(t *testing.T) {
	t.Parallel()
	h := newViewHarness(t)
	month := cliproto.StatsQuery{Period: "month", Anchor: "2026-11"}
	for _, tc := range []struct {
		name   string
		tab    cliproto.StatsTab
		filter cliproto.StatsDrillFilter
		ids    []string
		total  int64
	}{
		{"主類別", "expense", cliproto.StatsDrillFilter{CategoryID: "shopping"}, []string{"camera", "bag", "book"}, 635000},
		{"子類別", "expense", cliproto.StatsDrillFilter{SubcategoryID: "subscriptions"}, []string{"fee"}, 100500},
		{"店家", "expense", cliproto.StatsDrillFilter{MerchantID: "bic"}, []string{"camera"}, 420000},
		{"投資損益", "income", cliproto.StatsDrillFilter{CategoryID: "investment"}, []string{"sale"}, 50000},
		{"結餘的某一天", "balance", cliproto.StatsDrillFilter{Bucket: "2026-11-08"}, []string{"sale"}, 50000},
		{"結餘的某一月", "balance", cliproto.StatsDrillFilter{Bucket: "2026-11", SubcategoryID: "fx-gain-loss"}, []string{"exchange"}, -100000},
		{"條件互斥", "expense", cliproto.StatsDrillFilter{CategoryID: "food", MerchantID: "bic"}, []string{}, 0},
	} {
		tc.filter.StatsQuery = month
		tc.filter.Tab = tc.tab
		got := must[cliproto.ViewStatsDrillResult](t)(h.client(t).ViewStatsDrill(context.Background(), cliproto.ViewStatsDrillRequest{StatsDrillFilter: tc.filter}))
		ids := []string{}
		for _, tx := range got.Transactions {
			ids = append(ids, tx.ID)
		}
		if !slices.Equal(ids, tc.ids) || got.TotalMilli != tc.total || got.Count != len(tc.ids) || got.Filter != tc.filter || got.LedgerVersion != viewVersion {
			t.Errorf("%s = %v %+v", tc.name, ids, got)
		}
	}
}

func TestViewPrefillListsItemsByUse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newViewHarness(t)
	h.commit(t, "test", rules.NewTransaction{TxID: "again", CreatedAt: h.now.Add(time.Hour), Entry: rules.Expense{
		Date: "2026-11-09", Item: "背包", SubcategoryID: "electronics", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 300000, Currency: "TWD",
	}})
	c := h.client(t)
	got := must[cliproto.ViewPrefillResult](t)(c.ViewPrefill(ctx, cliproto.ViewPrefillRequest{SubcategoryID: "electronics"}))
	if got.LedgerVersion != viewVersion+1 || *got.SubcategoryID != "electronics" || len(got.ItemUsage) != 3 {
		t.Fatalf("prefill = %+v", got)
	}
	first := got.ItemUsage[0]
	if first.Item != "背包" || first.UseCount != 2 || *first.LastDate != "2026-11-09" || *first.LastAmountMilli != 300000 || *first.LastCurrency != "TWD" ||
		*first.LastAccountID != "cash" || *first.LastPaymentMethod != "cash" || first.LastUsedAt == nil {
		t.Errorf("最常用品項 = %+v", first)
	}
	if p := got.LastPayments; p.Expense.AccountID != "cash" || *p.Expense.PaymentMethod != "cash" || p.Income.AccountID != "bank" || p.Income.PaymentMethod != nil {
		t.Errorf("last_payments = %+v %+v", p.Expense, p.Income)
	}
	overview := must[cliproto.ViewOverviewResult](t)(c.ViewOverview(ctx, cliproto.ViewOverviewRequest{Month: "2026-11"}))
	sameData(t, "設定", got.Settings, overview.Settings)
	sameData(t, "使用次數", got.UsageLists, *overview.Uses)
	if top := got.SubcategoryUses[0]; top.ID != "electronics" || top.UseCount != 4 {
		t.Errorf("最常用子類別 = %+v", top)
	}

	plain := must[cliproto.ViewPrefillResult](t)(c.ViewPrefill(ctx, cliproto.ViewPrefillRequest{}))
	if plain.SubcategoryID != nil || plain.ItemUsage == nil || len(plain.ItemUsage) != 0 || plain.LastPayments != nil {
		t.Errorf("沒有指定子類別 = %+v", plain)
	}
	_, err := c.ViewPrefill(ctx, cliproto.ViewPrefillRequest{SubcategoryID: "nope"})
	h.wantCommandError(t, err, cliproto.CodeNotFound, 1)
}

func TestViewOverviewSurvivesUnknownSyncState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	secret := kuramaisync.RecoveryKeyPrefix + strings.Repeat("Ab3_", 6)
	for name, breakIt := range map[string]func(*testing.T, *writeHarness){
		"狀態檔損毀":  func(t *testing.T, h *writeHarness) { breakSyncState(t, h.cliHarness) },
		"版本是負數":  func(t *testing.T, h *writeHarness) { h.writeState(t, []byte(`{"synced_ledger_version":-1}`)) },
		"憑證讀不到":  func(_ *testing.T, h *writeHarness) { h.credStore = lockedCredStore{h.creds} },
		"錯誤帶有機密": func(_ *testing.T, h *writeHarness) { h.credStore = unreadableCredStore{h.creds, errors.New(secret)} },
	} {
		t.Run(name, func(t *testing.T) {
			h := newViewHarness(t)
			h.pair(t)
			breakIt(t, h)
			c := h.client(t)
			got := must[cliproto.ViewOverviewResult](t)(c.ViewOverview(ctx, cliproto.ViewOverviewRequest{Month: "2026-11"}))
			st := got.SyncStatus
			if got.LedgerVersion != viewVersion || got.Home.ExpenseMilli != 935000 || st.SyncStatus != cliproto.SyncStatusUnknown || st.PendingChanges != nil ||
				st.SyncError == nil || st.SyncError.Code != cliproto.CodeSyncStateUnknown {
				t.Errorf("overview = %+v，sync_status = %+v", got, st)
			}
			if leaksSecret(st.SyncError.Message, secret) {
				t.Error("sync_error 含有機密內容")
			}
			if out := h.mustRun(t, viewArgs("overview")...); leaksSecret(out, secret) || !strings.Contains(out, "狀態：未知") {
				t.Errorf("文字輸出 = %q", out)
			}
			_, err := c.ViewOverview(ctx, cliproto.ViewOverviewRequest{Month: "2026-11", Sync: true})
			h.wantCommandError(t, err, cliproto.CodeSyncStateUnknown, 1)
		})
	}
}

func TestViewsRejectBadFlagsBeforeTouchingAnything(t *testing.T) {
	t.Parallel()
	stats := []string{"--tab", "expense", "--period"}
	with := func(extra ...string) []string { return slices.Concat(stats, extra) }
	cases := map[string][][]string{
		"home":     {{}, {"--month", "2026-13"}, {"--month", "2026-11-01"}, {"--month", "2026-11", "--today", "2026-02-30"}, {"--month", "2026-11", "extra"}},
		"overview": {{}, {"--month", "nope"}, {"--month", "2026-11", "--today", ""}, {"--month", "2026-11", "extra"}},
		"calendar": {{}, {"--month", "2026/11"}, {"--month", "2026-11", "extra"}, {"--month", "2026-11", "--today", "2026-11-01"}},
		"prefill":  {{"extra"}, {"--month", "2026-11"}},
	}
	periods := [][]string{
		{}, {"--tab", "expense"}, {"--period", "month", "--anchor", "2026-11"}, {"--tab", "all", "--period", "month", "--anchor", "2026-11"}, with("week"),
		with("month"), with("month", "--anchor", "2026"), with("month", "--anchor", "2026-11", "--start", "2026-11-01"),
		with("six_month"), with("six_month", "--anchor", "2026-00"), with("six_month", "--anchor", "0000-12"), with("six_month", "--anchor", "2026-11", "--end", "2026-11-01"),
		with("year"), with("year", "--anchor", "2026-11"), with("year", "--anchor", "26"),
		with("custom"), with("custom", "--start", "2026-11-01"), with("custom", "--end", "2026-11-01"), with("custom", "--start", "2026-11-31", "--end", "2026-12-01"),
		with("custom", "--start", "2026-11-02", "--end", "2026-11-01"), with("custom", "--start", "2026-11-01", "--end", "2026-11-02", "--anchor", "2026-11"),
		with("month", "--anchor", "2026-11", "extra"),
	}
	cases["stats"] = append(slices.Clone(periods), with("month", "--anchor", "2026-11", "--budget-month", "2026"), with("month", "--anchor", "2026-11", "--today", "x"),
		with("month", "--anchor", "2026-11", "--bucket", "2026-11"))
	cases["stats-drill"] = append(slices.Clone(periods), with("month", "--anchor", "2026-11", "--bucket", "2026"), with("month", "--anchor", "2026-11", "--bucket", "2026-11-40"),
		with("month", "--anchor", "2026-11", "--budget-month", "2026-11"))
	h := newWriteHarness(t)
	for name, flags := range cases {
		for _, extra := range flags {
			args := slices.Concat([]string{"--json", "--env", "test", "view", name, "--sync"}, extra)
			code, out, errOut := h.run(args...)
			if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error == nil || env.Error.Code != cliproto.CodeUsage {
				t.Errorf("%v = %d %s", args, code, out)
			}
		}
		if code, out, _ := h.run(append([]string{"--json"}, viewArgs(name)...)...); code != 2 || !strings.Contains(out, "--env") {
			t.Errorf("view %s 沒有 --env = %d %s", name, code, out)
		}
	}
	h.wantNoCloudRequests(t)
	requireNoLedger(t, h.cliHarness)
}

func TestViewsWithSyncPullFirstAndReportPartial(t *testing.T) {
	t.Parallel()
	cloud := newViewHarness(t)
	cloud.pair(t)
	cloud.mustRun(t, "sync")
	for name := range viewCommands {
		t.Run(name, func(t *testing.T) {
			h := cloud.device(t)
			var data struct {
				LedgerVersion int64 `json:"ledger_version"`
			}
			if err := json.Unmarshal([]byte(h.data(t, viewArgs(name, "--sync")...)), &data); err != nil || data.LedgerVersion != viewVersion {
				t.Errorf("拉取後 = %+v（%v）", data, err)
			}

			h = cloud.device(t)
			h.hook.afterGet = func() { breakSyncState(t, h.cliHarness) }
			env := h.mustPartial(t, cliproto.CodeSyncStateUnknown, viewArgs(name, "--sync")...)
			if err := json.Unmarshal(env.Data, &data); err != nil || data.LedgerVersion != viewVersion || !env.Sync.PullUpdated || env.Sync.Seq != 1 || env.Error.Code != cliproto.CodeSyncIncomplete {
				t.Errorf("partial = %s %+v（%v）", env.Data, env.Sync, err)
			}

			h = cloud.device(t)
			h.hook.getErr = errors.New("connection reset")
			code, out, errOut := h.run(append([]string{"--json", "--env", "test"}, viewArgs(name, "--sync")...)...)
			if env := mustEnvelope(t, code, out, errOut); code != 1 || env.Error.Code != cliproto.CodeSyncFailed {
				t.Errorf("沒有拉到就失敗 = %d %s", code, out)
			}
		})
	}
	h := cloud.device(t)
	res, err := h.client(t).ViewPrefill(context.Background(), cliproto.ViewPrefillRequest{SubcategoryID: "nope", Sync: true})
	if err != nil || res.Outcome != cliproto.OutcomePartial || res.Error.Code != cliproto.CodeNotFound || res.Data.LedgerVersion != viewVersion || !res.Sync.PullUpdated || res.Sync.Error != nil {
		t.Errorf("拉取後查無子類別 = %+v（%v）", res, err)
	}
}

func TestViewOverviewNeverMixesLedgerVersions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	h.commit(t, "test", saveCash())
	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	done := make(chan error, 1)
	stop := make(chan struct{})
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			if _, err := s.Commit(ctx, []rules.Change{rules.NewTransaction{TxID: fmt.Sprint("tx-", i), CreatedAt: h.now, Entry: rules.Expense{
				Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 1000, Currency: "TWD",
			}}}, h.now, rules.Rates{}); err != nil {
				done <- err
				return
			}
		}
	}()
	for range 15 {
		res, err := h.client(t).ViewOverview(ctx, cliproto.ViewOverviewRequest{Month: "2026-11"})
		if err != nil {
			wantCode(t, err, cliproto.CodeVersionConflict)
			continue
		}
		got := res.Data
		count := got.LedgerVersion - 1
		lunch := got.Uses.SubcategoryUses[0]
		if got.Home.ExpenseMilli != count*1000 || got.Budget.TotalSpentMilli != count*1000 || got.Accounts.CashAndBank[0].BalanceMilli != -count*1000 ||
			int64(lunch.UseCount) != count || *got.SyncStatus.PendingChanges != got.LedgerVersion || got.SyncStatus.LedgerVersion != got.LedgerVersion {
			t.Errorf("第 %d 版混到其他版本：home=%d budget=%d uses=%+v", got.LedgerVersion, got.Home.ExpenseMilli, got.Budget.TotalSpentMilli, lunch)
		}
	}
	close(stop)
	if err := errors.Join(<-done, s.Close()); err != nil {
		t.Error(err)
	}
}

func TestViewTextOutput(t *testing.T) {
	t.Parallel()
	h := newViewHarness(t)
	for name, wants := range map[string][]string{
		"home":        {"2026-11 支出 935，收入 50，結餘 -885 TWD\n", "2026-11 已用 935 / 2000 TWD", "連續記帳 0 天，今天還沒記帳\n", "2026-11-05\t-635 TWD\n", "相機"},
		"overview":    {"環境：test\n", "證券 (stock)", "2026-11 支出 935"},
		"calendar":    {"2026-11 結餘 -885 TWD\n", "2026-11-08\t50\n"},
		"stats":       {"合計 935 TWD\n前期合計 200 TWD\n", "消費 (shopping)\t635\t3 筆\n  - 3C (electronics)\t635\t3 筆\n", "店家 BicCamera (bic)\t420\t1 筆\n", "2026-11 已用 935"},
		"stats-drill": {"共 6 筆，合計 935 TWD\n", "相機"},
		"prefill":     {"子類別：\n", "店家：\nBicCamera (bic)\t用過 1 次\n", "標籤：\n", "常用品項：\n", "相機\t用過 1 次\t2000 JPY\n"},
	} {
		out := h.mustRun(t, viewArgs(name)...)
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("view %s 缺少 %q：\n%s", name, want, out)
			}
		}
	}
	if out := h.mustRun(t, "view", "stats", "--tab", "balance", "--period", "custom", "--start", "2026-11-08", "--end", "2026-11-08"); out != "合計 50 TWD\n2026-11-08\t收入 50\t支出 0\t結餘 50\n" {
		t.Errorf("結餘 = %q", out)
	}
	empty := newHarness(t)
	if out := empty.mustRun(t, viewArgs("home")...); !strings.Contains(out, "沒有設定預算") || !strings.Contains(out, "沒有符合條件的交易。") {
		t.Errorf("空帳本 = %q", out)
	}
}

func (h *writeHarness) cloudOnly(t *testing.T) *writeHarness {
	t.Helper()
	other := h.device(t)
	t.Cleanup(func() {
		requireNoLedger(t, other.cliHarness)
		if left, err := filepath.Glob(filepath.Join(other.dir, "inspect-*")); err != nil || len(left) != 0 {
			t.Errorf("暫存檔沒有清掉：%v（%v）", left, err)
		}
	})
	return other
}

func TestSnapshotInspectPreviewsWithoutCreatingALedger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newViewHarness(t)
	h.pair(t)
	old := h.loadCreds(t)
	oldKey, err := kuramaisync.EncodeRecoveryKey(old.KeyID, old.Key)
	if err != nil {
		t.Fatal(err)
	}
	h.mustRun(t, "sync")

	t.Run("目前的金鑰", func(t *testing.T) {
		fresh := h.cloudOnly(t)
		got := must[cliproto.SnapshotInspectResult](t)(fresh.client(t).SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 1}))
		listed := must[cliproto.SnapshotListResult](t)(fresh.client(t).SnapshotList(ctx)).Snapshots[0]
		if want := (cliproto.SnapshotInspectResult{Snapshot: listed, KeyID: old.KeyID, UserVersion: ledger.CurrentUserVersion, TxCount: 13}); got != want {
			t.Errorf("SnapshotInspect() = %+v，要 %+v", got, want)
		}
		if out := fresh.mustRun(t, "snapshot", "inspect", "--seq", "1"); !strings.HasPrefix(out, "seq=1\t") || !strings.Contains(out, fmt.Sprintf("存活交易：%d 筆\nkey_id：%s\n", got.TxCount, old.KeyID)) {
			t.Errorf("文字輸出 = %q", out)
		}
	})
	t.Run("本機已有帳本", func(t *testing.T) {
		before := h.storedVersion(t)
		must[cliproto.SnapshotInspectResult](t)(h.client(t).SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 1}))
		if after := h.storedVersion(t); after != before {
			t.Errorf("檢查快照改了帳本：%d → %d", before, after)
		}
	})

	h.mustRun(t, "rotate-key")
	t.Run("舊金鑰", func(t *testing.T) {
		fresh := h.cloudOnly(t)
		c := fresh.client(t)
		_, err := c.SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 1})
		if d := fresh.wantCommandError(t, err, cliproto.CodeRecoveryKeyRequired, 1); d == nil || d.KeyID != old.KeyID {
			t.Errorf("details = %+v，要 key_id %s", d, old.KeyID)
		}
		got := must[cliproto.SnapshotInspectResult](t)(c.SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 1, RecoveryKey: " " + oldKey + "\n"}))
		if got.Seq != 1 || got.KeyID != old.KeyID || got.TxCount == 0 {
			t.Errorf("帶復原金鑰 = %+v", got)
		}
		if rotated := must[cliproto.SnapshotInspectResult](t)(c.SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 2})); rotated.KeyID == old.KeyID {
			t.Errorf("輪換後的快照仍用舊金鑰：%+v", rotated)
		}
		broken := oldKey[:len(oldKey)-1]
		_, err = c.SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 1, RecoveryKey: broken})
		fresh.wantCommandError(t, err, cliproto.CodeCorruptRecoveryKey, 2)
		for _, asJSON := range []string{"--json=true", "--json=false"} {
			if code, out, errOut := fresh.run(asJSON, "snapshot", "inspect", "--env", "test", "--seq", "1", "--recovery-key", broken); code != 2 || leaksSecret(out+errOut, broken) {
				t.Errorf("%s 壞掉的復原金鑰 = %d %q %q", asJSON, code, out, errOut)
			}
		}
	})
	t.Run("錯誤", func(t *testing.T) {
		fresh := h.cloudOnly(t)
		for _, args := range [][]string{{}, {"--seq", "0"}, {"--seq", "-1"}, {"--seq", "x"}, {"--seq", "1", "extra"}} {
			code, out, errOut := fresh.run(append([]string{"--json", "--env", "test", "snapshot", "inspect"}, args...)...)
			if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != cliproto.CodeUsage {
				t.Errorf("%v = %d %s", args, code, out)
			}
		}
		_, err := fresh.client(t).SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 99})
		fresh.wantCommandError(t, err, cliproto.CodeSnapshotNotFound, 1)
		fresh.hook.getErr = errors.New("下載失敗 " + oldKey)
		fresh.wantRedacted(t, 1, []string{oldKey}, "snapshot", "inspect", "--seq", "1")
		fresh.hook.getErr = nil

		current := h.loadCreds(t)
		notLedger, err := kuramaisync.SealSnapshot([]byte("不是 SQLite"), current.KeyID, current.Key, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		for seq, tc := range map[uint64]struct {
			body []byte
			code cliproto.Code
		}{8: {notLedger, cliproto.CodeSyncFailed}, 9: {[]byte("短"), cliproto.CodeCorruptSnapshot}} {
			h.srv.Put(fmt.Sprintf("snapshots/%010d.enc", seq), r2fake.Object{Body: tc.body, LastModified: h.now})
			_, err := fresh.client(t).SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: seq})
			fresh.wantCommandError(t, err, tc.code, 1)
		}

		unpaired := newWriteHarness(t)
		_, err = unpaired.client(t).SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 1})
		unpaired.wantCommandError(t, err, cliproto.CodeSyncNotPaired, 1)
		requireNoLedger(t, unpaired.cliHarness)

		h.srv.SetAccessKeyID("rotated")
		_, err = fresh.client(t).SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 1})
		fresh.wantCommandError(t, err, cliproto.CodeSyncAuthFailed, 4)
	})
}

func TestViewStatsStopsAtTheEdgesOfTheCalendar(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	c := newViewHarness(t).client(t)
	for _, tc := range []struct {
		query       cliproto.StatsQuery
		count       int
		first, last string
	}{
		{cliproto.StatsQuery{Period: "custom", StartDate: "9999-12-30", EndDate: "9999-12-31"}, 2, "9999-12-30", "9999-12-31"},
		{cliproto.StatsQuery{Period: "month", Anchor: "9999-12"}, 31, "9999-12-01", "9999-12-31"},
		{cliproto.StatsQuery{Period: "six_month", Anchor: "9999-12"}, 6, "9999-07", "9999-12"},
		{cliproto.StatsQuery{Period: "year", Anchor: "9999"}, 12, "9999-01", "9999-12"},
		{cliproto.StatsQuery{Period: "six_month", Anchor: "0001-01"}, 31, "0001-01-01", "0001-01-31"},
		{cliproto.StatsQuery{Period: "six_month", Anchor: "0001-08"}, 6, "0001-03", "0001-08"},
	} {
		tc.query.Tab = "balance"
		got := must[cliproto.ViewStatsResult](t)(c.ViewStats(ctx, cliproto.ViewStatsRequest{StatsQuery: tc.query}))
		line := got.Current.BalanceLine
		if len(line) != tc.count || line[0].Bucket != tc.first || line[len(line)-1].Bucket != tc.last {
			t.Errorf("%+v 有 %d 點 %+v，要 %d 點，從 %s 到 %s", tc.query, len(line), line, tc.count, tc.first, tc.last)
		}
	}
}

func TestViewStatsSaysWhetherThePreviousPeriodHasHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	stats := func(period cliproto.StatsPeriod, anchor string) cliproto.ViewStatsResult {
		t.Helper()
		return must[cliproto.ViewStatsResult](t)(h.client(t).ViewStats(ctx, cliproto.ViewStatsRequest{
			StatsQuery: cliproto.StatsQuery{Tab: "expense", Period: period, Anchor: anchor}, Today: "2027-06-15",
		}))
	}
	if stats("month", "2026-12").HasPrevious {
		t.Error("空帳本沒有前期")
	}
	h.commit(t, "test", saveCash(), rules.NewTransaction{TxID: "first", CreatedAt: h.now, Entry: rules.Expense{
		Date: "2026-11-02", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 120000, Currency: "TWD",
	}})
	for _, tc := range []struct {
		period cliproto.StatsPeriod
		anchor string
		want   bool
	}{
		{"month", "2026-11", false},
		{"month", "2026-12", true},
		{"six_month", "2027-09", false},
		{"six_month", "2027-10", true},
		{"year", "2026", false},
		{"year", "2027", false},
		{"year", "2028", true},
	} {
		got := stats(tc.period, tc.anchor)
		if got.HasPrevious != tc.want || got.Previous == nil || got.PreviousQuery == nil {
			t.Errorf("%s %s = has_previous %t，previous %+v，要 %t 且保留前期資料", tc.period, tc.anchor, got.HasPrevious, got.Previous, tc.want)
		}
		out := h.mustRun(t, "view", "stats", "--tab", "expense", "--period", string(tc.period), "--anchor", tc.anchor, "--today", "2027-06-15")
		if strings.Contains(out, "前期合計") != tc.want {
			t.Errorf("%s %s 的文字輸出 = %q", tc.period, tc.anchor, out)
		}
	}
	h.commit(t, "test", rules.NewTransaction{TxID: "earlier", CreatedAt: h.now, Entry: rules.Expense{
		Date: "2026-01-31", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 120000, Currency: "TWD",
	}})
	if got := stats("year", "2027"); !got.HasPrevious || got.PreviousQuery.Period != "custom" {
		t.Errorf("今年和去年同期 = has_previous %t，%+v", got.HasPrevious, got.PreviousQuery)
	}
	custom := must[cliproto.ViewStatsResult](t)(h.client(t).ViewStats(ctx, cliproto.ViewStatsRequest{
		StatsQuery: cliproto.StatsQuery{Tab: "expense", Period: "custom", StartDate: "2027-01-01", EndDate: "2027-01-31"},
	}))
	if custom.HasPrevious {
		t.Error("自訂期間沒有前期")
	}
}

func TestViewTransactionsCarryTheIconOfTheSameVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cloud := newViewHarness(t)
	cloud.pair(t)
	cloud.mustRun(t, "sync")
	h := cloud.device(t)
	month := cliproto.StatsDrillFilter{StatsQuery: cliproto.StatsQuery{Tab: "expense", Period: "month", Anchor: "2026-11"}, SubcategoryID: "electronics"}
	check := func(c *cliproto.Client, sync bool, version int64, icon string, swatch int) {
		t.Helper()
		home := must[cliproto.ViewHomeResult](t)(c.ViewHome(ctx, cliproto.ViewHomeRequest{Month: "2026-11", Sync: sync}))
		drill := must[cliproto.ViewStatsDrillResult](t)(c.ViewStatsDrill(ctx, cliproto.ViewStatsDrillRequest{StatsDrillFilter: month}))
		if home.LedgerVersion != version || drill.LedgerVersion != version || drill.Count != 3 {
			t.Fatalf("home 第 %d 版，stats-drill 第 %d 版有 %d 筆，要第 %d 版 3 筆", home.LedgerVersion, drill.LedgerVersion, drill.Count, version)
		}
		seen := 0
		for _, d := range home.Home.Days {
			for _, tx := range d.Transactions {
				if tx.Subcategory == nil && (tx.SubcategoryIcon != "" || tx.Swatch != 0) {
					t.Errorf("沒有子類別的交易 = %+v", tx)
				}
				if tx.Subcategory == nil || tx.Subcategory.ID != "electronics" {
					continue
				}
				seen++
				if tx.SubcategoryIcon != icon || tx.Swatch != swatch {
					t.Errorf("首頁的 %s = %s %d，要 %s %d", tx.ID, tx.SubcategoryIcon, tx.Swatch, icon, swatch)
				}
			}
		}
		if seen != 3 {
			t.Errorf("首頁有 %d 筆 3C，要 3", seen)
		}
		for _, tx := range drill.Transactions {
			if tx.SubcategoryIcon != icon || tx.Swatch != swatch {
				t.Errorf("統計底下的 %s = %s %d，要 %s %d", tx.ID, tx.SubcategoryIcon, tx.Swatch, icon, swatch)
			}
		}
	}
	check(h.client(t), true, viewVersion, "laptop", 2)
	must[cliproto.SubcategoryWriteResult](t)(cloud.client(t).SubcategoryEdit(ctx, cliproto.SubcategoryEditRequest{ID: "electronics", Icon: new("coffee"), Swatch: new(9)}, cliproto.WriteOptions{Sync: true}))
	check(cloud.client(t), false, viewVersion+1, "coffee", 9)
	check(h.client(t), true, viewVersion+1, "coffee", 9)
}

func (h *writeHarness) addExpense(t *testing.T, id string) {
	t.Helper()
	h.commit(t, "test", rules.NewTransaction{TxID: id, CreatedAt: h.now, Entry: rules.Expense{
		Date: "2026-11-05", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Amount: 1000, Currency: "TWD",
	}})
}

func TestOverviewSyncStatusFollowsAPushDuringTheRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	h.pair(t)
	h.commit(t, "test", saveCash())
	h.addExpense(t, "second")
	h.mustRun(t, "sync")
	h.addExpense(t, "third")
	c := newCLI(h.deps())
	c.env.val = "test"
	ec, err := c.openEnv(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer ec.close()
	status := func(race func(reads int)) (cliproto.StatusResult, int) {
		t.Helper()
		reads := 0
		got, err := readWithSyncStatus(ec, false, func() (int64, error) {
			reads++
			race(reads)
			read, err := ec.store.ReadOverview(ctx, view.OverviewRequest{Month: "2026-11", Today: "2026-11-12"})
			return read.Stamp.Version, err
		})
		if err != nil {
			t.Fatal(err)
		}
		return got, reads
	}

	got, reads := status(func(reads int) {
		if reads == 1 {
			h.mustRun(t, "sync")
			h.addExpense(t, "fourth")
		}
	})
	if got.LedgerVersion != 4 || *got.SyncedSeq != 2 || got.PendingChanges == nil || *got.PendingChanges != 1 || got.SyncStatus != cliproto.SyncStatusNone || reads != 2 {
		t.Errorf("讀取期間上傳第 3 版 = %+v，讀了 %d 次，要第 4 版、1 筆待上傳、讀 2 次", got, reads)
	}

	got, reads = status(func(reads int) {
		h.mustRun(t, "sync")
		h.addExpense(t, fmt.Sprint("race-", reads))
	})
	if got.LedgerVersion != 7 || got.PendingChanges != nil || got.SyncStatus != cliproto.SyncStatusUnknown || got.SyncError == nil || got.SyncError.Code != cliproto.CodeSyncStateUnknown || reads != maxStatusAttempts {
		t.Errorf("每次讀取都遇到上傳 = %+v，讀了 %d 次，要 unknown 且不回報筆數", got, reads)
	}
}

func TestViewOverviewRechecksTheSyncCursor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		moves   int
		pending *int64
		status  cliproto.SyncStatus
	}{
		"游標移動 1 次": {1, new(int64(1)), cliproto.SyncStatusNone},
		"游標一直移動":   {100, nil, cliproto.SyncStatusUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			h := newViewHarness(t)
			h.pair(t)
			h.writeState(t, []byte(`{"synced_seq":1,"synced_ledger_version":1}`))
			loads := 0
			h.credStore = loadHookCredStore{h.creds, func() {
				if loads++; loads > 1 && loads <= tc.moves+1 {
					h.writeState(t, fmt.Appendf(nil, `{"synced_seq":%d,"synced_ledger_version":2}`, loads))
				}
			}}
			got := must[cliproto.ViewOverviewResult](t)(h.client(t).ViewOverview(ctx, cliproto.ViewOverviewRequest{Month: "2026-11"}))
			st := got.SyncStatus
			if got.LedgerVersion != viewVersion || st.LedgerVersion != viewVersion || st.SyncStatus != tc.status || !reflect.DeepEqual(st.PendingChanges, tc.pending) {
				t.Errorf("第 %d 版的同步狀態 = %+v", got.LedgerVersion, st)
			}
		})
	}
}

func TestSnapshotSeqIsAlwaysDecimal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	h.pair(t)
	h.commit(t, "test", saveCash())
	h.mustRun(t, "sync")
	first, ok := h.srv.Get("snapshots/0000000001.enc")
	if !ok {
		t.Fatal("雲端沒有第 1 份快照")
	}
	for seq := 2; seq <= 10; seq++ {
		h.srv.Put(fmt.Sprintf("snapshots/%010d.enc", seq), first)
	}
	for raw, want := range map[string]uint64{"0000000008": 8, "0000000009": 9, "0000000010": 10} {
		var inspected cliproto.SnapshotInspectResult
		if err := json.Unmarshal([]byte(h.data(t, "snapshot", "inspect", "--seq", raw)), &inspected); err != nil || inspected.Seq != want {
			t.Errorf("snapshot inspect --seq %s = %+v（%v），要 %d", raw, inspected, err, want)
		}
		var restored cliproto.SnapshotRestoreResult
		if err := json.Unmarshal([]byte(h.data(t, "snapshot", "restore", "--seq", raw)), &restored); err != nil || restored.RestoredSeq != want {
			t.Errorf("snapshot restore --seq %s = %+v（%v），要 %d", raw, restored, err, want)
		}
	}
	before := len(h.srv.Requests())
	for _, action := range []string{"inspect", "restore"} {
		for _, raw := range []string{"", "0", "0x8", "0b1", "0o7", "1_0", "+1", "-1", "1.5", "18446744073709551616"} {
			code, out, errOut := h.runCtx(ctx, "--json", "--env", "test", "snapshot", action, "--seq", raw)
			if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != cliproto.CodeUsage {
				t.Errorf("snapshot %s --seq %q = %d %s", action, raw, code, out)
			}
		}
	}
	if after := len(h.srv.Requests()); after != before {
		t.Errorf("序號無效時不得連線雲端，多了 %d 次請求", after-before)
	}
}

func TestSnapshotCommandsReadTheRecoveryKeyFromStdin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	h.pair(t)
	old := h.loadCreds(t)
	oldKey, err := kuramaisync.EncodeRecoveryKey(old.KeyID, old.Key)
	if err != nil {
		t.Fatal(err)
	}
	h.commit(t, "test", saveCash())
	h.mustRun(t, "sync")
	h.mustRun(t, "rotate-key")

	var calls [][]string
	recording := cliproto.RunnerFunc(func(ctx context.Context, req cliproto.Request) (cliproto.Response, error) {
		calls = append(calls, req.Args)
		return h.runner().Run(ctx, req)
	})
	c, err := cliproto.NewClient(cliproto.EnvTest, recording)
	if err != nil {
		t.Fatal(err)
	}
	if got := must[cliproto.SnapshotInspectResult](t)(c.SnapshotInspect(ctx, cliproto.SnapshotInspectRequest{Seq: 1, RecoveryKey: oldKey})); got.KeyID != old.KeyID {
		t.Errorf("SnapshotInspect() = %+v", got)
	}
	if got := must[cliproto.SnapshotRestoreResult](t)(c.SnapshotRestore(ctx, cliproto.SnapshotRestoreRequest{Seq: 1, RecoveryKey: oldKey})); got.RestoredSeq != 1 {
		t.Errorf("SnapshotRestore() = %+v", got)
	}
	for _, args := range calls {
		if joined := strings.Join(args, " "); leaksSecret(joined, oldKey) || !slices.Contains(args, "--recovery-key=-") {
			t.Errorf("snapshot %s 沒有改用標準輸入傳送復原金鑰", args[4])
		}
	}

	for _, action := range []string{"inspect", "restore"} {
		for name, tc := range map[string]struct{ flag, stdin string }{
			"換行":     {"-", oldKey + "\n"},
			"CRLF":   {"-", oldKey + "\r\n"},
			"帶 BOM":  {"-", string(utf8BOM) + oldKey + "\r\n"},
			"直接寫在旗標": {oldKey, ""},
		} {
			h.stdin = strings.NewReader(tc.stdin)
			if code, out, errOut := h.run("--env", "test", "snapshot", action, "--seq", "1", "--recovery-key", tc.flag); code != 0 || leaksSecret(out+errOut, oldKey) {
				t.Errorf("snapshot %s %s = %d %q %q", action, name, code, out, errOut)
			}
		}
		for stdin, want := range map[string]cliproto.Code{"": cliproto.CodeUsage, " \r\n": cliproto.CodeUsage, oldKey[:len(oldKey)-1]: cliproto.CodeCorruptRecoveryKey} {
			h.stdin = strings.NewReader(stdin)
			code, out, errOut := h.run("--json", "--env", "test", "snapshot", action, "--seq", "1", "--recovery-key", "-")
			if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != want || leaksSecret(out, oldKey) {
				t.Errorf("snapshot %s 的標準輸入無效 = %d，要 %s", action, code, want)
			}
		}
		if code, out, errOut := h.run("snapshot", action, "--help"); code != 0 || !strings.Contains(out+errOut, "建議用 - 從標準輸入讀取") {
			t.Errorf("snapshot %s --help = %d %q %q", action, code, out, errOut)
		}
	}
}

func TestSnapshotInspectChecksTheTempDir(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	h.commit(t, "test", saveCash())
	h.mustRun(t, "sync")
	fresh := h.cloudOnly(t)

	dir := t.TempDir()
	kept := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(kept, []byte("呼叫端的檔案"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh.mustRun(t, "snapshot", "inspect", "--seq", "1", "--temp-dir", dir)
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 || left[0].Name() != "other.txt" {
		t.Errorf("呼叫端的目錄剩下 %v（%v），要只留原本的檔案", left, err)
	}

	link := filepath.Join(t.TempDir(), "link")
	invalid := map[string]string{"不存在": filepath.Join(dir, "missing"), "檔案": kept, "空字串": ""}
	if err := os.Symlink(dir, link); err == nil {
		invalid["符號連結"] = link
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	before := len(h.srv.Requests())
	for name, path := range invalid {
		code, out, errOut := fresh.run("--json", "--env", "test", "snapshot", "inspect", "--seq", "1", "--temp-dir", path)
		if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != cliproto.CodeUsage {
			t.Errorf("%s = %d %s", name, code, out)
		}
	}
	if after := len(h.srv.Requests()); after != before {
		t.Errorf("暫存目錄無效時不得下載快照，多了 %d 次請求", after-before)
	}
}

func TestInterruptibleReaderStopsWaitingWhenCanceled(t *testing.T) {
	t.Parallel()
	whole, err := io.ReadAll(interruptibleReader(context.Background(), strings.NewReader("完整內容")))
	if err != nil || string(whole) != "完整內容" {
		t.Errorf("= %q（%v）", whole, err)
	}
	silent, feed := io.Pipe()
	t.Cleanup(func() { _ = feed.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(interruptibleReader(ctx, silent))
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("得到 %v，要 context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("取消後仍在等標準輸入")
	}
}
