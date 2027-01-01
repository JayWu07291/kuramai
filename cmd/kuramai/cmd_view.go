package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
)

const (
	monthLayout = "2006-01"
	yearLayout  = "2006"
)

func (c *cli) runView(ctx context.Context, args []string) error {
	return c.runResource(ctx, "view", args,
		action{"home", c.runViewHome}, action{"overview", c.runViewOverview}, action{"calendar", c.runViewCalendar},
		action{"stats", c.runViewStats}, action{"stats-drill", c.runViewStatsDrill}, action{"prefill", c.runViewPrefill})
}

func (c *cli) addTodayFlag(fs *flag.FlagSet, usage string) *string {
	return fs.String("today", rates.TodayAt(c.d.now()), usage+" YYYY-MM-DD，預設台灣今天")
}

func protoHome(home view.HomeMonthData) *cliproto.HomeMonth {
	out := &cliproto.HomeMonth{
		Month: home.Month, ExpenseMilli: home.Expense, IncomeMilli: home.Income, NetMilli: home.Net,
		Days: make([]cliproto.DayGroup, len(home.Days)), MissingSubcategory: home.MissingSub,
	}
	for i, d := range home.Days {
		out.Days[i] = cliproto.DayGroup{Date: d.Date, NetMilli: d.NetAmount, Transactions: protoTransactions(d.Transactions)}
	}
	return out
}

func protoStreak(s view.StreakInfo) *cliproto.Streak {
	return &cliproto.Streak{Days: s.Days, RecordedToday: s.RecordedToday}
}

func protoSettings(set rules.Settings) *cliproto.Settings {
	out := &cliproto.Settings{
		Categories: protoCategories(set), Merchants: make([]cliproto.NamedRef, len(set.Merchants)), Tags: make([]cliproto.NamedRef, len(set.Tags)),
		Budget: protoBudget(set.Budget), Recurring: protoRecurringList(set.RecurringRules), Accounts: make([]cliproto.AccountItem, len(set.PaymentAccounts)),
	}
	for i, m := range set.Merchants {
		out.Merchants[i] = cliproto.NamedRef{ID: m.ID, Name: m.Name}
	}
	for i, t := range set.Tags {
		out.Tags[i] = cliproto.NamedRef{ID: t.ID, Name: t.Name}
	}
	for i, a := range set.PaymentAccounts {
		out.Accounts[i] = protoAccount(a)
	}
	return out
}

func protoUsageLists(set rules.Settings, subcategories rules.Uses, others rules.MerchantTagUses) cliproto.UsageLists {
	out := cliproto.UsageLists{
		SubcategoryUses: []cliproto.UsedItem{}, MerchantUses: usedMerchants(set, others.Merchants), TagUses: usedTags(set, others.Tags),
	}
	for _, kind := range []rules.Kind{rules.KindExpense, rules.KindIncome} {
		for _, s := range rules.SubcategoriesByUse(kind, set.Categories, set.Subcategories, subcategories) {
			out.SubcategoryUses = append(out.SubcategoryUses, usedItem(s.ID, s.Name, subcategories))
		}
	}
	return out
}

func printHome(w io.Writer, home view.HomeMonthData, budget cliproto.BudgetStatus, streak view.StreakInfo) {
	_, _ = fmt.Fprintf(w, "%s 支出 %s，收入 %s，結餘 %s TWD\n", home.Month, formatMilli(home.Expense), formatMilli(home.Income), formatMilli(home.Net))
	printBudgetStatus(w, budget)
	recorded := "今天還沒記帳"
	if streak.RecordedToday {
		recorded = "今天已記帳"
	}
	_, _ = fmt.Fprintf(w, "連續記帳 %d 天，%s\n", streak.Days, recorded)
	if len(home.Days) == 0 {
		printTransactions(w, nil)
	}
	for _, d := range home.Days {
		_, _ = fmt.Fprintf(w, "%s\t%s TWD\n", d.Date, formatMilli(d.NetAmount))
		printTransactions(w, d.Transactions)
	}
}

func (c *cli) parseMonthView(fs *flag.FlagSet, args []string) (view.OverviewRequest, bool, error) {
	month := fs.String("month", "", "月份 YYYY-MM（必填）")
	today := c.addTodayFlag(fs, "計算每日可用金額與連續記帳天數的日期")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return view.OverviewRequest{}, false, err
	}
	return view.OverviewRequest{Month: *month, Today: *today}, *doSync, cmp.Or(checkMonthFlag("month", *month), checkDateFlag("today", *today))
}

func (c *cli) runViewHome(ctx context.Context, args []string) error {
	req, doSync, err := c.parseMonthView(c.newFlagSet("kuramai view home"), args)
	if err != nil {
		return err
	}
	var read view.OverviewResult
	return runRead(ctx, c, doSync, func(version int64) cliproto.ViewHomeResult {
		return cliproto.ViewHomeResult{LedgerVersion: version, Month: req.Month, Today: req.Today}
	}, func(ec *envContext) (cliproto.ViewHomeResult, error) {
		var err error
		if read, err = ec.store.ReadOverview(ctx, req); err != nil {
			return cliproto.ViewHomeResult{}, err
		}
		budget := protoBudgetStatus(read.Budget)
		return cliproto.ViewHomeResult{
			LedgerVersion: read.Stamp.Version, Month: req.Month, Today: req.Today,
			Home: protoHome(read.Home), Budget: &budget, Streak: protoStreak(read.Streak),
		}, nil
	}, func(w io.Writer, data cliproto.ViewHomeResult) { printHome(w, read.Home, *data.Budget, read.Streak) })
}

func (c *cli) runViewOverview(ctx context.Context, args []string) error {
	req, doSync, err := c.parseMonthView(c.newFlagSet("kuramai view overview"), args)
	if err != nil {
		return err
	}
	var read view.OverviewResult
	return runRead(ctx, c, doSync, func(version int64) cliproto.ViewOverviewResult {
		return cliproto.ViewOverviewResult{LedgerVersion: version, Month: req.Month, Today: req.Today}
	}, func(ec *envContext) (cliproto.ViewOverviewResult, error) {
		status, err := readWithSyncStatus(ec, doSync, func() (int64, error) {
			var err error
			read, err = ec.store.ReadOverview(ctx, req)
			return read.Stamp.Version, err
		})
		if err != nil {
			return cliproto.ViewOverviewResult{}, err
		}
		uses := protoUsageLists(read.Settings, read.SubcategoryUses, read.MerchantTagUses)
		accounts := protoAccountGroups(read.Accounts)
		budget := protoBudgetStatus(read.Budget)
		return cliproto.ViewOverviewResult{
			LedgerVersion: read.Stamp.Version, Month: req.Month, Today: req.Today,
			Settings: protoSettings(read.Settings), Uses: &uses, Home: protoHome(read.Home), Accounts: &accounts,
			Streak: protoStreak(read.Streak), Budget: &budget, SyncStatus: &status,
		}, nil
	}, func(w io.Writer, data cliproto.ViewOverviewResult) {
		printStatus(w, *data.SyncStatus)
		printAccounts(w, *data.Accounts)
		printHome(w, read.Home, *data.Budget, read.Streak)
	})
}

func (c *cli) runViewCalendar(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai view calendar")
	month := fs.String("month", "", "月份 YYYY-MM（必填）")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if err := checkMonthFlag("month", *month); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.ViewCalendarResult {
		return cliproto.ViewCalendarResult{LedgerVersion: version, Month: *month}
	}, func(ec *envContext) (cliproto.ViewCalendarResult, error) {
		read, stamp, err := ec.store.ReadCalendarMonth(ctx, *month)
		data := cliproto.ViewCalendarResult{LedgerVersion: stamp.Version, Month: *month, Days: []cliproto.CalendarDay{}}
		for _, date := range slices.Sorted(maps.Keys(read.DayNet)) {
			data.Days = append(data.Days, cliproto.CalendarDay{Date: date, NetMilli: read.DayNet[date]})
			data.NetMilli += read.DayNet[date]
		}
		return data, err
	}, func(w io.Writer, data cliproto.ViewCalendarResult) {
		_, _ = fmt.Fprintf(w, "%s 結餘 %s TWD\n", data.Month, formatMilli(data.NetMilli))
		for _, d := range data.Days {
			_, _ = fmt.Fprintf(w, "%s\t%s\n", d.Date, formatMilli(d.NetMilli))
		}
	})
}

func addStatsQueryFlags(fs *flag.FlagSet, q *view.StatsQuery) {
	fs.StringVar(&q.Tab, "tab", "", "統計分頁：expense、income 或 balance（必填）")
	fs.StringVar((*string)(&q.Period), "period", "", "統計期間：month、six_month、year 或 custom（必填）")
	fs.StringVar(&q.Anchor, "anchor", "", "month 和 six_month 的最後一個月 YYYY-MM，或 year 的年份 YYYY（這 3 種期間必填）")
	fs.StringVar(&q.StartDate, "start", "", "custom 的開始日 YYYY-MM-DD（custom 必填）")
	fs.StringVar(&q.EndDate, "end", "", "custom 的結束日 YYYY-MM-DD，含當天（custom 必填）")
}

func checkStatsQuery(q view.StatsQuery) error {
	if !slices.Contains([]string{view.TabExpense, view.TabIncome, view.TabBalance}, q.Tab) {
		return usageErrorf("--tab 只接受 expense、income 或 balance，收到 %q", q.Tab)
	}
	if q.Period != view.PeriodCustom && (q.StartDate != "" || q.EndDate != "") {
		return usageErrorf("只有 --period custom 接受 --start 與 --end")
	}
	switch q.Period {
	case view.PeriodMonth, view.PeriodSixMonth:
		if err := checkMonthFlag("anchor", q.Anchor); err != nil {
			return err
		}
		if q.Period == view.PeriodSixMonth && q.Anchor < "0001-01" {
			return usageErrorf("--period six_month 的 --anchor 不得早於 0001-01，收到 %q", q.Anchor)
		}
		return nil
	case view.PeriodYear:
		if _, err := time.Parse(yearLayout, q.Anchor); err != nil {
			return usageErrorf("--anchor 必須是 YYYY，收到 %q", q.Anchor)
		}
		return nil
	case view.PeriodCustom:
		if q.Anchor != "" {
			return usageErrorf("--period custom 不接受 --anchor，請改用 --start 與 --end")
		}
		if err := cmp.Or(checkDateFlag("start", q.StartDate), checkDateFlag("end", q.EndDate)); err != nil {
			return err
		}
		if q.StartDate > q.EndDate {
			return usageErrorf("--start %s 不得晚於 --end %s", q.StartDate, q.EndDate)
		}
		return nil
	}
	return usageErrorf("--period 只接受 month、six_month、year 或 custom，收到 %q", q.Period)
}

func previousStatsQuery(q view.StatsQuery, today string) *view.StatsQuery {
	prev := view.StatsQuery{Tab: q.Tab, Period: q.Period}
	layout, years, months := monthLayout, 0, -1
	switch q.Period {
	case view.PeriodSixMonth:
		months = -6
	case view.PeriodYear:
		layout, years, months = yearLayout, -1, 0
	case view.PeriodCustom:
		return nil
	}
	first, err := time.Parse(layout, q.Anchor)
	if err != nil {
		return nil
	}
	start := first.AddDate(years, months, 0)
	if start.Year() < 1 {
		return nil
	}
	prev.Anchor = start.Format(layout)
	if day, err := time.Parse(time.DateOnly, today); err == nil && q.Period == view.PeriodYear && day.Year() == first.Year() {
		end := day.AddDate(-1, 0, 0)
		if end.Month() != day.Month() {
			end = end.AddDate(0, 0, -end.Day())
		}
		prev = view.StatsQuery{Tab: q.Tab, Period: view.PeriodCustom, StartDate: start.Format(time.DateOnly), EndDate: end.Format(time.DateOnly)}
	}
	return &prev
}

func firstMonthOf(q view.StatsQuery) string {
	switch q.Period {
	case view.PeriodSixMonth:
		if last, err := time.Parse(monthLayout, q.Anchor); err == nil {
			return last.AddDate(0, -5, 0).Format(monthLayout)
		}
	case view.PeriodYear:
		return q.Anchor + "-01"
	case view.PeriodCustom:
		return q.StartDate[:len(monthLayout)]
	}
	return q.Anchor
}

func hasPreviousStats(prev *view.StatsQuery, firstDate string) bool {
	return prev != nil && firstDate != "" && firstMonthOf(*prev) >= firstDate[:len(monthLayout)]
}

func protoStatsQuery(q view.StatsQuery) cliproto.StatsQuery {
	return cliproto.StatsQuery{
		Tab: cliproto.StatsTab(q.Tab), Period: cliproto.StatsPeriod(q.Period), Anchor: q.Anchor, StartDate: q.StartDate, EndDate: q.EndDate,
	}
}

func protoStatsData(d view.StatsData) *cliproto.StatsData {
	out := &cliproto.StatsData{
		TotalMilli: d.Total, PrevTotalMilli: d.PrevTotal, Categories: make([]cliproto.CategoryStat, len(d.Categories)),
		Merchants: make([]cliproto.MerchantStat, len(d.Merchants)), BalanceLine: make([]cliproto.BalancePoint, len(d.BalanceLine)),
	}
	for i, c := range d.Categories {
		out.Categories[i] = cliproto.CategoryStat{
			CategoryID: c.CategoryID, Name: c.Name, Swatch: c.Swatch, AmountMilli: c.Amount, Count: c.Count,
			Subcategories: make([]cliproto.SubcategoryStat, len(c.Subcategories)),
		}
		for j, s := range c.Subcategories {
			out.Categories[i].Subcategories[j] = cliproto.SubcategoryStat{
				SubcategoryID: s.SubcategoryID, Name: s.Name, Icon: s.Icon, Swatch: s.Swatch, AmountMilli: s.Amount, Count: s.Count,
			}
		}
	}
	for i, m := range d.Merchants {
		out.Merchants[i] = cliproto.MerchantStat{MerchantID: m.MerchantID, Name: m.Name, AmountMilli: m.Amount, Count: m.Count}
	}
	for i, p := range d.BalanceLine {
		out.BalanceLine[i] = cliproto.BalancePoint{Bucket: p.Bucket, IncomeMilli: p.Income, ExpenseMilli: p.Expense, NetMilli: p.Net}
	}
	return out
}

func protoViewStats(req view.StatsRequest, read view.StatsResult) cliproto.ViewStatsResult {
	thisMonth := protoBudgetStatus(read.ThisMonthBudget)
	data := cliproto.ViewStatsResult{
		LedgerVersion: read.Stamp.Version, Query: protoStatsQuery(req.Query), Today: req.Today, Settings: protoSettings(read.Settings),
		FirstTransactionDate: optionalRef(read.FirstTransactionDate), Current: protoStatsData(read.Data), ThisMonthBudget: &thisMonth,
		HasPrevious: hasPreviousStats(req.Prev, read.FirstTransactionDate),
	}
	if read.PrevData != nil {
		previous := protoStatsQuery(*req.Prev)
		data.PreviousQuery, data.Previous = &previous, protoStatsData(*read.PrevData)
	}
	if req.BudgetMonth != "" {
		budget := protoBudgetStatus(read.BudgetStatus)
		data.Budget, data.BudgetSpent = &budget, protoStatsData(read.BudgetSpent)
	}
	return data
}

func (c *cli) runViewStats(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai view stats")
	var req view.StatsRequest
	addStatsQueryFlags(fs, &req.Query)
	fs.StringVar(&req.BudgetMonth, "budget-month", "", "一併讀取這個月的預算 YYYY-MM；--tab expense --period month 預設用 --anchor")
	today := c.addTodayFlag(fs, "計算每日可用金額與去年同期的日期")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	req.Today = *today
	if err := cmp.Or(checkStatsQuery(req.Query), checkDateFlag("today", req.Today)); err != nil {
		return err
	}
	if req.BudgetMonth == "" && req.Query.Tab == view.TabExpense && req.Query.Period == view.PeriodMonth {
		req.BudgetMonth = req.Query.Anchor
	}
	if req.BudgetMonth != "" {
		if err := checkMonthFlag("budget-month", req.BudgetMonth); err != nil {
			return err
		}
	}
	req.Prev = previousStatsQuery(req.Query, req.Today)
	return runRead(ctx, c, *doSync, func(version int64) cliproto.ViewStatsResult {
		return cliproto.ViewStatsResult{LedgerVersion: version, Query: protoStatsQuery(req.Query), Today: req.Today}
	}, func(ec *envContext) (cliproto.ViewStatsResult, error) {
		read, err := ec.store.ReadStats(ctx, req)
		if err := errors.Join(err, read.StatsErr, read.ThisMonthBudgetErr, read.BudgetErr); err != nil {
			return cliproto.ViewStatsResult{}, err
		}
		return protoViewStats(req, read), nil
	}, printStats)
}

func printStats(w io.Writer, data cliproto.ViewStatsResult) {
	_, _ = fmt.Fprintf(w, "合計 %s TWD\n", formatMilli(data.Current.TotalMilli))
	if data.HasPrevious {
		_, _ = fmt.Fprintf(w, "前期合計 %s TWD\n", formatMilli(data.Previous.TotalMilli))
	}
	for _, c := range data.Current.Categories {
		_, _ = fmt.Fprintf(w, "%s (%s)\t%s\t%d 筆\n", c.Name, c.CategoryID, formatMilli(c.AmountMilli), c.Count)
		for _, s := range c.Subcategories {
			_, _ = fmt.Fprintf(w, "  - %s (%s)\t%s\t%d 筆\n", s.Name, s.SubcategoryID, formatMilli(s.AmountMilli), s.Count)
		}
	}
	for _, m := range data.Current.Merchants {
		_, _ = fmt.Fprintf(w, "店家 %s (%s)\t%s\t%d 筆\n", m.Name, m.MerchantID, formatMilli(m.AmountMilli), m.Count)
	}
	for _, p := range data.Current.BalanceLine {
		_, _ = fmt.Fprintf(w, "%s\t收入 %s\t支出 %s\t結餘 %s\n", p.Bucket, formatMilli(p.IncomeMilli), formatMilli(p.ExpenseMilli), formatMilli(p.NetMilli))
	}
	if data.Budget != nil {
		printBudgetStatus(w, *data.Budget)
	}
}

func checkBucketFlag(bucket string) error {
	if bucket == "" {
		return nil
	}
	for _, layout := range []string{monthLayout, time.DateOnly} {
		if _, err := time.Parse(layout, bucket); err == nil {
			return nil
		}
	}
	return usageErrorf("--bucket 必須是 YYYY-MM 或 YYYY-MM-DD，收到 %q", bucket)
}

func drillTotal(tab string, txs []view.TransactionView) int64 {
	var total int64
	for _, tv := range txs {
		income := tv.Row.Kind == rules.KindIncome || valueOf(tv.Row.SubcategoryID) == rules.InvestGainLossID
		if tab == view.TabBalance && !income {
			total -= tv.Row.SubcatAmount
		} else {
			total += tv.Row.SubcatAmount
		}
	}
	return total
}

func (c *cli) runViewStatsDrill(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai view stats-drill")
	var f view.StatsDrillFilter
	addStatsQueryFlags(fs, &f.Query)
	fs.StringVar(&f.CategoryID, "category", "", "主類別 ID")
	fs.StringVar(&f.SubcategoryID, "subcategory", "", "子類別 ID")
	fs.StringVar(&f.MerchantID, "merchant", "", "店家 ID")
	fs.StringVar(&f.BalanceBucket, "bucket", "", "結餘圖的月份 YYYY-MM 或日期 YYYY-MM-DD")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if err := cmp.Or(checkStatsQuery(f.Query), checkBucketFlag(f.BalanceBucket)); err != nil {
		return err
	}
	filter := cliproto.StatsDrillFilter{
		StatsQuery: protoStatsQuery(f.Query), CategoryID: f.CategoryID, SubcategoryID: f.SubcategoryID, MerchantID: f.MerchantID, Bucket: f.BalanceBucket,
	}
	var txs []view.TransactionView
	return runRead(ctx, c, *doSync, func(version int64) cliproto.ViewStatsDrillResult {
		return cliproto.ViewStatsDrillResult{LedgerVersion: version, Filter: filter}
	}, func(ec *envContext) (cliproto.ViewStatsDrillResult, error) {
		var stamp view.ReadStamp
		var err error
		txs, stamp, err = ec.store.ReadStatsDrill(ctx, f)
		return cliproto.ViewStatsDrillResult{
			LedgerVersion: stamp.Version, Filter: filter, TotalMilli: drillTotal(f.Query.Tab, txs), Count: len(txs), Transactions: protoTransactions(txs),
		}, err
	}, func(w io.Writer, data cliproto.ViewStatsDrillResult) {
		_, _ = fmt.Fprintf(w, "共 %d 筆，合計 %s TWD\n", data.Count, formatMilli(data.TotalMilli))
		printTransactions(w, txs)
	})
}

func protoItemUsage(usage rules.ItemUsage) []cliproto.ItemUse {
	out := make([]cliproto.ItemUse, len(usage.Items))
	for i, u := range usage.Items {
		out[i] = cliproto.ItemUse{
			Item: u.Item, UseCount: u.Count, LastDate: u.LastDate, LastUsedAt: u.LastCreatedAt, LastAmountMilli: u.LastAmount,
			LastCurrency: u.LastCurrency, LastAccountID: u.LastPaymentAccountID, LastPaymentMethod: (*string)(u.LastPaymentMethod),
		}
	}
	slices.SortStableFunc(out, func(a, b cliproto.ItemUse) int {
		return cmp.Or(cmp.Compare(b.UseCount, a.UseCount), cmp.Compare(valueOf(b.LastUsedAt), valueOf(a.LastUsedAt)))
	})
	return out
}

func protoLastPayment(p *rules.LastPayment) *cliproto.LastPayment {
	if p == nil {
		return nil
	}
	return &cliproto.LastPayment{AccountID: p.PaymentAccountID, PaymentMethod: optionalRef(string(p.PaymentMethod))}
}

func (c *cli) runViewPrefill(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai view prefill")
	subcategoryID := fs.String("subcategory", "", "一併列出這個子類別的常用品項（選填）")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.ViewPrefillResult {
		return cliproto.ViewPrefillResult{LedgerVersion: version, SubcategoryID: optionalRef(*subcategoryID)}
	}, func(ec *envContext) (cliproto.ViewPrefillResult, error) {
		var none cliproto.ViewPrefillResult
		read, err := ec.store.ReadPrefill(ctx, *subcategoryID)
		if err != nil {
			return none, err
		}
		data := cliproto.ViewPrefillResult{
			LedgerVersion: read.Stamp.Version, SubcategoryID: optionalRef(*subcategoryID), Settings: protoSettings(read.Settings),
			UsageLists: protoUsageLists(read.Settings, read.SubcategoryUses, read.MerchantTagUses), ItemUsage: []cliproto.ItemUse{},
		}
		if read.ItemUsage == nil {
			return data, nil
		}
		if _, ok := subcategorySettings.find(read.Settings, *subcategoryID); !ok {
			return none, notFound(subcategorySettings.label, *subcategoryID)
		}
		data.ItemUsage = protoItemUsage(*read.ItemUsage)
		data.LastPayments = &cliproto.LastPayments{
			Expense: protoLastPayment(read.ItemUsage.LastPayment.Expense), Income: protoLastPayment(read.ItemUsage.LastPayment.Income),
		}
		return data, nil
	}, func(w io.Writer, data cliproto.ViewPrefillResult) {
		for _, group := range []struct {
			label string
			items []cliproto.UsedItem
		}{{"子類別", data.SubcategoryUses}, {"店家", data.MerchantUses}, {"標籤", data.TagUses}} {
			_, _ = fmt.Fprintf(w, "%s：\n", group.label)
			printUsedItems(w, group.items)
		}
		if data.SubcategoryID != nil {
			_, _ = fmt.Fprintln(w, "常用品項：")
		}
		for _, it := range data.ItemUsage {
			_, _ = fmt.Fprintf(w, "%s\t用過 %d 次\t%s %s\n", it.Item, it.UseCount, formatMilli(valueOf(it.LastAmountMilli)), valueOf(it.LastCurrency))
		}
	})
}
