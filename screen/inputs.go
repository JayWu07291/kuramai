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
}

type StatsDrillResults struct {
	Filter view.StatsDrillFilter
	Rows   []view.TransactionView
}

type SyncStatus struct {
	Paired  bool
	State   sync.SyncState
	Pending int64
}

type SnapshotList struct {
	List    []sync.SnapshotSummary
	Loading bool
	Error   string
}

func (a *App) SetCalendarMonth(data view.CalendarMonthData) { a.Calendar = data }

func (a *App) SetStreak(info view.StreakInfo) { a.Streak, a.streakReceived = info, true }

func (a *App) SetStats(query view.StatsQuery, data view.StatsData) {
	a.Stats = StatsResults{Query: query, Data: data}
}

func (a *App) SetStatsDrillDown(filter view.StatsDrillFilter, rows []view.TransactionView) {
	a.StatsDrill = StatsDrillResults{Filter: filter, Rows: rows}
}

func (a *App) SetBudget(status view.BudgetStatus) { a.Budget = &status }

func (a *App) SetRecurring(list []rules.RecurringRule) { a.Recurring = list }

func (a *App) SetSyncState(paired bool, state sync.SyncState, currentLedgerVersion int64) {
	a.Sync = SyncStatus{Paired: paired, State: state, Pending: max(0, currentLedgerVersion-state.SyncedLedgerVersion)}
	a.ledgerVersion = currentLedgerVersion
	if a.CashCount != nil {
		a.CashCount.ledgerVersion = currentLedgerVersion
	}
	if a.SellForm != nil {
		a.SellForm.ledgerVersion = currentLedgerVersion
	}
}

func (a *App) SetSnapshots(list []sync.SnapshotSummary, loading bool, err error) {
	a.Snapshots = SnapshotList{List: list, Loading: loading}
	if err != nil {
		a.Snapshots.Error = errorText(err)
	}
}
