package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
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

type statsReading struct {
	statsFor
	version        int64
	data, prevData view.StatsData
	rows           []view.TransactionView
	budgetStatus   view.BudgetStatus
	budgetSpent    view.StatsData
	thisBudget     view.BudgetStatus
	first          string
	err, drillErr  error
	budgetErr      error
	thisErr        error
}

func failedStatsReading(f statsFor, err error) statsReading {
	return statsReading{statsFor: f, err: err, drillErr: err, budgetErr: err, thisErr: err}
}

func (b *backend) readStats(ctx context.Context, f statsFor, set rules.Settings, setErr error) statsReading {
	r := statsReading{statsFor: f}
	if !f.active {
		return r
	}
	var errs [2]error
	r.data, r.err = b.store.Stats(ctx, f.query)
	if f.prev != nil {
		r.prevData, errs[0] = b.store.Stats(ctx, *f.prev)
		r.err = errors.Join(r.err, errs[0])
	}
	r.first, errs[1] = b.store.FirstTransactionDate(ctx)
	r.err = errors.Join(r.err, errs[1])
	if f.drill != nil {
		r.rows, r.drillErr = b.store.StatsDrillDown(ctx, *f.drill)
	}
	this := screen.MonthOf(f.today)
	if setErr != nil {
		r.thisErr = setErr
		if f.budget != "" {
			r.budgetErr = setErr
		}
		return r
	}
	r.thisBudget, r.thisErr = b.store.BudgetStatus(ctx, this, f.today, set)
	if f.budget != "" {
		var spentErr error
		r.budgetStatus, r.budgetErr = b.store.BudgetStatus(ctx, f.budget, f.today, set)
		r.budgetSpent, spentErr = b.store.Stats(ctx, view.StatsQuery{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: f.budget})
		r.budgetErr = errors.Join(r.budgetErr, spentErr)
	}
	return r
}

func (r statsReading) apply(st *screen.App) {
	if !r.active {
		return
	}
	if r.err == nil || r.version != 0 {
		st.StatsLedgerVersion(r.version)
	}
	if r.err != nil {
		st.StatsFailed(r.query, readError(r.err))
	} else {
		st.SetFirstTransactionDate(r.first)
		st.SetStats(r.query, r.data)
		if r.prev != nil {
			st.SetStats(*r.prev, r.prevData)
		}
	}
	if r.drill != nil {
		if r.drillErr != nil {
			st.StatsDrillFailed(*r.drill, readError(r.drillErr))
		} else {
			st.SetStatsDrillDown(*r.drill, r.rows)
		}
	}
	if r.thisErr != nil {
		st.ThisMonthBudgetFailed(readError(r.thisErr))
	} else {
		st.SetThisMonthBudget(r.thisBudget)
	}
	if r.budget != "" {
		if r.budgetErr != nil {
			st.BudgetPageFailed(r.budget, readError(r.budgetErr))
		} else {
			st.SetBudgetPage(r.budget, r.budgetStatus, r.budgetSpent)
		}
	}
}

func (a *app) reloadStats() {
	a.reloadStatsAttempt(0, nil)
}

func (a *app) reloadStatsAttempt(attempt int, done func()) {
	f := ui.Untrack(a.statsFor)
	var r statsReading
	a.ioDBDone(func(ctx context.Context, b *backend) {
		var err error
		var ver int64
		r, ver, err = readConsistent(ctx, b.store, func() (statsReading, error) {
			if !f.active {
				return statsReading{statsFor: f}, nil
			}
			set, setErr := b.store.Settings(ctx)
			return b.readStats(ctx, f, set, setErr), nil
		})
		r.version = ver
		if err != nil {
			r = failedStatsReading(f, err)
		}
	}, func() {
		if errors.Is(r.err, view.ErrVersionConflict) {
			if f.key() != ui.Untrack(a.statsFor).key() {
				callDone(done)
				return
			}
			if shouldRetryConflict(r.err, attempt) {
				a.reloadStatsAttempt(attempt+1, done)
				return
			}
		}
		r.apply(&a.state)
		callDone(done)
	}, done)
}

func (a *app) retryStats() {
	if a.stats.busy.Peek() {
		return
	}
	a.stats.busy.Set(true)
	a.reloadStatsAttempt(0, func() { a.stats.busy.Set(false) })
}
