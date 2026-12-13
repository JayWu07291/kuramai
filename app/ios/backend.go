package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo/ui"
)

const pushDelay = 3 * time.Second

type backend struct {
	env    string
	dbPath string
	store  *ledger.Store
	coord  *ksync.Coordinator
	creds  ksync.CredStore
	rates  *rates.Client
}

type backendConfig struct {
	env      string
	dir      string
	creds    ksync.CredStore
	rates    *rates.Client
	platform Platform
	now      func() time.Time
	defaults *rules.Settings
}

func openBackend(ctx context.Context, cfg backendConfig) (*backend, error) {
	if cfg.dir == "" {
		return nil, errors.New("這台裝置沒有存放帳本的資料夾")
	}
	if err := os.MkdirAll(cfg.dir, 0o700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(cfg.dir, cfg.env+".db")
	stateFile := filepath.Join(cfg.dir, cfg.env+".sync_state.json")
	if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
		if err := os.Remove(stateFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	defaults := cfg.defaults
	if defaults == nil {
		d := rules.DefaultSettings()
		defaults = &d
	}
	store, err := ledger.Open(ctx, dbPath, ledger.OpenOptions{Defaults: defaults})
	if err != nil {
		return nil, err
	}
	if err := cfg.platform.ExcludeFromBackup(dbPath); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return nil, errors.Join(fmt.Errorf("帳本排除 iCloud 備份：%w", err), store.Close())
	}
	coord := ksync.NewCoordinator(ksync.CoordinatorConfig{
		Env: cfg.env, Store: store, Creds: cfg.creds, StateFile: stateFile,
		MaxUserVersion: ledger.CurrentUserVersion, Now: cfg.now,
	})
	return &backend{env: cfg.env, dbPath: dbPath, store: store, coord: coord, creds: cfg.creds, rates: cfg.rates}, nil
}

func (b *backend) paired() bool {
	_, err := b.creds.Load(b.env)
	return err == nil
}

func (b *backend) unsynced(ctx context.Context) (bool, error) {
	st, err := b.coord.State()
	if err != nil {
		return false, err
	}
	v, err := b.store.LedgerVersion(ctx)
	return v != st.SyncedLedgerVersion, err
}

type syncDelta struct {
	ledgerChanged bool
	syncChanged   bool
}

type syncSnap struct {
	paired bool
	state  ksync.SyncState
}

func (b *backend) captureSync() syncSnap {
	st, _ := b.coord.State()
	return syncSnap{paired: b.paired(), state: st}
}

func (b *backend) syncChangedSince(before syncSnap) bool {
	after, err := b.coord.State()
	return err == nil && (b.paired() != before.paired || !reflect.DeepEqual(before.state, after))
}

func (b *backend) pullStep(ctx context.Context, online bool, now time.Time, hasRecurring bool, before syncSnap) (syncDelta, bool, error) {
	var d syncDelta
	if before.paired {
		if !online {
			return d, false, nil
		}
		res, err := b.coord.Pull(ctx)
		if res.Updated {
			d.ledgerChanged = true
		}
		if err != nil {
			d.syncChanged = b.syncChangedSince(before)
			return d, false, err
		}
	}
	if hasRecurring || d.ledgerChanged {
		d.syncChanged = b.syncChangedSince(before)
		return d, true, nil
	}
	d, err := b.finishSyncStep(ctx, online, now, before, d)
	return d, false, err
}

func (b *backend) finishSyncStep(ctx context.Context, online bool, now time.Time, before syncSnap, d syncDelta) (syncDelta, error) {
	if online {
		n, err := ledger.FillPendingRates(ctx, b.store, b.rates, now)
		if n > 0 {
			d.ledgerChanged = true
		}
		if err != nil {
			d.syncChanged = d.syncChanged || b.syncChangedSince(before)
			return d, err
		}
	}
	var err error
	if b.paired() {
		err = b.push(ctx)
	}
	d.syncChanged = d.syncChanged || b.syncChangedSince(before)
	return d, err
}

func (b *backend) push(ctx context.Context) error {
	if !b.paired() {
		return nil
	}
	dirty, err := b.unsynced(ctx)
	if err != nil || !dirty {
		return err
	}
	_, err = b.coord.Push(ctx)
	return err
}

func splitMissingRates(err error) (optional, required []rules.RateDay, ok bool) {
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		return nil, nil, false
	}
	for _, it := range missing.Items {
		if it.Kind != rules.MissingMarketRate {
			return nil, nil, false
		}
		d := rules.RateDay{Currency: it.ID, Date: it.Date}
		if it.Required {
			required = append(required, d)
			continue
		}
		optional = append(optional, d)
	}
	return optional, required, len(optional) > 0 || len(required) > 0
}

func fillCachedRates(client *rates.Client, days []rules.RateDay, dst *rules.Rates) (uncached []rules.RateDay, hit bool) {
	for _, d := range days {
		if client != nil {
			if rate, ok := client.Cached(d.Currency, d.Date); ok {
				if dst.Market == nil {
					dst.Market = map[string]map[string]rules.Rate{}
				}
				if dst.Market[d.Currency] == nil {
					dst.Market[d.Currency] = map[string]rules.Rate{}
				}
				dst.Market[d.Currency][d.Date] = rate
				hit = true
				continue
			}
		}
		uncached = append(uncached, d)
	}
	return uncached, hit
}

type readFor struct{ month, today, query, account string }

type reading struct {
	readFor
	settings  rules.Settings
	subUses   rules.Uses
	mtUses    rules.MerchantTagUses
	home      view.HomeMonthData
	accounts  view.AccountsData
	detail    *view.AccountDetailData
	detailErr error
	streak    view.StreakInfo
	budget    view.BudgetStatus
	found     screen.SearchResults
	findErr   error
	paired    bool
	sync      ksync.SyncState
	version   int64
	err       error
}

const readConsistencyAttempts = 3

func (b *backend) read(ctx context.Context, f readFor) reading {
	for attempt := 0; ; attempt++ {
		vBefore, errBefore := b.store.LedgerVersion(ctx)
		r := reading{readFor: f}
		var errs [10]error
		errs[0] = errBefore
		r.settings, errs[1] = b.store.Settings(ctx)
		r.subUses, errs[2] = b.store.SubcategoryUses(ctx)
		r.mtUses, errs[3] = b.store.MerchantTagUses(ctx)
		r.home, errs[4] = b.store.HomeMonth(ctx, f.month)
		r.accounts, errs[5] = b.store.Accounts(ctx)
		r.streak, errs[6] = b.store.Streak(ctx, f.today)
		r.budget, errs[7] = b.store.BudgetStatus(ctx, f.month, f.today)
		if f.query != "" {
			var rows []view.TransactionView
			if rows, r.findErr = b.store.Search(ctx, f.query, ledger.NoLimit); r.findErr == nil {
				r.found = screen.BuildSearch(f.query, rows, r.settings)
			}
		}
		if f.account != "" {
			if d, err := b.store.AccountDetail(ctx, f.account); err != nil {
				r.detailErr = err
			} else {
				r.detail = &d
			}
		}
		r.version, errs[8] = b.store.LedgerVersion(ctx)
		r.sync, errs[9] = b.coord.State()
		r.paired = b.paired()
		r.err = errors.Join(errs[:]...)
		if r.err != nil || vBefore == r.version || attempt+1 == readConsistencyAttempts {
			return r
		}
	}
}

func (r reading) apply(st *screen.App) {
	if r.err != nil {
		if r.month == st.Month.Peek() {
			st.SetHomeError(r.err.Error())
		}
		st.AccountsFailed(r.err)
		if r.account != "" && r.account == ui.Untrack(st.AccountPageID) {
			st.AccountDetailFailed(r.account, r.err)
		}
		return
	}
	st.SetSettings(r.settings, r.subUses, r.mtUses)
	st.SetHomeMonth(r.home)
	st.SetAccounts(r.accounts)
	if r.account != "" && r.account == ui.Untrack(st.AccountPageID) {
		if r.detail != nil {
			st.SetAccountDetail(*r.detail)
		}
		st.AccountDetailFailed(r.account, r.detailErr)
	}
	today := ui.Untrack(st.Today)
	if r.today == today {
		st.SetStreak(r.streak)
	}
	if r.month == st.Month.Peek() && r.today == today {
		st.SetBudget(r.budget)
	}
	switch {
	case r.findErr != nil:
		st.SearchFailed(r.query, r.findErr)
	case r.query != "":
		st.ShowSearch(r.found)
	}
	st.SetSyncState(r.paired, r.sync, r.version)
}

type syncReading struct {
	paired  bool
	sync    ksync.SyncState
	version int64
	err     error
}

func (b *backend) readSync(ctx context.Context) syncReading {
	st, err1 := b.coord.State()
	v, err2 := b.store.LedgerVersion(ctx)
	return syncReading{paired: b.paired(), sync: st, version: v, err: errors.Join(err1, err2)}
}

func (r syncReading) apply(st *screen.App) {
	if r.err != nil {
		return
	}
	st.SetSyncState(r.paired, r.sync, r.version)
}

type monthReading struct {
	month  string
	today  string
	home   view.HomeMonthData
	budget view.BudgetStatus
	err    error
}

func (b *backend) readMonth(ctx context.Context, month, today string) monthReading {
	for attempt := 0; ; attempt++ {
		vBefore, err0 := b.store.LedgerVersion(ctx)
		home, err1 := b.store.HomeMonth(ctx, month)
		budget, err2 := b.store.BudgetStatus(ctx, month, today)
		vAfter, err3 := b.store.LedgerVersion(ctx)
		r := monthReading{month: month, today: today, home: home, budget: budget, err: errors.Join(err0, err1, err2, err3)}
		if r.err != nil || vBefore == vAfter || attempt+1 == readConsistencyAttempts {
			return r
		}
	}
}

func (r monthReading) apply(st *screen.App) {
	if r.month != st.Month.Peek() {
		return
	}
	if r.err != nil {
		st.SetHomeError(r.err.Error())
		return
	}
	st.SetHomeMonth(r.home)
	if r.today == ui.Untrack(st.Today) {
		st.SetBudget(r.budget)
	}
}

type accountReading struct {
	account string
	detail  *view.AccountDetailData
	err     error
}

func (b *backend) readAccount(ctx context.Context, account string) accountReading {
	if account == "" {
		return accountReading{}
	}
	d, err := b.store.AccountDetail(ctx, account)
	if err != nil {
		return accountReading{account: account, err: err}
	}
	return accountReading{account: account, detail: &d}
}

func (r accountReading) apply(st *screen.App) {
	if r.account == "" || r.account != ui.Untrack(st.AccountPageID) {
		return
	}
	if r.err != nil {
		st.AccountDetailFailed(r.account, r.err)
		return
	}
	if r.detail != nil {
		st.SetAccountDetail(*r.detail)
	}
}
