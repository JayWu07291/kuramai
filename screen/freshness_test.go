package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

var errStale = errors.New("過期讀取錯誤")

func at(store, generation uint64, version int64) view.ReadStamp {
	return view.NewReadStamp(store, generation, version)
}

func settingsNaming(merchant string) rules.Settings {
	s := settingsFixture()
	s.Merchants = []rules.Merchant{{ID: "dintaifung", Name: merchant}}
	return s
}

func monthTx(id, date, item string) rules.TransactionRow {
	tx := merchantLunchTx()
	tx.ID, tx.Date, tx.Item = id, date, item
	return tx
}

func monthRead(stamp view.ReadStamp, merchant, month string, rows ...rules.TransactionRow) view.MonthResult {
	data := monthOf(rows...)
	data.Month = month
	return view.MonthResult{Stamp: stamp, Settings: settingsNaming(merchant), Home: data, Budget: view.BudgetStatus{Month: month, TotalLimit: stamp.Version}}
}

func overviewRead(a *screen.App, stamp view.ReadStamp, merchant, month string, rows ...rules.TransactionRow) screen.OverviewRead {
	m := monthRead(stamp, merchant, month, rows...)
	return screen.OverviewRead{
		Seqs:    a.OverviewSeqs(),
		Request: view.OverviewRequest{Month: month, Today: today},
		Result:  view.OverviewResult{Stamp: stamp, Settings: m.Settings, Home: m.Home, Budget: m.Budget, Accounts: pageData()},
	}
}

func wantLoading(t *testing.T, a *screen.App) {
	t.Helper()
	if h := a.HomeState.Home.Peek(); h.Ready || h.Error != "" {
		t.Errorf("首頁應維持載入，實際 %+v", h)
	}
}

func merchantName(a *screen.App) string { return a.LedgerSettings().Merchants[0].Name }

func searchFor(t *testing.T, a *screen.App, query string) screen.ReadSeq {
	t.Helper()
	if _, ok := a.SearchFor(query); !ok {
		t.Fatalf("搜尋 %q 沒有送出", query)
	}
	return a.Reads.Search.Next()
}

func found(query string, rows ...rules.TransactionRow) screen.SearchResults {
	var views []view.TransactionView
	for _, r := range rows {
		views = append(views, view.TransactionView{Row: r})
	}
	return screen.BuildSearch(query, views, settingsNaming("鼎泰豐"))
}

func TestSearchingCoffeeRamenCoffeeKeepsOnlyTheThirdResult(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenSearch()
	first := searchFor(t, a, "咖啡")
	searchFor(t, a, "拉麵")
	third := searchFor(t, a, "咖啡")
	s := settingsNaming("鼎泰豐")

	a.ApplySearchRead(first, at(1, 1, 5), s, found("咖啡", lunchTx))
	a.SearchReadFailed(first, "咖啡", errStale)
	if r := a.HomeState.Search.Peek(); r.Ready || r.Error != "" {
		t.Fatalf("第一次的結果或錯誤結束了第三次的等待：%+v", r)
	}

	a.ApplySearchRead(third, at(1, 1, 5), s, found("咖啡", lunchTx, refundTx))
	a.ApplySearchRead(first, at(1, 1, 5), s, found("咖啡", lunchTx))
	a.SearchReadFailed(first, "咖啡", errStale)
	if r := a.HomeState.Search.Peek(); r.Count != "2 筆" || r.Error != "" {
		t.Errorf("第一次的結果或錯誤覆蓋了第三次：%q %q", r.Count, r.Error)
	}
}

func TestADelayedOctoberOverviewOnlyBringsItsSettingsToNovember(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ShowMonth("2026-10")
	a.Reads.Home.Next()
	october := overviewRead(a, at(1, 1, 5), "新店名", "2026-10", monthTx("oct", "2026-10-15", "十月拉麵"))

	a.ShowMonth("2026-11")
	november := a.Reads.Home.Next()
	if a.ApplyOverviewRead(october) != screen.ReadAccepted {
		t.Fatal("十月完整刷新的帳戶與設定仍有效，卻整份捨棄")
	}
	wantLoading(t, a)
	if a.BudgetState.Budget.Peek() != nil {
		t.Error("十月的預算填入十一月")
	}
	if merchantName(a) != "新店名" || !a.AccountsState.Accounts.Peek().Ready {
		t.Error("仍有效的設定與帳戶沒有套用")
	}

	a.ApplyMonthRead(november, today, monthRead(at(1, 1, 4), "舊店名", "2026-11", monthTx("nov", today, "便當")))
	wantLoading(t, a)
	a.ApplyMonthRead(november, today, monthRead(at(1, 1, 5), "新店名", "2026-11", monthTx("nov", today, "便當")))
	wantHomeTitle(t, a, "十一月首次顯示", "新店名・便當")
}

func TestALateOctoberErrorLeavesNovemberLoading(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ShowMonth("2026-10")
	old := a.Reads.Home.Next()
	october := overviewRead(a, at(1, 1, 5), "鼎泰豐", "2026-10")
	a.ShowMonth("2026-11")
	a.Reads.Home.Next()

	a.MonthReadFailed(old, "2026-10", errStale)
	a.OverviewReadFailed(october.Seqs, october.Request, errStale)
	wantLoading(t, a)

	a.ShowMonth("2026-10")
	a.Reads.Home.Next()
	a.MonthReadFailed(old, "2026-10", errStale)
	a.OverviewReadFailed(october.Seqs, october.Request, errStale)
	a.ApplyMonthRead(old, today, monthRead(at(1, 1, 5), "鼎泰豐", "2026-10", monthTx("oct", "2026-10-15", "拉麵")))
	wantLoading(t, a)
}

func TestAnOlderLedgerResultNeverReplacesNewerData(t *testing.T) {
	newer := at(7, 2, 5)
	for name, old := range map[string]view.ReadStamp{
		"較低版號": at(7, 2, 4),
		"較舊世代": at(7, 1, 9),
		"舊實例":  at(3, 9, 9),
		"沒有標記": {},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			if !old.IsZero() {
				a.ApplyOverviewRead(overviewRead(a, old, "舊店名", "2026-11", monthTx("old", today, "舊便當")))
			}
			a.SetAccounts(pageData())
			a.OpenAccount("cash")
			query := searchFor(t, a, "便當")

			o := overviewRead(a, newer, "新店名", "2026-11", monthTx("new", today, "新便當"))
			o.Result.Streak = view.StreakInfo{Days: 8}
			if a.ApplyOverviewRead(o) != screen.ReadAccepted {
				t.Fatal("較新的完整刷新沒有套用")
			}
			detail := cashDetailWithMerchantLunch()
			a.ApplyAccountRead(a.Reads.Account.Next(), "cash", view.AccountResult{Stamp: newer, Settings: settingsNaming("新店名"), Detail: detail})
			a.ApplySearchRead(query, newer, settingsNaming("新店名"), found("便當", lunchTx, refundTx))

			stale := overviewRead(a, old, "舊店名", "2026-11", monthTx("old", today, "舊便當"))
			stale.Result.Accounts = view.AccountsData{}
			if a.ApplyOverviewRead(stale) == screen.ReadAccepted {
				t.Error("舊的完整刷新視為已套用")
			}
			a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(old, "舊店名", "2026-11", monthTx("old", today, "舊便當")))
			a.ApplySearchRead(a.Reads.Search.Next(), old, settingsNaming("舊店名"), found("便當", lunchTx))
			a.ApplyAccountRead(a.Reads.Account.Next(), "cash", view.AccountResult{Stamp: old, Settings: settingsNaming("舊店名"), Detail: view.AccountDetailData{Summary: detail.Summary}})

			wantHomeTitle(t, a, "首頁不得倒退", "新店名・新便當")
			if merchantName(a) != "新店名" {
				t.Errorf("設定倒退成 %q", merchantName(a))
			}
			if b := a.BudgetState.Budget.Peek(); b == nil || b.TotalLimit != newer.Version {
				t.Errorf("預算倒退成 %+v", b)
			}
			if got := a.HomeState.Streak.Peek().Days; got != 8 {
				t.Errorf("連續記帳倒退成 %d 天", got)
			}
			if len(a.AccountsState.Accounts.Peek().Groups) == 0 {
				t.Error("帳戶倒退成空的")
			}
			if got := a.HomeState.Search.Peek().Count; got != "2 筆" {
				t.Errorf("搜尋倒退成 %q", got)
			}
			if got := len(a.AccountsState.AccountPage.Peek().Months); got != 1 {
				t.Errorf("付款帳戶的交易倒退成 %d 個月", got)
			}
		})
	}
}

func TestAStaleRequestMayStillBringNewerSettings(t *testing.T) {
	a := newApp(screen.Preferences{})
	seq := a.Reads.Home.Next()
	a.ApplyMonthRead(seq, today, monthRead(at(1, 1, 4), "舊店名", "2026-11", monthTx("nov", today, "便當")))
	old := a.Reads.Home.Next()
	a.Reads.Home.Next()
	a.ApplyMonthRead(old, today, monthRead(at(1, 1, 5), "新店名", "2026-11", monthTx("other", today, "消夜")))
	wantHomeTitle(t, a, "過期請求只更新設定", "新店名・便當")
}

func statsRequest(a *screen.App) view.StatsRequest {
	if m, ok := a.BudgetWanted(); ok {
		return view.StatsRequest{BudgetMonth: m, Today: today}
	}
	req := view.StatsRequest{Query: a.StatsQuery(), Today: today}
	if p, ok := a.StatsPrevWanted(); ok {
		req.Prev = &p
	}
	if f, ok := a.StatsDrillWanted(); ok {
		req.Drill = &f
	}
	return req
}

func statsRead(stamp view.ReadStamp, total int64) view.StatsResult {
	data := novExpense()
	data.Total = total
	return view.StatsResult{Stamp: stamp, Settings: entrySettings(), FirstTransactionDate: "2026-01-01", Data: data}
}

func openStats(t *testing.T) *screen.App {
	t.Helper()
	a := statsApp(t)
	a.Open(screen.TabStats)
	return a
}

func TestSwitchingStatsAwayAndBackKeepsOnlyTheLastRequest(t *testing.T) {
	a := openStats(t)
	req := statsRequest(a)
	first := a.Reads.Stats.Next()
	a.ChooseStatsTab(view.TabIncome)
	a.Reads.Stats.Next()
	a.ChooseStatsTab(view.TabExpense)
	third := a.Reads.Stats.Next()

	a.ApplyStatsRead(first, req, statsRead(at(1, 1, 5), 100_000))
	a.StatsReadFailed(first, req, errStale)
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsLoading {
		t.Fatalf("過期統計結束了新請求的載入：%+v", s)
	}
	a.ApplyStatsRead(third, req, statsRead(at(1, 1, 5), 300_000))
	a.ApplyStatsRead(first, req, statsRead(at(1, 1, 5), 100_000))
	a.StatsReadFailed(first, req, errStale)
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsReady || s.Total != "$300" {
		t.Errorf("過期統計覆蓋了新結果：%+v", s)
	}
}

func TestAnOlderLedgerStatsResultNeverFillsTheScreen(t *testing.T) {
	shown := at(1, 2, 5)
	for name, old := range map[string]view.ReadStamp{"較低版號": at(1, 2, 4), "較舊世代": at(1, 1, 9)} {
		t.Run(name, func(t *testing.T) {
			a := openStats(t)
			read := func(stamp view.ReadStamp) {
				res := statsRead(stamp, 100_000)
				res.DrillRows = []view.TransactionView{{Row: lunchTx}}
				res.BudgetStatus = budgetStatus(1_000_000, 0, 0)
				if stamp == old {
					res.FirstTransactionDate = "2020-01-01"
				}
				a.ApplyStatsRead(a.Reads.Stats.Next(), statsRequest(a), res)
			}
			a.ApplyStatsRead(a.Reads.Stats.Next(), statsRequest(a), statsRead(shown, 300_000))

			a.OpenStatsPage(screen.StatsPage{Kind: screen.StatsPageList, CategoryID: "food", SubcategoryID: "lunch"})
			read(old)
			if s := a.StatsNow().Summary(); s.Total != "$300" {
				t.Errorf("舊帳本的統計覆蓋了新結果：%+v", s)
			}
			if d := a.StatsState.StatsDrill.Peek(); d.Ready || len(d.Rows) != 0 {
				t.Errorf("舊帳本的交易填入還在載入的交易清單：%+v", d)
			}
			read(shown)
			if d := a.StatsState.StatsDrill.Peek(); !d.Ready || len(d.Rows) != 1 {
				t.Errorf("同一版帳本的交易清單沒有填入：%+v", d)
			}

			a.CloseStatsPages()
			a.ChooseStatsTab(view.TabIncome)
			read(old)
			if s := a.StatsNow().Summary(); s.Stage != screen.StatsLoading {
				t.Errorf("舊帳本的收入填入還在載入的統計：%+v", s)
			}
			if got := a.FirstTransactionDate(); got != "2026-01-01" {
				t.Errorf("最早交易日倒退成 %q", got)
			}
			read(shown)
			if s := a.StatsNow().Summary(); s.Stage != screen.StatsReady {
				t.Errorf("同一版帳本的收入沒有填入：%+v", s)
			}

			a.OpenBudget()
			read(old)
			if v := a.BudgetView(); v.Stage != screen.StatsLoading {
				t.Errorf("舊帳本的預算填入還在載入的預算頁：%+v", v)
			}
			read(shown)
			if v := a.BudgetView(); v.Stage != screen.StatsReady {
				t.Errorf("同一版帳本的預算沒有填入：%+v", v)
			}
		})
	}
}

func TestAnOlderLedgerNeverFillsAScreenStillLoading(t *testing.T) {
	seen := at(1, 2, 5)
	for name, old := range map[string]view.ReadStamp{"較低版號": at(1, 2, 4), "較舊世代": at(1, 1, 9)} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			changeLedger(t, a, seen)
			a.Open(screen.TabStats)
			a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(old, "舊店名", "2026-11", monthTx("old", today, "舊便當")))
			a.ApplyStatsRead(a.Reads.Stats.Next(), statsRequest(a), statsRead(old, 100_000))
			wantLoading(t, a)
			if s := a.StatsNow().Summary(); s.Stage != screen.StatsLoading {
				t.Errorf("舊帳本的統計填入還在載入的畫面：%+v", s)
			}
			if a.SettingsReady() || a.BudgetState.Budget.Peek() != nil {
				t.Error("舊帳本的設定或預算填入還在載入的畫面")
			}
			a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(seen, "新店名", "2026-11", monthTx("new", today, "新便當")))
			wantHomeTitle(t, a, "同一版帳本", "新店名・新便當")
		})
	}
}

func TestAnotherBudgetMonthDoesNotReplaceTheOneOpen(t *testing.T) {
	a := budgetApp(t)
	november := statsRequest(a)
	october := november
	october.BudgetMonth = "2026-10"
	res := statsRead(at(1, 1, 5), 100_000)
	res.BudgetStatus = budgetStatus(1_000_000, 0, 0)
	seq := a.Reads.Stats.Next()
	a.ApplyStatsRead(seq, october, res)
	if v := a.BudgetView(); v.Stage != screen.StatsLoading {
		t.Errorf("別的月份的預算結束了載入：%+v", v)
	}
	a.ApplyStatsRead(seq, november, res)
	a.ApplyStatsRead(seq, october, res)
	a.StatsReadFailed(seq, october, errStale)
	if v := a.BudgetView(); v.Stage != screen.StatsReady {
		t.Errorf("別的月份的預算蓋掉了已顯示的月份：%+v", v)
	}
}

func TestSwitchingAccountsAwayAndBackKeepsOnlyTheLastRequest(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	first := a.Reads.Account.Next()
	a.OpenAccount("esun")
	a.Reads.Account.Next()
	a.OpenAccount("cash")
	third := a.Reads.Account.Next()
	res := view.AccountResult{Stamp: at(1, 1, 5), Settings: pageSettings(), Detail: view.AccountDetailData{Summary: pageData().CashAndBank[0]}}

	a.ApplyAccountRead(first, "cash", res)
	a.AccountReadFailed(first, "cash", errStale)
	if p := a.AccountsState.AccountPage.Peek(); p.Ready || p.Error != "" {
		t.Fatalf("過期讀取結束了新請求的載入：%+v", p)
	}
	full := res
	full.Detail = cashDetailWithMerchantLunch()
	a.ApplyAccountRead(third, "cash", full)
	a.ApplyAccountRead(first, "cash", res)
	a.AccountReadFailed(first, "cash", errStale)
	if p := a.AccountsState.AccountPage.Peek(); !p.Ready || p.Error != "" || len(p.Months) != 1 {
		t.Errorf("過期讀取覆蓋了新結果：%+v", p)
	}

	a.CloseAccount()
	a.ApplyAccountRead(third, "cash", full)
	if a.AccountsState.AccountDetail.Peek() != nil {
		t.Error("關閉付款帳戶後仍留下交易")
	}
}

func TestANewRequestOfOneFeatureKeepsTheOthersValid(t *testing.T) {
	a := pageApp(t)
	a.Open(screen.TabStats)
	a.OpenAccount("cash")
	query := searchFor(t, a, "便當")
	home, account, stats := a.Reads.Home.Next(), a.Reads.Account.Next(), a.Reads.Stats.Next()
	stamp := at(1, 1, 5)

	a.ApplySearchRead(query, stamp, settingsNaming("鼎泰豐"), found("便當", lunchTx))
	a.Reads.Search.Next()
	a.ApplyMonthRead(home, today, monthRead(stamp, "鼎泰豐", "2026-11", monthTx("nov", today, "便當")))
	a.Reads.Home.Next()
	a.ApplyAccountRead(account, "cash", view.AccountResult{Stamp: stamp, Settings: pageSettings(), Detail: cashDetailWithMerchantLunch()})
	a.Reads.Account.Next()
	a.ApplyStatsRead(stats, statsRequest(a), statsRead(stamp, 300_000))

	if !a.HomeState.Search.Peek().Ready || !a.HomeState.Home.Peek().Ready || !a.AccountsState.AccountPage.Peek().Ready || a.StatsNow().Summary().Stage != screen.StatsReady {
		t.Error("其他功能的新請求取消了仍有效的結果")
	}
}

func TestAnOverviewYieldsToANewerFeatureRequest(t *testing.T) {
	a := pageApp(t)
	a.OpenAccount("cash")
	searchFor(t, a, "便當")
	a.Reads.Account.Next()
	o := overviewRead(a, at(1, 1, 5), "鼎泰豐", "2026-11")
	o.Request.AccountID, o.Request.Search = "cash", &view.SearchRequest{Query: "便當"}
	detail := cashDetailWithMerchantLunch()
	o.Result.Account, o.Result.Search = &detail, &view.SearchResult{}
	o.Found = found("便當", lunchTx)

	a.Reads.Search.Next()
	a.ApplyOverviewRead(o)
	if a.HomeState.Search.Peek().Ready {
		t.Error("較早的完整刷新蓋過較新的搜尋請求")
	}
	if !a.AccountsState.AccountPage.Peek().Ready {
		t.Error("新的搜尋請求取消了完整刷新帶回的付款帳戶")
	}
	a.OverviewReadFailed(o.Seqs, o.Request, view.ErrVersionConflict)
	if r := a.HomeState.Search.Peek(); r.Ready || r.Error != "" {
		t.Errorf("較早的完整刷新衝突結束了較新的搜尋：%+v", r)
	}
}

func TestARetiredStoreNeverFillsAnUnloadedScreen(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.RetireStore(3)

	if a.ApplyOverviewRead(overviewRead(a, at(3, 1, 1), "舊店名", "2026-11", monthTx("old", today, "舊便當"))) != screen.ReadAgain {
		t.Error("已淘汰帳本實例的完整刷新沒有要求重讀")
	}
	if a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(at(3, 1, 1), "舊店名", "2026-11", monthTx("old", today, "舊便當"))) != screen.ReadAgain {
		t.Error("已淘汰帳本實例的切月讀取沒有要求重讀")
	}
	wantLoading(t, a)
	if a.SettingsReady() || a.AccountsState.Accounts.Peek().Ready {
		t.Error("已淘汰帳本實例填入設定或帳戶")
	}
}

func TestAnErrorFromARetiredStoreNeverReachesTheScreen(t *testing.T) {
	for name, err := range map[string]error{"讀取失敗": errStale, "版本衝突": view.ErrVersionConflict} {
		t.Run(name, func(t *testing.T) {
			a := pageApp(t)
			changeLedger(t, a, at(3, 1, 1))
			a.Open(screen.TabStats)
			a.OpenAccount("cash")
			query := searchFor(t, a, "便當")
			home, account, stats := a.Reads.Home.Next(), a.Reads.Account.Next(), a.Reads.Stats.Next()
			req := statsRequest(a)
			o := overviewRead(a, at(3, 1, 1), "舊店名", "2026-11")
			o.Request.AccountID, o.Request.Search, o.Request.Stats = "cash", &view.SearchRequest{Query: "便當"}, &req

			a.RetireStore(3)
			a.MonthReadFailed(home, "2026-11", err)
			a.SearchReadFailed(query, "便當", err)
			a.AccountReadFailed(account, "cash", err)
			a.StatsReadFailed(stats, req, err)
			a.OverviewReadFailed(o.Seqs, o.Request, err)

			wantLoading(t, a)
			if got := a.HomeState.Search.Peek().Error; got != "" {
				t.Errorf("搜尋顯示舊實例的錯誤 %q", got)
			}
			if got := a.AccountsState.AccountPage.Peek().Error; got != "" {
				t.Errorf("付款帳戶顯示舊實例的錯誤 %q", got)
			}
			if got := a.AccountsState.Accounts.Peek().Error; got != "" {
				t.Errorf("帳戶列表顯示舊實例的錯誤 %q", got)
			}
			if s := a.StatsNow().Summary(); s.Stage != screen.StatsLoading {
				t.Errorf("統計顯示舊實例的錯誤：%+v", s)
			}

			a.MonthReadFailed(a.Reads.Home.Next(), "2026-11", err)
			if a.HomeState.Home.Peek().Error == "" {
				t.Error("新實例的錯誤沒有顯示")
			}
		})
	}
}

func TestADelayedOctoberOverviewFromANewerLedgerRereadsTheShownNovember(t *testing.T) {
	shown := at(1, 1, 5)
	for name, tc := range map[string]struct {
		stamp  view.ReadStamp
		reread bool
	}{
		"一般寫入": {at(1, 1, 6), true},
		"替換快照": {at(1, 2, 5), true},
		"同一版":  {shown, false},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			a.ShowMonth("2026-10")
			a.Reads.Home.Next()
			october := overviewRead(a, tc.stamp, "新店名", "2026-10", monthTx("oct", "2026-10-15", "十月拉麵"))
			a.ShowMonth("2026-11")
			a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(shown, "舊店名", "2026-11", monthTx("nov", today, "便當")))

			if a.ApplyOverviewRead(october) != screen.ReadAccepted {
				t.Fatal("十月完整刷新的設定仍有效，卻整份捨棄")
			}
			wantHomeTitle(t, a, "十月的交易不得填入十一月", "新店名・便當")
			if got := a.ClaimOverviewRefresh(); got != tc.reread {
				t.Fatalf("要重讀十一月 = %v，要 %v", got, tc.reread)
			}
			if a.ClaimOverviewRefresh() {
				t.Error("已經要求重讀十一月，又要再讀一次")
			}
			a.ApplyOverviewRead(overviewRead(a, tc.stamp, "新店名", "2026-11", monthTx("nov", today, "新便當")))
			wantHomeTitle(t, a, "重讀後的十一月", "新店名・新便當")
			if a.ClaimOverviewRefresh() {
				t.Error("十一月已經讀到這一版帳本，又要重讀")
			}
		})
	}
}

func TestADelayedOctoberOverviewLeavesTheNovemberReadUnderWay(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ShowMonth("2026-10")
	a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(at(1, 1, 5), "舊店名", "2026-10"))
	october := overviewRead(a, at(1, 1, 6), "新店名", "2026-10")
	a.ShowMonth("2026-11")
	november := a.Reads.Home.Next()

	a.ApplyOverviewRead(october)
	if a.ClaimOverviewRefresh() {
		t.Error("十一月還在讀取，又要完整刷新")
	}
	a.MonthReadFailed(november, "2026-11", errStale)
	if !a.ClaimOverviewRefresh() {
		t.Error("十一月讀取失敗後，沒有重讀新的帳本")
	}
}

func TestABudgetOnlyReadLeavesTheStatsAlone(t *testing.T) {
	a := openStats(t)
	a.ApplyStatsRead(a.Reads.Stats.Next(), statsRequest(a), statsRead(at(1, 1, 5), 300_000))
	stats := statsRequest(a)
	a.OpenBudget()
	res := view.StatsResult{Stamp: at(1, 1, 5), Settings: entrySettings(), BudgetStatus: budgetStatus(1_000_000, 0, 0)}

	a.ApplyStatsRead(a.Reads.Stats.Next(), stats, res)
	if v := a.BudgetView(); v.Stage != screen.StatsLoading {
		t.Errorf("統計的請求結束了預算的載入：%+v", v)
	}
	budget := view.StatsRequest{BudgetMonth: "2026-11", Today: today}
	a.ApplyStatsRead(a.Reads.Stats.Next(), budget, res)
	if v := a.BudgetView(); v.Stage != screen.StatsReady {
		t.Errorf("只讀預算的結果沒有填入：%+v", v)
	}
	if s := a.StatsNow().Summary(); s.Total != "$300" || a.FirstTransactionDate() != "2026-01-01" {
		t.Errorf("只讀預算的結果改了統計 %+v 或第一筆交易日 %q", s, a.FirstTransactionDate())
	}

	a.StatsReadFailed(a.Reads.Stats.Next(), budget, errStale)
	if v := a.BudgetView(); v.Stage != screen.StatsFailed {
		t.Errorf("只讀預算失敗後沒有顯示錯誤：%+v", v)
	}
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsReady {
		t.Errorf("只讀預算的錯誤顯示在統計：%+v", s)
	}

	res.Stamp = at(1, 1, 6)
	a.ApplyStatsRead(a.Reads.Stats.Next(), budget, res)
	if a.ClaimStatsRefresh() {
		t.Error("預算已經讀到這一版帳本，又要重讀")
	}
}
