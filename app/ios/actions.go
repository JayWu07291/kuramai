package main

import (
	"context"
	"net/url"
	"time"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/seed"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type app struct {
	win   *mygo.Window
	state screen.App
	about about
	rates *rates.Client
	now   func() time.Time
	early []string

	dataDir string

	probing   bool
	native    iosnative.Bridge
	nativeErr error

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

	manageTab        *ui.Signal[manageTab]
	formArchived     bool
	formArchivable   bool
	deletingEntry    *ui.Signal[bool]
	subcatDialogOpen *ui.Signal[bool]
	itemText         *ui.Signal[string]
}

func (a *app) today() string {
	if a.rates != nil {
		return a.rates.Today()
	}
	return rates.New(rates.Config{Now: a.now}).Today()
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

func (a *app) tryCashCount(_ screen.CashCountTrial) {}

func defaultSettings() rules.Settings {
	d := seed.DefaultSettings()
	return rules.Settings{
		Categories:    d.Categories,
		Subcategories: d.Subcategories,
		Tags:          d.Tags,
	}
}

func (a *app) readCategories() {
	a.state.CategoriesCached(rules.Settings{}, false)
	if a.win == nil {
		return
	}
	a.state.CategoriesRead(defaultSettings(), nil)
}

func (a *app) rereadCategories() {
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
	if a.win == nil {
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

func (a *app) openURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	if u.Host == "new" {
		a.initSignals()
		a.sheet, a.choosingCurrency = sheetNone, false
		a.sheetSig.Set(sheetNone)
		a.currencyOpen.Set(false)
		a.state.OpenShortcut(raw, a.today())
		a.bump()
	}
}

func (a *app) readHome() {
	a.state.HomeCached(screen.Month{}, false)
	if a.win == nil {
		return
	}
	a.state.HomeRead(a.state.Month, screen.Month{Settings: defaultSettings()}, nil)
}

func (a *app) readAccounts() {
	a.state.AccountsCached(screen.AccountsData{}, false)
	if a.win == nil {
		return
	}
	a.state.AccountsRead(screen.AccountsData{}, nil)
}

func (a *app) readEntry() {
	a.readEntrySettings()
}

func (a *app) readItems(subcategoryID string) {
	a.state.EntryItemsCached(subcategoryID, rules.ItemUsage{}, false)
}

func (a *app) readRate(currency, date string) {
	key := rules.RateDay{Currency: currency, Date: date}
	if a.win == nil || a.rates == nil || a.ratesAsked[key] {
		return
	}
	if a.ratesAsked == nil {
		a.ratesAsked = map[rules.RateDay]bool{}
	}
	a.ratesAsked[key] = true
	var rate rules.Rate
	a.background(func(ctx context.Context) (err error) {
		rate, err = a.rates.MarketRate(ctx, currency, date)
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
	a.state.EntrySettingsCached(rules.Settings{}, false)
	if a.win == nil {
		return
	}
	a.state.EntrySettingsRead(defaultSettings(), nil)
}

func (a *app) saveEntry() {
	_, _ = a.state.EntrySave(time.Now(), a.savePreferences)
	a.bump()
}

func (a *app) deleteEntry() {
	_, _ = a.state.EntryDelete()
	a.bump()
}

func (a *app) savePreferences(p screen.Preferences) error { return p.Save(a.dataDir) }

func (a *app) rereadHome() {
	a.readHome()
	a.bump()
}

func (a *app) rereadAccounts() {
	a.readAccounts()
	a.bump()
}

func (a *app) reopen() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		a.state.Reopen(a.today())
		a.bump()
	})
}

func (a *app) toggleBalance() {
	a.state.ToggleBalance(a.savePreferences)
	a.bump()
}

func (a *app) sendForm(sub screen.Submission, ok bool) {
	if !ok || a.win == nil {
		return
	}
	a.state.ChangeSent(sub.ID, nil)
}
