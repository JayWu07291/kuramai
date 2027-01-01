package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/sync"
)

var ledgerNow = view.NewReadStamp(7, 2, 9)

var ledgerChanges = []struct {
	name string
	next view.ReadStamp
}{
	{"一般寫入", view.NewReadStamp(7, 2, 10)},
	{"同版號替換", view.NewReadStamp(7, 3, 9)},
	{"還原較低版號", view.NewReadStamp(7, 3, 4)},
	{"更換帳本實例", view.NewReadStamp(8, 1, 9)},
}

func eachLedgerChange(t *testing.T, run func(t *testing.T, next view.ReadStamp)) {
	t.Helper()
	for _, c := range ledgerChanges {
		t.Run(c.name, func(t *testing.T) { run(t, c.next) })
	}
}

func changeLedger(t *testing.T, a *screen.App, stamp view.ReadStamp) {
	t.Helper()
	if !a.SetLedgerStamp(stamp) {
		t.Fatalf("沒有接受帳本標記 %+v", stamp)
	}
}

func TestAnOlderLedgerIsRefused(t *testing.T) {
	a := newApp(screen.Preferences{})
	changeLedger(t, a, ledgerNow)
	for _, old := range []view.ReadStamp{view.NewReadStamp(7, 2, 8), view.NewReadStamp(7, 1, 99)} {
		if a.SetLedgerStamp(old) {
			t.Errorf("接受了較舊的標記 %+v", old)
		}
	}
	changeLedger(t, a, view.NewReadStamp(8, 1, 1))
	for _, old := range []view.ReadStamp{ledgerNow, view.NewReadStamp(7, 9, 99)} {
		if a.SetLedgerStamp(old) {
			t.Errorf("更換帳本實例後，接受了舊實例的標記 %+v", old)
		}
	}
	changeLedger(t, a, view.NewReadStamp(8, 1, 2))
}

func TestALedgerChangeRecountsTheBookBalanceAndKeepsTheActualAmount(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		a := accountsApp(t)
		changeLedger(t, a, ledgerNow)
		a.OpenCashCount("cash")
		f := a.AccountsState.CashCount.Get()
		typeAmount(f, "800")
		f.Date.Set("2026-11-10")
		before, _ := a.CashCountWanted()
		a.CashCountTried(before, screen.CashCountResult{BookBalance: 700_000}, nil)

		changeLedger(t, a, next)
		a.SetAccounts(sampleAccountsData())
		if f.BookBalance() != screen.Unknown {
			t.Errorf("帳本改變後還顯示舊的帳上餘額 %q", f.BookBalance())
		}
		after, ok := a.CashCountWanted()
		if !ok || after.Stamp != next || after.Date != "2026-11-10" {
			t.Fatalf("沒有重算帳上餘額：%+v %v", after, ok)
		}
		a.CashCountTried(before, screen.CashCountResult{BookBalance: 999_000}, nil)
		if f.BookBalance() != screen.Unknown {
			t.Errorf("舊帳本的帳上餘額 %q 被拿來顯示", f.BookBalance())
		}
		a.CashCountTried(after, screen.CashCountResult{BookBalance: 600_000}, nil)
		if f.BookBalance() != "$600" || f.Difference() != "$200" || f.Actual.Display() != "800" || f.Date.Get() != "2026-11-10" {
			t.Errorf("重算後帳上餘額 %q 差額 %q 實際金額 %q 交易日 %q", f.BookBalance(), f.Difference(), f.Actual.Display(), f.Date.Get())
		}
	})
}

func TestALedgerChangeRereadsTheSaleCostAndKeepsTheTypedAmounts(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		a := pageApp(t)
		changeLedger(t, a, ledgerNow)
		a.SetAccounts(pageData())
		a.OpenSell("yuanta")
		f := a.AccountsState.SellForm.Get()
		f.Date.Set("2026-11-10")
		typeSale(a, "32000", "30000")
		before, _ := a.SellCostWanted()
		a.SellCostRead(before, 10_000_000, nil)

		changeLedger(t, a, next)
		if hint, _ := f.CostHint(); hint != "" {
			t.Errorf("帳本改變後還顯示舊的可用成本 %q", hint)
		}
		after, ok := a.SellCostWanted()
		if !ok || after.Stamp != next {
			t.Fatalf("沒有重讀可用成本：%+v %v", after, ok)
		}
		a.SellCostRead(before, 10_000_000, nil)
		a.SellCostRead(after, 150_000_000, nil)
		if hint, bad := f.CostHint(); bad || hint != "賣出日的成本 $150,000" {
			t.Errorf("成本提示 %q（%v）", hint, bad)
		}
		if f.Proceeds.Display() != "32,000" || f.Cost.Display() != "30,000" || f.Date.Get() != "2026-11-10" || !f.CostActive.Get() {
			t.Errorf("手填內容沒有保留：實收 %q 成本 %q 交易日 %q", f.Proceeds.Display(), f.Cost.Display(), f.Date.Get())
		}
	})
}

func TestTheSyncStateDoesNotDecideWhenFormsReadTheLedgerAgain(t *testing.T) {
	a := accountsApp(t)
	changeLedger(t, a, ledgerNow)
	a.OpenCashCount("cash")
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 700_000}, nil)
	a.SetSyncState(true, sync.SyncState{SyncedLedgerVersion: 9}, 12)
	if got := a.SyncState.Sync.Get().Pending; got != 3 {
		t.Errorf("待上傳 %d 筆，要 3", got)
	}
	if _, again := a.CashCountWanted(); again || a.AccountsState.CashCount.Get().BookBalance() != "$700" {
		t.Error("只有同步狀態改變，也重算帳上餘額")
	}
}

func TestALedgerChangeUpdatesTheFrequentItemsAndKeepsTheInput(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		a := newApp(screen.Preferences{})
		changeLedger(t, a, ledgerNow)
		useSettings(a, entrySettings())
		a.OpenEntry(today)
		e := a.EntryState.Entry.Get()
		e.ChooseSubcategory("lunch")
		before, _ := e.ItemsWanted()
		a.SetItemUsage(before, sampleLunchUsage())
		if e.AccountID.Get() != "esun" {
			t.Fatalf("預設帳戶 %q，要全域上次使用的 esun", e.AccountID.Get())
		}
		e.ChooseItem("午餐")
		e.TypeItem("自己打的品項")
		press(e, "9", "0")
		e.ChooseMerchant("dintaifung")
		e.ToggleTag("trip")
		e.Note.Set("備註")
		e.ChooseDate("2026-11-10")
		account := e.AccountID.Get()

		changeLedger(t, a, next)
		useSettings(a, entrySettings())
		after, ok := e.ItemsWanted()
		if !ok || after.SubcategoryID != "lunch" || after.Stamp != next {
			t.Fatalf("沒有重讀常用品項：%+v %v", after, ok)
		}
		if replaced := next.Generation != ledgerNow.Generation || next.StoreID != ledgerNow.StoreID; replaced != (len(e.FrequentItems()) == 0) {
			t.Errorf("重讀期間的常用品項 %v", itemLabels(e.FrequentItems()))
		}
		a.SetItemUsage(before, sampleLunchUsage())
		if _, still := e.ItemsWanted(); !still {
			t.Error("舊帳本的常用品項被當成新帳本的結果")
		}
		a.SetItemUsage(after, rules.ItemUsage{
			Items:       []rules.ItemUse{{Item: "鍋貼", Count: 4, LastCreatedAt: ptr("2026-11-12T04:00:00Z")}},
			LastPayment: rules.LastPayments{Expense: &rules.LastPayment{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}},
		})
		assertItemRows(t, e.FrequentItems(), "鍋貼")
		if e.Item.Get() != "自己打的品項" || e.Amount.Display() != "90" || e.MerchantID.Get() != "dintaifung" || len(e.TagIDs.Get()) != 1 ||
			e.Note.Get() != "備註" || e.Date.Get() != "2026-11-10" || e.AccountID.Get() != account {
			t.Errorf("手動輸入沒有保留：品項 %q 金額 %q 店家 %q 標籤 %v 備註 %q 交易日 %q 帳戶 %q",
				e.Item.Get(), e.Amount.Display(), e.MerchantID.Get(), e.TagIDs.Get(), e.Note.Get(), e.Date.Get(), e.AccountID.Get())
		}
	})
}

func TestRefreshedFrequentItemsDoNotReplaceTheAccount(t *testing.T) {
	refreshed := rules.ItemUsage{LastPayment: rules.LastPayments{Expense: &rules.LastPayment{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}}}
	for _, tc := range []struct {
		name     string
		settings rules.Settings
		account  string
	}{
		{"預設帳戶", entrySettings(), "esun"},
		{"已封存的帳戶", archivedSettings("esun"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := lunchEntry(t, screen.Preferences{})
			e := a.EntryState.Entry.Get()
			changeLedger(t, a, ledgerNow)
			useSettings(a, tc.settings)
			key, ok := e.ItemsWanted()
			if !ok {
				t.Fatal("帳本改變後沒有重讀常用品項")
			}
			a.SetItemUsage(key, refreshed)
			useSettings(a, tc.settings)
			if e.AccountID.Get() != tc.account {
				t.Errorf("更新常用品項後，帳戶 %q，要 %q", e.AccountID.Get(), tc.account)
			}
		})
	}
}

func TestALedgerChangeKeepsTheMarketRates(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		a := yenEPay(t)
		changeLedger(t, a, ledgerNow)
		a.SetAccounts(sampleAccountsData())
		a.TodayRatesWanted()
		a.SetTodayRate("JPY", 0.2)
		a.EntryRateRead("JPY", today, 0.215, nil)
		changeLedger(t, a, next)
		a.SetAccounts(sampleAccountsData())
		if _, _, ok := a.EntryState.Entry.Get().RateWanted(); ok {
			t.Error("帳本改變後重讀記帳用的市場匯率")
		}
		if got := a.EntryState.Entry.Get().Second.Display(); got != "215" {
			t.Errorf("實際扣款 %q，要沿用匯率算出的 215", got)
		}
		if wanted := a.TodayRatesWanted(); len(wanted) != 0 {
			t.Errorf("帳本改變後重讀今天的匯率 %v", wanted)
		}
	})
}

func TestALedgerChangeRereadsOnlyTheOpenStatsAndBudget(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(a *screen.App)
		want bool
	}{
		{"關閉", func(*screen.App) {}, false},
		{"統計開啟", func(a *screen.App) { a.Open(screen.TabStats) }, true},
		{"預算開啟", func(a *screen.App) { a.OpenBudget() }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
				a := statsApp(t)
				changeLedger(t, a, ledgerNow)
				a.OpenBudget()
				loaded(a, novExpense(), octExpense())
				a.SetFirstTransactionDate("2026-10-01")
				a.SetBudgetPage("2026-11", budgetStatus(1, 1, 1), otherSpent(0))
				a.CloseBudget()
				tc.open(a)
				if a.ClaimStatsRefresh() {
					t.Fatal("帳本沒變也要重讀統計")
				}

				changeLedger(t, a, next)
				if s := a.StatsNow().Summary(); s.Stage != screen.StatsLoading {
					t.Errorf("還顯示舊帳本的統計 %+v", s)
				}
				if a.StatsLive() || !tc.want && a.FirstTransactionDate() != "" {
					t.Errorf("還用舊帳本的第一筆交易日 %q", a.FirstTransactionDate())
				}
				if b := a.BudgetView(); b.Stage != screen.StatsLoading {
					t.Errorf("還顯示舊帳本的預算 %+v", b)
				}
				if stale := a.ClaimStatsRefresh(); stale != tc.want {
					t.Errorf("要重讀 = %v，要 %v", stale, tc.want)
				}
				a.SetStats(a.StatsQuery(), octExpense())
				if a.ClaimStatsRefresh() {
					t.Error("讀到新帳本的統計後又要重讀")
				}
			})
		})
	}
}

func TestFailingToReadTheNewLedgerForgetsTheFirstTransaction(t *testing.T) {
	a := statsApp(t)
	changeLedger(t, a, ledgerNow)
	a.Open(screen.TabStats)
	a.SetFirstTransactionDate("2026-10-01")
	a.StatsFailed(a.StatsQuery(), errors.New("disk I/O error"))
	if a.FirstTransactionDate() != "2026-10-01" {
		t.Error("同一版帳本讀取失敗，也忘了第一筆交易日")
	}
	changeLedger(t, a, view.NewReadStamp(8, 1, 9))
	a.StatsFailed(a.StatsQuery(), errors.New("disk I/O error"))
	if got := a.FirstTransactionDate(); got != "" {
		t.Errorf("新帳本讀取失敗後，還用舊帳本的第一筆交易日 %q", got)
	}
}

func TestALedgerChangeDropsTheStatsTransactions(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		a := statsApp(t)
		changeLedger(t, a, ledgerNow)
		loaded(a, novExpense(), octExpense())
		page := screen.StatsPage{Kind: screen.StatsPageList, CategoryID: "food", SubcategoryID: "lunch"}
		a.OpenStatsPage(page)
		filter, _ := a.StatsDrillWanted()
		a.SetStatsDrillDown(filter, nil)
		if a.StatsList(page).Stage == screen.StatsLoading {
			t.Fatal("交易清單沒有讀到")
		}
		changeLedger(t, a, next)
		if got := a.StatsList(page).Stage; got != screen.StatsLoading {
			t.Errorf("還顯示舊帳本的交易清單：%v", got)
		}
		if now, ok := a.StatsDrillWanted(); !ok || now != filter {
			t.Error("帳本改變後，離開了使用者打開的交易清單")
		}
	})
}

func TestALedgerChangeQueriesAnOpenSearchAgain(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		a := newApp(screen.Preferences{})
		changeLedger(t, a, ledgerNow)
		useSettings(a, entrySettings())
		a.OpenSearch()
		if q, ok := a.SearchFor("咖啡"); !ok || q != "咖啡" {
			t.Fatal("沒有開始搜尋")
		}
		a.SetSearchResults("咖啡", nil)
		if _, stale := a.ClaimSearchRefresh(); stale {
			t.Fatal("帳本沒變也要重新查詢")
		}
		changeLedger(t, a, next)
		if a.HomeState.Search.Get().Ready || a.HomeState.SearchQuery.Get() != "咖啡" {
			t.Errorf("還顯示舊帳本的搜尋結果，搜尋字 %q", a.HomeState.SearchQuery.Get())
		}
		if q, stale := a.ClaimSearchRefresh(); !stale || q != "咖啡" {
			t.Error("搜尋開啟時沒有重新查詢")
		}
		if _, ok := a.SearchFor("咖啡"); !ok {
			t.Error("同一個搜尋字不能重新查詢")
		}
		if _, stale := a.ClaimSearchRefresh(); stale {
			t.Error("已經重新查詢，又要再查一次")
		}
		a.SearchFailed("咖啡", errors.New("disk I/O error"))
		if _, stale := a.ClaimSearchRefresh(); stale {
			t.Error("查詢失敗後不停重試")
		}
		changeLedger(t, a, view.NewReadStamp(next.StoreID, next.Generation, next.Version+1))
		a.CloseSearch()
		if _, stale := a.ClaimSearchRefresh(); stale {
			t.Error("搜尋關閉後還要重新查詢")
		}
	})
}

func TestALedgerChangeRereadsOnlyAnOpenAccountPage(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		a := pageApp(t)
		changeLedger(t, a, ledgerNow)
		a.SetAccounts(pageData())
		a.OpenAccount("cash")
		a.SetAccountDetail(cashDetail(t))
		if _, stale := a.ClaimAccountRefresh(); stale {
			t.Fatal("帳本沒變也要重讀帳戶")
		}
		changeLedger(t, a, next)
		a.SetAccounts(pageData())
		if p := a.AccountsState.AccountPage.Get(); p == nil || p.Ready || len(p.Months) != 0 {
			t.Errorf("還顯示舊帳本的帳戶交易 %+v", p)
		}
		if id, stale := a.ClaimAccountRefresh(); !stale || id != "cash" {
			t.Error("帳戶頁開啟時沒有重讀")
		}
		a.SetAccountDetail(cashDetail(t))
		if p := a.AccountsState.AccountPage.Get(); !p.Ready {
			t.Error("讀到新帳本後沒有顯示交易")
		}
		if _, stale := a.ClaimAccountRefresh(); stale {
			t.Error("讀到新帳本後又要重讀")
		}
		a.CloseAccount()
		changeLedger(t, a, view.NewReadStamp(next.StoreID, next.Generation, next.Version+1))
		if _, stale := a.ClaimAccountRefresh(); stale || a.AccountsState.AccountDetail.Get() != nil {
			t.Error("帳戶頁關閉後還保留交易或要重讀")
		}
	})
}

func readOverview(a *screen.App) {
	useSettings(a, entrySettings())
	a.SetHomeMonth(view.HomeMonthData{Month: "2026-11", Expense: 5_000})
	a.SetStreak(view.StreakInfo{Days: 3})
	a.SetBudget(budgetStatus(1, 1, 1))
	a.SetAccounts(sampleAccountsData())
}

func wantNothingFromTheOldStore(t *testing.T, a *screen.App) {
	t.Helper()
	if a.HomeState.Home.Get().Ready || a.AccountsState.Accounts.Get().Ready || a.StreakChip().Known || a.BudgetState.Budget.Get() != nil || a.SettingsReady() {
		t.Error("更換帳本實例後，還顯示舊實例的首頁、帳戶、連續天數、預算或設定")
	}
	if c := a.CategoriesState.Categories.Get(); c.Ready {
		t.Error("更換帳本實例後，還顯示舊實例的分類")
	}
}

func TestAnotherStoreDropsEverythingReadFromTheOldOne(t *testing.T) {
	a := newApp(screen.Preferences{})
	changeLedger(t, a, ledgerNow)
	readOverview(a)
	changeLedger(t, a, view.NewReadStamp(8, 1, 9))
	wantNothingFromTheOldStore(t, a)
	if !a.ClaimOverviewRefresh() {
		t.Error("更換帳本實例後，沒有要完整刷新")
	}
	readOverview(a)
	if a.ClaimOverviewRefresh() || !a.HomeState.Home.Get().Ready {
		t.Error("完整刷新後又要刷新")
	}
}

func TestReplacingAStoreDropsItsCachesBeforeTheNewOneIsRead(t *testing.T) {
	a := newApp(screen.Preferences{})
	changeLedger(t, a, ledgerNow)
	readOverview(a)
	a.OpenSearch()
	a.SearchFor("咖啡")
	a.SetSearchResults("咖啡", nil)

	a.RetireStore(ledgerNow.StoreID)
	a.DropReplacedStore(8)
	wantNothingFromTheOldStore(t, a)
	if a.HomeState.Search.Get().Ready || a.HomeState.SearchQuery.Get() != "咖啡" {
		t.Error("更換帳本實例後，還顯示舊實例的搜尋結果，或沒有保留搜尋字")
	}
	if a.ClaimOverviewRefresh() {
		t.Error("新實例還沒讀到資料，就重複要求完整刷新")
	}
	if a.SetLedgerStamp(view.NewReadStamp(7, 9, 99)) {
		t.Error("清除快取後，又接受已淘汰實例的標記")
	}
	a.OverviewReadFailed(a.OverviewSeqs(), view.OverviewRequest{Month: "2026-11"}, errors.New("disk I/O error"))
	wantNothingFromTheOldStore(t, a)

	changeLedger(t, a, view.NewReadStamp(8, 1, 1))
	if a.ClaimOverviewRefresh() {
		t.Error("首頁關閉時，更換帳本實例主動帶動完整刷新")
	}
	a.CloseSearch()
	if !a.ClaimOverviewRefreshOnEnter() {
		t.Error("新實例的首次完整刷新失敗後，回到首頁沒有完整刷新")
	}
}

func TestReplacingAStoreTwiceBeforeAnyReadDropsTheMiddleOne(t *testing.T) {
	a := accountsApp(t)
	changeLedger(t, a, ledgerNow)
	a.OpenCashCount("cash")
	a.RetireStore(ledgerNow.StoreID)
	a.DropReplacedStore(8)
	f := a.AccountsState.CashCount.Get()
	trial, _ := a.CashCountWanted()
	a.CashCountTried(trial, screen.CashCountResult{BookBalance: 700_000}, nil)
	if f.BookBalance() != "$700" {
		t.Fatalf("新實例的帳上餘額 %q，要 $700", f.BookBalance())
	}

	a.RetireStore(8)
	a.DropReplacedStore(9)
	if f.BookBalance() != screen.Unknown {
		t.Errorf("還顯示中間那個實例的帳上餘額 %q", f.BookBalance())
	}
	if _, ok := a.CashCountWanted(); !ok {
		t.Error("沒有向最新的實例重讀帳上餘額")
	}
}

func TestReplacingAStoreDropsTheFormLookupsAndKeepsTheInput(t *testing.T) {
	replace := func(a *screen.App) {
		a.RetireStore(ledgerNow.StoreID)
		a.DropReplacedStore(8)
	}
	t.Run("盤點", func(t *testing.T) {
		a := accountsApp(t)
		changeLedger(t, a, ledgerNow)
		a.OpenCashCount("cash")
		f := a.AccountsState.CashCount.Get()
		typeAmount(f, "800")
		trial, _ := a.CashCountWanted()
		a.CashCountTried(trial, screen.CashCountResult{BookBalance: 700_000}, nil)
		replace(a)
		if f.BookBalance() != screen.Unknown || f.Difference() != screen.Unknown {
			t.Errorf("還顯示舊實例的帳上餘額 %q 差額 %q", f.BookBalance(), f.Difference())
		}
		if f.Actual.Display() != "800" {
			t.Errorf("實際金額 %q 沒有保留", f.Actual.Display())
		}
		if _, ok := a.CashCountWanted(); !ok {
			t.Error("沒有向新實例重讀帳上餘額")
		}
	})
	t.Run("賣出", func(t *testing.T) {
		a := pageApp(t)
		changeLedger(t, a, ledgerNow)
		a.SetAccounts(pageData())
		a.OpenSell("yuanta")
		f := a.AccountsState.SellForm.Get()
		typeSale(a, "32000", "30000")
		trial, _ := a.SellCostWanted()
		a.SellCostRead(trial, 10_000_000, nil)
		replace(a)
		if hint, _ := f.CostHint(); hint != "" {
			t.Errorf("還顯示舊實例的可用成本 %q", hint)
		}
		if f.Proceeds.Display() != "32,000" || f.Cost.Display() != "30,000" {
			t.Errorf("手填內容沒有保留：實收 %q 成本 %q", f.Proceeds.Display(), f.Cost.Display())
		}
		if _, ok := a.SellCostWanted(); !ok {
			t.Error("沒有向新實例重讀可用成本")
		}
	})
	t.Run("常用品項", func(t *testing.T) {
		a := lunchEntry(t, screen.Preferences{})
		changeLedger(t, a, ledgerNow)
		e := a.EntryState.Entry.Get()
		key, _ := e.ItemsWanted()
		a.SetItemUsage(key, sampleLunchUsage())
		e.TypeItem("自己打的品項")
		press(e, "9", "0")
		e.Note.Set("備註")
		account := e.AccountID.Get()
		replace(a)
		if got := itemLabels(e.FrequentItems()); len(got) != 0 {
			t.Errorf("還顯示舊實例的常用品項 %v", got)
		}
		if e.Item.Get() != "自己打的品項" || e.Amount.Display() != "90" || e.Note.Get() != "備註" || e.AccountID.Get() != account {
			t.Errorf("手動輸入沒有保留：品項 %q 金額 %q 備註 %q 帳戶 %q", e.Item.Get(), e.Amount.Display(), e.Note.Get(), e.AccountID.Get())
		}
		if _, ok := e.ItemsWanted(); !ok {
			t.Error("沒有向新實例重讀常用品項")
		}
	})
}

func TestReplacingAStoreForgetsTheFirstTransactionWhileStatsIsOpen(t *testing.T) {
	a := statsApp(t)
	changeLedger(t, a, ledgerNow)
	a.Open(screen.TabStats)
	loaded(a, novExpense(), octExpense())
	a.SetFirstTransactionDate("2026-11-01")
	if a.StatsStepper().CanPrev {
		t.Fatal("第一筆交易在這個月，卻可以往前一個月")
	}
	a.RetireStore(ledgerNow.StoreID)
	a.DropReplacedStore(8)
	if got := a.FirstTransactionDate(); got != "" || !a.StatsStepper().CanPrev {
		t.Errorf("更換帳本實例後，還用舊實例的第一筆交易日 %q 限制期間", got)
	}
}

func TestARestoredSnapshotReplacesTheFirstTransactionWhileStatsIsOpen(t *testing.T) {
	a := statsApp(t)
	a.Open(screen.TabStats)
	read := func(stamp view.ReadStamp, first string) {
		res := statsRead(stamp, 100_000)
		res.FirstTransactionDate = first
		a.ApplyStatsRead(a.Reads.Stats.Next(), statsRequest(a), res)
	}
	read(at(7, 2, 9), "2026-11-01")
	read(at(7, 2, 9), "2026-11-01")

	changeLedger(t, a, at(7, 3, 9))
	if got := a.FirstTransactionDate(); got != "" {
		t.Errorf("替換快照後，還用舊快照的第一筆交易日 %q", got)
	}
	read(at(7, 3, 9), "2026-11-01")
	read(at(7, 4, 9), "2026-09-01")
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsReady || a.FirstTransactionDate() != "2026-09-01" {
		t.Errorf("帶回新快照的統計沒有套用：%+v，第一筆交易日 %q", s, a.FirstTransactionDate())
	}
}

func TestAResultWithoutAStampIsRefusedOnceTheLedgerIsKnown(t *testing.T) {
	a := pageApp(t)
	if !a.SetLedgerStamp(view.ReadStamp{}) {
		t.Fatal("還沒有帳本標記時，沒有接受不帶標記的結果")
	}
	changeLedger(t, a, ledgerNow)
	if a.SetLedgerStamp(view.ReadStamp{}) {
		t.Error("有帳本標記後，還接受不帶標記的結果")
	}
	a.ShowMonth("2026-11")
	if a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(view.ReadStamp{}, "舊店名", "2026-11", monthTx("old", today, "舊便當"))) != screen.ReadAgain {
		t.Error("不帶標記的切月結果沒有重讀")
	}
	wantLoading(t, a)
	a.Open(screen.TabStats)
	if a.ApplyStatsRead(a.Reads.Stats.Next(), statsRequest(a), statsRead(view.ReadStamp{}, 100_000)) != screen.ReadAgain {
		t.Error("不帶標記的統計結果沒有重讀")
	}
	if s := a.StatsNow().Summary(); s.Stage != screen.StatsLoading {
		t.Errorf("不帶標記的統計填入畫面：%+v", s)
	}
}

func TestASwapSeenByAMonthReadNeverLeavesOldBalances(t *testing.T) {
	for name, next := range map[string]view.ReadStamp{"同版號替換": at(7, 3, 9), "還原較低版號": at(7, 3, 4)} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			a.ApplyOverviewRead(overviewRead(a, ledgerNow, "舊店名", "2026-11", monthTx("old", today, "舊便當")))
			if a.ClaimOverviewRefresh() || a.ClaimOverviewRefreshOnEnter() {
				t.Fatal("完整刷新後又要刷新")
			}

			a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(next, "新店名", "2026-11", monthTx("new", today, "新便當")))
			wantHomeTitle(t, a, "切月讀取", "新店名・新便當")
			if a.AccountsState.Accounts.Get().Ready || a.StreakChip().Known {
				t.Error("還保留舊快照的帳戶或連續天數")
			}
			if a.ClaimOverviewRefresh() {
				t.Error("帳戶分頁關閉時，主動完整刷新")
			}

			a.Open(screen.TabAccounts)
			if !a.ClaimOverviewRefreshOnEnter() {
				t.Fatal("切到帳戶分頁後，沒有完整刷新")
			}
			if a.ClaimOverviewRefreshOnEnter() || a.ClaimOverviewRefresh() {
				t.Error("已經要求完整刷新，又要再刷新一次")
			}
			a.ApplyOverviewRead(overviewRead(a, next, "新店名", "2026-11", monthTx("new", today, "新便當")))
			if !a.AccountsState.Accounts.Get().Ready || a.ClaimOverviewRefresh() {
				t.Error("完整刷新後，帳戶沒有顯示或又要刷新")
			}
		})
	}
}

func TestASwapClearsTheOpenHomeUntilItsResultArrives(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ApplyOverviewRead(overviewRead(a, ledgerNow, "舊店名", "2026-11", monthTx("old", today, "舊便當")))
	changeLedger(t, a, at(7, 3, 9))
	wantLoading(t, a)
	if a.BudgetState.Budget.Peek() != nil {
		t.Error("還保留舊快照的預算")
	}
	if !a.ClaimOverviewRefresh() {
		t.Error("首頁開啟時，沒有重讀")
	}
	a.ApplyOverviewRead(overviewRead(a, at(7, 3, 9), "新店名", "2026-11", monthTx("new", today, "新便當")))
	wantHomeTitle(t, a, "新快照", "新店名・新便當")

	changeLedger(t, a, at(7, 3, 10))
	wantHomeTitle(t, a, "一般寫入後保留首頁", "新店名・新便當")
}

func TestASwapSeenWhileAccountsIsOpenIsReadAtOnce(t *testing.T) {
	a := pageApp(t)
	a.ApplyOverviewRead(overviewRead(a, ledgerNow, "舊店名", "2026-11"))
	a.Open(screen.TabAccounts)
	a.OpenAccount("cash")
	a.ApplyAccountRead(a.Reads.Account.Next(), "cash", view.AccountResult{Stamp: at(7, 3, 9), Settings: pageSettings(), Detail: cashDetailWithMerchantLunch()})
	if !a.AccountsState.AccountPage.Get().Ready {
		t.Error("帶回新快照的付款帳戶沒有顯示")
	}
	if !a.ClaimOverviewRefresh() {
		t.Error("帳戶分頁開啟時，沒有立即完整刷新")
	}
}

func TestASwapSeenWhileHomeIsClosedIsReadWhenHomeOpensAgain(t *testing.T) {
	for name, closed := range map[string]struct {
		leave, read, back func(t *testing.T, a *screen.App)
	}{
		"統計": {
			leave: func(_ *testing.T, a *screen.App) { a.Open(screen.TabStats) },
			read: func(_ *testing.T, a *screen.App) {
				a.ApplyStatsRead(a.Reads.Stats.Next(), statsRequest(a), statsRead(at(7, 3, 9), 100_000))
			},
			back: func(_ *testing.T, a *screen.App) { a.Open(screen.TabHome) },
		},
		"搜尋": {
			leave: func(_ *testing.T, a *screen.App) { a.OpenSearch() },
			read: func(t *testing.T, a *screen.App) {
				a.ApplySearchRead(searchFor(t, a, "便當"), at(7, 3, 9), settingsNaming("新店名"), found("便當", lunchTx))
			},
			back: func(_ *testing.T, a *screen.App) { a.CloseSearch() },
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			a.ApplyOverviewRead(overviewRead(a, ledgerNow, "舊店名", "2026-11", monthTx("old", today, "舊便當")))
			closed.leave(t, a)
			closed.read(t, a)
			wantLoading(t, a)
			if a.StreakChip().Known {
				t.Error("還保留舊快照的連續天數")
			}
			if a.ClaimOverviewRefresh() || a.ClaimOverviewRefreshOnEnter() {
				t.Error("首頁關閉時，主動完整刷新")
			}
			closed.back(t, a)
			if !a.ClaimOverviewRefreshOnEnter() {
				t.Error("回到首頁後，沒有完整刷新")
			}
		})
	}
}

func TestASwapDropsTheUsageCountsUntilAnEntryOpens(t *testing.T) {
	a := newApp(screen.Preferences{})
	old := overviewRead(a, ledgerNow, "舊店名", "2026-11")
	old.Result.Settings, old.Result.SubcategoryUses = entrySettings(), usesOf("dinner", 9)
	a.ApplyOverviewRead(old)
	month := monthRead(at(7, 3, 9), "新店名", "2026-11")
	month.Settings = entrySettings()
	a.ApplyMonthRead(a.Reads.Home.Next(), today, month)

	a.OpenEntry(today)
	e := a.EntryState.Entry.Get()
	assertSubcategories(t, e, "早餐", "午餐", "晚餐")
	if !a.ClaimOverviewRefreshOnEnter() {
		t.Fatal("開啟記帳時，沒有重讀使用次數")
	}
	fresh := overviewRead(a, at(7, 3, 9), "新店名", "2026-11")
	fresh.Result.Settings, fresh.Result.SubcategoryUses = entrySettings(), usesOf("lunch", 5)
	a.ApplyOverviewRead(fresh)
	assertSubcategories(t, e, "午餐", "早餐", "晚餐")
	if a.ClaimOverviewRefresh() {
		t.Error("讀到使用次數後，又要再刷新一次")
	}
}

func TestAFormLookupFromARetiredStoreIsRefused(t *testing.T) {
	next := view.NewReadStamp(8, 1, 1)
	t.Run("常用品項", func(t *testing.T) {
		a := lunchEntry(t, screen.Preferences{})
		changeLedger(t, a, ledgerNow)
		e := a.EntryState.Entry.Get()
		key, _ := e.ItemsWanted()
		a.RetireStore(ledgerNow.StoreID)
		a.SetItemUsage(key, sampleLunchUsage())
		if got := itemLabels(e.FrequentItems()); len(got) != 0 {
			t.Errorf("舊實例的常用品項填入記帳頁：%v", got)
		}
		if _, ok := e.ItemsWanted(); !ok {
			t.Error("舊實例的結果結束了常用品項的等待")
		}
		changeLedger(t, a, next)
		useSettings(a, entrySettings())
		key, _ = e.ItemsWanted()
		a.SetItemUsage(key, sampleLunchUsage())
		if len(e.FrequentItems()) == 0 {
			t.Error("新實例的常用品項沒有填入")
		}
	})
	lookupErr := errors.New("disk I/O error")
	t.Run("盤點", func(t *testing.T) {
		a := accountsApp(t)
		changeLedger(t, a, ledgerNow)
		a.OpenCashCount("cash")
		f := a.AccountsState.CashCount.Get()
		trial, _ := a.CashCountWanted()
		a.RetireStore(ledgerNow.StoreID)
		a.CashCountTried(trial, screen.CashCountResult{BookBalance: 700_000}, nil)
		if got := f.BookBalance(); got != screen.Unknown {
			t.Errorf("舊實例的帳上餘額填入盤點：%q", got)
		}
		a.CashCountTried(trial, screen.CashCountResult{}, lookupErr)
		if got := f.TrialError(); got != "" {
			t.Errorf("盤點顯示舊實例的錯誤 %q", got)
		}
		changeLedger(t, a, next)
		trial, ok := a.CashCountWanted()
		if !ok {
			t.Fatal("更換帳本實例後，沒有重算帳上餘額")
		}
		a.CashCountTried(trial, screen.CashCountResult{BookBalance: 600_000}, nil)
		if got := f.BookBalance(); got != "$600" {
			t.Errorf("新實例的帳上餘額 %q，要 $600", got)
		}
	})
	t.Run("賣出", func(t *testing.T) {
		a := pageApp(t)
		changeLedger(t, a, ledgerNow)
		a.SetAccounts(pageData())
		a.OpenSell("yuanta")
		f := a.AccountsState.SellForm.Get()
		trial, _ := a.SellCostWanted()
		a.RetireStore(ledgerNow.StoreID)
		a.SellCostRead(trial, 10_000_000, nil)
		if hint, _ := f.CostHint(); hint != "" {
			t.Errorf("舊實例的可用成本填入賣出：%q", hint)
		}
		a.SellCostRead(trial, 0, lookupErr)
		if got := f.CostError(); got != "" {
			t.Errorf("賣出顯示舊實例的錯誤 %q", got)
		}
		changeLedger(t, a, next)
		trial, ok := a.SellCostWanted()
		if !ok {
			t.Fatal("更換帳本實例後，沒有重讀可用成本")
		}
		a.SellCostRead(trial, 150_000_000, nil)
		if hint, _ := f.CostHint(); hint != "賣出日的成本 $150,000" {
			t.Errorf("新實例的成本提示 %q", hint)
		}
	})
}

func overviewWithUses(a *screen.App, stamp view.ReadStamp, s rules.Settings, sub rules.Uses, mt rules.MerchantTagUses) screen.OverviewRead {
	o := overviewRead(a, stamp, "", "2026-11")
	o.Result.Settings, o.Result.SubcategoryUses, o.Result.MerchantTagUses = s, sub, mt
	return o
}

func TestAnOpenEntryUsesTheNewLedgersUsageAndKeepsTheInput(t *testing.T) {
	eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
		a := newApp(screen.Preferences{})
		a.ApplyOverviewRead(overviewWithUses(a, ledgerNow, entrySettings(), usesOf("dinner", 9), merchantTagUses(usesOf("dintaifung", 4), usesOf("trip", 3))))
		a.OpenEntry(today)
		e := a.EntryState.Entry.Get()
		e.ChooseSubcategory("lunch")
		e.ChooseMerchant("dintaifung")
		e.ToggleTag("trip")
		e.TypeItem("自己打的品項")
		press(e, "9", "0")
		e.Note.Set("備註")
		e.ChooseDate("2026-11-10")
		e.ChooseAccount("esun")

		uses := merchantTagUses(usesOf("bakery", 2), usesOf("non-essential", 1))
		uses.MerchantLast = map[string]rules.Prefill{"bakery": {Item: "吐司"}}
		a.ApplyOverviewRead(overviewWithUses(a, next, entrySettings(), usesOf("snacks", 5), uses))
		assertSubcategories(t, e, "零食", "早餐", "午餐")
		assertNamesEqual(t, "店家", e.Merchants(), "麵包店", "鼎泰豐")
		assertNamesEqual(t, "常用店家", e.FrequentMerchants(), "麵包店")
		assertNamesEqual(t, "標籤", e.Tags(), "非必要", "旅行")
		if e.SubcategoryID.Get() != "lunch" || e.MerchantID.Get() != "dintaifung" || len(e.TagIDs.Get()) != 1 || e.Item.Get() != "自己打的品項" ||
			e.Amount.Display() != "90" || e.Note.Get() != "備註" || e.Date.Get() != "2026-11-10" || e.AccountID.Get() != "esun" {
			t.Errorf("手動輸入沒有保留：子類別 %q 店家 %q 標籤 %v 品項 %q 金額 %q 備註 %q 交易日 %q 帳戶 %q",
				e.SubcategoryID.Get(), e.MerchantID.Get(), e.TagIDs.Get(), e.Item.Get(), e.Amount.Display(), e.Note.Get(), e.Date.Get(), e.AccountID.Get())
		}
		e.TypeItem("")
		e.ChooseMerchant("bakery")
		if e.Item.Get() != "吐司" || e.SubcategoryID.Get() != "lunch" {
			t.Errorf("選店家帶入 %q、%q，要新帳本的吐司，子類別不變", e.Item.Get(), e.SubcategoryID.Get())
		}
	})
}

func TestAnOpenEntryForgetsTheReplacedStoreBeforeTheNewOneIsRead(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ApplyOverviewRead(overviewWithUses(a, ledgerNow, entrySettings(), usesOf("lunch", 9), merchantTagUses(usesOf("bakery", 4), usesOf("trip", 3))))
	a.OpenEntry(today)
	e := a.EntryState.Entry.Get()
	key, _ := e.ItemsWanted()
	a.SetItemUsage(key, sampleLunchUsage())
	if e.AccountID.Get() != "esun" {
		t.Fatalf("預設帳戶 %q，要全域上次使用的 esun", e.AccountID.Get())
	}
	press(e, "9", "0")

	a.RetireStore(ledgerNow.StoreID)
	a.DropReplacedStore(8)
	if len(e.Merchants())+len(e.FrequentMerchants())+len(e.Tags())+len(e.Subcategories()) != 0 {
		t.Errorf("還列出舊實例的店家 %v、標籤 %v 或子類別 %v", names(e.Merchants()), names(e.Tags()), names(e.Subcategories()))
	}
	e.ChooseMerchant("bakery")
	if e.Item.Get() != "" || e.SubcategoryID.Get() != "lunch" || e.AccountID.Get() != "esun" {
		t.Errorf("用舊實例的紀錄帶入品項 %q、子類別 %q、帳戶 %q", e.Item.Get(), e.SubcategoryID.Get(), e.AccountID.Get())
	}

	a.ApplyOverviewRead(overviewWithUses(a, at(8, 1, 1), entrySettings(), usesOf("dinner", 1), rules.MerchantTagUses{}))
	assertSubcategories(t, e, "晚餐", "早餐", "午餐")
	if e.AccountID.Get() != "esun" || e.Amount.Display() != "90" || e.SubcategoryID.Get() != "lunch" {
		t.Errorf("畫面上的帳戶 %q、金額 %q、子類別 %q 沒有保留", e.AccountID.Get(), e.Amount.Display(), e.SubcategoryID.Get())
	}
	key, _ = e.ItemsWanted()
	a.SetItemUsage(key, rules.ItemUsage{LastPayment: rules.LastPayments{Expense: &rules.LastPayment{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}}})
	if e.AccountID.Get() != "esun" {
		t.Errorf("讀到新實例的常用品項後，自動改用 %q", e.AccountID.Get())
	}
}

func TestSwitchingTheKindAfterAReplacementIgnoresTheOldLastUse(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	changeLedger(t, a, ledgerNow)
	useSettings(a, entrySettings())
	e := a.EntryState.Entry.Get()
	changeLedger(t, a, at(8, 1, 1))
	useSettings(a, entrySettings())
	e.ChooseKind(rules.KindIncome)
	e.ChooseKind(rules.KindExpense)
	if e.AccountID.Get() != "cash" {
		t.Errorf("換回支出後帶入舊實例上次使用的帳戶 %q，要 cash", e.AccountID.Get())
	}
	e.ChooseSubcategory("lunch")
	key, _ := e.ItemsWanted()
	a.SetItemUsage(key, sampleLunchUsage())
	if e.AccountID.Get() != "esun" {
		t.Errorf("換回支出後的預設帳戶 %q，要新實例上次使用的 esun", e.AccountID.Get())
	}
}

func TestReplacingAStoreKeepsTheTypedSecondAmount(t *testing.T) {
	a := newApp(screen.Preferences{})
	changeLedger(t, a, ledgerNow)
	useSettings(a, entrySettings())
	a.OpenEntry(today)
	e := a.EntryState.Entry.Get()
	e.ChooseKind(rules.KindTransfer)
	e.ChooseAccount("esun")
	e.ChooseToAccount("cash-jpy")
	press(e, "9", "0")
	e.ChooseSecond(true)
	press(e, "4", "0", "0")

	a.RetireStore(ledgerNow.StoreID)
	a.DropReplacedStore(8)
	e.ChooseCurrency("TWD")
	changeLedger(t, a, at(8, 1, 1))
	useSettings(a, entrySettings())
	if e.Amount.Display() != "90" || e.Second.Display() != "400" || e.ToAccountID.Get() != "cash-jpy" {
		t.Errorf("更換帳本實例後，金額 %q、換到的金額 %q、轉入帳戶 %q 沒有保留", e.Amount.Display(), e.Second.Display(), e.ToAccountID.Get())
	}
}

func TestALookupFromTheMiddleStoreNeverFillsTheLatestOne(t *testing.T) {
	replace := func(a *screen.App, old, next uint64) {
		a.RetireStore(old)
		a.DropReplacedStore(next)
	}
	t.Run("盤點", func(t *testing.T) {
		a := accountsApp(t)
		changeLedger(t, a, ledgerNow)
		a.OpenCashCount("cash")
		f := a.AccountsState.CashCount.Get()
		replace(a, 7, 8)
		middle, _ := a.CashCountWanted()
		replace(a, 8, 9)
		latest, ok := a.CashCountWanted()
		if !ok || latest == middle {
			t.Fatalf("沒有向最新的實例重讀帳上餘額：%+v", latest)
		}
		a.CashCountTried(middle, screen.CashCountResult{BookBalance: 700_000}, nil)
		if f.BookBalance() != screen.Unknown {
			t.Errorf("中間那個實例的帳上餘額 %q 填入盤點", f.BookBalance())
		}
		a.CashCountTried(latest, screen.CashCountResult{BookBalance: 600_000}, nil)
		if f.BookBalance() != "$600" {
			t.Errorf("最新實例的帳上餘額 %q，要 $600", f.BookBalance())
		}
	})
	t.Run("賣出", func(t *testing.T) {
		a := pageApp(t)
		changeLedger(t, a, ledgerNow)
		a.OpenSell("yuanta")
		f := a.AccountsState.SellForm.Get()
		replace(a, 7, 8)
		middle, _ := a.SellCostWanted()
		replace(a, 8, 9)
		latest, ok := a.SellCostWanted()
		if !ok || latest == middle {
			t.Fatalf("沒有向最新的實例重讀可用成本：%+v", latest)
		}
		a.SellCostRead(middle, 10_000_000, nil)
		if hint, _ := f.CostHint(); hint != "" {
			t.Errorf("中間那個實例的可用成本 %q 填入賣出", hint)
		}
		a.SellCostRead(latest, 150_000_000, nil)
		if hint, _ := f.CostHint(); hint != "賣出日的成本 $150,000" {
			t.Errorf("最新實例的成本提示 %q", hint)
		}
	})
	t.Run("常用品項", func(t *testing.T) {
		a := lunchEntry(t, screen.Preferences{})
		changeLedger(t, a, ledgerNow)
		e := a.EntryState.Entry.Get()
		replace(a, 7, 8)
		middle, _ := e.ItemsWanted()
		replace(a, 8, 9)
		a.SetItemUsage(middle, sampleLunchUsage())
		latest, ok := e.ItemsWanted()
		if !ok || latest == middle {
			t.Fatalf("中間那個實例的常用品項結束了最新實例的等待：%+v", latest)
		}
		changeLedger(t, a, at(9, 1, 1))
		useSettings(a, entrySettings())
		key, _ := e.ItemsWanted()
		a.SetItemUsage(key, rules.ItemUsage{Items: []rules.ItemUse{{Item: "鍋貼", Count: 4}}})
		assertItemRows(t, e.FrequentItems(), "鍋貼")
	})
}

func TestTheFirstReadOfAReplacedStoreIsNewerThanItsReplacement(t *testing.T) {
	a := newApp(screen.Preferences{})
	changeLedger(t, a, ledgerNow)
	a.RetireStore(7)
	a.DropReplacedStore(8)
	if a.SetLedgerStamp(view.ReadStamp{}) {
		t.Error("更換帳本實例後，接受不帶標記的結果")
	}
	changeLedger(t, a, at(8, 1, 1))
	a.RetireStore(8)
	a.DropReplacedStore(9)
	if a.SetLedgerStamp(at(8, 1, 2)) {
		t.Error("接受了中間那個實例的標記")
	}
}

func TestAnAbandonedReadIsAskedForAgain(t *testing.T) {
	a := pageApp(t)
	changeLedger(t, a, ledgerNow)
	a.Open(screen.TabAccounts)
	if !a.ClaimOverviewRefreshOnEnter() || a.ClaimOverviewRefreshOnEnter() {
		t.Fatal("開啟帳戶分頁時，要剛好要求一次完整刷新")
	}
	a.Reads.Overview.Finish(a.Reads.Overview.Current())
	a.Open(screen.TabHome)
	a.Open(screen.TabAccounts)
	if !a.ClaimOverviewRefreshOnEnter() {
		t.Error("完整刷新中途放棄後，再開啟帳戶分頁沒有重讀")
	}
	a.Reads.Overview.Finish(a.Reads.Overview.Current())

	a.OpenAccount("cash")
	a.Reads.Account.Finish(a.Reads.Account.Next())
	if _, ok := a.ClaimAccountRefresh(); !ok {
		t.Error("付款帳戶的讀取中途放棄後，沒有重讀")
	}
	a.OpenSearch()
	a.Reads.Search.Finish(searchFor(t, a, "便當"))
	if _, ok := a.ClaimSearchRefresh(); !ok {
		t.Error("搜尋中途放棄後，沒有重新查詢")
	}
}

func TestAReplacementDropsTheCategoriesAndRecurringRules(t *testing.T) {
	for name, next := range map[string]view.ReadStamp{"替換快照": at(7, 3, 9), "更換帳本實例": at(8, 1, 1)} {
		t.Run(name, func(t *testing.T) {
			a := newApp(screen.Preferences{})
			a.ApplyOverviewRead(overviewWithUses(a, ledgerNow, settingsNaming("舊店名"), rules.Uses{}, merchantTagUses(usesOf("dintaifung", 4), rules.Uses{})))
			a.SetRecurring([]rules.RecurringRule{{ID: "rent"}})
			changeLedger(t, a, next)
			if a.CategoriesState.Categories.Peek().Ready || len(a.RecurringState.Recurring.Peek()) != 0 {
				t.Error("還保留舊帳本的分類或定期交易")
			}

			a.OpenCategories()
			a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(next, "新店名", "2026-11"))
			c := a.CategoriesState.Categories.Peek()
			if !c.Ready || c.Merchants[0].Name != "新店名" || c.MerchantUses("dintaifung") != 0 {
				t.Errorf("分類開啟時，沒有用新設定重建：%+v", c)
			}
			if !a.ClaimOverviewRefresh() {
				t.Error("分類開啟時，沒有重讀使用次數")
			}
		})
	}
}

func TestCategoriesAndRecurringAreRereadOnlyWhenOpened(t *testing.T) {
	for name, page := range map[string]struct{ open, close func(a *screen.App) }{
		"分類":   {func(a *screen.App) { a.OpenCategories() }, func(a *screen.App) { a.CloseCategories() }},
		"定期交易": {func(a *screen.App) { a.OpenRecurring() }, func(a *screen.App) { a.CloseRecurring() }},
	} {
		t.Run(name, func(t *testing.T) {
			eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
				a := newApp(screen.Preferences{})
				a.ApplyOverviewRead(overviewRead(a, ledgerNow, "舊店名", "2026-11"))
				a.Open(screen.TabSettings)
				before := a.ShownView()
				page.open(a)
				if a.ShownView() == before {
					t.Error("開啟後，畫面狀態沒有改變")
				}
				if a.ClaimOverviewRefreshOnEnter() {
					t.Error("帳本沒變也要重讀")
				}
				page.close(a)
				changeLedger(t, a, next)
				if a.ClaimOverviewRefresh() || a.ClaimOverviewRefreshOnEnter() {
					t.Error("關閉時主動重讀")
				}
				page.open(a)
				if !a.ClaimOverviewRefreshOnEnter() {
					t.Error("開啟後沒有重讀")
				}
			})
		})
	}
}

func TestSwitchingTheMonthDropsTheOldCalendar(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetCalendarMonth(view.CalendarMonthData{Month: "2026-11"})
	a.ShowMonth("2026-10")
	if got := a.HomeState.Calendar.Peek().Month; got != "" {
		t.Errorf("切到十月後還留下 %s 的月曆", got)
	}
}

func accountSettingsWith(id string, change func(p *rules.PaymentAccount)) rules.Settings {
	s := pageSettings()
	for i := range s.PaymentAccounts {
		if s.PaymentAccounts[i].ID == id {
			change(&s.PaymentAccounts[i])
		}
	}
	return s
}

func TestAnOpenSaleFollowsTheSettlementAccount(t *testing.T) {
	for _, tc := range []struct {
		name, account string
		change        func(p *rules.PaymentAccount)
		id, label     string
	}{
		{"改名", "esun", func(p *rules.PaymentAccount) { p.Name = "玉山新名" }, "esun", "實收（存入 玉山新名）"},
		{"換交割帳戶", "yuanta", func(p *rules.PaymentAccount) { p.SettlementAccountID = "cash" }, "", "實收"},
		{"封存交割帳戶", "esun", func(p *rules.PaymentAccount) { p.Archived = true }, "", "實收"},
		{"移除交割帳戶", "esun", func(p *rules.PaymentAccount) { p.ID = "other" }, "", "實收"},
		{"封存投資帳戶", "yuanta", func(p *rules.PaymentAccount) { p.Archived = true }, "", "實收"},
		{"移除投資帳戶", "yuanta", func(p *rules.PaymentAccount) { p.ID = "other" }, "", "實收"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachLedgerChange(t, func(t *testing.T, next view.ReadStamp) {
				a := pageApp(t)
				changeLedger(t, a, ledgerNow)
				a.SetAccounts(pageData())
				a.OpenSell("yuanta")
				f := a.AccountsState.SellForm.Get()
				f.Date.Set("2026-11-10")
				typeSale(a, "32000", "30000")
				changeLedger(t, a, next)
				if next.StoreID != ledgerNow.StoreID && f.SettlementID != "" {
					t.Errorf("更換帳本實例後，還保留舊的交割帳戶 %q", f.SettlementID)
				}
				res := monthRead(next, "", "2026-11")
				res.Settings = accountSettingsWith(tc.account, tc.change)
				a.ApplyMonthRead(a.Reads.Home.Next(), today, res)
				if f.SettlementID != tc.id || f.ProceedsLabel() != tc.label {
					t.Errorf("交割帳戶 %q %q，要 %q %q", f.SettlementID, f.ProceedsLabel(), tc.id, tc.label)
				}
				if f.Proceeds.Display() != "32,000" || f.Cost.Display() != "30,000" || f.Date.Get() != "2026-11-10" {
					t.Errorf("手填內容沒有保留：%q %q %q", f.Proceeds.Display(), f.Cost.Display(), f.Date.Get())
				}
				costKnown(t, a, 150_000_000)
				if _, ok := a.SellSave(noon()); ok != (tc.id != "") {
					t.Errorf("可以儲存 = %v：%q", ok, f.Change.Get().Error)
				}
			})
		})
	}
}

func TestAnOpenCashCountFollowsItsAccount(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p *rules.PaymentAccount)
		usable bool
	}{
		{"改幣別", func(p *rules.PaymentAccount) { p.Currency = "JPY" }, true},
		{"封存", func(p *rules.PaymentAccount) { p.Archived = true }, false},
		{"移除", func(p *rules.PaymentAccount) { p.ID = "other" }, false},
		{"改成投資帳戶", func(p *rules.PaymentAccount) { p.Kind = rules.AccountInvestment }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := pageApp(t)
			changeLedger(t, a, ledgerNow)
			a.SetAccounts(pageData())
			a.OpenCashCount("cash")
			f := a.AccountsState.CashCount.Get()
			typeAmount(f, "800")
			f.Date.Set("2026-11-10")
			trial, _ := a.CashCountWanted()
			a.CashCountTried(trial, screen.CashCountResult{BookBalance: 700_000}, nil)

			useSettings(a, accountSettingsWith("cash", tc.change))
			if f.BookBalance() != screen.Unknown {
				t.Errorf("還顯示舊的帳上餘額 %q", f.BookBalance())
			}
			if f.Actual.Display() != "800" || f.Date.Get() != "2026-11-10" {
				t.Errorf("手填內容沒有保留：%q %q", f.Actual.Display(), f.Date.Get())
			}
			next, ok := a.CashCountWanted()
			if ok != tc.usable || tc.usable && (next.Currency != "JPY" || f.Actual.Currency.Get() != "JPY") {
				t.Errorf("重算帳上餘額 = %v %+v", ok, next)
			}
			if _, ok := a.CashCountSave(noon()); ok != tc.usable {
				t.Errorf("可以儲存 = %v：%q", ok, f.Change.Get().Error)
			}
		})
	}
}

func TestChoosingAnAccountNotOfferedKeepsTheReselection(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
	e := a.EntryState.Entry.Get()
	useSettings(a, archivedSettings("cash"))
	for _, id := range []string{"cash", "沒有這個帳戶"} {
		e.ChooseAccount(id)
		if e.AccountID.Get() != "" {
			t.Errorf("選了不能用的帳戶 %q", id)
		}
	}
	e.ChooseMerchant("bakery")
	if e.AccountID.Get() != "" {
		t.Errorf("還沒重選，就自動改用 %q", e.AccountID.Get())
	}
}

func TestAFormLookupFromAnOlderStampNeverEntersTheForm(t *testing.T) {
	a := pageApp(t)
	changeLedger(t, a, ledgerNow)
	a.SetAccounts(pageData())
	a.OpenCashCount("cash")
	a.OpenSell("yuanta")
	count, _ := a.CashCountWanted()
	sale, _ := a.SellCostWanted()
	count.Stamp, sale.Stamp = at(7, 2, 10), at(7, 2, 10)
	a.CashCountTried(count, screen.CashCountResult{BookBalance: 700_000}, nil)
	a.SellCostRead(sale, 10_000_000, nil)
	changeLedger(t, a, at(7, 2, 10))
	if got := a.AccountsState.CashCount.Get().BookBalance(); got != screen.Unknown {
		t.Errorf("別的標記的帳上餘額 %q 留在盤點", got)
	}
	if hint, _ := a.AccountsState.SellForm.Get().CostHint(); hint != "" {
		t.Errorf("別的標記的可用成本 %q 留在賣出", hint)
	}
}

func TestDropReplacedStoreDoesNotResetAlreadyLoadedStore(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.ApplyMonthRead(a.Reads.Home.Next(), today, monthRead(at(8, 1, 3), "新店名", "2026-11", monthTx("nov", today, "便當")))
	a.DropReplacedStore(8)
	if a.LedgerStamp() != at(8, 1, 3) {
		t.Errorf("標記退回 %+v，要維持 %+v", a.LedgerStamp(), at(8, 1, 3))
	}
	if !a.HomeState.Home.Get().Ready {
		t.Error("已讀到的新實例資料被清除")
	}
}

func TestADelayedSameGenerationSearchFailureDoesNotBlockRefresh(t *testing.T) {
	a := newApp(screen.Preferences{})
	changeLedger(t, a, at(1, 1, 5))
	a.OpenSearch()
	a.SearchFor("咖啡")
	seq := a.Reads.Search.Next()
	changeLedger(t, a, at(1, 1, 6))
	a.SearchReadFailed(seq, at(1, 1, 5), "咖啡", errors.New("舊版錯誤"))
	if a.HomeState.Search.Get().Error != "" {
		t.Errorf("舊版搜尋錯誤覆蓋載入中畫面：%q", a.HomeState.Search.Get().Error)
	}
	q, ok := a.ClaimSearchRefresh()
	if !ok || q != "咖啡" {
		t.Fatalf("ClaimSearchRefresh = (%q, %v)，要 (\"咖啡\", true)", q, ok)
	}
	if _, again := a.SearchFor(q); !again {
		t.Error("SearchFor 擋住了新版重查")
	}
}
