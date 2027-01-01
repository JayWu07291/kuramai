package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type ledgerChange struct {
	name  string
	apply func(t *testing.T, a *app, tt *appTester, changes ...rules.Change)
}

func bump(t *testing.T, a *app, times int) {
	t.Helper()
	for range times {
		commitReadingChanges(t, a, rules.SaveTag{Tag: rules.Tag{ID: "bump", Name: "墊版號"}})
	}
}

func ledgerVersion(t *testing.T, s *ledger.Store) int64 {
	t.Helper()
	v, err := s.LedgerVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func forkedStore(t *testing.T, a *app, changes ...rules.Change) *ledger.Store {
	t.Helper()
	raw, _, err := a.back.store.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fork.db")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := ledger.Open(bg, path, ledger.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err := s.Commit(bg, changes, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	return s
}

func refreshedStamp(t *testing.T, a *app, tt *appTester) view.ReadStamp {
	t.Helper()
	var shown view.ReadStamp
	before := a.hooks.overview
	a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		return &scriptedStep[view.OverviewResult]{real: real, on: func(ctx context.Context, _ int, real readStep[view.OverviewResult]) (view.OverviewResult, bool, error) {
			res, retry, err := real.Step(ctx)
			shown = res.Stamp
			return res, retry, err
		}}
	}
	reloaded(a, tt)
	a.hooks.overview = before
	if shown.IsZero() {
		t.Fatal("完整刷新沒有讀到帳本")
	}
	return shown
}

func swapSnapshot(t *testing.T, a *app, tt *appTester, newerBy int, changes ...rules.Change) view.ReadStamp {
	t.Helper()
	fork := forkedStore(t, a, changes...)
	raw, _, err := fork.SnapshotBytes(bg)
	if err != nil {
		t.Fatal(err)
	}
	bump(t, a, 1+newerBy)
	shown := refreshedStamp(t, a, tt)
	if swapped := ledgerVersion(t, fork); shown.Version != swapped+int64(newerBy) {
		t.Fatalf("畫面的版號 %d、換入的版號 %d，要相差 %d", shown.Version, swapped, newerBy)
	}
	if _, _, err := a.back.store.VerifyAndSwap(bg, raw, ledger.CurrentUserVersion, nil); err != nil {
		t.Fatal(err)
	}
	return shown
}

func swapSameVersion(t *testing.T, a *app, tt *appTester, changes ...rules.Change) {
	t.Helper()
	swapSnapshot(t, a, tt, 0, changes...)
}

func swapLowerVersion(t *testing.T, a *app, tt *appTester, changes ...rules.Change) {
	t.Helper()
	swapSnapshot(t, a, tt, 3, changes...)
}

func replaceStore(t *testing.T, a *app, changes ...rules.Change) {
	t.Helper()
	next := *a.back
	next.store = forkedStore(t, a, changes...)
	old := a.back.store
	t.Cleanup(func() { _ = old.Close() })
	a.useBackend(&next, a.setBackend(&next))
}

var ledgerChangeKinds = []ledgerChange{
	{"一般寫入", func(t *testing.T, a *app, _ *appTester, changes ...rules.Change) {
		commitReadingChanges(t, a, changes...)
	}},
	{"同版號替換", swapSameVersion},
	{"還原較低版號", swapLowerVersion},
	{"更換帳本實例", func(t *testing.T, a *app, _ *appTester, changes ...rules.Change) { replaceStore(t, a, changes...) }},
}

func eachLedgerChange(t *testing.T, run func(t *testing.T, change func(t *testing.T, a *app, tt *appTester, changes ...rules.Change))) {
	t.Helper()
	for _, c := range ledgerChangeKinds {
		t.Run(c.name, func(t *testing.T) { run(t, c.apply) })
	}
}

func settleReads(a *app, tt *appTester) {
	for range 4 {
		if jobs(a).dbQueued() == 0 {
			break
		}
		jobs(a).drainDB()
		tt.Frame()
	}
	settle(tt)
}

func reloaded(a *app, tt *appTester) {
	a.reload()
	settleReads(a, tt)
}

func archivedAccount(t *testing.T, base rules.Settings, id string) rules.Change {
	t.Helper()
	p := findAccount(t, base, id)
	p.Archived = true
	return rules.SavePaymentAccount{Account: p}
}

func TestASwappedSnapshotReplacesTheShownLedgerWhateverItsVersion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		newerBy int
	}{
		{"同版號替換", 0},
		{"還原較低版號", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, _ := startedReadingApp(t)
			before := swapSnapshot(t, a, tt, tc.newerBy, spend("more", today, "lunch", "", 20_000))
			noTexts(t, tt, "便當")

			after := refreshedStamp(t, a, tt)
			if !after.SameStore(before) || after.Generation <= before.Generation || after.Version != before.Version-int64(tc.newerBy) {
				t.Errorf("替換後的標記 %+v，替換前 %+v", after, before)
			}
			wantTexts(t, tt, "便當", "麵包店・小籠包")
		})
	}
}

func TestReplacingTheLedgerWhileCountingKeepsTheActualAmount(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, *appTester, ...rules.Change)) {
		a, tt, _ := startedReadingApp(t)
		tap(t, tt, "帳戶", "現金")
		settleReads(a, tt)
		tap(t, tt, "盤點", "8", "0", "0")
		settleReads(a, tt)
		wantTexts(t, tt, "帳上餘額", "$-180", "$980", "$800")

		change(t, a, tt, spend("more", today, "lunch", "", 20_000))
		reloaded(a, tt)
		wantTexts(t, tt, "帳上餘額", "$-200", "$1,000", "$800")
		noExactTexts(t, tt, "$980")
	})
}

func TestReplacingTheLedgerWhileSellingKeepsTheTypedAmounts(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, *appTester, ...rules.Change)) {
		s := accountSettings()
		s.Categories = append(s.Categories, rules.Category{ID: "invest", Kind: rules.KindIncome, Name: "投資"})
		s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.InvestGainLossID, CategoryID: "invest", Kind: rules.KindIncome, Name: "投資損益", Swatch: 10, IsSystem: true})
		a, tt := startedApp(t, func(a *app) { a.defaults = &s })
		buy := func(id string, amount int64) rules.Change {
			return rules.NewTransaction{TxID: id, CreatedAt: noon(), Entry: rules.Transfer{Date: today, Item: "買進", FromAccountID: "esun", ToAccountID: "yuanta", Amount: amount}}
		}
		commitReadingChanges(t, a, buy("buy-1", 100_000))
		reloaded(a, tt)
		tap(t, tt, "帳戶", "元大證券")
		settleReads(a, tt)
		tap(t, tt, "賣出", "1", "2", "0", "OK", "8", "0")
		settleReads(a, tt)
		wantTexts(t, tt, "賣出日的成本 $100", "$120", "$80")

		change(t, a, tt, buy("buy-2", 50_000))
		reloaded(a, tt)
		wantTexts(t, tt, "賣出日的成本 $150", "$120", "$80")
		noTexts(t, tt, "賣出日的成本 $100")
	})
}

func TestReplacingTheLedgerWhileRecordingUpdatesTheItemsAndKeepsTheInput(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, *appTester, ...rules.Change)) {
		a, tt, _ := startedReadingApp(t)
		tap(t, tt, "記一筆", "午餐", "9", "0")
		settleReads(a, tt)
		wantTexts(t, tt, "小籠包", "$90")
		typeEntryItem(t, tt, "自己打的品項")
		hidePad(t, tt)
		tap(t, tt, "店家", "選 麵包店")
		settleReads(a, tt)

		change(t, a, tt, spend("more", today, "lunch", "", 20_000))
		reloaded(a, tt)
		wantTexts(t, tt, "便當", "小籠包", "自己打的品項", "$90", "麵包店", "現金")
	})
}

func savedFor(t *testing.T, a *app, amount int64) rules.TransactionRow {
	t.Helper()
	month, err := a.back.store.HomeMonth(bg, today[:7])
	if err != nil {
		t.Fatal(err)
	}
	for _, day := range month.Days {
		for _, tx := range day.Transactions {
			if tx.Row.OrigAmount == amount {
				return tx.Row
			}
		}
	}
	t.Fatalf("帳本沒有金額 %d 的交易：%+v", amount, month.Days)
	return rules.TransactionRow{}
}

func TestADeletedTransactionHiddenByAFrequentItemIsNeverRecordedAgain(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, *appTester, ...rules.Change)) {
		a, tt := prefillApp(t)
		tap(t, tt, "常用品項：牛肉麵")
		settleReads(a, tt)
		chooseMerchant(t, a, tt, "選 麵包店")
		shown := entryShown{subcategory: "午餐", item: "牛肉麵", amount: "$160", payment: "玉山・匯款", merchant: "麵包店"}
		wantEntry(t, tt, "常用品項遮住麵包店後", shown)

		change(t, a, tt, rules.DeleteTransaction{TxID: "可頌"})
		reloaded(a, tt)
		wantEntry(t, tt, "刪了可頌後", shown)

		tap(t, tt, "常用品項：牛肉麵")
		settleReads(a, tt)
		left := freshEntry
		left.merchant = "麵包店"
		wantEntry(t, tt, "取消牛肉麵後", left)

		tap(t, tt, "金額", "9", "0")
		hidePad(t, tt)
		tap(t, tt, "儲存")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "已儲存")
		got := savedFor(t, a, 90_000)
		if got.Item != "午餐" || *got.SubcategoryID != "lunch" || got.AccountID != "cash" || *got.PaymentMethod != rules.MethodCash || *got.MerchantID != "bakery" {
			t.Errorf("記下 %s %s %s %s %s，要麵包店的午餐、現金，沒有刪除的可頌、晚餐和玉山刷卡", got.Item, *got.SubcategoryID, got.AccountID, *got.PaymentMethod, *got.MerchantID)
		}
		assertCleanReactivity(t, tt.Tester)
	})
}

func TestReplacingTheLedgerWithAnArchivedAccountAsksToChooseAgain(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, *appTester, ...rules.Change)) {
		a, tt, base := startedReadingApp(t)
		tap(t, tt, "記一筆", "午餐", "9", "0")
		settleReads(a, tt)
		typeEntryItem(t, tt, "自己打的品項")
		wantTexts(t, tt, "現金")

		change(t, a, tt, archivedAccount(t, base, "cash"))
		reloaded(a, tt)
		wantTexts(t, tt, "付款帳戶", "自己打的品項", "$90")
		noExactTexts(t, tt, "現金", "玉山")
		tap(t, tt, "OK")
		tt.Frame()
		wantTexts(t, tt, "沒有存成：必須選擇一個付款帳戶")

		hidePad(t, tt)
		tap(t, tt, "付款", "玉山", "刷卡", "儲存")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "已儲存")
		if n := liveCount(t, a); n != 2 {
			t.Errorf("重選付款帳戶後帳本有 %d 筆，要 2 筆", n)
		}
	})
}

func typeEntryItem(t *testing.T, tt *appTester, text string) {
	t.Helper()
	tap(t, tt, "品項")
	tt.Type(text)
	click(t, tt, "完成")
	tt.Advance(settleTime)
	tt.Frame()
}

type readCounts struct{ overview, month, stats, search, account int }

func countReads(a *app) *readCounts {
	n := &readCounts{}
	a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		n.overview++
		return real
	}
	a.hooks.month = func(_ view.MonthRequest, real readStep[view.MonthResult]) readStep[view.MonthResult] {
		n.month++
		return real
	}
	a.hooks.stats = func(_ view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
		n.stats++
		return real
	}
	a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
		n.search++
		return real
	}
	a.hooks.account = func(_ view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
		n.account++
		return real
	}
	return n
}

func recordStatsRequests(a *app) *[]view.StatsRequest {
	asked := &[]view.StatsRequest{}
	overview, stats := a.hooks.overview, a.hooks.stats
	a.hooks.overview = func(req view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		if req.Stats != nil {
			*asked = append(*asked, *req.Stats)
		}
		return overview(req, real)
	}
	a.hooks.stats = func(req view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
		*asked = append(*asked, req)
		return stats(req, real)
	}
	return asked
}

func monthReadArrives(a *app, tt *appTester) {
	a.reloadMonth("2026-11")
	settleReads(a, tt)
}

type openViewRereadCase struct {
	name   string
	seed   []rules.Change
	open   func(t *testing.T, a *app, tt *appTester)
	alone  readCounts
	stats  []view.StatsRequest
	before []string
	after  []string
	absent []string
}

func runOpenViewRereadCase(t *testing.T, v openViewRereadCase) {
	t.Helper()
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, *appTester, ...rules.Change)) {
		for _, by := range []string{"完整刷新", "切月讀取"} {
			t.Run(by, func(t *testing.T) {
				a, tt, _ := startedReadingApp(t, v.seed...)
				v.open(t, a, tt)
				settleReads(a, tt)
				wantTexts(t, tt, v.before...)

				change(t, a, tt, spend("more", today, "lunch", "", 20_000))
				got := countReads(a)
				stats := recordStatsRequests(a)
				want := readCounts{overview: 1}
				if by == "完整刷新" {
					reloaded(a, tt)
				} else {
					monthReadArrives(a, tt)
					want = v.alone
				}
				wantTexts(t, tt, v.after...)
				noExactTexts(t, tt, v.absent...)
				if *got != want {
					t.Errorf("讀取次數 %+v，要 %+v", *got, want)
				}
				if len(*stats) != len(v.stats) || len(v.stats) > 0 && !reflect.DeepEqual(*stats, v.stats) {
					t.Errorf("統計的讀取範圍 %+v，要 %+v", *stats, v.stats)
				}
				assertCleanReactivity(t, tt.Tester)
			})
		}
	})
}

func twoMonthsSeed() ([]rules.Change, view.StatsQuery, view.StatsQuery) {
	november := view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: "2026-11"}
	october := november
	october.Anchor = "2026-10"
	seed := []rules.Change{
		spend("tx-1", today, "lunch", "bakery", 180_000),
		spend("oct", "2026-10-20", "lunch", "", 50_000),
		rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000}},
	}
	return seed, november, october
}

func TestALedgerChangeRereadsOnlyTheOpenView_Closed(t *testing.T) {
	runOpenViewRereadCase(t, openViewRereadCase{
		name:   "都關閉",
		open:   func(*testing.T, *app, *appTester) {},
		alone:  readCounts{month: 1},
		before: []string{"麵包店・小籠包"}, after: []string{"便當"},
	})
}

func TestALedgerChangeRereadsOnlyTheOpenView_Stats(t *testing.T) {
	twoMonths, november, october := twoMonthsSeed()
	runOpenViewRereadCase(t, openViewRereadCase{
		name:   "統計",
		seed:   twoMonths,
		open:   func(t *testing.T, _ *app, tt *appTester) { tap(t, tt, "統計") },
		alone:  readCounts{month: 1, stats: 1},
		stats:  []view.StatsRequest{{Query: november, Prev: &october, Today: today}},
		before: []string{"總支出", "$180"}, after: []string{"總支出", "$200"},
	})
}

func TestALedgerChangeRereadsOnlyTheOpenView_StatsDrill(t *testing.T) {
	twoMonths, november, october := twoMonthsSeed()
	runOpenViewRereadCase(t, openViewRereadCase{
		name: "統計的交易清單",
		seed: twoMonths,
		open: func(t *testing.T, a *app, tt *appTester) {
			tap(t, tt, "統計")
			settleReads(a, tt)
			tap(t, tt, "飲食 $180", "午餐 $180")
		},
		alone: readCounts{month: 1, stats: 1},
		stats: []view.StatsRequest{{Query: november, Prev: &october, Today: today, Drill: &view.StatsDrillFilter{
			Query: november, CategoryID: "food", SubcategoryID: "lunch",
		}}},
		before: []string{"2026 年 11 月・飲食", "$180"}, after: []string{"2026 年 11 月・飲食", "$200"},
	})
}

func TestALedgerChangeRereadsOnlyTheOpenView_Budget(t *testing.T) {
	twoMonths, _, _ := twoMonthsSeed()
	runOpenViewRereadCase(t, openViewRereadCase{
		name: "預算",
		seed: twoMonths,
		open: func(t *testing.T, a *app, tt *appTester) {
			tap(t, tt, "設定", "預算")
			settleReads(a, tt)
			tap(t, tt, "上個月")
		},
		alone:  readCounts{month: 1, stats: 1},
		stats:  []view.StatsRequest{{Today: today, BudgetMonth: "2026-10"}},
		before: []string{"已用 $50・預算 $1,000"}, after: []string{"已用 $50・預算 $1,000"},
	})
}

func TestALedgerChangeRereadsOnlyTheOpenView_Search(t *testing.T) {
	runOpenViewRereadCase(t, openViewRereadCase{
		name: "搜尋",
		open: func(t *testing.T, _ *app, tt *appTester) {
			click(t, tt, "搜尋")
			typeSearch(t, tt, "午餐")
		},
		alone:  readCounts{month: 1, search: 1},
		before: []string{"1 筆", "合計 $-180"}, after: []string{"2 筆", "合計 $-200"}, absent: []string{"1 筆"},
	})
}

func TestALedgerChangeRereadsOnlyTheOpenView_Account(t *testing.T) {
	runOpenViewRereadCase(t, openViewRereadCase{
		name:   "付款帳戶",
		open:   func(t *testing.T, _ *app, tt *appTester) { tap(t, tt, "帳戶", "現金") },
		alone:  readCounts{month: 1, overview: 1},
		before: []string{"小籠包", "$-180"}, after: []string{"便當", "小籠包", "$-200"},
	})
}

func eachSwap(t *testing.T, run func(t *testing.T, a *app, tt *appTester, swap func())) {
	t.Helper()
	for _, c := range []ledgerChange{{"同版號替換", swapSameVersion}, {"還原較低版號", swapLowerVersion}} {
		t.Run(c.name, func(t *testing.T) {
			a, tt, _ := startedReadingApp(t)
			run(t, a, tt, func() { c.apply(t, a, tt, spend("more", today, "lunch", "", 20_000)) })
		})
	}
}

func wantReads(t *testing.T, when string, got *readCounts, want readCounts) {
	t.Helper()
	if *got != want {
		t.Errorf("%s，讀取次數 %+v，要 %+v", when, *got, want)
	}
}

func TestASwapSeenByAMonthSwitchReloadsTheAccountsOnlyWhenOpened(t *testing.T) {
	eachSwap(t, func(t *testing.T, a *app, tt *appTester, swap func()) {
		tap(t, tt, "帳戶")
		access(t, tt, "現金，$-180")
		tap(t, tt, "首頁")
		swap()
		got := countReads(a)
		pickMonth(t, tt, "10 月")
		settleReads(a, tt)
		wantReads(t, "帳戶分頁關閉時", got, readCounts{month: 1})
		noButtons(t, tt, "現金，$-180", "連續記帳 1 天，今天已記帳")

		click(t, tt, "帳戶")
		tt.Frame()
		wantTexts(t, tt, "載入中")
		noButtons(t, tt, "現金，$-180")
		settleReads(a, tt)
		access(t, tt, "現金，$-200")
		wantReads(t, "切到帳戶分頁後", got, readCounts{month: 1, overview: 1})
		tap(t, tt, "首頁")
		settleReads(a, tt)
		access(t, tt, "連續記帳 1 天，今天已記帳")
		wantReads(t, "回到首頁後", got, readCounts{month: 1, overview: 1})
		assertCleanReactivity(t, tt.Tester)
	})
}

func TestASwapSeenByAnAccountPageReloadsTheOpenAccounts(t *testing.T) {
	eachSwap(t, func(t *testing.T, a *app, tt *appTester, swap func()) {
		tap(t, tt, "帳戶")
		swap()
		got := countReads(a)
		tap(t, tt, "現金")
		settleReads(a, tt)
		wantTexts(t, tt, "便當", "$-200")
		tap(t, tt, "返回")
		settleReads(a, tt)
		access(t, tt, "現金，$-200")
		wantReads(t, "帳戶分頁開啟時", got, readCounts{account: 1, overview: 1})
	})
}

func TestASwapSeenAwayFromHomeReloadsHomeWhenItOpensAgain(t *testing.T) {
	for _, away := range []struct {
		name  string
		leave func(t *testing.T, tt *appTester)
		back  string
	}{
		{"統計", func(t *testing.T, tt *appTester) { tap(t, tt, "統計") }, "首頁"},
		{"搜尋", func(t *testing.T, tt *appTester) {
			click(t, tt, "搜尋")
			typeSearch(t, tt, "午餐")
		}, "返回"},
	} {
		t.Run(away.name, func(t *testing.T) {
			eachSwap(t, func(t *testing.T, a *app, tt *appTester, swap func()) {
				swap()
				got := countReads(a)
				away.leave(t, tt)
				settleReads(a, tt)
				if got.overview+got.month != 0 || got.stats+got.search == 0 {
					t.Errorf("首頁關閉時，讀取次數 %+v，要只讀開啟中的畫面", *got)
				}

				click(t, tt, away.back)
				tt.Frame()
				noTexts(t, tt, "月結餘 $-180")
				settleReads(a, tt)
				wantTexts(t, tt, "便當", "麵包店・小籠包", "$-200")
				access(t, tt, "連續記帳 1 天，今天已記帳")
				if got.overview != 1 {
					t.Errorf("回到首頁後完整刷新 %d 次，要 1 次", got.overview)
				}
			})
		})
	}
}

func reopenedWithoutAFirstRead(t *testing.T, open func(a *app, tt *appTester)) (*app, *appTester) {
	t.Helper()
	a, tt, _ := startedReadingApp(t)
	open(a, tt)
	old := a.back.store
	t.Cleanup(func() { _ = old.Close() })
	commitReadingChanges(t, a, spend("more", today, "lunch", "", 20_000))
	a.hooks.overview = func(view.OverviewRequest, readStep[view.OverviewResult]) readStep[view.OverviewResult] {
		return errorStep[view.OverviewResult](errStaleRead, nil)
	}
	a.start()
	if !jobs(a).stepDB() {
		t.Fatal("沒有重新開啟帳本")
	}
	if a.back.store == old {
		t.Fatal("沒有更換帳本實例")
	}
	return a, tt
}

func TestReopeningTheLedgerHidesTheOldDataEvenWhenTheFirstReadFails(t *testing.T) {
	a, tt := reopenedWithoutAFirstRead(t, func(_ *app, tt *appTester) {
		tap(t, tt, "帳戶")
		access(t, tt, "現金，$-180")
	})
	gone := func(when string) {
		t.Helper()
		if _, ok := tt.Find("現金，$-180"); ok || tt.HasText("麵包店・小籠包") {
			t.Errorf("%s，還顯示舊實例的帳戶或交易：texts %q", when, tt.Texts())
		}
	}
	tt.Frame()
	gone("新實例讀取完成前")
	wantTexts(t, tt, "載入中")
	settleReads(a, tt)
	gone("新實例讀取失敗後")
	wantTexts(t, tt, "讀不到帳戶", errStaleRead.Error())

	a.hooks.overview = nil
	tap(t, tt, "重試")
	settleReads(a, tt)
	access(t, tt, "現金，$-200")
}

func TestReopeningTheLedgerWhileCountingReadsTheNewBalance(t *testing.T) {
	a, tt := reopenedWithoutAFirstRead(t, func(a *app, tt *appTester) {
		tap(t, tt, "帳戶", "現金")
		settleReads(a, tt)
		tap(t, tt, "盤點", "8", "0", "0")
		settleReads(a, tt)
		wantTexts(t, tt, "$980", "$800")
	})
	tt.Frame()
	noExactTexts(t, tt, "$980")
	wantTexts(t, tt, "$800")
	settleReads(a, tt)
	wantTexts(t, tt, "$-200", "$1,000", "$800")
}

func TestASearchAfterReopeningKeepsItsNewerResult(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	click(t, tt, "搜尋")
	typeSearch(t, tt, "午餐")
	wantTexts(t, tt, "1 筆")
	old := a.back.store
	t.Cleanup(func() { _ = old.Close() })

	hr := holdDB(a)
	a.start()
	hr.release(0)
	wantHeld(t, hr, 1)
	hr.runWork(0)
	retypeSearch(t, tt, "拉麵")
	retypeSearch(t, tt, "午餐")
	wantHeld(t, hr, 3)
	commitReadingChanges(t, a, spend("more", today, "lunch", "", 20_000))
	hr.release(2)
	tt.Frame()
	wantTexts(t, tt, "2 筆", "合計 $-200")
	hr.release(0)
	tt.Frame()
	wantTexts(t, tt, "2 筆", "合計 $-200")
	noExactTexts(t, tt, "1 筆")
}

func TestClosedViewsDoNotShowTheOldLedgerWhenOpenedAgain(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, change func(*testing.T, *app, *appTester, ...rules.Change)) {
		a, tt, _ := startedReadingApp(t)
		tap(t, tt, "統計")
		settleReads(a, tt)
		wantTexts(t, tt, "總支出", "$180")
		tap(t, tt, "首頁")

		change(t, a, tt, spend("more", today, "lunch", "", 20_000))
		got := countReads(a)
		reloaded(a, tt)
		if *got != (readCounts{overview: 1}) {
			t.Errorf("統計關閉時讀取次數 %+v，要只有完整刷新", *got)
		}
		tap(t, tt, "統計")
		tt.Frame()
		wantTexts(t, tt, "載入中")
		noTexts(t, tt, "總支出")
		settleReads(a, tt)
		wantTexts(t, tt, "總支出", "$200")
	})
}

func TestReadsFromAReplacedStoreAreReadAgain(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	click(t, tt, "搜尋")
	typeSearch(t, tt, "午餐")
	settleReads(a, tt)
	hr := &holdDBRunner{testRunner: jobs(a), hold: true}
	a.run = hr
	a.reload()
	hr.runWork(0)
	hr.hold = false

	replaceStore(t, a, spend("more", today, "lunch", "", 20_000))
	a.reloadMonth("2026-11")
	hr.drain()
	tt.Frame()
	hr.drain()
	tt.Frame()
	hr.release(0)
	for range 3 {
		hr.drain()
		tt.Frame()
	}
	wantTexts(t, tt, "2 筆", "合計 $-200")
	noExactTexts(t, tt, "1 筆")
	tap(t, tt, "返回", "帳戶")
	a.run = hr.testRunner
	settleReads(a, tt)
	access(t, tt, "現金，$-200")
}

func TestAnArchivedAccountSeenByAnyReadAsksToChooseAgain(t *testing.T) {
	a, tt, base := startedReadingApp(t)
	tap(t, tt, "記一筆", "午餐", "9", "0")
	settleReads(a, tt)
	commitReadingChanges(t, a, archivedAccount(t, base, "cash"))
	monthReadArrives(a, tt)
	wantTexts(t, tt, "付款帳戶", "$90")
	noExactTexts(t, tt, "現金", "玉山")
}

func TestAnOverviewOlderThanTheShownLedgerIsReadAgain(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	tap(t, tt, "帳戶")
	access(t, tt, "現金，$-180")
	tap(t, tt, "首頁")
	hr := &holdDBRunner{testRunner: jobs(a), hold: true}
	a.run = hr
	a.reload()
	hr.runWork(0)
	hr.hold = false
	commitReadingChanges(t, a, spend("more", today, "lunch", "", 20_000))
	pickMonth(t, tt, "10 月")
	hr.drain()
	hr.release(0)
	hr.drain()
	tt.Frame()
	tap(t, tt, "帳戶")
	a.run = hr.testRunner
	settleReads(a, tt)
	access(t, tt, "現金，$-200")
}

func reselecting(t *testing.T) (*app, *appTester) {
	t.Helper()
	a, tt := entryApp(t)
	hidePad(t, tt)
	tap(t, tt, "金額", "9", "0")
	hidePad(t, tt)
	s := entrySettings()
	s.PaymentAccounts[0].Archived = true
	useSettings(a, s)
	tt.Frame()
	tt.Advance(settleTime)
	return a, tt
}

func TestAnUnsetPaymentAccountIsDrawnMuted(t *testing.T) {
	a, tt := reselecting(t)
	s := entrySettings()
	s.PaymentAccounts[0].Archived = true
	s.PaymentAccounts[1].Name = "ESUN"
	useSettings(a, s)
	tt.Frame()
	darkest := func(text string) uint8 {
		t.Helper()
		box, ok := tt.Find(text)
		if !ok {
			t.Fatalf("沒有 %q：texts %q", text, tt.Texts())
		}
		img := tt.Image()
		sc := float32(img.Bounds().Dx()) / 402
		low := uint8(255)
		for y := int(box.Y * sc); y < int((box.Y+box.H)*sc); y++ {
			for x := int(box.X * sc); x < int((box.X+box.W)*sc); x++ {
				low = min(low, img.RGBAAt(x, y).R)
			}
		}
		return low
	}
	muted := a.shell.look.Peek().light.TextMuted.R
	if got := darkest("付款帳戶"); got+3 < muted {
		t.Errorf("還沒選付款帳戶時，文字最深 %#x，要次要文字 %#x", got, muted)
	}
	tap(t, tt, "付款", "ESUN", "刷卡")
	tt.Advance(settleTime)
	tt.Frame()
	if got := darkest("ESUN・刷卡"); got+3 >= muted {
		t.Errorf("選了付款帳戶後，文字最深 %#x，要一般文字", got)
	}
}

func TestReplacingTheStoreWhileRecordingUsesItsUsageCounts(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	tap(t, tt, "記一筆", "午餐", "9", "0")
	settleReads(a, tt)
	before := func(first, second string) bool {
		x, y := access(t, tt, first).Bounds, access(t, tt, second).Bounds
		return x.Y < y.Y || x.Y == y.Y && x.X < y.X
	}
	if !before("午餐", "晚餐") {
		t.Fatal("用過 1 次的午餐沒有排在晚餐前面")
	}

	latest := spend("d2", today, "dinner", "bakery", 10_000)
	latest.CreatedAt = latest.CreatedAt.Add(time.Minute)
	replaceStore(t, a, spend("d1", today, "dinner", "", 10_000), latest)
	reloaded(a, tt)
	if !before("晚餐", "午餐") {
		t.Error("更換帳本實例後，子類別還依舊實例的使用次數排列")
	}
	wantTexts(t, tt, "$90")
	hidePad(t, tt)
	tap(t, tt, "店家", "選 麵包店")
	settleReads(a, tt)
	wantEntry(t, tt, "選新實例的麵包店後", entryShown{subcategory: "午餐", item: "便當", amount: "$90", payment: "現金", merchant: "麵包店"})
	access(t, tt, "常用品項：小籠包")
}

func TestABalanceReadFromTheMiddleStoreIsNotShown(t *testing.T) {
	a, tt, _ := startedReadingApp(t)
	tap(t, tt, "帳戶", "現金")
	settleReads(a, tt)
	tap(t, tt, "盤點", "8", "0", "0")
	settleReads(a, tt)
	wantTexts(t, tt, "$-180", "$980")

	hr := holdDB(a)
	replaceStore(t, a, spend("middle", today, "lunch", "", 20_000))
	tt.Frame()
	wantHeld(t, hr, 1)
	hr.runWork(0)
	replaceStore(t, a, spend("latest", today, "lunch", "", 50_000))
	tt.Frame()
	hr.release(0)
	tt.Frame()
	noExactTexts(t, tt, "$-180", "$-200", "$980", "$1,000")
	hr.release(0)
	tt.Frame()
	wantTexts(t, tt, "$-250", "$1,050", "$800")
}
