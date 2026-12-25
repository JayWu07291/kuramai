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
	monthSeq                     uint64
	accountMark                  uint64
	searchMark                   uint64
	statsMark                    uint64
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
	stamp     view.ReadStamp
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
	stats     *view.StatsResult
	err       error
}

func readError(err error) error {
	if errors.Is(err, view.ErrVersionConflict) {
		return errors.New("帳本正在更新，請稍後重試")
	}
	return err
}

func (b *backend) syncMeta() (ksync.SyncState, string, bool, error) {
	st, err := b.coord.State()
	keyID, paired := b.syncKey()
	return st, keyID, paired, err
}

type overviewReadStep struct {
	b  *backend
	f  readFor
	op readStep[view.OverviewResult]
}

func (s *overviewReadStep) Step(ctx context.Context) (reading, bool, error) {
	r, retry := s.b.read(ctx, s.f, s.op)
	return r, retry, r.err
}

type searchReading struct {
	stamp    view.ReadStamp
	settings rules.Settings
	found    screen.SearchResults
}

type searchReadStep struct {
	query string
	op    readStep[view.SearchResult]
}

func (s *searchReadStep) Step(ctx context.Context) (searchReading, bool, error) {
	res, retry, err := s.op.Step(ctx)
	if retry || err != nil {
		return searchReading{}, retry, err
	}
	return searchReading{
		stamp:    res.Stamp,
		settings: res.Settings,
		found:    screen.BuildSearch(s.query, res.Rows, res.Settings),
	}, false, nil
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
		stamp:     res.Stamp,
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
		stats:     res.Stats,
	}
	if res.Search != nil && res.SearchErr == nil {
		r.found = screen.BuildSearch(f.query, res.Search.Rows, res.Search.Settings)
	}
	return r, false
}

func (a *app) acceptSettingsStamp(stamp view.ReadStamp) bool {
	if !stamp.IsZero() && !a.bg.settingsStamp.IsZero() {
		if cmp, ok := stamp.Compare(a.bg.settingsStamp); ok && cmp < 0 {
			return false
		}
	}
	if !stamp.IsZero() {
		a.bg.settingsStamp = stamp
	}
	return true
}

func (a *app) applySettingsBase(stamp view.ReadStamp, set rules.Settings) {
	if !a.acceptSettingsStamp(stamp) {
		return
	}
	a.state.SetSettingsBase(set)
}

func (a *app) applyFullSettings(stamp view.ReadStamp, set rules.Settings, subUses rules.Uses, mtUses rules.MerchantTagUses) bool {
	if !a.acceptSettingsStamp(stamp) {
		return false
	}
	a.state.SetSettings(set, subUses, mtUses)
	return true
}

func (r reading) apply(a *app) {
	st := &a.state
	monthMatches := r.month == st.HomeState.Month.Peek() && a.bg.month.isCurrent(r.monthSeq)
	accountOpen := r.account != "" && r.account == ui.Untrack(st.AccountPageID)
	searchOpen := r.query != "" && r.query == st.HomeState.SearchQuery.Peek()
	statsOpen := r.readFor.stats.active && r.readFor.stats.key() == ui.Untrack(a.statsFor).key()
	if r.err != nil {
		err := readError(r.err)
		conflict := errors.Is(r.err, view.ErrVersionConflict)
		if monthMatches {
			st.SetHomeError(err.Error())
		}
		st.AccountsFailed(err)
		if accountOpen {
			if conflict {
				if a.accounts.order.claimOverview(r.accountMark) {
					st.AccountDetailFailed(r.account, err)
				}
			} else if a.accounts.order.reloadMark() == r.accountMark {
				st.AccountDetailFailed(r.account, err)
			}
		}
		if searchOpen && conflict && a.home.searchOrder.claimOverview(r.searchMark) {
			st.SearchFailed(r.query, err)
		}
		if statsOpen && conflict && a.stats.order.claimOverview(r.statsMark) {
			a.applyStatsError(r.readFor.stats, r.err)
		}
		return
	}
	if a.applyFullSettings(r.stamp, r.settings, r.subUses, r.mtUses) {
		st.RefreshSettingsDomains()
	}
	if !monthMatches || !st.SetHomeMonth(r.home) {
		st.RefreshHome()
	}
	st.SetAccounts(r.accounts)
	if accountOpen && a.accounts.order.claimOverview(r.accountMark) {
		if r.detail != nil {
			st.SetAccountDetail(*r.detail)
		}
		st.AccountDetailFailed(r.account, readError(r.detailErr))
	}
	today := ui.Untrack(st.Today)
	if r.today == today {
		st.SetStreak(r.streak)
	}
	if monthMatches && r.today == today {
		st.SetBudget(r.budget)
	}
	if searchOpen && a.home.searchOrder.claimOverview(r.searchMark) {
		if r.findErr != nil {
			st.SearchFailed(r.query, readError(r.findErr))
		} else {
			st.ShowSearch(r.found)
		}
	}
	st.SetSyncState(r.paired, r.sync, r.version)
	st.SetSyncKey(r.keyID)
	if r.stats != nil && statsOpen && a.stats.order.claimOverview(r.statsMark) {
		a.applyStatsResult(r.readFor.stats, *r.stats)
	}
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

func (a *app) applyMonthResult(month, today string, res view.MonthResult, err error) {
	st := &a.state
	if month != st.HomeState.Month.Peek() {
		return
	}
	if err != nil {
		st.SetHomeError(readError(err).Error())
		return
	}
	a.applySettingsBase(res.Stamp, res.Settings)
	st.SetHomeMonth(res.Home)
	if today == ui.Untrack(st.Today) {
		st.SetBudget(res.Budget)
	}
}

func (a *app) applyAccountResult(account string, res view.AccountResult, err error) {
	st := &a.state
	if account == "" || account != ui.Untrack(st.AccountPageID) {
		return
	}
	if err != nil {
		st.AccountDetailFailed(account, readError(err))
		return
	}
	if !res.Stamp.IsZero() {
		a.applySettingsBase(res.Stamp, res.Settings)
	}
	st.SetAccountDetail(res.Detail)
}
