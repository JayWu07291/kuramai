package main

import (
	"fmt"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

type statsFor struct {
	active bool
	query  view.StatsQuery
	prev   *view.StatsQuery
	drill  *view.StatsDrillFilter
	budget string
	today  string
}

func (f statsFor) key() string {
	if !f.active {
		return ""
	}
	key := fmt.Sprint(f.query, "|", f.budget, "|", f.today)
	if f.prev != nil {
		key += fmt.Sprint("|", *f.prev)
	}
	if f.drill != nil {
		key += fmt.Sprint("|", *f.drill)
	}
	return key
}

func (a *app) statsActive() bool {
	return a.state.Tab.Get() == screen.TabStats || a.state.BudgetOpen()
}

func (a *app) statsFor() statsFor {
	f := statsFor{active: a.statsActive(), query: a.state.StatsQuery(), today: a.today()}
	if p, ok := a.state.StatsPrevQuery(); ok {
		f.prev = &p
	}
	if d, ok := a.state.StatsDrillWanted(); ok {
		f.drill = &d
	}
	if m, ok := a.state.BudgetWanted(); ok {
		f.budget = m
	}
	return f
}

func (f statsFor) request() *view.StatsRequest {
	if !f.active {
		return nil
	}
	req := view.StatsRequest{
		Query:       f.query,
		BudgetMonth: f.budget,
		Today:       f.today,
	}
	if f.prev != nil {
		p := *f.prev
		req.Prev = &p
	}
	if f.drill != nil {
		d := *f.drill
		req.Drill = &d
	}
	return &req
}

func (b *backend) startStatsRead(req view.StatsRequest) readStep[view.StatsResult] {
	var op readStep[view.StatsResult] = b.store.StartStatsRead(req)
	if b.featureHooks.stats != nil {
		return b.featureHooks.stats(req, op)
	}
	return op
}

func applyStatsResult(st *screen.App, f statsFor, res view.StatsResult) {
	if !f.active {
		return
	}
	if !res.Stamp.IsZero() {
		st.SetSettingsBase(res.Settings)
		st.StatsLedgerVersion(res.Stamp.Version)
	}
	if res.StatsErr != nil {
		st.StatsFailed(f.query, readError(res.StatsErr))
	} else {
		st.SetFirstTransactionDate(res.FirstTransactionDate)
		st.SetStats(f.query, res.Data)
		if f.prev != nil && res.PrevData != nil {
			st.SetStats(*f.prev, *res.PrevData)
		}
	}
	if f.drill != nil {
		if res.DrillErr != nil {
			st.StatsDrillFailed(*f.drill, readError(res.DrillErr))
		} else {
			st.SetStatsDrillDown(*f.drill, res.DrillRows)
		}
	}
	if res.ThisMonthBudgetErr != nil {
		st.ThisMonthBudgetFailed(readError(res.ThisMonthBudgetErr))
	} else {
		st.SetThisMonthBudget(res.ThisMonthBudget)
	}
	if f.budget != "" {
		if res.BudgetErr != nil {
			st.BudgetPageFailed(f.budget, readError(res.BudgetErr))
		} else {
			st.SetBudgetPage(f.budget, res.BudgetStatus, res.BudgetSpent)
		}
	}
}

func applyStatsError(st *screen.App, f statsFor, err error) {
	applyStatsResult(st, f, view.StatsResult{
		StatsErr:           err,
		DrillErr:           err,
		ThisMonthBudgetErr: err,
		BudgetErr:          err,
	})
}

func (a *app) reloadStats() {
	a.reloadStatsDone(nil)
}

func (a *app) reloadStatsDone(done func()) {
	f := ui.Untrack(a.statsFor)
	req := f.request()
	if req == nil {
		a.stats.seq.Add(1)
		callDone(done)
		return
	}
	seq := a.stats.seq.Add(1)
	scheduleRead(a, readPlan[view.StatsResult]{
		start: func(b *backend) readStep[view.StatsResult] {
			return b.startStatsRead(*req)
		},
		staleDB: func() bool {
			return a.stats.seq.Load() != seq
		},
		staleUI: func() bool {
			return a.stats.seq.Load() != seq || f.key() != ui.Untrack(a.statsFor).key()
		},
		apply: func(res view.StatsResult, err error) {
			if err != nil {
				applyStatsError(&a.state, f, err)
				return
			}
			applyStatsResult(&a.state, f, res)
		},
		done: done,
	})
}

func (a *app) retryStats() {
	if a.stats.busy.Peek() {
		return
	}
	a.stats.busy.Set(true)
	a.reloadStatsDone(func() { a.stats.busy.Set(false) })
}
