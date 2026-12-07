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

	rev              *ui.Signal[int]
	sheet            entrySheet
	sheetSig         *ui.Signal[entrySheet]
	newName          *ui.Signal[string]
	choosingCurrency bool
	currencyOpen     *ui.Signal[bool]
	currencyWheel    *ui.ScrollState
	wheelIndex       *ui.Signal[int]
	ratesAsked       map[rules.RateDay]bool

	formAccount       string
	askingCountDelete *ui.Signal[bool]
	countsAsked       map[syncer.CashCountTrial]bool

	manageTab        *ui.Signal[manageTab]
	formArchived     bool
	formArchivable   bool
	logoutOpen       *ui.Signal[bool]
	deletingEntry    *ui.Signal[bool]
	subcatDialogOpen *ui.Signal[bool]
	itemText         *ui.Signal[string]
}

func (a *app) initSignals() {
	if a.rev != nil {
		return
	}
	a.rev = ui.NewSignal(0)
	a.sheetSig = ui.NewSignal(a.sheet)
	a.newName = ui.NewSignal("")
	a.currencyOpen = ui.NewSignal(a.choosingCurrency)
	a.currencyWheel = ui.NewScrollState()
	a.wheelIndex = ui.NewSignal(0)
	a.askingCountDelete = ui.NewSignal(false)
	a.manageTab = ui.NewSignal(manageKind)
	a.logoutOpen = ui.NewSignal(a.state.LogoutWarning != "")
	item := ""
	delEntry := false
	subOpen := false
	if a.state.Entry != nil {
		item = a.state.Entry.Item
		delEntry = a.state.Entry.AskingDelete
		subOpen = a.state.SubcategoryForm != nil && !a.state.SubcategoryForm.Editing()
	}
	a.itemText = ui.NewSignal(item)
	a.deletingEntry = ui.NewSignal(delEntry)
	a.subcatDialogOpen = ui.NewSignal(subOpen)
}

func (a *app) bump() {
	a.initSignals()
	if a.state.Entry == nil {
		a.sheet = sheetNone
		if a.sheetSig.Peek() != sheetNone {
			a.sheetSig.Set(sheetNone)
		}
		a.choosingCurrency = false
		if a.currencyOpen.Peek() {
			a.currencyOpen.Set(false)
		}
		if a.deletingEntry.Peek() {
			a.deletingEntry.Set(false)
		}
		if a.subcatDialogOpen.Peek() {
			a.subcatDialogOpen.Set(false)
		}
	} else {
		e := a.state.Entry
		if a.itemText.Peek() != e.Item {
			a.itemText.Set(e.Item)
		}
		if a.deletingEntry.Peek() != e.AskingDelete {
			a.deletingEntry.Set(e.AskingDelete)
		}
		subOpen := a.state.SubcategoryForm != nil && !a.state.SubcategoryForm.Editing()
		if a.subcatDialogOpen.Peek() != subOpen {
			a.subcatDialogOpen.Set(subOpen)
		}
	}
	if a.state.CashCount == nil && a.askingCountDelete.Peek() {
		a.askingCountDelete.Set(false)
	}
	wantLogout := a.state.LogoutWarning != ""
	if a.logoutOpen.Peek() != wantLogout {
		a.logoutOpen.Set(wantLogout)
	}
	a.rev.Update(func(v int) int { return v + 1 })
}

func (a *app) saveAccount() {
	a.sendForm(a.state.AccountSave())
	a.bump()
}

func (a *app) archiveAccount(archived bool) {
	a.sendForm(a.state.AccountArchive(archived))
	a.bump()
}

func (a *app) saveOpening() {
	a.sendForm(a.state.OpeningSave(time.Now()))
	a.bump()
}

func (a *app) saveCashCount() {
	a.sendForm(a.state.CashCountSave(time.Now()))
	a.bump()
}

func (a *app) deleteCashCount() {
	a.sendForm(a.state.CashCountDelete())
	a.bump()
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
	a.bump()
}

func (a *app) saveCategory() {
	a.sendForm(a.state.CategorySave())
	a.bump()
}

func (a *app) archiveCategory(archived bool) {
	a.sendForm(a.state.CategoryArchive(archived))
	a.bump()
}

func (a *app) archiveSubcategory(archived bool) {
	a.sendForm(a.state.SubcategoryArchive(archived))
	a.bump()
}

func (a *app) saveTag() {
	a.sendForm(a.state.TagSave())
	a.bump()
}

func (a *app) saveMerchant() {
	a.sendForm(a.state.MerchantSave())
	a.bump()
}

func (a *app) background(work func(ctx context.Context) error, done func(err error)) {
	if a.win == nil || a.auth == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := work(ctx)
		a.win.Update(func() {
			done(err)
			a.bump()
		})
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
		a.win.Update(func() {
			done(version, err)
			a.bump()
		})
	}()
}

func (a *app) login() {
	a.state.AuthStarted()
	a.background(a.auth.Login, a.state.BrowserOpened)
	a.bump()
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
		a.bump()
	case "new":
		a.initSignals()
		a.sheet, a.choosingCurrency = sheetNone, false
		a.sheetSig.Set(sheetNone)
		a.currencyOpen.Set(false)
		a.state.OpenShortcut(raw, a.sync.Today())
		a.bump()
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
	a.bump()
}

func (a *app) addMerchant() {
	a.initSignals()
	a.sendForm(a.state.EntryNewMerchant(a.newName.Peek()))
	a.bump()
}

func (a *app) addTag() {
	a.initSignals()
	a.sendForm(a.state.EntryNewTag(a.newName.Peek()))
	a.bump()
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
	a.bump()
}

func (a *app) deleteEntry() {
	if _, ok := a.state.EntryDelete(); ok {
		a.sendQueue()
	}
	a.bump()
}

func (a *app) sendQueue() {
	if a.win == nil || a.queue == nil || a.state.Phase != screen.PhaseReady {
		return
	}
	a.state.SendQueued()
	go func() {
		err := a.sync.SendQueue(context.Background(), a.queue, func(sub syncer.Submission, version int, err error) {
			a.win.Update(func() {
				a.entrySent(sub, version, err)
				a.bump()
			})
		})
		if err != nil {
			log.Print(err)
		}
	}()
}

func (a *app) sendAgain(o *screen.Outgoing) {
	a.state.SendAgain(o)
	a.sendQueue()
	a.bump()
}

func (a *app) keepMine() {
	if _, ok := a.state.KeepMine(); ok {
		a.sendQueue()
	}
	a.bump()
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
	a.bump()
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
		return
	}
	a.bump()
}

func (a *app) savePreferences(p screen.Preferences) error { return p.Save(a.dataDir) }

func (a *app) rereadHome() {
	a.sync.ExpireCache()
	a.readHome()
	a.bump()
}

func (a *app) rereadAccounts() {
	a.sync.ExpireCache()
	a.readAccounts()
	a.bump()
}

func (a *app) reopen() {
	a.sync.ExpireCache()
	a.win.Update(func() {
		a.state.Reopen(a.sync.Today())
		a.bump()
	})
}

func (a *app) logout() {
	a.state.AuthStarted()
	a.background(a.endLogin, a.state.LogoutFinished)
	a.bump()
}

func (a *app) endLogin(ctx context.Context) error {
	if err := a.auth.Logout(ctx); err != nil {
		return err
	}
	return a.sync.ClearCache()
}

func (a *app) toggleBalance() {
	a.state.ToggleBalance(a.savePreferences)
	a.bump()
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
