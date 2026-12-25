package main

import (
	"context"
	"io"
	"log"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type entryUI struct {
	sheet        *ui.Signal[entrySheet]
	newName      *ui.Signal[string]
	currencyOpen *ui.Signal[bool]
	wheelIndex   *ui.Signal[int]
	newTagOpen   *ui.Signal[bool]
	dateOpen     *ui.Signal[bool]
	dateMonth    *ui.Signal[string]
	ratesAsked   map[rules.RateDay]bool
	itemsAsked   map[string]bool
	kindPager    *pager
	from         ui.Rect
	grow         bool
	flyScope     string
}

type accountsUI struct {
	formAccount    string
	askingDelete   *ui.Signal[bool]
	archivedOpen   *ui.Signal[bool]
	settleOpen     *ui.Signal[bool]
	currencyOpen   *ui.Signal[bool]
	wheel          *ui.Signal[int]
	askingArch     *ui.Signal[bool]
	pad            *ui.Signal[bool]
	leaving        *ui.Signal[string]
	saleShakes     [2]*ui.Animated
	openingShake   *ui.Animated
	dateDialogOpen bool
	busy           *ui.Signal[bool]
	seq            atomic.Uint64
}

type categoriesUI struct {
	manageTab    *ui.Signal[manageTab]
	showArchived *ui.Signal[bool]
}

type homeUI struct {
	monthOpen      *ui.Signal[bool]
	pickYear       *ui.Signal[int]
	monthTarget    *ui.Signal[string]
	askingTxDelete *ui.Signal[bool]
	deletingTx     string
	leavingTx      *ui.Signal[string]
	viewAnim       viewSwap
	dayDir         float32
	flyGen         int
	cancelPick     func()
	searchSeq      atomic.Uint64
}

type pendingWrite struct {
	owner  *app
	cancel func()
	commit func()
	done   bool
}

func (a *app) newPendingWrite(commit func()) *pendingWrite {
	pw := &pendingWrite{owner: a, commit: commit}
	a.bg.pending = append(a.bg.pending, pw)
	return pw
}

func (pw *pendingWrite) after(c *ui.Context, d time.Duration, fn func()) {
	pw.cancel = c.After(d, func() {
		if pw.done {
			return
		}
		fn()
	})
}

func (pw *pendingWrite) run() {
	if pw.done {
		return
	}
	pw.done = true
	if pw.cancel != nil {
		pw.cancel()
		pw.cancel = nil
	}
	pw.owner.bg.pending = slices.DeleteFunc(pw.owner.bg.pending, func(p *pendingWrite) bool { return p == pw })
	pw.commit()
}

type bgState struct {
	cancelPush  func()
	pushing     int
	syncing     int
	sync        syncGate
	writing     int
	pending     []*pendingWrite
	overviewSeq atomic.Uint64
	monthSeq    atomic.Uint64
	background  atomic.Bool
	task        io.Closer
}

func (b *bgState) busy() bool {
	return b.writing > 0 || b.pushing > 0 || b.syncing > 0 || b.cancelPush != nil || len(b.pending) > 0
}

type shellUI struct {
	look        *ui.Memo[look]
	toast       *ui.Signal[toastNote]
	tabPager    *pager
	openSwipe   *ui.Signal[string]
	retrying    *ui.Signal[bool]
	openFailed  bool
	capsuleMini *ui.Signal[bool]
}

type pageUI struct {
	entry      entryUI
	accounts   accountsUI
	categories categoriesUI
	home       homeUI
	stats      statsUI
	recurring  recurringUI
	themeEdit  themeEditUI
	syncView   syncViewUI
}

type app struct {
	win        *mygo.Window
	state      screen.App
	about      about
	rates      *rates.Client
	now        func() time.Time
	early      []string
	dataDir    string
	platform   Platform
	creds      ksync.CredStore
	run        runner
	back       *backend
	backPtr    atomic.Pointer[backend]
	defaults   *rules.Settings
	overviewOp func(*ledger.Store, view.OverviewRequest) readStep[view.OverviewResult]
	monthOp    func(*ledger.Store, view.MonthRequest) readStep[view.MonthResult]

	bg    bgState
	shell shellUI
	pageUI
}

func (a *app) today() string {
	if a.rates != nil {
		return a.rates.Today()
	}
	return rates.New(rates.Config{Now: a.now}).Today()
}

func (a *app) initSignals() {
	if a.shell.look != nil {
		return
	}
	a.shell.look = ui.NewMemo(func() look { return lookOf(a.state.ThemeState.Themes.Get()) })
	a.shell.toast = ui.NewSignal(toastNote{})
	a.shell.openSwipe = ui.NewSignal("")
	a.shell.retrying = ui.NewSignal(false)
	a.shell.capsuleMini = ui.NewSignal(false)

	a.entry.sheet = ui.NewSignal(sheetNone)
	a.entry.newName = ui.NewSignal("")
	a.entry.currencyOpen = ui.NewSignal(false)
	a.entry.wheelIndex = ui.NewSignal(0)
	a.entry.newTagOpen = ui.NewSignal(false)
	a.entry.dateOpen = ui.NewSignal(false)
	a.entry.dateMonth = ui.NewSignal("")

	a.accounts.askingDelete = ui.NewSignal(false)
	a.accounts.archivedOpen = ui.NewSignal(false)
	a.accounts.settleOpen = ui.NewSignal(false)
	a.accounts.currencyOpen = ui.NewSignal(false)
	a.accounts.wheel = ui.NewSignal(0)
	a.accounts.askingArch = ui.NewSignal(false)
	a.accounts.pad = ui.NewSignal(false)
	a.accounts.leaving = ui.NewSignal("")
	a.accounts.busy = ui.NewSignal(false)

	a.categories.manageTab = ui.NewSignal(manageKind)
	a.categories.showArchived = ui.NewSignal(false)

	a.home.monthOpen = ui.NewSignal(false)
	a.home.pickYear = ui.NewSignal(0)
	a.home.monthTarget = ui.NewSignal("")
	a.home.askingTxDelete = ui.NewSignal(false)
	a.home.leavingTx = ui.NewSignal("")

	a.stats.askingDelete = ui.NewSignal(false)
	a.stats.busy = ui.NewSignal(false)

	a.initRecurringSignals()
	a.themeEdit = newThemeEditUI()
	a.syncView = newSyncViewUI()
}

func (a *app) resetEntryOverlays() {
	a.entry.grow = false
	a.entry.sheet.Set(sheetNone)
	a.entry.currencyOpen.Set(false)
	a.entry.newTagOpen.Set(false)
	a.entry.dateOpen.Set(false)
}

func (a *app) resetAccountFormOverlays() {
	a.accounts.askingArch.Set(false)
	a.accounts.settleOpen.Set(false)
	a.accounts.currencyOpen.Set(false)
	a.accounts.pad.Set(false)
}

func (a *app) saveAccount() {
	saved := "已儲存"
	if f := a.state.AccountsState.AccountForm.Peek(); f != nil && !f.Editing() {
		saved = "已新增「" + strings.TrimSpace(f.Name.Peek()) + "」"
	}
	a.sendSaved(saved)(a.state.AccountSave(a.clock()))
}

func (a *app) archiveAccount(archived bool) {
	if archived {
		a.archiveAndLeave()
		return
	}
	a.sendSaved(archiveDone(archived))(a.state.AccountArchive(archived))
}

func (a *app) archiveAndLeave() {
	id := a.accounts.formAccount
	sub, ok := a.state.AccountArchive(true)
	if !ok {
		return
	}
	c := ui.Current()
	leave := motion("row-collapse")
	closed := false
	closeUI := func() {
		if closed {
			return
		}
		closed = true
		a.state.CloseAccountForms()
		a.closeAccount()
		a.accounts.settleOpen.Set(false)
	}
	pw := a.newPendingWrite(func() {
		closeUI()
		a.write(sub, archiveDone(true), func(err error) {
			if err == nil {
				a.platform.Haptic(HapticSuccess)
			}
			a.state.ChangeSent(sub.ID, err)
			a.accounts.leaving.Set("")
		})
	})
	pw.after(c, motion("dialog-into-control").duration, func() {
		closeUI()
		pw.after(c, motion("slide-out").duration, func() {
			a.accounts.leaving.Set(id)
			pw.after(c, leave.delay+leave.duration, pw.run)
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
	if f := a.state.AccountsState.OpeningForm.Peek(); !ok && f != nil && f.Tried.Peek() && f.DateProblem() != "" {
		a.platform.Haptic(HapticError)
		refuse(a.accounts.openingShake)
	}
	a.sendSaved("已儲存")(sub, ok)
}

func (a *app) saveCashCount() {
	saved := "已盤點"
	if f := a.state.AccountsState.CashCount.Peek(); f != nil && f.Editing() {
		saved = "已儲存"
	}
	a.sendSaved(saved)(a.state.CashCountSave(a.clock()))
}

func (a *app) saveSale() {
	saved := "已賣出"
	if f := a.state.AccountsState.SellForm.Peek(); f != nil && f.Editing() {
		saved = "已儲存"
	}
	sub, ok := a.state.SellSave(a.clock())
	if f := a.state.AccountsState.SellForm.Peek(); !ok && f != nil && f.Tried.Peek() {
		_, costBad := f.CostHint()
		proceedsBad := f.ProceedsProblem() != ""
		if costBad || proceedsBad {
			a.platform.Haptic(HapticError)
		}
		if proceedsBad {
			refuse(a.accounts.saleShakes[0])
		}
		if costBad {
			refuse(a.accounts.saleShakes[1])
		}
	}
	a.sendSaved(saved)(sub, ok)
}

func (a *app) deleteCashCount() {
	a.sendSaved("已刪除")(a.state.CashCountDelete())
}

func (a *app) showMonth(month string) {
	a.home.dayDir = 0
	a.home.flyGen++
	a.shell.openSwipe.Set("")
	a.state.ShowMonth(month)
	a.reloadMonth(month)
}

func (a *app) saveCategory() {
	a.sendForm(a.state.CategorySave())
}

func (a *app) archiveSubcategory(archived bool) {
	a.sendForm(a.state.SubcategoryArchive(archived))
}

func (a *app) swipeArchive(sub screen.SubcategoryRow) {
	submission, ok := a.state.SubcategorySetArchived(sub.ID, !sub.Archived)
	if c := a.state.CategoriesState.CategoriesChange.Peek(); !ok && c.State == screen.ChangeFailed {
		a.platform.Haptic(HapticError)
		a.showError("沒有" + archiveText(sub.Archived, "") + "：" + c.Error)
	}
	a.sendForm(submission, ok)
}

func (a *app) setCategoryArchived(g screen.CategoryRow, archived bool) {
	submission, ok := a.state.CategorySetArchived(g.ID, archived)
	if c := a.state.CategoriesState.CategoriesChange.Peek(); !ok && c.State == screen.ChangeFailed {
		a.platform.Haptic(HapticError)
		a.showError("沒有" + archiveText(!archived, "") + "：" + c.Error)
	}
	a.sendForm(submission, ok)
}

func (a *app) saveTag() {
	a.sendForm(a.state.TagSave())
}

func (a *app) saveMerchant() {
	a.sendForm(a.state.MerchantSave())
}

func (a *app) openURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	if u.Host == "new" {
		a.initSignals()
		a.entry.sheet.Set(sheetNone)
		a.entry.currencyOpen.Set(false)
		a.state.OpenShortcut(raw, a.today())
	}
}

func (a *app) readItems(subcategoryID string) {
	if a.run == nil || a.backend() == nil || a.entry.itemsAsked[subcategoryID] {
		return
	}
	if a.entry.itemsAsked == nil {
		a.entry.itemsAsked = map[string]bool{}
	}
	a.entry.itemsAsked[subcategoryID] = true
	var u rules.ItemUsage
	var err error
	a.run.doDB(func(ctx context.Context) {
		b := a.backend()
		if b == nil {
			err = errNoLedger
			return
		}
		u, err = b.store.ItemUsage(ctx, subcategoryID)
	}, func() {
		delete(a.entry.itemsAsked, subcategoryID)
		if err != nil {
			log.Print(err)
			return
		}
		a.state.SetItemUsage(subcategoryID, u)
	})
}

func (a *app) readRate(currency, date string) {
	key := rules.RateDay{Currency: currency, Date: date}
	if a.run == nil || a.rates == nil || a.entry.ratesAsked[key] {
		return
	}
	if a.entry.ratesAsked == nil {
		a.entry.ratesAsked = map[rules.RateDay]bool{}
	}
	a.entry.ratesAsked[key] = true
	var rate rules.Rate
	var err error
	a.run.doNet(func(ctx context.Context) {
		rate, err = a.rates.MarketRate(ctx, currency, date)
	}, func() {
		delete(a.entry.ratesAsked, key)
		a.state.EntryRateRead(currency, date, rate, err)
	})
}

func (a *app) saveSubcategory() {
	a.sendForm(a.state.SubcategorySave())
}

func (a *app) addMerchant() {
	a.initSignals()
	a.sendForm(a.state.EntryNewMerchant(a.entry.newName.Peek()))
}

func (a *app) addTag() {
	a.initSignals()
	a.sendForm(a.state.EntryNewTag(a.entry.newName.Peek()))
}

func (a *app) saveEntry() {
	a.sendSaved("已儲存")(a.state.EntrySave(a.clock(), a.savePreferences))
}

func (a *app) deleteEntry() {
	id := ""
	if e := a.state.EntryState.Entry.Peek(); e != nil {
		id = e.TxID()
	}
	sub, ok := a.state.EntryDelete()
	if ok {
		a.leaveThenWrite(id, sub, motion("page-into-row").duration)
	}
}

func (a *app) savePreferences(p screen.Preferences) error { return p.Save(a.dataDir) }

func (a *app) activate() {
	a.bg.background.Store(false)
	today := a.today()
	dayChanged := today != ui.Untrack(a.state.Today)
	a.state.Reopen(today)
	if dayChanged {
		a.reload()
	}
	a.syncNow()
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
