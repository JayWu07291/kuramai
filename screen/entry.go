package screen

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func newEntryState(prefs Preferences) EntryState {
	return EntryState{
		Entry:            ui.NewSignal[*Entry](nil),
		Preferences:      ui.NewSignal(prefs),
		PreferencesError: ui.NewSignal(""),
	}
}

type Entry struct {
	Kind          *ui.Signal[rules.Kind]
	Amount        *Calculator
	Keypad        *ui.Signal[bool]
	CategoryID    *ui.Signal[string]
	SubcategoryID *ui.Signal[string]
	MerchantID    *ui.Signal[string]
	Item, Note    *ui.Signal[string]
	AccountID     *ui.Signal[string]
	ToAccountID   *ui.Signal[string]
	Method        *ui.Signal[rules.PaymentMethod]
	Date          *ui.Signal[string]
	TagIDs        *ui.Signal[[]string]

	Second       *Calculator
	SecondActive *ui.Signal[bool]
	secondTyped  bool
	secondHeld   bool

	Change *ui.Signal[FormChange]

	AskingDelete *ui.Signal[bool]

	Items      *ui.Signal[rules.ItemUsage]
	ItemsReady *ui.Signal[bool]

	original      *original
	settings      *ui.Signal[rules.Settings]
	last          Preferences
	paymentChosen bool
	reselect      bool
	prefilledItem string
	currency      string
	fx            entryFx
	today         string
	ledger        *ui.Signal[view.ReadStamp]
	itemsFor      *ui.Signal[ItemsKey]
	filledIn      string
	global        map[rules.Kind]LastUse
	keepsDefault  bool

	subcategoryUses   *ui.Signal[rules.Uses]
	usesShown         bool
	usesAt            view.ReadStamp
	merchantTagUses   *ui.Signal[rules.MerchantTagUses]
	subcategoryChosen bool

	shortcut *shortcut
}

type Choice struct{ ID, Name string }

func initEntry(kind rules.Kind, keypad bool, date, today string, last Preferences, currency string) *Entry {
	return &Entry{
		Kind:            ui.NewSignal(kind),
		Amount:          newCalculator(currency),
		Keypad:          ui.NewSignal(keypad),
		CategoryID:      ui.NewSignal(""),
		SubcategoryID:   ui.NewSignal(""),
		MerchantID:      ui.NewSignal(""),
		Item:            ui.NewSignal(""),
		Note:            ui.NewSignal(""),
		AccountID:       ui.NewSignal(""),
		ToAccountID:     ui.NewSignal(""),
		Method:          ui.NewSignal(rules.PaymentMethod("")),
		Date:            ui.NewSignal(date),
		TagIDs:          ui.NewSignalFunc([]string(nil), slices.Equal),
		Second:          newCalculator(""),
		SecondActive:    ui.NewSignal(false),
		Change:          ui.NewSignal(FormChange{}),
		AskingDelete:    ui.NewSignal(false),
		Items:           ui.NewSignalFunc(rules.ItemUsage{}, nil),
		ItemsReady:      ui.NewSignal(false),
		settings:        ui.NewSignalFunc(rules.Settings{}, nil),
		last:            last,
		currency:        currency,
		fx:              newEntryFx(),
		today:           today,
		ledger:          ui.NewSignal(view.ReadStamp{}),
		itemsFor:        ui.NewSignal(ItemsKey{}),
		subcategoryUses: ui.NewSignalFunc(rules.Uses{}, nil),
		merchantTagUses: ui.NewSignalFunc(rules.MerchantTagUses{}, nil),
	}
}

func newEntry(today string, last Preferences) *Entry {
	return initEntry(rules.KindExpense, true, today, today, last, rules.HomeCurrency)
}

func (e *Entry) isSending() bool {
	return e.Change.Peek().State == ChangeSending
}

func (e *Entry) use(s rules.Settings) {
	e.settings.Set(ordered(s))
	if e.isSending() {
		return
	}
	e.clearArchivedAccounts()
	if e.AccountID.Peek() == "" {
		e.defaultAccount()
	}
	e.fitMethod()
	e.fit()
	e.useShortcut()
	e.fitCategory()
}

func (e *Entry) offersAccount(id string) bool {
	return slices.ContainsFunc(e.accounts(), func(a rules.PaymentAccount) bool { return a.ID == id })
}

func (e *Entry) canAutofillAccount(id string) bool {
	return !e.reselect && e.offersAccount(id)
}

func (e *Entry) clearArchivedAccounts() {
	cleared := false
	if id := e.AccountID.Peek(); id != "" && !e.offersAccount(id) {
		e.AccountID.Set("")
		e.Method.Set("")
		e.currency = e.Amount.Currency.Peek()
		e.paymentChosen, e.reselect, e.shortcut = true, true, nil
		cleared = true
	}
	if id := e.ToAccountID.Peek(); id != "" && !e.offersAccount(id) {
		e.ToAccountID.Set("")
		cleared = true
	}
	if cleared && e.secondEntered() {
		e.secondHeld = true
	}
}

func (e *Entry) defaultAccount() {
	if e.paymentChosen {
		return
	}
	last := e.lastUse()
	e.AccountID.Set(last.PaymentAccountID)
	e.Method.Set(last.PaymentMethod)
	if _, ok := e.account(); !ok {
		e.AccountID.Set("")
		if accounts := e.accounts(); len(accounts) > 0 {
			e.AccountID.Set(accounts[0].ID)
		}
	}
}

func (e *Entry) fitAccount() {
	e.defaultAccount()
	e.fitMethod()
	e.fit()
}

func (e *Entry) lastUse() LastUse {
	kind := e.Kind.Peek()
	last := *policyForKind(kind).slot(&e.last)
	if e.offersAccount(last.PaymentAccountID) {
		return last
	}
	if global, ok := e.global[kind]; ok {
		return global
	}
	return last
}

func (e *Entry) fitMethod() {
	if a, ok := e.account(); ok {
		e.Method.Set(rules.FitMethod(a.Kind, e.Method.Peek()))
	}
}

func (e *Entry) fitCategory() {
	s := e.settings.Peek()
	kind := e.Kind.Peek()
	if !e.Editing() && !e.subcategoryChosen {
		if current := e.SubcategoryID.Peek(); slices.ContainsFunc(e.selectable(), func(s rules.Subcategory) bool { return s.ID == current }) {
			e.setSubcategory(current)
			return
		}
		if sub, ok := rules.MostUsedSubcategory(kind, s.Categories, s.Subcategories, e.subcategoryUses.Peek()); ok {
			e.setSubcategory(sub.ID)
			return
		}
	}
	catID := e.CategoryID.Peek()
	if slices.ContainsFunc(e.selectable(), func(s rules.Subcategory) bool { return s.CategoryID == catID }) {
		return
	}
	e.CategoryID.Set("")
	if subs := e.selectable(); len(subs) > 0 {
		e.CategoryID.Set(subs[0].CategoryID)
	}
}

func (e *Entry) ChooseKind(k rules.Kind) {
	if e.isSending() || k == e.Kind.Peek() {
		return
	}
	e.Kind.Set(k)
	e.shortcut, e.keepsDefault = nil, false
	e.forgetItems()
	e.CategoryID.Set("")
	e.SubcategoryID.Set("")
	e.Item.Set("")
	e.prefilledItem = ""
	e.paymentChosen, e.subcategoryChosen = e.Editing() || e.reselect, false
	e.dropHeldSecond()
	if k == rules.KindTransfer {
		e.MerchantID.Set("")
	}
	e.fitAccount()
	e.fitCategory()
}

func (e *Entry) Press(key CalcKey) {
	if e.isSending() {
		return
	}
	box := ui.Untrack(e.ActiveBox)
	e.secondTyped = e.secondTyped || box == e.Second
	box.Press(key)
	e.fillSecond()
}

func (e *Entry) ActiveBox() *Calculator {
	if e.SecondActive.Get() && e.HasSecond() {
		return e.Second
	}
	return e.Amount
}

func (e *Entry) ChooseSubcategory(id string) {
	if e.isSending() {
		return
	}
	e.subcategoryChosen = true
	e.setSubcategory(id)
}

func (e *Entry) setSubcategory(id string) {
	if id != e.SubcategoryID.Peek() {
		e.forgetItems()
	}
	e.SubcategoryID.Set(id)
	if s, ok := e.subcategory(); ok {
		e.CategoryID.Set(s.CategoryID)
	}
}

func (e *Entry) ChooseAccount(id string) {
	if e.isSending() || id != "" && !e.offersAccount(id) {
		return
	}
	e.AccountID.Set(id)
	e.paymentChosen, e.shortcut = true, nil
	e.reselect = e.reselect && id == ""
	e.fitMethod()
	e.fit()
}

func (e *Entry) ChooseMethod(m rules.PaymentMethod) {
	if e.isSending() {
		return
	}
	e.Method.Set(m)
	e.paymentChosen, e.shortcut = true, nil
	e.fit()
}

func (e *Entry) ChooseMerchant(id string) {
	if e.isSending() {
		return
	}
	e.MerchantID.Set(id)
	if e.Editing() {
		return
	}
	if e.Item.Peek() == e.prefilledItem {
		e.Item.Set("")
	}
	e.prefilledItem = ""
	p := rules.MerchantPrefill(id, e.settings.Peek())
	if i := slices.IndexFunc(e.selectable(), func(s rules.Subcategory) bool { return s.ID == p.SubcategoryID }); i >= 0 {
		s := e.selectable()[i]
		e.subcategoryChosen = true
		e.setSubcategory(s.ID)
	}
	if e.canAutofillAccount(p.PaymentAccountID) {
		e.ChooseAccount(p.PaymentAccountID)
	}
	if p.Item != "" && e.Item.Peek() == "" {
		e.Item.Set(p.Item)
		e.prefilledItem = p.Item
	}
}

func (e *Entry) ToggleTag(id string) {
	if e.isSending() {
		return
	}
	cur := e.TagIDs.Peek()
	if i := slices.Index(cur, id); i >= 0 {
		e.TagIDs.Set(slices.Delete(slices.Clone(cur), i, i+1))
		return
	}
	e.TagIDs.Set(append(slices.Clone(cur), id))
}

func (e *Entry) ShiftDate(days int) {
	if e.isSending() {
		return
	}
	if d, err := time.Parse(time.DateOnly, e.Date.Peek()); err == nil {
		e.Date.Set(d.AddDate(0, 0, days).Format(time.DateOnly))
	}
	e.fillSecond()
}

func (e *Entry) DateLabel() string { return dayLabel(e.Date.Get()) }

func (e *Entry) selectableFor(k rules.Kind) []rules.Subcategory {
	s := e.settings.Get()
	out := rules.SubcategoriesByUse(k, s.Categories, s.Subcategories, e.subcategoryUses.Get())
	recorded, ok := e.recordedSubcategory()
	if ok && recorded.Kind == k && !slices.ContainsFunc(out, func(sub rules.Subcategory) bool { return sub.ID == recorded.ID }) {
		out = append(out, recorded)
	}
	return out
}

func (e *Entry) selectable() []rules.Subcategory {
	return e.selectableFor(e.Kind.Get())
}

func (e *Entry) Subcategories() []Choice {
	return e.SubcategoriesFor(e.Kind.Get())
}

func (e *Entry) SubcategoriesFor(k rules.Kind) []Choice {
	var out []Choice
	for _, s := range e.selectableFor(k) {
		out = append(out, Choice{s.ID, s.Name})
	}
	return out
}

func (e *Entry) SubcategoryName() string {
	subID := e.SubcategoryID.Get()
	for _, s := range e.Subcategories() {
		if s.ID == subID {
			return s.Name
		}
	}
	return ""
}

func (e *Entry) SubcategoryIcon(id string) string {
	subs := e.settings.Get().Subcategories
	i := slices.IndexFunc(subs, func(s rules.Subcategory) bool { return s.ID == id })
	if i < 0 {
		return ""
	}
	return subs[i].Icon
}

func (e *Entry) accounts() []rules.PaymentAccount {
	var out []rules.PaymentAccount
	for _, a := range e.settings.Get().PaymentAccounts {
		if !a.Archived || e.keepsAccount(a.ID) {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b rules.PaymentAccount) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (e *Entry) account() (rules.PaymentAccount, bool) {
	accounts := e.accounts()
	accountID := e.AccountID.Get()
	if i := slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.ID == accountID }); i >= 0 {
		return accounts[i], true
	}
	return rules.PaymentAccount{}, false
}

func (e *Entry) Accounts() []Choice {
	var out []Choice
	for _, a := range e.accounts() {
		out = append(out, Choice{a.ID, a.Name})
	}
	return out
}

func (e *Entry) Methods() []rules.PaymentMethod {
	if a, ok := e.account(); ok && e.Kind.Get() == rules.KindExpense {
		return rules.AllowedMethods(a.Kind)
	}
	return nil
}

func (e *Entry) NeedsMethod() bool { return len(e.Methods()) > 1 }

func (e *Entry) Merchants() []Choice {
	return merchantChoices(e.settings.Get().Merchants, e.merchantTagUses.Get().Merchants)
}

func (e *Entry) FrequentMerchants() []Choice {
	return usedOnly(e.Merchants(), e.merchantTagUses.Get().Merchants)
}

func (e *Entry) Tags() []Choice {
	return tagChoices(e.settings.Get().Tags, e.merchantTagUses.Get().Tags)
}

func (e *Entry) FrequentTags() []Choice { return usedOnly(e.Tags(), e.merchantTagUses.Get().Tags) }

func (e *Entry) content(amount int64) rules.Entry {
	item := e.itemToSave()
	date := e.Date.Peek()
	note := e.Note.Peek()
	accountID := e.AccountID.Peek()
	tags := e.TagIDs.Peek()
	switch e.Kind.Peek() {
	case rules.KindTransfer:
		return rules.Transfer{
			Date: date, Item: item, Note: note, FromAccountID: accountID, ToAccountID: e.ToAccountID.Peek(),
			Amount: amount, ToAmount: e.secondAmount(), TagIDs: tags,
		}
	case rules.KindIncome:
		return rules.Income{
			Date: date, Item: item, MerchantID: e.MerchantID.Peek(), Note: note, SubcategoryID: e.SubcategoryID.Peek(),
			PaymentAccountID: accountID, Amount: amount, Currency: e.Amount.Currency.Peek(),
			SettledHomeAmount: e.keptSettledHome(amount), TagIDs: tags,
		}
	}
	return rules.Expense{
		Date: date, Item: item, MerchantID: e.MerchantID.Peek(), Note: note, SubcategoryID: e.SubcategoryID.Peek(),
		PaymentAccountID: accountID, PaymentMethod: e.Method.Peek(), Amount: amount, Currency: e.Amount.Currency.Peek(),
		HomeAmount: e.secondAmount(), SettledHomeAmount: e.keptSettledHome(amount), TagIDs: tags,
	}
}

func (e *Entry) submit(now time.Time) (Submission, error) {
	if e.HasSecond() && e.Second.blankPeek() {
		return Submission{}, errors.New("請輸入" + e.SecondLabel())
	}
	if e.Kind.Peek() == rules.KindTransfer && (e.AccountID.Peek() == "" || e.ToAccountID.Peek() == "") {
		return Submission{}, errors.New("轉出和轉入都必須是付款帳戶")
	}
	content := e.content(e.Amount.amount())
	if e.Editing() {
		tx := e.original.tx
		return e.prepare(rules.EditTransaction{TxID: tx.ID, Entry: content}, tx)
	}
	return e.prepare(rules.NewTransaction{TxID: NewID(), Entry: content, CreatedAt: now})
}

func (e *Entry) prepare(c rules.Change, seen ...rules.TransactionRow) (Submission, error) {
	if err := validateChange(e.settings.Peek(), c, seen...); err != nil {
		return Submission{}, err
	}
	return Submission{ID: NewID(), Changes: []rules.Change{c}}, nil
}

type lastUsePolicy struct {
	slot       func(*Preferences) *LastUse
	saveMethod bool
	saves      bool
}

var (
	expenseLastUse = lastUsePolicy{slot: func(p *Preferences) *LastUse { return &p.LastExpense }, saveMethod: true, saves: true}
	incomeLastUse  = lastUsePolicy{slot: func(p *Preferences) *LastUse { return &p.LastIncome }, saves: true}
	otherLastUse   = lastUsePolicy{slot: func(p *Preferences) *LastUse { return &p.LastExpense }}
)

func policyForKind(kind rules.Kind) lastUsePolicy {
	switch kind {
	case rules.KindExpense:
		return expenseLastUse
	case rules.KindIncome:
		return incomeLastUse
	default:
		return otherLastUse
	}
}

func (a *App) EntrySave(now time.Time, save func(Preferences) error) (Submission, bool) {
	e := a.EntryState.Entry.Peek()
	if e == nil || a.changeSending != nil {
		return Submission{}, false
	}
	boxes := []*Calculator{e.Amount}
	if e.HasSecond() {
		boxes = append(boxes, e.Second)
	}
	if equalsWhereWaiting(boxes...) {
		e.Change.Set(FormChange{})
		return Submission{}, false
	}
	if e.paid() && !e.SecondActive.Peek() && (e.Second.blankPeek() || e.Second.dim.Peek()) {
		e.Change.Set(FormChange{})
		e.SecondActive.Set(true)
		return Submission{}, false
	}
	sub, err := e.submit(now)
	if err != nil {
		return a.changeFailed(e.Change, errorText(err))
	}
	sub, ok := a.sendChanges(e.Change, sub.Changes...)
	if !ok {
		return Submission{}, false
	}
	if kind := e.Kind.Peek(); !e.Editing() {
		if policy := policyForKind(kind); policy.saves {
			use := LastUse{PaymentAccountID: e.AccountID.Peek()}
			if policy.saveMethod {
				use.PaymentMethod = e.Method.Peek()
			}
			a.changeSending.remember = &entryLastUse{kind: kind, use: use, save: save}
		}
	}
	return sub, true
}

func (a *App) OpenEntry(today string) {
	a.openEntry(newEntry(today, a.EntryState.Preferences.Peek()))
}

func (a *App) openEntry(e *Entry) {
	if cur := a.EntryState.Entry.Peek(); cur != nil && cur.isSending() {
		return
	}
	if e.today == "" {
		e.today = a.today.Peek()
	}
	e.ledger = a.ledger.stamp
	a.EntryState.Entry.Set(e)
	a.entryFx()
	a.RefreshEntryDefaults()
}

func (a *App) CloseEntry() {
	if e := a.EntryState.Entry.Peek(); e != nil && e.isSending() {
		return
	}
	a.EntryState.Entry.Set(nil)
}

func (a *App) RefreshEntryDefaults() {
	e := a.EntryState.Entry.Peek()
	if e == nil || !a.settingsReady.Peek() {
		return
	}
	if a.usesReady && (!e.usesShown || e.usesAt != a.usesAt) {
		e.usesShown, e.usesAt = true, a.usesAt
		e.subcategoryUses.Set(a.subcategoryUses)
		e.merchantTagUses.Set(a.merchantTagUses)
	}
	e.use(a.settingsBase.Peek())
}

func (e *Entry) dropUsage() {
	_, defaulted := e.global[e.Kind.Peek()]
	e.keepsDefault = e.keepsDefault || defaulted
	e.global, e.usesShown = nil, false
	e.subcategoryUses.Set(rules.Uses{})
	e.merchantTagUses.Set(rules.MerchantTagUses{})
}

func (e *Entry) dropStore() {
	if e.secondEntered() {
		e.secondHeld = true
	}
	e.settings.Set(rules.Settings{})
	e.dropUsage()
	e.clearItems()
}

func (a *App) remember(r entryLastUse) {
	policy := policyForKind(r.kind)
	if !policy.saves {
		return
	}
	p := a.EntryState.Preferences.Peek()
	*policy.slot(&p) = r.use
	if p == a.EntryState.Preferences.Peek() {
		return
	}
	a.keep(p, r.save)
}

func (a *App) keep(p Preferences, save func(Preferences) error) {
	a.EntryState.Preferences.Set(p)
	a.EntryState.PreferencesError.Set("")
	if err := save(p); err != nil {
		a.EntryState.PreferencesError.Set(err.Error())
	}
}
