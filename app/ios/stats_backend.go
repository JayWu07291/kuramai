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

func (a *app) reloadStats() {
	a.stats.retries.supersede(a.stats.busy)
	a.reloadStatsDone(nil)
}

func (a *app) reloadStatsDone(done func()) {
	f := ui.Untrack(a.statsFor)
	seq := a.state.Reads.Stats.Next()
	req := f.request()
	if req == nil {
		callDone(done)
		return
	}
	scheduleRead(a, readPlan[view.StatsResult]{
		start: func(b *backend) readStep[view.StatsResult] {
			return a.startStatsRead(b, *req)
		},
		staleDB: orderStale(&a.state.Reads.Stats, seq),
		staleUI: orderStaleUI(&a.state.Reads.Stats, seq, func() bool {
			return f.key() == ui.Untrack(a.statsFor).key()
		}),
		apply: func(res view.StatsResult, err error) {
			if err != nil {
				a.state.StatsReadFailed(seq, *req, err)
				return
			}
			a.state.ApplyStatsRead(seq, *req, res)
		},
		done: done,
	})
}

func (a *app) retryStats() {
	if a.stats.busy.Peek() {
		return
	}
	a.reloadStatsDone(a.stats.retries.begin(a.stats.busy))
}
