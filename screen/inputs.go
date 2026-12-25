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

type SyncPairing int

const (
	PairingNone SyncPairing = iota
	PairingConfirmed
	PairingRemembered
	PairingUnknown
)

type SyncStatus struct {
	Pairing        SyncPairing
	Unreadable     bool
	State          sync.SyncState
	Pending        int64
	PendingUnknown bool
}

func (s SyncStatus) Paired() bool {
	return s.Pairing == PairingConfirmed || s.Pairing == PairingRemembered
}

func (s SyncStatus) Unknown() bool {
	return s.Unreadable || s.Pairing == PairingRemembered || s.Pairing == PairingUnknown
}

func confirmedPairing(paired bool) SyncPairing {
	if paired {
		return PairingConfirmed
	}
	return PairingNone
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
	a.SyncState.Sync.Set(SyncStatus{Pairing: confirmedPairing(paired), State: state, Pending: max(0, currentLedgerVersion-state.SyncedLedgerVersion)})
}

func (a *App) SetSyncPendingUnknown(paired bool, state sync.SyncState) {
	a.SyncState.Sync.Set(SyncStatus{Pairing: confirmedPairing(paired), State: state, PendingUnknown: true})
}

func (a *App) SetSyncStateUnknown(paired bool, keyID string) {
	a.SyncState.Sync.Set(SyncStatus{Pairing: confirmedPairing(paired), Unreadable: true})
	a.SetSyncKey(keyID)
}

func (a *App) SetSyncPairingUnknown() {
	pairing := PairingUnknown
	if a.SyncState.Sync.Peek().Paired() {
		pairing = PairingRemembered
	}
	a.SyncState.Sync.Set(SyncStatus{Pairing: pairing})
}

func (a *App) SetSnapshots(list []sync.SnapshotSummary, loading bool, err error) {
	s := SnapshotList{List: list, Loading: loading}
	if err != nil {
		s.Error = SyncErrorText(err)
	}
	a.SyncState.Snapshots.Set(s)
}
