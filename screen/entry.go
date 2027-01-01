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

	Change *ui.Signal[FormChange]

	AskingDelete *ui.Signal[bool]

	Items      *ui.Signal[rules.ItemUsage]
	ItemsReady *ui.Signal[bool]

	fsm *ui.Signal[entryFSM]

	original *original
	settings *ui.Signal[rules.Settings]
	replaced *rules.Settings
	last     Preferences
	fx       entryFx
	today    string
	ledger   *ui.Signal[view.ReadStamp]
	itemsFor *ui.Signal[ItemsKey]

	subcategoryUses *ui.Signal[rules.Uses]
	usesShown       bool
	usesAt          view.ReadStamp
	merchantTagUses *ui.Signal[rules.MerchantTagUses]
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
		fsm:             ui.NewSignal(entryFSM{kind: kind}),
		settings:        ui.NewSignalFunc(rules.Settings{}, nil),
		last:            last,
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

func (e *Entry) facts() entryFacts {
	f := entryFacts{
		settings: e.shownSettings(), replaced: e.replaced != nil, original: e.original, preferences: e.last,
		uses: e.subcategoryUses.Get(), usesReady: e.usesShown,
		rates: e.fx.rates.Get(), date: e.Date.Get(),
		amount: e.Amount.amount(), amountBlank: e.Amount.Blank(), secondCurrency: e.Second.Currency.Get(),
	}
	merchantLast, ledger := e.merchantTagUses.Get().MerchantLast, e.ledger.Get()
	if !f.replaced && f.usesReady && e.usesAt == ledger {
		f.merchantLast = merchantLast
	}
	return f
}

func (e *Entry) shownSettings() rules.Settings {
	s := e.settings.Get()
	if e.replaced != nil {
		return *e.replaced
	}
	return s
}

func (e *Entry) apply(change func(m *entryFSM, f entryFacts)) {
	if e.isSending() {
		return
	}
	f := ui.Untrack(e.facts)
	m := e.fsm.Peek()
	m.absorb(f, e.Item.Peek(), e.MerchantID.Peek(), e.ToAccountID.Peek())
	change(&m, f)
	m.settle(f)
	e.sync(m, f)
}

func (e *Entry) sync(m entryFSM, f entryFacts) {
	r := m.resolve(f)
	e.Kind.Set(m.kind)
	if r.subcategoryID != e.SubcategoryID.Peek() {
		e.clearItems()
	}
	e.SubcategoryID.Set(r.subcategoryID)
	e.CategoryID.Set(f.categoryOf(m.kind, r.subcategoryID, e.CategoryID.Peek()))
	e.MerchantID.Set(r.merchantID)
	e.Item.Set(r.item)
	e.AccountID.Set(r.accountID)
	e.ToAccountID.Set(r.toAccountID)
	e.Method.Set(r.method)
	e.Amount.project(r.currency, r.amount, r.amountSrc)
	e.Second.project(r.secondCurrency, r.second, r.secondSrc)
	e.SecondActive.Set(e.SecondActive.Peek() && r.hasSecond)
	m.second, m.projected = r.secondSrc, r
	if m.amountCurrency != "" {
		m.amountCurrency = r.currency
	}
	e.fsm.Set(m)
}

func (c *Calculator) project(currency string, amount int64, src fieldSource) {
	switch {
	case src == srcReselectRequired:
	case src.locked():
		c.Currency.Set(currency)
	case src == srcNone:
		c.clearTo(currency)
	default:
		c.setShowing(currency, amount, true)
	}
}

func (e *Entry) refresh() { e.apply(func(*entryFSM, entryFacts) {}) }

func (e *Entry) use(s rules.Settings) {
	e.replaced = nil
	e.settings.Set(ordered(s))
	e.apply(func(m *entryFSM, f entryFacts) {
		m.dropArchived(f)
		e.recallItems(m)
	})
}

func (e *Entry) ChooseKind(k rules.Kind) {
	e.apply(func(m *entryFSM, _ entryFacts) {
		if k != m.kind {
			m.chooseKind(k, e.Editing())
		}
	})
}

func (e *Entry) Press(key CalcKey) {
	if e.isSending() {
		return
	}
	box := ui.Untrack(e.ActiveBox)
	box.Press(key)
	e.apply(func(m *entryFSM, f entryFacts) {
		if box == e.Second {
			m.typeSecond()
		} else {
			m.typeAmount(f)
		}
	})
}

func (e *Entry) ActiveBox() *Calculator {
	if e.SecondActive.Get() && e.HasSecond() {
		return e.Second
	}
	return e.Amount
}

func (e *Entry) ChooseSubcategory(id string) {
	e.apply(func(m *entryFSM, _ entryFacts) { m.chooseSubcategory(id) })
}

func (e *Entry) ChooseAccount(id string) {
	e.apply(func(m *entryFSM, f entryFacts) { m.chooseAccount(id, f) })
}

func (e *Entry) ChooseMethod(method rules.PaymentMethod) {
	e.apply(func(m *entryFSM, _ entryFacts) { m.chooseMethod(method) })
}

func (e *Entry) ChooseMerchant(id string) {
	e.apply(func(m *entryFSM, f entryFacts) { m.chooseMerchant(id, f) })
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
	e.refresh()
}

func (e *Entry) DateLabel() string { return dayLabel(e.Date.Get()) }

func selectableSubcategories(k rules.Kind, s rules.Settings, u rules.Uses, o *original) []rules.Subcategory {
	out := rules.SubcategoriesByUse(k, s.Categories, s.Subcategories, u)
	recorded, ok := o.subcategory(s)
	if ok && recorded.Kind == k && !slices.ContainsFunc(out, func(sub rules.Subcategory) bool { return sub.ID == recorded.ID }) {
		out = append(out, recorded)
	}
	return out
}

func (e *Entry) Subcategories() []Choice {
	return e.SubcategoriesFor(e.Kind.Get())
}

func (e *Entry) SubcategoriesFor(k rules.Kind) []Choice {
	var out []Choice
	for _, s := range selectableSubcategories(k, e.settings.Get(), e.subcategoryUses.Get(), e.original) {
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

func offeredAccounts(s rules.Settings, o *original) []rules.PaymentAccount {
	var out []rules.PaymentAccount
	for _, a := range s.PaymentAccounts {
		if !a.Archived || o.uses(a.ID) {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b rules.PaymentAccount) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (e *Entry) accounts() []rules.PaymentAccount {
	return offeredAccounts(e.settings.Get(), e.original)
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
		e.refresh()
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
	lastRead := e.merchantTagUses.Peek().MerchantLast == nil && a.merchantTagUses.MerchantLast != nil
	if a.usesReady && (!e.usesShown || e.usesAt != a.usesAt || lastRead) {
		e.usesShown, e.usesAt = true, a.usesAt
		e.subcategoryUses.Set(a.subcategoryUses)
		e.merchantTagUses.Set(a.merchantTagUses)
	}
	e.use(a.settingsBase.Peek())
}

func (e *Entry) dropUsage() {
	m := e.fsm.Peek()
	m.globalLast = Preferences{}
	e.fsm.Set(m)
	e.usesShown = false
	e.subcategoryUses.Set(rules.Uses{})
	e.merchantTagUses.Set(rules.MerchantTagUses{})
}

func (e *Entry) dropStore() {
	if e.replaced == nil {
		shown := e.settings.Peek()
		e.replaced = &shown
	}
	e.settings.Set(rules.Settings{})
	e.dropUsage()
	e.clearItems()
}

func (e *Entry) forgetHiddenMerchant() {
	m := e.fsm.Peek()
	m.forgetHiddenMerchant()
	e.fsm.Set(m)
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
