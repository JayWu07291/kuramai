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

	Saving      bool
	Unconfirmed bool
	Error       string

	settings      rules.Settings
	last          Preferences
	paymentChosen bool
	prefilledItem string
	submission    syncer.Submission
	preview       syncer.Preview
}

type Choice struct{ ID, Name string }

func newEntry(today string, last Preferences) *Entry {
	return &Entry{Kind: rules.KindExpense, Keypad: true, Date: today, last: last, Amount: rules.AmountInput{Currency: rules.HomeCurrency}}
}

func (e *Entry) use(s rules.Settings) {
	e.settings = s
	e.fitAccount()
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
}

func (e *Entry) lastUse() LastUse {
	if e.Kind == rules.KindIncome {
		return e.last.LastIncome
	}
	return e.last.LastExpense
}

func (e *Entry) fitMethod() {
	if a, ok := e.account(); ok {
		e.Method = rules.FitMethod(a.IsCash, e.Method)
	}
}

func (e *Entry) fitCategory() {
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
	e.Kind = k
	e.CategoryID, e.SubcategoryID = "", ""
	e.paymentChosen = false
	if k == rules.KindTransfer {
		e.ChooseMerchant("")
	}
	e.fitAccount()
	e.fitCategory()
}

func (e *Entry) Press(key rules.CalcKey) { e.Amount = rules.PressAmount(e.Amount, key) }

func (e *Entry) ChooseCategory(id string) {
	if id != e.CategoryID {
		e.CategoryID, e.SubcategoryID = id, ""
	}
}

func (e *Entry) ChooseSubcategory(id string) { e.SubcategoryID = id }

func (e *Entry) ChooseAccount(id string) {
	e.AccountID, e.paymentChosen = id, true
	e.fitMethod()
}

func (e *Entry) ChooseMethod(m rules.PaymentMethod) { e.Method, e.paymentChosen = m, true }

func (e *Entry) ChooseMerchant(id string) {
	e.MerchantID = id
	if e.Item == e.prefilledItem {
		e.Item = ""
	}
	e.prefilledItem = ""
	p := rules.MerchantPrefill(id, e.settings)
	if i := slices.IndexFunc(e.selectable(), func(s rules.Subcategory) bool { return s.ID == p.SubcategoryID }); i >= 0 {
		s := e.selectable()[i]
		e.CategoryID, e.SubcategoryID = s.CategoryID, s.ID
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
	return rules.SelectableSubcategories(e.Kind, e.settings.Categories, e.settings.Subcategories)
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

func (e *Entry) accounts() []rules.PaymentAccount {
	var out []rules.PaymentAccount
	for _, a := range e.settings.PaymentAccounts {
		if !a.Archived && a.Currency == rules.HomeCurrency {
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
	switch e.Kind {
	case rules.KindTransfer:
		return rules.Transfer{
			Date: e.Date, Item: e.Item, Note: e.Note, FromAccountID: e.AccountID, ToAccountID: e.ToAccountID, Amount: amount, TagIDs: e.TagIDs,
		}
	case rules.KindIncome:
		return rules.Income{
			Date: e.Date, Item: e.Item, MerchantID: e.MerchantID, Note: e.Note, SubcategoryID: e.SubcategoryID,
			PaymentAccountID: e.AccountID, Amount: amount, Currency: e.Amount.Currency, TagIDs: e.TagIDs,
		}
	}
	return rules.Expense{
		Date: e.Date, Item: e.Item, MerchantID: e.MerchantID, Note: e.Note, SubcategoryID: e.SubcategoryID,
		PaymentAccountID: e.AccountID, PaymentMethod: e.Method, Amount: amount, Currency: e.Amount.Currency, TagIDs: e.TagIDs,
	}
}

func (e *Entry) Title() string {
	title := cmp.Or(e.Item, e.SubcategoryName())
	if e.Kind == rules.KindTransfer {
		title = cmp.Or(e.Item, "轉帳")
	}
	return title + " " + FormatAmount(e.Amount.Settle().Amount, e.Amount.Currency)
}

func (e *Entry) prepare(now time.Time) bool {
	settled := e.Amount.Settle()
	switch {
	case settled.Problem != "":
		e.Error = settled.Problem
		return false
	case !settled.HasAmount:
		e.Error = "請輸入完整的金額"
		return false
	}
	sub := syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{
		rules.NewTransaction{TxID: syncer.NewID(), Entry: e.content(settled.Amount), CreatedAt: now},
	}}
	preview, err := syncer.NewPreview(e.settings, sub)
	if err != nil {
		e.Error = errorText(err)
		return false
	}
	e.submission, e.preview = sub, preview
	return true
}

func (e *Entry) start() syncer.Submission {
	e.Saving, e.Error = true, ""
	return e.submission
}

func (e *Entry) failed(err error) {
	e.Saving = false
	var unconfirmed *syncer.UnconfirmedError
	e.Unconfirmed = e.Unconfirmed || errors.As(err, &unconfirmed)
	e.Error = errorText(err)
}

func (a *App) OpenEntry(today string) {
	a.Entry = newEntry(today, a.Preferences)
	a.EntrySettings = Page[rules.Settings]{}
}

func (a *App) CloseEntry() { a.Entry = nil }

func (a *App) EntrySettingsCached(s rules.Settings, ok bool) {
	a.EntrySettings.show(s, ok)
	a.entryUse()
}

func (a *App) EntrySettingsLoading() { a.EntrySettings.load() }

func (a *App) EntrySettingsRead(s rules.Settings, err error) {
	a.relogin(err)
	if a.Phase != PhaseReady {
		return
	}
	a.EntrySettings.finish(s, err)
	a.entryUse()
}

func (a *App) entryUse() {
	if a.Entry != nil && a.EntrySettings.Loaded {
		a.Entry.use(a.EntrySettings.Content)
	}
}

func (a *App) EntrySave(now time.Time, save func(Preferences) error) (syncer.Submission, bool) {
	e := a.Entry
	if e == nil || !e.prepare(now) {
		return syncer.Submission{}, false
	}
	a.remember(e, save)
	if !slices.Contains(a.Unsent, e) {
		a.Unsent = append(a.Unsent, e)
	}
	a.Entry = nil
	sub := e.start()
	a.redraw()
	return sub, true
}

func (a *App) EntrySent(id string, err error) (syncer.Preview, bool) {
	a.relogin(err)
	i := slices.IndexFunc(a.Unsent, func(e *Entry) bool { return e.Saving && e.submission.ID == id })
	if i < 0 {
		return syncer.Preview{}, false
	}
	e := a.Unsent[i]
	a.Accounts.reopen()
	if err != nil {
		e.failed(err)
		a.redraw()
		return syncer.Preview{}, false
	}
	a.Unsent = slices.Delete(a.Unsent, i, i+1)
	a.month = e.preview.Month(a.month, a.Month)
	a.accounts = e.preview.Accounts(a.accounts)
	a.redraw()
	return e.preview, true
}

func (a *App) SentMonthCached(p syncer.Preview, m syncer.Month, ok bool) {
	if !ok || !p.In(m) {
		a.Home.reopen()
		return
	}
	a.month = m
	a.redraw()
}

func (a *App) Failed() []*Entry {
	var out []*Entry
	for _, e := range a.Unsent {
		if !e.Saving {
			out = append(out, e)
		}
	}
	return out
}

func (a *App) SendAgain(e *Entry) syncer.Submission {
	sub := e.start()
	a.redraw()
	return sub
}

func (a *App) EditUnsent(e *Entry) {
	a.Entry = e
	a.EntrySettings = Page[rules.Settings]{}
}

func (a *App) DropUnsent(e *Entry) {
	a.Unsent = slices.DeleteFunc(a.Unsent, func(x *Entry) bool { return x == e })
	a.redraw()
}

func (a *App) remember(e *Entry, save func(Preferences) error) {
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
