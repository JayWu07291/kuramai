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

func (a *app) statsFor() statsFor {
	f := statsFor{active: a.state.StatsOpen(), today: a.state.Today()}
	if m, ok := a.state.BudgetWanted(); ok {
		f.budget = m
		return f
	}
	f.query = a.state.StatsQuery()
	if p, ok := a.state.StatsPrevWanted(); ok {
		f.prev = &p
	}
	if d, ok := a.state.StatsDrillWanted(); ok {
		f.drill = &d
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
	a.stats.retries.supersede()
	a.reloadStatsDone(nil)
}

func (a *app) reloadStatsDone(done func()) {
	f := ui.Untrack(a.statsFor)
	req := f.request()
	if req == nil {
		a.state.Reads.Stats.Cancel()
		callDone(done)
		return
	}
	seq, start := a.state.Reads.Stats.Next(), a.state.LedgerStamp()
	scheduleFeatureRead(a, featureRead[view.StatsResult]{
		order:  &a.state.Reads.Stats,
		seq:    seq,
		wanted: func() bool { return f.key() == ui.Untrack(a.statsFor).key() },
		start:  func(b *backend) readStep[view.StatsResult] { return a.startStatsRead(b, *req) },
		failed: func(err error) { a.state.StatsReadFailed(seq, start, *req, err) },
		apply:  func(res view.StatsResult) screen.ReadOutcome { return a.state.ApplyStatsRead(seq, *req, res) },
		again:  func() { a.reloadStatsDone(done) },
		done:   done,
	})
}

func (a *app) retryStats() {
	if a.stats.retries.busy.Peek() {
		return
	}
	a.reloadStatsDone(a.stats.retries.begin())
}
