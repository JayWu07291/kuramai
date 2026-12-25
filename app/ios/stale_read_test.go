package main

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

var errStaleRead = errors.New("過期讀取錯誤")

func failFirst[Req, Res any](on *bool) func(Req, readStep[Res]) readStep[Res] {
	return func(_ Req, real readStep[Res]) readStep[Res] {
		if *on {
			*on = false
			return errorStep[Res](errStaleRead, nil)
		}
		return real
	}
}

func holdDB(a *app) *holdDBRunner {
	hr := &holdDBRunner{testRunner: jobs(a), hold: true}
	a.run = hr
	return hr
}

func resumeDB(a *app, hr *holdDBRunner) {
	for len(hr.held) > 0 {
		hr.release(0)
	}
	a.run = hr.testRunner
}

func wantHeld(t *testing.T, hr *holdDBRunner, n int) {
	t.Helper()
	if len(hr.held) != n {
		t.Fatalf("應暫停 %d 筆讀取，實際 %d", n, len(hr.held))
	}
}

func retypeSearch(t *testing.T, tt *appTester, text string) {
	t.Helper()
	click(t, tt, "清除")
	click(t, tt, "搜尋交易")
	tt.Type(text)
	tt.Frame()
}

func forStaleOutcomes(t *testing.T, run func(t *testing.T, fail bool)) {
	t.Helper()
	t.Run("舊請求成功", func(t *testing.T) { run(t, false) })
	t.Run("舊請求失敗", func(t *testing.T) { run(t, true) })
}

func TestTheFirstOfThreeSearchesNeverReplacesTheLast(t *testing.T) {
	forStaleOutcomes(t, func(t *testing.T, fail bool) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "coffee-1", today, "咖啡", 60_000)
		click(t, tt, "搜尋")
		a.hooks.search = failFirst[view.SearchRequest, view.SearchResult](&fail)

		hr := holdDB(a)
		tt.Advance(settleTime)
		tt.Type("咖啡")
		tt.Frame()
		hr.runWork(0)
		commitExpense(t, a, "coffee-2", today, "咖啡豆", 90_000)
		retypeSearch(t, tt, "拉麵")
		retypeSearch(t, tt, "咖啡")
		wantHeld(t, hr, 3)

		hr.release(2)
		tt.Frame()
		wantTexts(t, tt, "2 筆", "合計 $-150")

		hr.release(0)
		hr.release(0)
		tt.Frame()
		wantTexts(t, tt, "2 筆", "合計 $-150")
		noTexts(t, tt, "搜尋不了", errStaleRead.Error())
	})
}

func TestAStaleSearchKeepsTheNewSearchWaiting(t *testing.T) {
	forStaleOutcomes(t, func(t *testing.T, fail bool) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "coffee-1", today, "咖啡", 60_000)
		click(t, tt, "搜尋")
		a.hooks.search = failFirst[view.SearchRequest, view.SearchResult](&fail)

		hr := holdDB(a)
		tt.Advance(settleTime)
		tt.Type("咖啡")
		tt.Frame()
		hr.runWork(0)
		retypeSearch(t, tt, "拉麵")
		retypeSearch(t, tt, "咖啡")
		hr.release(0)
		tt.Frame()
		noExactTexts(t, tt, "1 筆", "搜尋不了")
		hr.release(1)
		tt.Frame()
		wantTexts(t, tt, "1 筆", "合計 $-60")
	})
}

func TestADelayedOctoberRefreshLeavesNovemberLoadingWithTheNewMerchantName(t *testing.T) {
	expense := func(id, date, item string) rules.Change {
		return rules.NewTransaction{TxID: id, CreatedAt: noon(), Entry: rules.Expense{
			Date: date, SubcategoryID: "lunch", MerchantID: "bakery", PaymentAccountID: "cash",
			PaymentMethod: rules.MethodCash, Item: item, Amount: 180_000, Currency: "TWD",
		}}
	}
	a, tt, base := startedReadingApp(t, expense("nov", today, "十一月便當"), expense("oct", "2026-10-15", "十月拉麵"))
	pickMonth(t, tt, "10 月")
	jobs(a).drain()
	tt.Advance(settleTime)
	wantTexts(t, tt, "麵包店・十月拉麵")

	bakery := findMerchant(t, base, "bakery")
	bakery.Name = "麵包店新名"
	commitReadingChanges(t, a, rules.SaveMerchant{Merchant: bakery})

	hr := holdDB(a)
	a.reload()
	hr.runWork(0)
	pickMonth(t, tt, "11 月")
	wantHeld(t, hr, 2)

	hr.release(0)
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月", "載入中")
	noTexts(t, tt, "十月拉麵", "十一月便當")

	hr.release(0)
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月", "麵包店新名・十一月便當")
	noTexts(t, tt, "十月拉麵", "載入中")
}

func TestADelayedOctoberRefreshRereadsTheShownNovember(t *testing.T) {
	a, tt, base := startedReadingApp(t, spend("nov", today, "lunch", "bakery", 180_000), spend("oct", "2026-10-15", "lunch", "", 70_000))
	pickMonth(t, tt, "10 月")
	settleReads(a, tt)
	wantTexts(t, tt, "$-70")

	hr := holdDB(a)
	a.reload()
	pickMonth(t, tt, "11 月")
	wantHeld(t, hr, 2)
	hr.release(1)
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "麵包店・便當", "$-180")

	bakery := findMerchant(t, base, "bakery")
	bakery.Name = "麵包店新名"
	commitReadingChanges(t, a, rules.SaveMerchant{Merchant: bakery}, spend("nov-2", today, "dinner", "", 20_000))
	hr.release(0)
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月", "麵包店新名・便當")
	noTexts(t, tt, "$-70")
	wantHeld(t, hr, 1)
	hr.release(0)
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月", "$-200")
	wantHeld(t, hr, 0)
}

func TestAStaleMonthReadKeepsTheNewMonthLoading(t *testing.T) {
	forStaleOutcomes(t, func(t *testing.T, fail bool) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "oct", "2026-10-12", "十月便當", 120_000)
		a.hooks.month = failFirst[view.MonthRequest, view.MonthResult](&fail)

		hr := holdDB(a)
		pickMonth(t, tt, "10 月")
		hr.runWork(0)
		commitExpense(t, a, "oct-2", "2026-10-13", "十月消夜", 80_000)
		pickMonth(t, tt, "11 月")
		pickMonth(t, tt, "10 月")
		wantHeld(t, hr, 3)

		hr.release(0)
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "載入中")
		noTexts(t, tt, "十月便當", "讀不到這個月的帳")

		hr.release(1)
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "十月便當", "十月消夜")
		noTexts(t, tt, "載入中")
	})
}

func TestAStaleStatsReadKeepsTheNewStatsLoading(t *testing.T) {
	forStaleOutcomes(t, func(t *testing.T, fail bool) {
		salary := func(id, date string, amount int64) rules.Change {
			return rules.NewTransaction{TxID: id, CreatedAt: noon(), Entry: rules.Income{
				Date: date, Item: "薪資", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: amount, Currency: "TWD",
			}}
		}
		a, tt := startedApp(t, func(*app) {})
		commitReadingChanges(t, a, spend("lunch", "2026-11-05", "lunch", "", 70_000), salary("pay-1", "2026-11-05", 100_000))
		reloaded(a, tt)
		click(t, tt, "統計")
		settleReads(a, tt)
		wantTexts(t, tt, "總支出", "$70")
		a.hooks.stats = failFirst[view.StatsRequest, view.StatsResult](&fail)

		hr := holdDB(a)
		click(t, tt, "收入")
		wantHeld(t, hr, 1)
		hr.runWork(0)
		commitReadingChanges(t, a, salary("pay-2", "2026-11-06", 50_000))
		click(t, tt, "支出")
		click(t, tt, "收入")
		wantHeld(t, hr, 3)

		hr.release(0)
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "載入中")
		noTexts(t, tt, "讀不到統計", "$100")

		hr.release(1)
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "總收入", "$150")
		noTexts(t, tt, "載入中")
	})
}

func TestAStaleAccountReadKeepsTheNewAccountLoading(t *testing.T) {
	forStaleOutcomes(t, func(t *testing.T, fail bool) {
		a, tt := startedApp(t, func(*app) {})
		commitExpense(t, a, "acc-1", today, "現金豆漿", 60_000)
		tap(t, tt, "帳戶")
		a.hooks.account = failFirst[view.AccountRequest, view.AccountResult](&fail)

		hr := holdDB(a)
		tap(t, tt, "現金")
		hr.runWork(0)
		commitExpense(t, a, "acc-2", today, "現金蛋餅", 40_000)
		tap(t, tt, "返回", "玉山", "返回", "現金")
		wantHeld(t, hr, 3)

		hr.release(0)
		tt.Advance(settleTime)
		tt.Frame()
		noTexts(t, tt, "現金豆漿", "讀不到這個帳戶的交易")

		hr.release(1)
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "現金豆漿", "現金蛋餅", "$-100")
	})
}

func wantOnlyTheNewRetryToEndBusy(t *testing.T, tt *appTester, hr *holdDBRunner) {
	t.Helper()
	tap(t, tt, "重試")
	wantHeld(t, hr, 2)
	hr.release(0)
	tt.Frame()
	if !access(t, tt, "重試").Disabled {
		t.Fatal("被取代的重試清除了新重試的忙碌狀態")
	}
	hr.release(0)
	tt.Frame()
	if access(t, tt, "重試").Disabled {
		t.Error("新的重試完成後仍忙碌")
	}
}

func TestASupersededStatsRetryKeepsTheNewRetryBusy(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	a.hooks.stats = func(view.StatsRequest, readStep[view.StatsResult]) readStep[view.StatsResult] {
		return errorStep[view.StatsResult](errors.New("統計磁碟錯誤"), nil)
	}
	click(t, tt, "統計")
	jobs(a).drain()
	tt.Frame()

	hr := holdDB(a)
	tap(t, tt, "重試", "首頁", "統計")
	wantHeld(t, hr, 2)
	hr.release(1)
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "讀不到統計")
	if access(t, tt, "重試").Disabled {
		t.Fatal("重新開啟統計後，被取代的重試仍讓重試按鈕忙碌")
	}

	wantOnlyTheNewRetryToEndBusy(t, tt, hr)
}

func TestASupersededAccountRetryKeepsTheNewRetryBusy(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	a.hooks.account = func(view.AccountRequest, readStep[view.AccountResult]) readStep[view.AccountResult] {
		return errorStep[view.AccountResult](errors.New("帳戶磁碟錯誤"), nil)
	}
	tap(t, tt, "帳戶", "現金")
	jobs(a).drain()
	tt.Frame()

	hr := holdDB(a)
	tap(t, tt, "重試", "返回", "玉山")
	wantHeld(t, hr, 2)
	hr.release(1)
	tt.Frame()
	wantTexts(t, tt, "讀不到這個帳戶的交易")
	if access(t, tt, "重試").Disabled {
		t.Fatal("換了帳戶後，被取代的重試仍讓新畫面的重試按鈕忙碌")
	}

	wantOnlyTheNewRetryToEndBusy(t, tt, hr)
}

func TestASupersededHomeRetryStaysBusyUntilTheNewRefreshFinishes(t *testing.T) {
	fail := true
	a, tt := startedApp(t, func(a *app) { a.hooks.overview = failFirst[view.OverviewRequest, view.OverviewResult](&fail) })
	wantTexts(t, tt, "讀不到這個月的帳")
	hr := holdDB(a)
	tap(t, tt, "重試")
	a.reload()
	wantHeld(t, hr, 2)

	hr.release(0)
	tt.Frame()
	if !access(t, tt, "重試").Disabled {
		t.Fatal("被取代的重試清除了新刷新的忙碌狀態")
	}
	hr.release(0)
	tt.Advance(settleTime)
	tt.Frame()
	noTexts(t, tt, "讀不到這個月的帳")
	if a.shell.retrying.Peek() {
		t.Error("新刷新完成後仍忙碌")
	}
}

func TestAReplacedStoreNeverAppliesAnUnfinishedRead(t *testing.T) {
	overview := func(stepOnce func(real readStep[view.OverviewResult]) readStep[view.OverviewResult]) func(a *app) {
		return func(a *app) {
			first := true
			a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
				if !first {
					return real
				}
				first = false
				return stepOnce(real)
			}
		}
	}
	for name, setup := range map[string]func(a *app){
		"成功": func(*app) {},
		"失敗": overview(func(readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return errorStep[view.OverviewResult](errStaleRead, nil)
		}),
		"衝突重試": overview(func(real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 1, nil, nil, nil)
		}),
	} {
		t.Run(name, func(t *testing.T) {
			a, tt, _ := startedReadingApp(t)
			tap(t, tt, "帳戶")
			setup(a)
			hr := holdDB(a)
			a.reload()
			hr.runWork(0)
			hr.hold = false

			replaceStore(t, a, spend("after-swap", today, "lunch", "", 20_000))
			hr.release(0)
			noTexts(t, tt, errStaleRead.Error())
			hr.drain()
			tt.Frame()
			access(t, tt, "現金，$-200")
			tap(t, tt, "首頁")
			wantTexts(t, tt, "便當", "小籠包")
			noTexts(t, tt, errStaleRead.Error())
		})
	}
}

func TestOpeningTheLedgerAgainShowsTheNewStore(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	old := a.back.store
	t.Cleanup(func() { _ = old.Close() })
	commitReadingChanges(t, a, spend("more", today, "lunch", "", 20_000))
	a.start()
	jobs(a).drain()
	tt.Frame()
	if a.back.store == old {
		t.Fatal("沒有更換帳本實例")
	}
	wantTexts(t, tt, "便當", "小籠包")
	noTexts(t, tt, "載入中")
}

func TestASupersededReadStillBringsItsNewerSettings(t *testing.T) {
	for _, tc := range []struct {
		name          string
		open          func(t *testing.T, tt *appTester)
		first, second func(t *testing.T, a *app, tt *appTester)
	}{
		{
			name:   "切月",
			open:   func(*testing.T, *appTester) {},
			first:  func(t *testing.T, _ *app, tt *appTester) { pickMonth(t, tt, "10 月") },
			second: func(t *testing.T, _ *app, tt *appTester) { pickMonth(t, tt, "9 月") },
		},
		{
			name:   "搜尋",
			open:   func(t *testing.T, tt *appTester) { click(t, tt, "搜尋") },
			first:  func(_ *testing.T, a *app, _ *appTester) { a.search("小籠包") },
			second: func(_ *testing.T, a *app, _ *appTester) { a.search("拉麵") },
		},
		{
			name:   "付款帳戶",
			open:   func(t *testing.T, tt *appTester) { tap(t, tt, "帳戶") },
			first:  func(_ *testing.T, a *app, _ *appTester) { a.openAccount("cash") },
			second: func(_ *testing.T, a *app, _ *appTester) { a.openAccount("esun") },
		},
		{
			name:   "統計",
			open:   func(t *testing.T, tt *appTester) { tap(t, tt, "統計") },
			first:  func(t *testing.T, _ *app, tt *appTester) { click(t, tt, "收入") },
			second: func(t *testing.T, _ *app, tt *appTester) { click(t, tt, "結餘") },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, base := startedReadingApp(t)
			tc.open(t, tt)
			settleReads(a, tt)
			bakery := findMerchant(t, base, "bakery")
			bakery.Name = "麵包店新名"
			commitReadingChanges(t, a, rules.SaveMerchant{Merchant: bakery})

			hr := holdDB(a)
			tc.first(t, a, tt)
			tt.Frame()
			wantHeld(t, hr, 1)
			hr.runWork(0)
			tc.second(t, a, tt)
			tt.Frame()
			wantHeld(t, hr, 2)
			hr.release(0)
			tt.Frame()
			noTexts(t, tt, "麵包店新名・小籠包", "總收入", "1 筆")
			a.openURL("kuramai://new")
			tt.Frame()
			tt.Advance(settleTime)
			hidePad(t, tt)
			tap(t, tt, "店家", "選 麵包店新名")
		})
	}
}

func TestASupersededStartupErrorNeverReachesTheScreen(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	dir := a.dataDir
	hr := holdDB(a)
	a.dataDir = ""
	a.start()
	hr.runWork(0)
	a.dataDir = dir
	a.shell.retrying.Set(true)
	a.reload()
	hr.release(0)
	tt.Frame()
	noTexts(t, tt, "帳本打不開", "讀不到這個月的帳")
	if a.shell.openFailed || !a.shell.retrying.Peek() {
		t.Error("過期的開帳錯誤改了開帳狀態，或清除了新刷新的忙碌狀態")
	}
	hr.release(0)
	tt.Frame()
	wantTexts(t, tt, "麵包店・小籠包")
	if a.shell.retrying.Peek() {
		t.Error("新刷新完成後仍忙碌")
	}
}

func TestASupersededStartupNeverReplacesTheActiveLedger(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	active := a.back
	hr := holdDB(a)
	a.start()
	a.reload()
	hr.release(0)
	if a.back != active || a.backend() != active {
		t.Error("過期的開帳換掉了使用中的帳本")
	}
	hr.release(0)
	tt.Frame()
	wantTexts(t, tt, "麵包店・小籠包")
	noTexts(t, tt, "載入中")
}

func TestStartupsFinishingOutOfOrderKeepTheLastLedger(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	first := a.back.store
	hr := holdDB(a)
	a.start()
	hr.runWork(0)
	middle := a.backend()
	a.start()
	hr.runWork(1)
	last := a.backend()
	if last == nil || last.store == first {
		t.Fatal("沒有重新開啟帳本")
	}
	t.Cleanup(func() { _ = first.Close(); _ = last.store.Close(); _ = middle.store.Close() })
	hr.release(1)
	hr.release(0)
	if a.back != last || a.backend() != last {
		t.Error("較早的開帳換掉了較新的帳本")
	}
	resumeDB(a, hr)
	settleReads(a, tt)
	wantTexts(t, tt, "麵包店・小籠包")
}

func TestARefreshBeforeTheFirstStartupStillOpensTheLedger(t *testing.T) {
	a, tt := startedApp(t, func(*app) {})
	old := a.backend()
	t.Cleanup(func() { _ = old.store.Close() })
	a.backPtr.Store(nil)
	hr := holdDB(a)
	a.start()
	a.reload()
	hr.release(0)
	if a.backend() == nil {
		t.Fatal("開帳前先刷新，就沒有開啟帳本")
	}
	resumeDB(a, hr)
	settleReads(a, tt)
	noTexts(t, tt, "載入中", "帳本打不開")
}

func TestARetryReissuedForANewerLedgerStaysBusy(t *testing.T) {
	for _, tc := range []struct {
		name string
		open []string
		fail func(a *app, on *bool)
		busy func(a *app) bool
	}{
		{"統計", []string{"統計"}, func(a *app, on *bool) { a.hooks.stats = failFirst[view.StatsRequest, view.StatsResult](on) },
			func(a *app) bool { return a.stats.retries.busy.Peek() }},
		{"付款帳戶", []string{"帳戶", "現金"}, func(a *app, on *bool) { a.hooks.account = failFirst[view.AccountRequest, view.AccountResult](on) },
			func(a *app) bool { return a.accounts.retries.busy.Peek() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, _ := startedReadingApp(t)
			fail := true
			tc.fail(a, &fail)
			tap(t, tt, tc.open...)
			settleReads(a, tt)
			hr := holdDB(a)
			tap(t, tt, "重試")
			wantHeld(t, hr, 1)
			hr.runWork(0)
			commitReadingChanges(t, a, spend("more", today, "lunch", "", 20_000))
			v, err := a.back.store.LedgerVersion(bg)
			if err != nil {
				t.Fatal(err)
			}
			now := a.state.LedgerStamp()
			a.state.SetLedgerStamp(view.NewReadStamp(now.StoreID, now.Generation, v))
			hr.release(0)
			if len(hr.held) == 0 {
				t.Fatal("沒有重新送出讀取")
			}
			if !tc.busy(a) {
				t.Error("重新送出的讀取還沒完成，重試就不再忙碌")
			}
			for len(hr.held) > 0 {
				hr.release(0)
			}
			tt.Frame()
			if tc.busy(a) {
				t.Error("重新送出的讀取完成後仍忙碌")
			}
		})
	}
}

func TestAnAbandonedRefreshIsReadAgainWhenAccountsOpens(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	commitReadingChanges(t, a, spend("more", today, "lunch", "", 20_000))
	monthReadArrives(a, tt)
	conflict := true
	a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		if conflict {
			conflict = false
			return scriptedConflict(real, 1, nil, nil, nil)
		}
		return real
	}
	hr := holdDB(a)
	click(t, tt, "帳戶")
	tt.Frame()
	wantHeld(t, hr, 1)
	hr.runWork(0)
	click(t, tt, "首頁")
	tt.Frame()
	a.showMonth("2026-10")
	hr.release(0)
	resumeDB(a, hr)
	tt.Frame()
	tap(t, tt, "帳戶")
	settleReads(a, tt)
	access(t, tt, "現金，$-200")
}
