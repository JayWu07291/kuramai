package main

import (
	"context"
	"errors"
	"log"
	"net/url"
	"time"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type app struct {
	win   *mygo.Window
	state screen.App
	about about
	auth  *auth.Client
	sync  *syncer.Sync
	queue *syncer.Queue
	early []string

	dataDir string

	sheet            entrySheet
	itemDone         bool
	newName          string
	choosingCurrency bool
	currencyWheel    ui.ScrollState
	wheelIndex       int
	ratesAsked       map[rules.RateDay]bool

	formAccount       string
	askingCountDelete bool
	countsAsked       map[syncer.CashCountTrial]bool

	manageTab      manageTab
	formArchived   bool
	formArchivable bool
}

func (a *app) saveAccount() {
	a.sendForm(a.state.AccountSave())
}

func (a *app) archiveAccount(archived bool) {
	a.sendForm(a.state.AccountArchive(archived))
}

func (a *app) saveOpening() {
	a.sendForm(a.state.OpeningSave(time.Now()))
}

func (a *app) saveCashCount() {
	a.sendForm(a.state.CashCountSave(time.Now()))
}

func (a *app) deleteCashCount() {
	a.sendForm(a.state.CashCountDelete())
}

func (a *app) tryCashCount(trial syncer.CashCountTrial) {
	if a.win == nil || a.auth == nil || a.countsAsked[trial] {
		return
	}
	if a.countsAsked == nil {
		a.countsAsked = map[syncer.CashCountTrial]bool{}
	}
	a.countsAsked[trial] = true
	var r syncer.CashCountResult
	a.background(func(ctx context.Context) (err error) {
		r, err = a.sync.TryCashCount(ctx, trial)
		return err
	}, func(err error) {
		delete(a.countsAsked, trial)
		a.state.CashCountTried(trial, r, err)
	})
}

func (a *app) readCategories() {
	a.readMerchantTagUses()
	a.state.CategoriesCached(a.sync.CachedSettings())
	if a.win == nil {
		return
	}
	a.state.CategoriesLoading()
	var s rules.Settings
	a.background(func(ctx context.Context) (err error) {
		s, err = a.sync.ReadSettings(ctx)
		return err
	}, func(err error) { a.state.CategoriesRead(s, err) })
}

func (a *app) rereadCategories() {
	a.sync.ExpireCache()
	a.readCategories()
}

func (a *app) saveCategory() {
	a.sendForm(a.state.CategorySave())
}

func (a *app) archiveCategory(archived bool) {
	a.sendForm(a.state.CategoryArchive(archived))
}

func (a *app) archiveSubcategory(archived bool) {
	a.sendForm(a.state.SubcategoryArchive(archived))
}

func (a *app) saveTag() {
	a.sendForm(a.state.TagSave())
}

func (a *app) saveMerchant() {
	a.sendForm(a.state.MerchantSave())
}

func (a *app) background(work func(ctx context.Context) error, done func(err error)) {
	if a.win == nil || a.auth == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := work(ctx)
		a.win.Update(func() { done(err) })
	}()
}

func (a *app) sendChange(sub syncer.Submission, done func(id string, err error)) {
	a.commit(sub, func(_ int, err error) { done(sub.ID, err) })
}

func (a *app) commit(sub syncer.Submission, done func(version int, err error)) {
	if a.win == nil {
		return
	}
	go func() {
		version, err := a.sync.Send(context.Background(), sub)
		a.win.Update(func() { done(version, err) })
	}()
}

func (a *app) login() {
	a.state.AuthStarted()
	a.background(a.auth.Login, a.state.BrowserOpened)
}

func (a *app) openURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	switch u.Host {
	case "oauth":
		if a.state.Phase == screen.PhaseReady {
			return
		}
		a.state.AuthStarted()
		a.background(func(ctx context.Context) error { return a.auth.HandleCallback(ctx, raw) }, func(err error) {
			a.state.LoginFinished(err)
			a.connected()
		})
	case "new":
		a.sheet, a.choosingCurrency = sheetNone, false
		a.state.OpenShortcut(raw, a.sync.Today())
	}
}

func (a *app) readHome() {
	month := a.state.Month
	a.state.HomeCached(a.sync.CachedMonth(month))
	if a.win == nil {
		return
	}
	a.state.HomeLoading()
	var m syncer.Month
	a.background(func(ctx context.Context) (err error) {
		m, err = a.sync.ReadMonth(ctx, month)
		return err
	}, func(err error) { a.state.HomeRead(month, m, err) })
}

func (a *app) readAccounts() {
	a.state.AccountsCached(a.sync.CachedAccounts())
	if a.win == nil {
		return
	}
	a.state.AccountsLoading()
	var acc syncer.Accounts
	a.background(func(ctx context.Context) (err error) {
		acc, err = a.sync.ReadAccounts(ctx)
		return err
	}, func(err error) { a.state.AccountsRead(acc, err) })
}

func (a *app) readEntry() {
	if !a.state.EntrySettings.Loaded {
		a.readSubcategoryUses()
		a.readMerchantTagUses()
		if a.state.Accounts.NeedsRead() {
			a.readAccounts()
		}
	}
	a.readEntrySettings()
}

func (a *app) readSubcategoryUses() {
	a.state.EntrySubcategoryUsesCached(a.sync.CachedSubcategoryUses())
	var u rules.Uses
	a.background(func(ctx context.Context) (err error) {
		u, err = a.sync.ReadSubcategoryUses(ctx)
		return err
	}, func(err error) { a.state.EntrySubcategoryUsesRead(u, err) })
}

func (a *app) readMerchantTagUses() {
	a.state.MerchantTagUsesCached(a.sync.CachedMerchantTagUses())
	var u rules.MerchantTagUses
	a.background(func(ctx context.Context) (err error) {
		u, err = a.sync.ReadMerchantTagUses(ctx)
		return err
	}, func(err error) { a.state.MerchantTagUsesRead(u, err) })
}

func (a *app) readItems(subcategoryID string) {
	u, ok := a.sync.CachedItemUsage(subcategoryID)
	a.state.EntryItemsCached(subcategoryID, u, ok)
	if a.win == nil {
		return
	}
	a.state.EntryItemsLoading()
	a.background(func(ctx context.Context) (err error) {
		u, err = a.sync.ReadItemUsage(ctx, subcategoryID)
		return err
	}, func(err error) { a.state.EntryItemsRead(subcategoryID, u, err) })
}

func (a *app) readRate(currency, date string) {
	key := rules.RateDay{Currency: currency, Date: date}
	if a.win == nil || a.auth == nil || a.ratesAsked[key] {
		return
	}
	if a.ratesAsked == nil {
		a.ratesAsked = map[rules.RateDay]bool{}
	}
	a.ratesAsked[key] = true
	var rate rules.Rate
	a.background(func(ctx context.Context) (err error) {
		rate, err = a.sync.MarketRate(ctx, currency, date)
		return err
	}, func(err error) {
		delete(a.ratesAsked, key)
		a.state.EntryRateRead(currency, date, rate, err)
	})
}

func (a *app) saveSubcategory() {
	a.sendForm(a.state.SubcategorySave())
}

func (a *app) addMerchant() {
	a.sendForm(a.state.EntryNewMerchant(a.newName))
}

func (a *app) addTag() {
	a.sendForm(a.state.EntryNewTag(a.newName))
}

func (a *app) readEntrySettings() {
	a.state.EntrySettingsCached(a.sync.CachedSettings())
	if a.win == nil {
		return
	}
	a.state.EntrySettingsLoading()
	var s rules.Settings
	a.background(func(ctx context.Context) (err error) {
		s, err = a.sync.ReadSettings(ctx)
		return err
	}, func(err error) { a.state.EntrySettingsRead(s, err) })
}

func (a *app) saveEntry() {
	if _, ok := a.state.EntrySave(time.Now(), a.savePreferences); ok {
		a.sendQueue()
	}
}

func (a *app) deleteEntry() {
	if _, ok := a.state.EntryDelete(); ok {
		a.sendQueue()
	}
}

func (a *app) sendQueue() {
	if a.win == nil || a.queue == nil || a.state.Phase != screen.PhaseReady || !a.state.Online() {
		return
	}
	a.state.SendQueued()
	go func() {
		err := a.sync.SendQueue(context.Background(), a.queue, func(sub syncer.Submission, version int, err error) {
			a.win.Update(func() { a.entrySent(sub, version, err) })
		})
		if err != nil {
			log.Print(err)
		}
	}()
}

func (a *app) sendAgain(o *screen.Outgoing) {
	a.state.SendAgain(o)
	a.sendQueue()
}

func (a *app) keepMine() {
	if _, ok := a.state.KeepMine(); ok {
		a.sendQueue()
	}
}

func (a *app) connected() {
	if a.state.Phase != screen.PhaseReady {
		return
	}
	a.sendQueue()
	var filled int
	a.background(func(ctx context.Context) (err error) {
		filled, err = a.sync.FillEstimates(ctx)
		return err
	}, func(error) {
		if filled > 0 {
			a.sync.ExpireCache()
			a.state.Reopen(a.sync.Today())
		}
	})
}

func (a *app) entrySent(sub syncer.Submission, version int, err error) {
	p, ok := a.state.EntrySent(sub.ID, version, err)
	if !ok {
		return
	}
	m, cached := a.sync.CachedMonth(a.state.Month)
	a.state.SentMonthCached(p, m, cached)
}

func (a *app) dropFailed(o *screen.Outgoing) {
	a.state.DropFailed(o)
	if o.Unconfirmed {
		a.rereadHome()
	}
}

func (a *app) savePreferences(p screen.Preferences) error { return p.Save(a.dataDir) }

func (a *app) rereadHome() {
	a.sync.ExpireCache()
	a.readHome()
}

func (a *app) rereadAccounts() {
	a.sync.ExpireCache()
	a.readAccounts()
}

func (a *app) reopen() {
	a.sync.ExpireCache()
	a.win.Update(func() { a.state.Reopen(a.sync.Today()) })
}

func (a *app) logout() {
	a.state.AuthStarted()
	a.background(a.endLogin, a.state.LogoutFinished)
}

func (a *app) endLogin(ctx context.Context) error {
	if err := a.auth.Logout(ctx); err != nil {
		return err
	}
	return a.sync.ClearCache()
}

func (a *app) toggleBalance() {
	a.state.ToggleBalance(a.savePreferences)
}

type mygoSecrets struct{}

func (mygoSecrets) Get(key string) ([]byte, error) {
	b, err := mygo.Secrets.Get(key)
	return b, secretErr(err)
}

func (mygoSecrets) Set(key string, v []byte) error { return mygo.Secrets.Set(key, v) }

func (mygoSecrets) Delete(key string) error { return secretErr(mygo.Secrets.Delete(key)) }

func secretErr(err error) error {
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return auth.ErrNoSecret
	}
	return err
}

func (a *app) sendForm(sub syncer.Submission, ok bool) {
	if ok {
		a.sendChange(sub, a.state.ChangeSent)
	}
}
