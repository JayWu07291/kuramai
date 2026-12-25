package screen

import (
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/sync"
)

type SearchResults struct {
	Query        string
	Rows         []view.TransactionView
	Ready        bool
	Count, Total string
	Groups       []SearchGroup
	Error        string
}

type StatsResults struct {
	Query view.StatsQuery
	Data  view.StatsData
	Ready bool
	Error string
}

type StatsDrillResults struct {
	Filter view.StatsDrillFilter
	Rows   []view.TransactionView
	Ready  bool
	Error  string
}

type SyncStatus struct {
	Paired         bool
	State          sync.SyncState
	Pending        int64
	Unknown        bool
	PairingUnknown bool
}

type SnapshotList struct {
	List    []sync.SnapshotSummary
	Loading bool
	Error   string
}

func (a *App) SetCalendarMonth(data view.CalendarMonthData) { a.HomeState.Calendar.Set(data) }

func (a *App) SetStreak(info view.StreakInfo) {
	a.HomeState.Streak.Set(info)
	a.HomeState.streakReceived.Set(true)
}

func (a *App) SetBudget(status view.BudgetStatus) { a.BudgetState.Budget.Set(&status) }

func (a *App) SetRecurring(list []rules.RecurringRule) { a.RecurringState.Recurring.Set(list) }

func (a *App) SetSyncState(paired bool, state sync.SyncState, currentLedgerVersion int64) {
	a.SyncState.Sync.Set(SyncStatus{Paired: paired, State: state, Pending: max(0, currentLedgerVersion-state.SyncedLedgerVersion)})
}

func (a *App) SetSyncStateUnknown(paired bool, keyID string) {
	a.SyncState.Sync.Set(SyncStatus{Paired: paired, Unknown: true})
	a.SetSyncKey(keyID)
}

func (a *App) SetSyncPairingUnknown() {
	a.SyncState.Sync.Set(SyncStatus{Paired: a.SyncState.Sync.Peek().Paired, Unknown: true, PairingUnknown: true})
}

func (a *App) SetSnapshots(list []sync.SnapshotSummary, loading bool, err error) {
	s := SnapshotList{List: list, Loading: loading}
	if err != nil {
		s.Error = SyncErrorText(err)
	}
	a.SyncState.Snapshots.Set(s)
}
