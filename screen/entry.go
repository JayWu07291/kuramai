package screen

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type Entry struct {
	Kind          rules.Kind
	Amount        rules.AmountInput
	Keypad        bool
	CategoryID    string
	SubcategoryID string
	MerchantID    string
	Item, Note    string
	AccountID     string
	ToAccountID   string
	Method        rules.PaymentMethod
	Date          string
	TagIDs        []string

	Second       rules.AmountInput
	SecondActive bool

	Error string

	AskingDelete bool

	Items Page[rules.ItemUsage]

	original      *original
	settings      rules.Settings
	last          Preferences
	paymentChosen bool
	prefilledItem string
	currency      string
	fx            entryFx
	today         string
	itemsFor      string
	filled        *filledAmount
	global        map[rules.Kind]LastUse

	uses              rules.SubcategoryUses
	usesShown         bool
	subcategoryChosen bool

	shortcut *shortcut
}

type Choice struct{ ID, Name string }

func newEntry(today string, last Preferences) *Entry {
	return &Entry{Kind: rules.KindExpense, Keypad: true, Date: today, today: today, last: last, Amount: rules.AmountInput{Currency: rules.HomeCurrency}, currency: rules.HomeCurrency}
}

func (e *Entry) use(s rules.Settings) {
	e.settings = ordered(s)
	e.fitAccount()
	e.useShortcut()
	e.fitCategory()
}

func (e *Entry) fitAccount() {
	if !e.paymentChosen {
		last := e.lastUse()
		e.AccountID, e.Method = last.PaymentAccountID, last.PaymentMethod
	}
	if _, ok := e.account(); !ok {
		e.AccountID = ""
		if accounts := e.accounts(); len(accounts) > 0 && !e.paymentChosen {
			e.AccountID = accounts[0].ID
		}
	}
	e.fitMethod()
	e.fit()
}

func (e *Entry) lastUse() LastUse {
	last := e.last.LastExpense
	if e.Kind == rules.KindIncome {
		last = e.last.LastIncome
	}
	if slices.ContainsFunc(e.accounts(), func(a rules.PaymentAccount) bool { return a.ID == last.PaymentAccountID }) {
		return last
	}
	if global, ok := e.global[e.Kind]; ok {
		return global
	}
	return last
}

func (e *Entry) fitMethod() {
	if a, ok := e.account(); ok {
		e.Method = rules.FitMethod(a.IsCash, e.Method)
	}
}

func (e *Entry) fitCategory() {
	if !e.Editing() && !e.subcategoryChosen {
		if s, ok := rules.MostUsedSubcategory(e.Kind, e.settings.Categories, e.settings.Subcategories, e.uses); ok {
			e.CategoryID = s.CategoryID
			e.setSubcategory(s.ID)
			return
		}
	}
	if slices.ContainsFunc(e.Categories(), func(c Choice) bool { return c.ID == e.CategoryID }) {
		return
	}
	e.CategoryID = ""
	if c := e.Categories(); len(c) > 0 {
		e.CategoryID = c[0].ID
	}
}

func (e *Entry) ChooseKind(k rules.Kind) {
	if k == e.Kind {
		return
	}
	e.Kind, e.shortcut = k, nil
	e.forgetItems()
	e.CategoryID, e.SubcategoryID = "", ""
	e.Item, e.prefilledItem = "", ""
	e.paymentChosen, e.subcategoryChosen = e.Editing(), false
	if k == rules.KindTransfer {
		e.MerchantID = ""
	}
	e.fitAccount()
	e.fitCategory()
}

func (e *Entry) Press(key rules.CalcKey) { pressAmount(e.activeBox(), key) }

func (e *Entry) activeBox() *rules.AmountInput {
	if e.SecondActive && e.HasSecond() {
		return &e.Second
	}
	return &e.Amount
}

func (e *Entry) ChooseCategory(id string) {
	if id != e.CategoryID {
		e.CategoryID = id
		e.ChooseSubcategory("")
	}
}

func (e *Entry) ChooseSubcategory(id string) {
	e.subcategoryChosen = true
	e.setSubcategory(id)
}

func (e *Entry) setSubcategory(id string) {
	if id != e.SubcategoryID {
		e.forgetItems()
	}
	e.SubcategoryID = id
}

func (e *Entry) ChooseAccount(id string) {
	e.AccountID, e.paymentChosen, e.shortcut = id, true, nil
	e.fitMethod()
	e.fit()
}

func (e *Entry) ChooseMethod(m rules.PaymentMethod) {
	e.Method, e.paymentChosen, e.shortcut = m, true, nil
	e.fit()
}

func (e *Entry) ChooseMerchant(id string) {
	e.MerchantID = id
	if e.Editing() {
		return
	}
	if e.Item == e.prefilledItem {
		e.Item = ""
	}
	e.prefilledItem = ""
	p := rules.MerchantPrefill(id, e.settings)
	if i := slices.IndexFunc(e.selectable(), func(s rules.Subcategory) bool { return s.ID == p.SubcategoryID }); i >= 0 {
		s := e.selectable()[i]
		e.CategoryID, e.subcategoryChosen = s.CategoryID, true
		e.setSubcategory(s.ID)
	}
	if slices.ContainsFunc(e.accounts(), func(a rules.PaymentAccount) bool { return a.ID == p.PaymentAccountID }) {
		e.ChooseAccount(p.PaymentAccountID)
	}
	if p.Item != "" && e.Item == "" {
		e.Item, e.prefilledItem = p.Item, p.Item
	}
}

func (e *Entry) ToggleTag(id string) {
	if i := slices.Index(e.TagIDs, id); i >= 0 {
		e.TagIDs = slices.Delete(slices.Clone(e.TagIDs), i, i+1)
		return
	}
	e.TagIDs = append(slices.Clone(e.TagIDs), id)
}

func (e *Entry) ShiftDate(days int) {
	if d, err := time.Parse(time.DateOnly, e.Date); err == nil {
		e.Date = d.AddDate(0, 0, days).Format(time.DateOnly)
	}
}

func (e *Entry) DateLabel() string { return dayLabel(e.Date) }

func (e *Entry) selectable() []rules.Subcategory {
	out := rules.SubcategoriesByUse(e.Kind, e.settings.Categories, e.settings.Subcategories, e.uses)
	recorded, ok := e.recordedSubcategory()
	if ok && recorded.Kind == e.Kind && !slices.ContainsFunc(out, func(s rules.Subcategory) bool { return s.ID == recorded.ID }) {
		out = append(out, recorded)
	}
	return out
}

func (e *Entry) Categories() []Choice {
	used := map[string]bool{}
	for _, s := range e.selectable() {
		used[s.CategoryID] = true
	}
	var out []Choice
	for _, c := range e.settings.Categories {
		if used[c.ID] {
			out = append(out, Choice{c.ID, c.Name})
		}
	}
	return out
}

func (e *Entry) Subcategories() []Choice {
	var out []Choice
	for _, s := range e.selectable() {
		if s.CategoryID == e.CategoryID {
			out = append(out, Choice{s.ID, s.Name})
		}
	}
	return out
}

func (e *Entry) SubcategoryName() string {
	for _, s := range e.Subcategories() {
		if s.ID == e.SubcategoryID {
			return s.Name
		}
	}
	return ""
}

func (e *Entry) SubcategoryIcon(id string) string {
	i := slices.IndexFunc(e.settings.Subcategories, func(s rules.Subcategory) bool { return s.ID == id })
	if i < 0 {
		return ""
	}
	return e.settings.Subcategories[i].Icon
}

func (e *Entry) accounts() []rules.PaymentAccount {
	var out []rules.PaymentAccount
	for _, a := range e.settings.PaymentAccounts {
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
	if i := slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.ID == e.AccountID }); i >= 0 {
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
	if a, ok := e.account(); ok && e.Kind == rules.KindExpense {
		return rules.AllowedMethods(a.IsCash)
	}
	return nil
}

func (e *Entry) Merchants() []Choice {
	var out []Choice
	for _, m := range e.settings.Merchants {
		out = append(out, Choice{m.ID, m.Name})
	}
	return out
}

func (e *Entry) Tags() []Choice {
	var out []Choice
	for _, t := range e.settings.Tags {
		out = append(out, Choice{t.ID, t.Name})
	}
	return out
}

func (e *Entry) Total() (text, problem string) {
	settled := e.Amount.Settle()
	if rules.HasOperator(e.Amount.Expr) && settled.HasAmount && settled.Problem == "" {
		text = FormatAmount(settled.Amount, e.Amount.Currency)
	}
	if settled.Problem != "" && e.Amount.Expr != "" && rules.HasOperator(e.Amount.Expr) {
		problem = settled.Problem
	}
	return text, problem
}

func (e *Entry) content(amount int64) rules.Entry {
	item := e.itemToSave()
	switch e.Kind {
	case rules.KindTransfer:
		return rules.Transfer{
			Date: e.Date, Item: item, Note: e.Note, FromAccountID: e.AccountID, ToAccountID: e.ToAccountID,
			Amount: amount, ToAmount: e.secondAmount(), TagIDs: e.TagIDs,
		}
	case rules.KindIncome:
		return rules.Income{
			Date: e.Date, Item: item, MerchantID: e.MerchantID, Note: e.Note, SubcategoryID: e.SubcategoryID,
			PaymentAccountID: e.AccountID, Amount: amount, Currency: e.Amount.Currency, TagIDs: e.TagIDs,
		}
	}
	return rules.Expense{
		Date: e.Date, Item: item, MerchantID: e.MerchantID, Note: e.Note, SubcategoryID: e.SubcategoryID,
		PaymentAccountID: e.AccountID, PaymentMethod: e.Method, Amount: amount, Currency: e.Amount.Currency,
		HomeAmount: e.secondAmount(), TagIDs: e.TagIDs,
	}
}

func (e *Entry) title() string {
	title := cmp.Or(e.itemToSave(), e.SubcategoryName())
	if e.Kind == rules.KindTransfer {
		title = cmp.Or(e.itemToSave(), "轉帳")
	}
	return title + " " + FormatAmount(e.Amount.Settle().Amount, e.Amount.Currency)
}

func (e *Entry) submit(now time.Time) (syncer.Submission, syncer.Preview, error) {
	settled := e.Amount.Settle()
	if untyped := e.Amount.Expr == "" && e.Amount.Last == nil; untyped {
		settled = rules.Settled{Amount: 0, HasAmount: true}
	}
	switch {
	case settled.Problem != "":
		return syncer.Submission{}, syncer.Preview{}, errors.New(settled.Problem)
	case !settled.HasAmount:
		return syncer.Submission{}, syncer.Preview{}, errors.New("請輸入完整的金額")
	}
	if e.HasSecond() {
		second := e.Second.Settle()
		switch {
		case second.Problem != "":
			return syncer.Submission{}, syncer.Preview{}, errors.New(second.Problem)
		case !second.HasAmount:
			return syncer.Submission{}, syncer.Preview{}, errors.New("請輸入" + e.SecondLabel())
		}
	}
	content := e.content(settled.Amount)
	if e.Editing() {
		tx := e.original.tx
		return e.prepare(rules.EditTransaction{TxID: tx.ID, Entry: content, SeenVersion: tx.Version}, tx)
	}
	return e.prepare(rules.NewTransaction{TxID: syncer.NewID(), Entry: content, CreatedAt: now})
}

func (e *Entry) prepare(c rules.Change, seen ...rules.StoredTransaction) (syncer.Submission, syncer.Preview, error) {
	sub := syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{c}}
	preview, err := syncer.NewPreview(e.settings, sub, seen...)
	return sub, preview, err
}

func (a *App) OpenEntry(today string) {
	a.openEntry(newEntry(today, a.Preferences), nil)
}

func (a *App) openEntry(e *Entry, failed *Outgoing) {
	if e.today == "" {
		e.today = a.today
	}
	a.Entry, a.editing = e, failed
	a.EntrySettings = Page[rules.Settings]{}
	a.entryFx()
}

func (a *App) CloseEntry() { a.Entry, a.editing = nil, nil }

func (a *App) EntrySettingsCached(s rules.Settings, ok bool) {
	a.EntrySettings.show(s, ok)
	if ok {
		a.settingsRead(s)
	}
	a.entryUse()
}

func (a *App) EntrySettingsLoading() { a.EntrySettings.load() }

func (a *App) EntrySettingsRead(s rules.Settings, err error) {
	a.reloginOrUpdate(err)
	if a.Phase != PhaseReady {
		return
	}
	a.EntrySettings.finish(s, err)
	if err == nil {
		a.settingsRead(s)
	}
	a.entryUse()
}

func (a *App) entryUse() {
	if a.Entry != nil && a.EntrySettings.Loaded {
		a.Entry.use(a.EntrySettings.Content)
	}
}

func (a *App) remember(e *Entry, save func(Preferences) error) {
	if e.Editing() {
		return
	}
	p := a.Preferences
	switch e.Kind {
	case rules.KindExpense:
		p.LastExpense = LastUse{e.AccountID, e.Method}
	case rules.KindIncome:
		p.LastIncome = LastUse{PaymentAccountID: e.AccountID}
	}
	if p == a.Preferences {
		return
	}
	a.keep(p, save)
}

func (a *App) keep(p Preferences, save func(Preferences) error) {
	a.Preferences, a.PreferencesError = p, ""
	if err := save(p); err != nil {
		a.PreferencesError = err.Error()
	}
}
