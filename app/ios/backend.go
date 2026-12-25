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

type featureReadHooks struct {
	stats   func(view.StatsRequest, readStep[view.StatsResult]) readStep[view.StatsResult]
	search  func(view.SearchRequest, readStep[view.SearchResult]) readStep[view.SearchResult]
	account func(view.AccountRequest, readStep[view.AccountResult]) readStep[view.AccountResult]
}

type backend struct {
	env          string
	dbPath       string
	store        *ledger.Store
	coord        *ksync.Coordinator
	creds        ksync.CredStore
	rates        *rates.Client
	featureHooks featureReadHooks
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
	if err := cfg.platform.ExcludeFromBackup(cfg.dir); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return nil, fmt.Errorf("帳本資料夾排除 iCloud 備份：%w", err)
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
	coord := ksync.NewCoordinator(ksync.CoordinatorConfig{
		Env: cfg.env, Store: store, Creds: cfg.creds, StateFile: stateFile,
		MaxUserVersion: ledger.CurrentUserVersion, Now: cfg.now,
	})
	return &backend{env: cfg.env, dbPath: dbPath, store: store, coord: coord, creds: cfg.creds, rates: cfg.rates}, nil
}

func (b *backend) paired() bool {
	_, ok := b.syncKey()
	return ok
}

func (b *backend) syncKey() (string, bool) {
	c, err := b.creds.Load(b.env)
	return c.KeyID, err == nil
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

type syncStep struct {
	online      bool
	now         time.Time
	skipCleanup func() bool
	before      syncSnap
}

func (s syncStep) isBackground() bool {
	return s.skipCleanup != nil && s.skipCleanup()
}

func (s syncStep) pushOptions() ksync.PushOptions {
	return ksync.PushOptions{SkipCleanupFunc: s.skipCleanup}
}

func (b *backend) pullStep(ctx context.Context, step syncStep, hasRecurring bool) (syncDelta, bool, error) {
	var d syncDelta
	if step.before.paired {
		if !step.online {
			return d, false, nil
		}
		res, err := b.coord.Pull(ctx)
		if res.Updated {
			d.ledgerChanged = true
		}
		if err != nil {
			d.syncChanged = b.syncChangedSince(step.before)
			return d, false, err
		}
	}
	if hasRecurring || d.ledgerChanged {
		d.syncChanged = b.syncChangedSince(step.before)
		return d, true, nil
	}
	d, err := b.finishSyncStep(ctx, step, d)
	return d, false, err
}

func (b *backend) finishSyncStep(ctx context.Context, step syncStep, d syncDelta) (syncDelta, error) {
	if step.online {
		n, err := ledger.FillPendingRates(ctx, b.store, b.rates, step.now)
		if n > 0 {
			d.ledgerChanged = true
		}
		if err != nil {
			d.syncChanged = d.syncChanged || b.syncChangedSince(step.before)
			return d, err
		}
	}
	var err error
	if b.paired() {
		var uploaded bool
		uploaded, err = b.push(ctx, step.pushOptions())
		if err == nil && !uploaded && step.online && !step.isBackground() {
			b.coord.CleanupIfDue(ctx)
		}
	}
	d.syncChanged = d.syncChanged || b.syncChangedSince(step.before)
	return d, err
}

func (b *backend) push(ctx context.Context, opts ksync.PushOptions) (bool, error) {
	if !b.paired() {
		return false, nil
	}
	dirty, err := b.unsynced(ctx)
	if err != nil || !dirty {
		return false, err
	}
	res, err := b.coord.PushWithOptions(ctx, opts)
	return res.Uploaded, err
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
				dst.SetMarket(d.Currency, d.Date, rate)
				hit = true
				continue
			}
		}
		uncached = append(uncached, d)
	}
	return uncached, hit
}

type readFor struct {
	month, today, query, account string
	stats                        statsFor
}

func (f readFor) request() view.OverviewRequest {
	req := view.OverviewRequest{
		Month:     f.month,
		Today:     f.today,
		AccountID: f.account,
		Stats:     f.stats.request(),
	}
	if f.query != "" {
		req.Search = &view.SearchRequest{Query: f.query, Limit: ledger.NoLimit}
	}
	return req
}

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
	keyID     string
	sync      ksync.SyncState
	version   int64
	stats     statsReading
	err       error
}

const readConsistencyAttempts = 3

func readError(err error) error {
	if errors.Is(err, view.ErrVersionConflict) {
		return errors.New("帳本正在更新，請稍後重試")
	}
	return err
}

type ledgerReader interface {
	view.LedgerReader
	FirstTransactionDate(ctx context.Context) (string, error)
}

func readConsistent[T any](ctx context.Context, reader ledgerReader, read func() (T, error)) (T, int64, error) {
	var zero T
	for range readConsistencyAttempts {
		vBefore, err := reader.LedgerVersion(ctx)
		if err != nil {
			return zero, 0, err
		}
		val, err := read()
		if err != nil {
			return val, 0, err
		}
		vAfter, err := reader.LedgerVersion(ctx)
		if err != nil {
			return zero, 0, err
		}
		if vBefore == vAfter {
			return val, vAfter, nil
		}
	}
	return zero, 0, view.ErrVersionConflict
}

func (b *backend) syncMeta() (ksync.SyncState, string, bool, error) {
	st, err := b.coord.State()
	keyID, paired := b.syncKey()
	return st, keyID, paired, err
}

func (b *backend) read(ctx context.Context, f readFor, op readStep[view.OverviewResult]) (reading, bool) {
	res, retry, err := op.Step(ctx)
	if retry {
		return reading{readFor: f, err: err}, true
	}
	if err != nil {
		return reading{readFor: f, err: err}, false
	}
	syncState, keyID, paired, syncErr := b.syncMeta()
	if syncErr != nil {
		return reading{readFor: f, err: syncErr}, false
	}
	r := reading{
		readFor:   f,
		settings:  res.Settings,
		subUses:   res.SubcategoryUses,
		mtUses:    res.MerchantTagUses,
		home:      res.Home,
		accounts:  res.Accounts,
		detail:    res.Account,
		detailErr: res.AccountErr,
		streak:    res.Streak,
		budget:    res.Budget,
		findErr:   res.SearchErr,
		paired:    paired,
		keyID:     keyID,
		sync:      syncState,
		version:   res.Stamp.Version,
		stats:     statsReadingFromResult(f.stats, res.Stats),
	}
	if res.Search != nil && res.SearchErr == nil {
		r.found = screen.BuildSearch(f.query, res.Search.Rows, res.Search.Settings)
	}
	return r, false
}

func readLedger(ctx context.Context, reader ledgerReader, f readFor, syncMeta func() (ksync.SyncState, string, bool, error)) reading {
	r, ver, err := readConsistent(ctx, reader, func() (reading, error) {
		r := reading{readFor: f}
		var errs [8]error
		r.settings, errs[0] = reader.Settings(ctx)
		r.subUses, errs[1] = reader.SubcategoryUses(ctx)
		r.mtUses, errs[2] = reader.MerchantTagUses(ctx)
		r.home, errs[3] = reader.HomeMonth(ctx, f.month)
		r.accounts, errs[4] = reader.Accounts(ctx)
		r.streak, errs[5] = reader.Streak(ctx, f.today)
		if errs[0] == nil {
			r.budget, errs[6] = reader.BudgetStatus(ctx, f.month, f.today, r.settings)
		}
		if f.query != "" {
			var rows []view.TransactionView
			if rows, r.findErr = reader.Search(ctx, f.query, ledger.NoLimit); r.findErr == nil {
				r.found = screen.BuildSearch(f.query, rows, r.settings)
			}
		}
		if f.account != "" {
			if d, derr := reader.AccountDetail(ctx, f.account); derr != nil {
				r.detailErr = derr
			} else {
				r.detail = &d
			}
		}
		r.sync, r.keyID, r.paired, errs[7] = syncMeta()
		r.stats = readStatsFrom(ctx, reader, f.stats, r.settings, errs[0])
		return r, errors.Join(errs[:]...)
	})
	r.readFor = f
	r.version = ver
	r.err = err
	return r
}

func (r reading) apply(st *screen.App) {
	if r.err != nil {
		err := readError(r.err)
		if r.month == st.HomeState.Month.Peek() {
			st.SetHomeError(err.Error())
		}
		st.AccountsFailed(err)
		if r.account != "" && r.account == ui.Untrack(st.AccountPageID) {
			st.AccountDetailFailed(r.account, err)
		}
		if r.readFor.stats.active && errors.Is(r.err, view.ErrVersionConflict) {
			failedStatsReading(r.readFor.stats, err).apply(st)
		}
		return
	}
	st.SetSettings(r.settings, r.subUses, r.mtUses)
	st.RefreshSettingsDomains()
	if !st.SetHomeMonth(r.home) {
		st.RefreshHome()
	}
	st.SetAccounts(r.accounts)
	if r.account != "" && r.account == ui.Untrack(st.AccountPageID) {
		if r.detail != nil {
			st.SetAccountDetail(*r.detail)
		}
		st.AccountDetailFailed(r.account, readError(r.detailErr))
	}
	today := ui.Untrack(st.Today)
	if r.today == today {
		st.SetStreak(r.streak)
	}
	if r.month == st.HomeState.Month.Peek() && r.today == today {
		st.SetBudget(r.budget)
	}
	switch {
	case r.findErr != nil:
		st.SearchFailed(r.query, readError(r.findErr))
	case r.query != "":
		st.ShowSearch(r.found)
	}
	st.SetSyncState(r.paired, r.sync, r.version)
	st.SetSyncKey(r.keyID)
	r.stats.version = r.version
	r.stats.apply(st)
}

type syncReading struct {
	paired  bool
	keyID   string
	sync    ksync.SyncState
	version int64
	err     error
}

func (b *backend) readSync(ctx context.Context) syncReading {
	st, err1 := b.coord.State()
	v, err2 := b.store.LedgerVersion(ctx)
	key, paired := b.syncKey()
	return syncReading{paired: paired, keyID: key, sync: st, version: v, err: errors.Join(err1, err2)}
}

func (r syncReading) apply(st *screen.App) {
	if r.err != nil {
		return
	}
	st.SetSyncState(r.paired, r.sync, r.version)
	st.SetSyncKey(r.keyID)
}

type monthReading struct {
	month    string
	today    string
	settings rules.Settings
	home     view.HomeMonthData
	budget   view.BudgetStatus
	err      error
}

func (b *backend) readMonth(ctx context.Context, month, today string, op readStep[view.MonthResult]) (monthReading, bool) {
	res, retry, err := op.Step(ctx)
	if retry {
		return monthReading{month: month, today: today, err: err}, true
	}
	if err != nil {
		return monthReading{month: month, today: today, err: err}, false
	}
	return monthReading{
		month:    month,
		today:    today,
		settings: res.Settings,
		home:     res.Home,
		budget:   res.Budget,
	}, false
}

func readMonthFrom(ctx context.Context, reader ledgerReader, month, today string) monthReading {
	r, _, err := readConsistent(ctx, reader, func() (monthReading, error) {
		home, err1 := reader.HomeMonth(ctx, month)
		set, err2 := reader.Settings(ctx)
		var budget view.BudgetStatus
		var err3 error
		if err2 == nil {
			budget, err3 = reader.BudgetStatus(ctx, month, today, set)
		}
		return monthReading{month: month, today: today, settings: set, home: home, budget: budget}, errors.Join(err1, err2, err3)
	})
	r.month, r.today, r.err = month, today, err
	return r
}

func (r monthReading) apply(st *screen.App) {
	if r.month != st.HomeState.Month.Peek() {
		return
	}
	if r.err != nil {
		st.SetHomeError(readError(r.err).Error())
		return
	}
	st.SetSettingsBase(r.settings)
	st.SetHomeMonth(r.home)
	if r.today == ui.Untrack(st.Today) {
		st.SetBudget(r.budget)
	}
}

func (b *backend) startSearchRead(req view.SearchRequest) readStep[view.SearchResult] {
	var op readStep[view.SearchResult] = b.store.StartSearchRead(req)
	if b.featureHooks.search != nil {
		return b.featureHooks.search(req, op)
	}
	return op
}

func (b *backend) startAccountRead(req view.AccountRequest) readStep[view.AccountResult] {
	var op readStep[view.AccountResult] = b.store.StartAccountRead(req)
	if b.featureHooks.account != nil {
		return b.featureHooks.account(req, op)
	}
	return op
}

func applyAccountResult(st *screen.App, account string, res view.AccountResult, err error) {
	if account == "" || account != ui.Untrack(st.AccountPageID) {
		return
	}
	if err != nil {
		st.AccountDetailFailed(account, readError(err))
		return
	}
	if !res.Stamp.IsZero() {
		st.SetSettingsBase(res.Settings)
	}
	st.SetAccountDetail(res.Detail)
}
