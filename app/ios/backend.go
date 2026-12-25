package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
)

const (
	pushDelay      = 3 * time.Second
	syncReadRounds = 4
)

type backend struct {
	env    string
	dbPath string
	store  *ledger.Store
	coord  *ksync.Coordinator
	creds  ksync.CredStore
	rates  *rates.Client
	upload *uploadGuard
}

type uploadGuard struct {
	mu          sync.Mutex
	cause       error
	unconfirmed atomic.Bool
	stateLosses atomic.Uint64
	pulledAfter atomic.Uint64
}

var (
	errPullFirst            = fmt.Errorf("%w：要先拉取雲端才能上傳", ksync.ErrStateUnknown)
	errUploadAlreadyBlocked = errors.New("前一次上傳的結果還沒確認")
)

func (g *uploadGuard) requirePull() { g.stateLosses.Add(1) }

func (g *uploadGuard) pullRequired() bool { return g.stateLosses.Load() != g.pulledAfter.Load() }

func (g *uploadGuard) blocked() bool { return g.unconfirmed.Load() || g.pullRequired() }

func (g *uploadGuard) noteStateLoss(err error) {
	if errors.Is(err, ksync.ErrStateUnknown) {
		g.requirePull()
	}
}

func isServerError(err error) bool {
	var status ksync.HTTPStatusError
	return errors.As(err, &status) && status.Status >= http.StatusInternalServerError
}

func isUnconfirmed(err error) bool { return isNetwork(err) || isServerError(err) }

func (g *uploadGuard) send(needed, upload func() (bool, error)) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if ok, err := needed(); err != nil || !ok {
		g.noteStateLoss(err)
		return false, err
	}
	if g.cause != nil {
		return false, fmt.Errorf("%w：%w", errUploadAlreadyBlocked, g.cause)
	}
	if g.pullRequired() {
		return false, errPullFirst
	}
	uploaded, err := upload()
	g.noteStateLoss(err)
	if err != nil && (uploaded || isUnconfirmed(err)) {
		g.block(err)
	}
	return uploaded, err
}

func (g *uploadGuard) block(cause error) {
	g.cause = cause
	g.unconfirmed.Store(true)
}

func (g *uploadGuard) confirmAndUnblock(check func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.unblockAfter(check)
}

func (g *uploadGuard) forceUpload(upload func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	err := g.unblockAfter(upload)
	if isUnconfirmed(err) {
		g.block(err)
	}
	return err
}

func (g *uploadGuard) unblockAfter(check func() error) error {
	losses := g.stateLosses.Load()
	if err := check(); err != nil {
		g.noteStateLoss(err)
		return err
	}
	g.cause = nil
	g.unconfirmed.Store(false)
	g.pulledAfter.Store(losses)
	return nil
}

type uploadError struct {
	uploaded bool
	reported bool
	err      error
}

func (e *uploadError) Error() string { return e.err.Error() }
func (e *uploadError) Unwrap() error { return e.err }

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
	return &backend{env: cfg.env, dbPath: dbPath, store: store, coord: coord, creds: cfg.creds, rates: cfg.rates, upload: &uploadGuard{}}, nil
}

type syncProbe struct {
	pairing screen.SyncPairing
	keyID   string
	state   ksync.SyncState
	err     error
}

func (b *backend) probeSync() syncProbe {
	p := b.readProbe()
	b.upload.noteStateLoss(p.paused())
	return p
}

func (b *backend) readProbe() syncProbe {
	c, err := b.creds.Load(b.env)
	p := syncProbe{keyID: c.KeyID}
	switch {
	case err == nil:
		p.pairing = screen.PairingConfirmed
	case !errors.Is(err, ksync.ErrNotPaired):
		p.pairing = screen.PairingUnknown
		p.err = fmt.Errorf("%w：%w", ksync.ErrStateUnknown, err)
		return p
	}
	p.state, p.err = b.coord.State()
	return p
}

func (p syncProbe) paused() error {
	if p.pairing == screen.PairingNone {
		return nil
	}
	return p.err
}

func (p syncProbe) changedFrom(before syncProbe) bool {
	return p.pairing != before.pairing || p.keyID != before.keyID || (p.err == nil) != (before.err == nil) ||
		!reflect.DeepEqual(p.state, before.state)
}

func (p syncProbe) apply(st *screen.App, version int64, stampErr error) {
	paired := p.pairing == screen.PairingConfirmed
	switch {
	case p.pairing == screen.PairingUnknown:
		st.SetSyncPairingUnknown()
	case p.err != nil:
		st.SetSyncStateUnknown(paired, p.keyID)
	case stampErr != nil:
		st.SetSyncPendingUnknown(paired, p.state)
		st.SetSyncKey(p.keyID)
	default:
		st.SetSyncState(paired, p.state, version)
		st.SetSyncKey(p.keyID)
	}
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

func (b *backend) syncChangedSince(before syncProbe) bool {
	return b.probeSync().changedFrom(before)
}

type syncStep struct {
	online      bool
	now         time.Time
	skipCleanup func() bool
	before      syncProbe
}

func (s syncStep) isBackground() bool {
	return s.skipCleanup != nil && s.skipCleanup()
}

func (s syncStep) pushOptions() ksync.PushOptions {
	return ksync.PushOptions{SkipCleanupFunc: s.skipCleanup}
}

func (b *backend) pullStep(ctx context.Context, step syncStep, hasRecurring bool) (syncDelta, bool, error) {
	var d syncDelta
	if err := step.before.paused(); err != nil {
		return d, false, err
	}
	if step.before.pairing == screen.PairingConfirmed {
		if !step.online {
			return d, false, nil
		}
		var res ksync.PullResult
		err := b.upload.confirmAndUnblock(func() (err error) {
			res, err = b.coord.Pull(ctx)
			return err
		})
		if res.Updated {
			d.ledgerChanged = true
		}
		if err != nil {
			d.syncChanged = b.syncChangedSince(step.before)
			return d, false, err
		}
		if err := b.stateLostSincePull(); err != nil {
			d.syncChanged = true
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

func (b *backend) stateLostSincePull() error {
	if err := b.probeSync().paused(); err != nil {
		return err
	}
	if b.upload.pullRequired() {
		return errPullFirst
	}
	return nil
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
	if step.before.pairing != screen.PairingConfirmed {
		d.syncChanged = d.syncChanged || b.syncChangedSince(step.before)
		return d, nil
	}
	uploaded, err := b.push(ctx, step.pushOptions())
	if err == nil && !uploaded && step.online && !step.isBackground() {
		b.coord.CleanupIfDue(ctx)
	}
	d.syncChanged = d.syncChanged || b.syncChangedSince(step.before)
	if err != nil {
		return d, &uploadError{uploaded: uploaded, err: err}
	}
	return d, nil
}

func (b *backend) push(ctx context.Context, opts ksync.PushOptions) (bool, error) {
	return b.upload.send(func() (bool, error) {
		p := b.readProbe()
		if err := p.paused(); err != nil || p.pairing == screen.PairingNone {
			return false, err
		}
		return b.unsynced(ctx)
	}, func() (bool, error) {
		res, err := b.coord.PushWithOptions(ctx, opts)
		return res.Uploaded, err
	})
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
	seqs                         screen.OverviewSeqs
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
	result view.OverviewResult
	found  screen.SearchResults
	sync   syncReading
	err    error
}

type overviewReadStep struct {
	st *screen.App
	b  *backend
	f  readFor
	op readStep[view.OverviewResult]
}

func (s *overviewReadStep) Step(ctx context.Context) (reading, bool, error) {
	r, retry := s.b.read(ctx, s.st, s.f, s.op)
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

func (b *backend) read(ctx context.Context, st *screen.App, f readFor, op readStep[view.OverviewResult]) (reading, bool) {
	res, retry, err := op.Step(ctx)
	if retry {
		return reading{readFor: f, err: err}, true
	}
	if err != nil {
		return reading{readFor: f, err: err}, false
	}
	r := reading{readFor: f, result: res, sync: b.beginSyncRead(st)}
	r.sync.stamp = res.Stamp
	if res.Search != nil && res.SearchErr == nil {
		r.found = screen.BuildSearch(f.query, res.Search.Rows, res.Search.Settings)
	}
	return r, false
}

func (r reading) apply(a *app) {
	st := &a.state
	req := r.request()
	if r.err != nil {
		if st.OverviewReadFailed(r.seqs, req, r.err) == screen.ReadAgain {
			a.reloadRequired()
		}
		return
	}
	switch st.ApplyOverviewRead(screen.OverviewRead{Seqs: r.seqs, Request: req, Result: r.result, Found: r.found}) {
	case screen.ReadAgain:
		a.reloadRequired()
		return
	case screen.ReadIgnored:
		return
	}
	a.applySync(r.sync)
}

type syncReading struct {
	seq      uint64
	sync     syncProbe
	stamp    view.ReadStamp
	stampErr error
}

func (b *backend) beginSyncRead(st *screen.App) syncReading {
	seq := st.BeginSyncRead()
	return syncReading{seq: seq, sync: b.probeSync()}
}

func (b *backend) readSync(ctx context.Context, st *screen.App) syncReading {
	r := syncReading{seq: st.BeginSyncRead()}
	for range syncReadRounds {
		before, _ := b.store.Stamp(ctx)
		r.sync = b.probeSync()
		after, err := b.store.Stamp(ctx)
		r.stamp, r.stampErr = before, err
		if before == after {
			return r
		}
	}
	r.stampErr = fmt.Errorf("讀取同步狀態時帳本一直在變：%w", view.ErrVersionConflict)
	return r
}

func (r syncReading) apply(st *screen.App) (accepted bool) {
	version, ok := st.AcceptSyncRead(r.seq, r.stamp)
	if !ok {
		return false
	}
	if r.stampErr != nil {
		log.Print(r.stampErr)
	}
	r.sync.apply(st, version, r.stampErr)
	return true
}
