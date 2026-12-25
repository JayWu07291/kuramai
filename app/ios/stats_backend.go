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

func (a *app) startStatsRead(b *backend, req view.StatsRequest) readStep[view.StatsResult] {
	return wrapReadOp(req, b.store.StartStatsRead(req), a.hooks.stats)
}

func (a *app) applyStatsResult(f statsFor, res view.StatsResult) {
	if !f.active {
		return
	}
	st := &a.state
	if !res.Stamp.IsZero() {
		a.applySettingsBase(res.Stamp, res.Settings)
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

func (a *app) applyStatsError(f statsFor, err error) {
	a.applyStatsResult(f, view.StatsResult{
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
		a.stats.order.nextReload()
		callDone(done)
		return
	}
	seq := a.stats.order.nextReload()
	scheduleRead(a, readPlan[view.StatsResult]{
		start: func(b *backend) readStep[view.StatsResult] {
			return a.startStatsRead(b, *req)
		},
		staleDB: orderStale(&a.stats.order, seq),
		staleUI: orderStaleUI(&a.stats.order, seq, func() bool {
			return f.key() == ui.Untrack(a.statsFor).key()
		}),
		apply: func(res view.StatsResult, err error) {
			if err != nil {
				a.applyStatsError(f, err)
				return
			}
			a.applyStatsResult(f, res)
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
