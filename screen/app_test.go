package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/sync"
)

func TestOnlyGoingFromOfflineToOnlineCountsAsComingOnline(t *testing.T) {
	a := newApp(screen.Preferences{})
	for i, step := range []struct{ online, came bool }{{true, false}, {false, false}, {false, false}, {true, true}, {true, false}} {
		if got := a.CameOnline(step.online); got != step.came {
			t.Errorf("第 %d 次變化（連線 %v）：恢復連線是 %v，要 %v", i+1, step.online, got, step.came)
		}
	}
}

func TestTheAppHasFiveTabs(t *testing.T) {
	a := newApp(screen.Preferences{})
	for _, tab := range []screen.Tab{screen.TabHome, screen.TabStats, screen.TabEntry, screen.TabAccounts, screen.TabSettings} {
		a.Open(tab)
		if a.Tab.Get() != tab {
			t.Errorf("打開分頁 %d，停在 %d", tab, a.Tab.Get())
		}
	}
	if screen.TabSettings != 4 {
		t.Errorf("設定是第 %d 個分頁，要第 5 個", screen.TabSettings+1)
	}
}

func TestTheHomeWaitsForItsMonth(t *testing.T) {
	a := newApp(screen.Preferences{})
	if a.HomeState.Home.Get().Ready {
		t.Error("還沒收到這個月的資料，首頁就顯示了")
	}
	useSettings(a, homeSettings())
	a.SetHomeMonth(monthTotals(180_000, 0))
	if !a.HomeState.Home.Get().Ready || a.HomeState.Home.Get().Expense.Text != "$-180" {
		t.Errorf("收到這個月的資料後，首頁是 %+v", a.HomeState.Home.Get())
	}
}

func TestPendingUploadsAreTheLedgerVersionsNotYetSynced(t *testing.T) {
	a := newApp(screen.Preferences{})
	for _, c := range []struct {
		synced, current, want int64
	}{{3, 7, 4}, {7, 7, 0}, {9, 7, 0}} {
		a.SetSyncState(true, sync.SyncState{SyncedLedgerVersion: c.synced}, c.current)
		if a.SyncState.Sync.Get().Pending != c.want || !a.SyncState.Sync.Get().Paired() {
			t.Errorf("已同步到 %d、現在 %d：待上傳 %d，要 %d", c.synced, c.current, a.SyncState.Sync.Get().Pending, c.want)
		}
	}
}

func TestInjectedQueryResultsAreKeptForTheirScreens(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SearchFor("拉麵")
	a.SetSearchResults("拉麵", []view.TransactionView{{Row: pendingTx}})
	a.SetStreak(view.StreakInfo{Days: 3, RecordedToday: true})
	a.SetBudget(view.BudgetStatus{Month: "2026-11", TotalLimit: 1_000_000})
	if a.HomeState.Search.Get().Query != "拉麵" || len(a.HomeState.Search.Get().Rows) != 1 || a.HomeState.Streak.Get().Days != 3 || a.BudgetState.Budget.Get() == nil || a.BudgetState.Budget.Get().TotalLimit != 1_000_000 {
		t.Errorf("搜尋 %+v、連續記帳 %+v、預算 %+v", a.HomeState.Search.Get(), a.HomeState.Streak.Get(), a.BudgetState.Budget.Get())
	}
}
