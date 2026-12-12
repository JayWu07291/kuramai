package main

import (
	"context"
	"io"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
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

	dataDir    string
	platform   Platform
	creds      ksync.CredStore
	run        runner
	back       *backend
	defaults   *rules.Settings
	online     bool
	cancelPush func()
	look       *ui.Signal[look]
	toast      *ui.Signal[toastNote]
	pushing    int
	writing    int
	background bool
	bgTask     io.Closer

	rev          *ui.Signal[int]
	sheetSig     *ui.Signal[entrySheet]
	newName      *ui.Signal[string]
	currencyOpen *ui.Signal[bool]
	wheelIndex   *ui.Signal[int]
	ratesAsked   map[rules.RateDay]bool
	itemsAsked   map[string]bool

	formAccount       string
	askingCountDelete *ui.Signal[bool]
	archivedOpen      *ui.Signal[bool]
	settleOpen        *ui.Signal[bool]
	acctCurrencyOpen  *ui.Signal[bool]
	acctWheel         *ui.Signal[int]
	askingArchive     *ui.Signal[bool]
	acctPad           *ui.Signal[bool]
	accountFrom       ui.Rect
	saleShakes        [2]*ui.Animated
	openingShake      *ui.Animated

	manageTab     *ui.Signal[manageTab]
	kindPager     *pager
	tabPager      *pager
	openSwipe     *ui.Signal[string]
	showArchived  *ui.Signal[bool]
	deletingEntry *ui.Signal[bool]
	newTagOpen    *ui.Signal[bool]
	dateOpen      *ui.Signal[bool]
	dateMonth     *ui.Signal[string]
	itemText      *ui.Signal[string]

	monthOpen      *ui.Signal[bool]
	pickYear       *ui.Signal[int]
	monthTarget    *ui.Signal[string]
	searchText     *ui.Signal[string]
	askingTxDelete *ui.Signal[bool]
	deletingTx     string
	leavingTx      *ui.Signal[string]
	leavingAccount *ui.Signal[string]
	retrying       *ui.Signal[bool]
	flyAccount     string
	openFailed     bool
	capsuleMini    *ui.Signal[bool]
	viewAnim       viewSwap
	dayDir         float32
	entryFrom      ui.Rect
	entryGrow      bool
	flyGen         int
	flyScope       string
	cancelPick     func()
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
	a.look = ui.NewSignal(lookOf(a.state.Themes))
	a.toast = ui.NewSignal(toastNote{})
	a.sheetSig = ui.NewSignal(sheetNone)
	a.newName = ui.NewSignal("")
	a.currencyOpen = ui.NewSignal(false)
	a.wheelIndex = ui.NewSignal(0)
	a.askingCountDelete = ui.NewSignal(false)
	a.archivedOpen = ui.NewSignal(false)
	a.settleOpen = ui.NewSignal(false)
	a.acctCurrencyOpen = ui.NewSignal(false)
	a.acctWheel = ui.NewSignal(0)
	a.askingArchive = ui.NewSignal(false)
	a.acctPad = ui.NewSignal(false)
	a.manageTab = ui.NewSignal(manageKind)
	a.openSwipe = ui.NewSignal("")
	a.showArchived = ui.NewSignal(false)
	a.newTagOpen = ui.NewSignal(false)
	a.dateOpen = ui.NewSignal(false)
	a.dateMonth = ui.NewSignal("")
	a.monthOpen = ui.NewSignal(false)
	a.pickYear = ui.NewSignal(0)
	a.monthTarget = ui.NewSignal("")
	a.searchText = ui.NewSignal(a.state.SearchQuery)
	a.askingTxDelete = ui.NewSignal(false)
	a.leavingTx = ui.NewSignal("")
	a.leavingAccount = ui.NewSignal("")
	a.retrying = ui.NewSignal(false)
	a.capsuleMini = ui.NewSignal(false)
	item := ""
	delEntry := false
	if a.state.Entry != nil {
		item = a.state.Entry.Item
		delEntry = a.state.Entry.AskingDelete
	}
	a.itemText = ui.NewSignal(item)
	a.deletingEntry = ui.NewSignal(delEntry)
}

func (a *app) bump() {
	a.initSignals()
	if a.state.Entry == nil {
		a.entryGrow = false
		if a.sheetSig.Peek() != sheetNone {
			a.sheetSig.Set(sheetNone)
		}
		for _, open := range []*ui.Signal[bool]{a.currencyOpen, a.deletingEntry, a.newTagOpen, a.dateOpen} {
			if open.Peek() {
				open.Set(false)
			}
		}
	} else {
		e := a.state.Entry
		if a.itemText.Peek() != e.Item {
			a.itemText.Set(e.Item)
		}
		if a.deletingEntry.Peek() != e.AskingDelete {
			a.deletingEntry.Set(e.AskingDelete)
		}
	}
	if a.state.CashCount == nil && a.askingCountDelete.Peek() {
		a.askingCountDelete.Set(false)
	}
	if a.state.AccountForm == nil {
		for _, open := range []*ui.Signal[bool]{a.askingArchive, a.settleOpen, a.acctCurrencyOpen, a.acctPad} {
			if open.Peek() {
				open.Set(false)
			}
		}
	}
	a.rev.Update(func(v int) int { return v + 1 })
}

func (a *app) saveAccount() {
	saved := "已儲存"
	if f := a.state.AccountForm; f != nil && !f.Editing() {
		saved = "已新增「" + strings.TrimSpace(f.Name) + "」"
	}
	a.sendSaved(saved)(a.state.AccountSave(a.clock()))
	a.bump()
}

func (a *app) archiveAccount(archived bool) {
	if archived {
		a.archiveAndLeave()
		return
	}
	a.sendSaved(archiveDone(archived))(a.state.AccountArchive(archived))
	a.bump()
}

func (a *app) archiveAndLeave() {
	id := a.formAccount
	sub, ok := a.state.AccountArchive(true)
	if !ok {
		a.bump()
		return
	}
	c := ui.Current()
	leave := motion("row-collapse")
	c.After(motion("dialog-into-control").duration, func() {
		a.state.CloseAccountForms()
		a.state.CloseAccount()
		a.flyAccount = ""
		a.settleOpen.Set(false)
		a.bump()
		c.After(motion("page-into-row").duration, func() {
			a.leavingAccount.Set(id)
			c.After(leave.delay+leave.duration, func() {
				a.write(sub, archiveDone(true), func(err error) {
					if err == nil {
						a.platform.Haptic(HapticSuccess)
					}
					a.state.ChangeSent(sub.ID, err)
					a.leavingAccount.Set("")
				})
			})
		})
	})
}

func archiveDone(archived bool) string {
	if archived {
		return "已封存"
	}
	return "已取消封存"
}

func (a *app) saveOpening() {
	sub, ok := a.state.OpeningSave(a.clock())
	if f := a.state.OpeningForm; !ok && f != nil && f.Tried && f.DateProblem() != "" {
		a.platform.Haptic(HapticError)
		refuse(a.openingShake)
	}
	a.sendSaved("已儲存")(sub, ok)
	a.bump()
}

func (a *app) saveCashCount() {
	saved := "已盤點"
	if f := a.state.CashCount; f != nil && f.Editing() {
		saved = "已儲存"
	}
	a.sendSaved(saved)(a.state.CashCountSave(a.clock()))
	a.bump()
}

func (a *app) saveSale() {
	saved := "已賣出"
	if f := a.state.SellForm; f != nil && f.Editing() {
		saved = "已儲存"
	}
	sub, ok := a.state.SellSave(a.clock())
	if f := a.state.SellForm; !ok && f != nil && f.Tried {
		_, costBad := f.CostHint()
		proceedsBad := f.ProceedsProblem() != ""
		if costBad || proceedsBad {
			a.platform.Haptic(HapticError)
		}
		if proceedsBad {
			refuse(a.saleShakes[0])
		}
		if costBad {
			refuse(a.saleShakes[1])
		}
	}
	a.sendSaved(saved)(sub, ok)
	a.bump()
}

func (a *app) deleteCashCount() {
	a.sendSaved("已刪除")(a.state.CashCountDelete())
	a.bump()
}

func (a *app) showMonth(month string) {
	a.dayDir = 0
	a.flyGen++
	a.openSwipe.Set("")
	a.state.ShowMonth(month)
	a.reload()
	a.bump()
}

func (a *app) saveCategory() {
	a.sendForm(a.state.CategorySave())
	a.bump()
}

func (a *app) archiveSubcategory(archived bool) {
	a.sendForm(a.state.SubcategoryArchive(archived))
	a.bump()
}

func (a *app) swipeArchive(sub screen.SubcategoryRow) {
	submission, ok := a.state.SubcategorySetArchived(sub.ID, !sub.Archived)
	if c := a.state.CategoriesChange; !ok && c.State == screen.ChangeFailed {
		a.platform.Haptic(HapticError)
		a.showError("沒有" + archiveText(sub.Archived, "") + "：" + c.Error)
	}
	a.sendForm(submission, ok)
	a.bump()
}

func (a *app) setCategoryArchived(g screen.CategoryRow, archived bool) {
	submission, ok := a.state.CategorySetArchived(g.ID, archived)
	if c := a.state.CategoriesChange; !ok && c.State == screen.ChangeFailed {
		a.platform.Haptic(HapticError)
		a.showError("沒有" + archiveText(!archived, "") + "：" + c.Error)
	}
	a.sendForm(submission, ok)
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

func (a *app) openURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	if u.Host == "new" {
		a.initSignals()
		a.sheetSig.Set(sheetNone)
		a.currencyOpen.Set(false)
		a.state.OpenShortcut(raw, a.today())
		a.bump()
	}
}

func (a *app) readItems(subcategoryID string) {
	if a.itemsAsked[subcategoryID] {
		return
	}
	if a.itemsAsked == nil {
		a.itemsAsked = map[string]bool{}
	}
	a.itemsAsked[subcategoryID] = true
	var u rules.ItemUsage
	var err error
	a.io(func(ctx context.Context, b *backend) {
		u, err = b.store.ItemUsage(ctx, subcategoryID)
	}, func() {
		if err != nil {
			log.Print(err)
			return
		}
		delete(a.itemsAsked, subcategoryID)
		a.state.SetItemUsage(subcategoryID, u)
	})
}

func (a *app) readRate(currency, date string) {
	key := rules.RateDay{Currency: currency, Date: date}
	if a.run == nil || a.rates == nil || a.ratesAsked[key] {
		return
	}
	if a.ratesAsked == nil {
		a.ratesAsked = map[rules.RateDay]bool{}
	}
	a.ratesAsked[key] = true
	var rate rules.Rate
	var err error
	a.run.do(func(ctx context.Context) {
		rate, err = a.rates.MarketRate(ctx, currency, date)
	}, func() {
		delete(a.ratesAsked, key)
		a.state.EntryRateRead(currency, date, rate, err)
		a.bump()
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

func (a *app) saveEntry() {
	sub, ok := a.state.EntrySave(a.clock(), a.savePreferences)
	a.bump()
	if ok {
		a.write(sub, "已儲存", func(error) {})
	}
}

func (a *app) deleteEntry() {
	id := ""
	if e := a.state.Entry; e != nil {
		id = e.TxID()
	}
	sub, ok := a.state.EntryDelete()
	a.bump()
	if ok {
		a.leaveThenWrite(id, sub, motion("page-into-row").duration)
	}
}

func (a *app) savePreferences(p screen.Preferences) error { return p.Save(a.dataDir) }

func (a *app) activate() {
	a.background = false
	a.state.Reopen(a.today())
	a.syncNow()
	a.bump()
}

func (a *app) sendSaved(saved string) func(screen.Submission, bool) {
	return func(sub screen.Submission, ok bool) {
		if !ok {
			return
		}
		a.write(sub, saved, func(err error) {
			if err == nil {
				a.platform.Haptic(HapticSuccess)
			}
			a.state.ChangeSent(sub.ID, err)
		})
	}
}

func (a *app) sendForm(sub screen.Submission, ok bool) {
	if !ok {
		return
	}
	a.write(sub, "", func(err error) { a.state.ChangeSent(sub.ID, err) })
}
