package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
)

const (
	maxIDLength       = 128
	transactionLabel  = "交易"
	assumedCostPrefix = "\x00assumed-cost-"
)

type conflictError struct{ msg string }

func (e conflictError) Error() string { return e.msg }

func notFound(label, id string) error {
	return fmt.Errorf("找不到%s %q：%w", label, id, view.ErrNotFound)
}

type draft struct {
	store   *ledger.Store
	now     time.Time
	rand    io.Reader
	version int64
	bound   bool
	set     rules.Settings
	rates   map[rules.RateDay]rules.Rate
	opened  map[string]bool
	claimed map[string]bool
	changes []rules.Change
}

type draftedOperation struct {
	id         string
	replay     *view.TransactionView
	backfilled []string
}

func (c *cli) newDraft(ctx context.Context, store *ledger.Store, manual map[rules.RateDay]rules.Rate) (*draft, error) {
	set, stamp, err := store.ReadSettings(ctx)
	if err != nil {
		return nil, err
	}
	return &draft{
		store: store, now: c.d.now(), rand: c.d.rand, version: stamp.Version, set: set, rates: manual,
		opened: map[string]bool{}, claimed: map[string]bool{},
	}, nil
}

func checkNewID(given *string, label string) error {
	if given == nil {
		return nil
	}
	id := *given
	switch {
	case strings.TrimSpace(id) == "":
		return usageErrorf("%s的 id 不得是空字串，要自動產生時請省略 id", label)
	case !utf8.ValidString(id) || strings.ContainsFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		return usageErrorf("%s的 id 不得包含空白或控制字元", label)
	case len(id) > maxIDLength:
		return usageErrorf("%s的 id 最多 %d 個位元組", label, maxIDLength)
	case strings.HasPrefix(id, rules.OpeningTxID("")):
		return usageErrorf("%s的 id 不得使用期初餘額專用的前綴 %s", label, rules.OpeningTxID(""))
	}
	return nil
}

func (d *draft) claim(label, id string) error {
	if strings.TrimSpace(id) == "" {
		return usageErrorf("必須指定%s的 id", label)
	}
	key := label + "\x00" + id
	if d.claimed[key] {
		return usageErrorf("同一批操作不得重複異動%s %q", label, id)
	}
	d.claimed[key] = true
	return nil
}

func (d *draft) newID(label string, given *string) (string, error) {
	if given == nil {
		id, err := randomUUIDv4(d.rand)
		if err != nil {
			return "", err
		}
		return id, d.claim(label, id)
	}
	if err := checkNewID(given, label); err != nil {
		return "", err
	}
	d.bound = true
	return *given, d.claim(label, *given)
}

func (d *draft) assemble(c rules.Change, seen ...rules.TransactionRow) (rules.Ledger, rules.Commit, error) {
	for _, a := range d.set.PaymentAccounts {
		if a.Kind == rules.AccountInvestment {
			seen = append(seen, rules.TransactionRow{
				ID: assumedCostPrefix + a.ID, Kind: rules.KindOpeningBalance, AccountID: a.ID, AccountDelta: math.MaxInt64 / 4,
			})
		}
	}
	l := rules.NewLedger(0, d.set).WithTransactions(seen...)
	commit, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{c}, Now: d.now})
	return l, commit, err
}

func (d *draft) saveSettings(c rules.Change) error {
	l, commit, err := d.assemble(c)
	if err != nil {
		return err
	}
	d.set = l.Apply(commit, 0).Settings()
	d.changes = append(d.changes, c)
	return nil
}

func (d *draft) saveTransaction(c rules.Change, seen ...rules.TransactionRow) error {
	_, _, err := d.assemble(c, seen...)
	var missing *rules.MissingError
	if err != nil && !errors.As(err, &missing) {
		return err
	}
	d.changes = append(d.changes, c)
	return nil
}

func readTransactionAt(ctx context.Context, store *ledger.Store, id string, version int64) (view.TransactionView, error) {
	tv, stamp, err := store.ReadTransaction(ctx, id)
	if err != nil {
		return view.TransactionView{}, err
	}
	if stamp.Version != version {
		return view.TransactionView{}, versionConflict(stamp.Version, version)
	}
	return tv, nil
}

func (d *draft) existingTransaction(ctx context.Context, id string) (rules.TransactionRow, error) {
	if err := d.claim(transactionLabel, id); err != nil {
		return rules.TransactionRow{}, err
	}
	d.bound = true
	tv, err := readTransactionAt(ctx, d.store, id, d.version)
	return tv.Row, err
}

func (d *draft) decode(row rules.TransactionRow) (rules.Entry, error) {
	account, _ := accountSettings.find(d.set, row.AccountID)
	return rules.DecodeRow(row, account.Currency)
}

func (d *draft) records(stored rules.TransactionRow, submitted rules.Entry) bool {
	_, commit, err := d.assemble(rules.EditTransaction{TxID: stored.ID, Entry: submitted}, stored)
	if err != nil || len(commit.Rows.UpdateTransactions) != 1 {
		return false
	}
	before, beforeErr := d.decode(stored)
	after, afterErr := d.decode(commit.Rows.UpdateTransactions[0])
	return beforeErr == nil && afterErr == nil && reflect.DeepEqual(before, after)
}

func (d *draft) keepsManualRate(stored rules.TransactionRow) bool {
	currency := stored.OrigCurrency
	if stored.Kind == rules.KindTransfer {
		if stored.ToOrigCurrency == nil {
			return true
		}
		if currency == rules.HomeCurrency {
			currency = *stored.ToOrigCurrency
		}
	}
	manual, given := d.rates[rules.RateDay{Currency: currency, Date: stored.Date}]
	return !given || (stored.MarketRate != nil && *stored.MarketRate == manual)
}

func (d *draft) addTransaction(ctx context.Context, given *string, e rules.Entry) (draftedOperation, error) {
	id, err := d.newID(transactionLabel, given)
	if err != nil {
		return draftedOperation{}, err
	}
	if given != nil {
		stored, err := readTransactionAt(ctx, d.store, id, d.version)
		switch {
		case err == nil && d.records(stored.Row, e):
			if !d.keepsManualRate(stored.Row) {
				return draftedOperation{}, conflictError{fmt.Sprintf("交易 ID %q 已存在，但帳本裡的市場匯率和 --rate 指定的不同", id)}
			}
			return draftedOperation{id: id, replay: &stored}, nil
		case err == nil:
			return draftedOperation{}, conflictError{fmt.Sprintf("交易 ID %q 已存在且內容不同", id)}
		case !errors.Is(err, view.ErrNotFound):
			return draftedOperation{}, err
		}
	}
	return draftedOperation{id: id}, d.saveTransaction(rules.NewTransaction{TxID: id, Entry: e, CreatedAt: d.now})
}

func (d *draft) editTransaction(ctx context.Context, req cliproto.TxEditRequest) (draftedOperation, error) {
	stored, err := d.existingTransaction(ctx, req.ID)
	if err != nil {
		return draftedOperation{}, err
	}
	old, err := d.decode(stored)
	if err != nil {
		return draftedOperation{}, err
	}
	e, err := d.entry(req.TxInput, req.SettledHomeAmountMilli.Value)
	if err != nil {
		return draftedOperation{}, err
	}
	if err := d.checkArchived(referencesOf(old), referencesOf(e)); err != nil {
		return draftedOperation{}, err
	}
	if !req.SettledHomeAmountMilli.Set {
		e = keepSettlement(old, e)
	}
	return draftedOperation{id: req.ID}, d.saveTransaction(rules.EditTransaction{TxID: req.ID, Entry: e}, stored)
}

func keepSettlement(old, next rules.Entry) rules.Entry {
	switch next := next.(type) {
	case rules.Expense:
		was, ok := old.(rules.Expense)
		if ok && next.PaymentMethod != rules.MethodEPay && next.PaymentAccountID == was.PaymentAccountID &&
			next.Date == was.Date && next.Currency == was.Currency && next.Amount == was.Amount {
			next.SettledHomeAmount = was.SettledHomeAmount
		}
		return next
	case rules.Income:
		was, ok := old.(rules.Income)
		if ok && next.PaymentAccountID == was.PaymentAccountID && next.Date == was.Date && next.Currency == was.Currency && next.Amount == was.Amount {
			next.SettledHomeAmount = was.SettledHomeAmount
		}
		return next
	}
	return next
}

type references struct {
	accountIDs    []string
	subcategoryID string
}

func referencesOf(e rules.Entry) references {
	switch e := e.(type) {
	case rules.Expense:
		return references{[]string{e.PaymentAccountID}, e.SubcategoryID}
	case rules.Income:
		return references{[]string{e.PaymentAccountID}, e.SubcategoryID}
	case rules.Transfer:
		return references{accountIDs: []string{e.FromAccountID, e.ToAccountID}}
	}
	return references{}
}

func (d *draft) checkArchived(old, next references) error {
	for _, id := range next.accountIDs {
		if err := d.checkArchivedAccount(rules.CodeInvalidPaymentAccount, id, old.accountIDs...); err != nil {
			return err
		}
	}
	return d.checkArchivedSubcategory(next.subcategoryID, old.subcategoryID)
}

func (d *draft) checkArchivedAccount(code rules.ErrorCode, id string, kept ...string) error {
	if a, _ := accountSettings.find(d.set, id); a.Archived && !slices.Contains(kept, id) {
		return &rules.InputError{Code: code, Message: fmt.Sprintf("付款帳戶「%s」已封存，要先取消封存它", a.Name)}
	}
	return nil
}

func (d *draft) checkArchivedSubcategory(id, kept string) error {
	sub, _ := subcategorySettings.find(d.set, id)
	cat, _ := categorySettings.find(d.set, sub.CategoryID)
	if (sub.Archived || cat.Archived) && id != kept {
		return &rules.InputError{Code: rules.CodeInvalidSubcategory, Message: fmt.Sprintf("子類別「%s」或它的主類別已封存，要先取消封存", sub.Name)}
	}
	return nil
}

func (d *draft) checkSelectable(subcategoryID string) error {
	if sub, _ := subcategorySettings.find(d.set, subcategoryID); sub.IsSystem {
		return &rules.InputError{Code: rules.CodeSystemSubcategory, Message: fmt.Sprintf("「%s」是系統子類別，只能由系統記帳，不能自己選", sub.Name)}
	}
	return nil
}

func (d *draft) deleteTransaction(ctx context.Context, id string, only rules.Kind) (draftedOperation, error) {
	stored, err := d.existingTransaction(ctx, id)
	if err != nil {
		return draftedOperation{}, err
	}
	if only != "" && stored.Kind != only {
		return draftedOperation{}, usageErrorf("交易 %q 是%s，不是%s", id, kindLabel(stored.Kind), kindLabel(only))
	}
	return draftedOperation{id: id}, d.saveTransaction(rules.DeleteTransaction{TxID: id}, stored)
}

func (d *draft) editCashCount(ctx context.Context, req cliproto.CashCountEditRequest) (draftedOperation, error) {
	stored, err := d.existingTransaction(ctx, req.ID)
	if err != nil {
		return draftedOperation{}, err
	}
	e, err := d.decode(stored)
	if err != nil {
		return draftedOperation{}, err
	}
	count, ok := e.(rules.CashCount)
	if !ok {
		return draftedOperation{}, usageErrorf("交易 %q 是%s，不是%s", req.ID, kindLabel(stored.Kind), kindLabel(rules.KindCashCount))
	}
	assign(&count.PaymentAccountID, req.AccountID)
	assign(&count.Date, req.Date)
	assign(&count.ActualAmount, req.ActualAmountMilli)
	return draftedOperation{id: req.ID}, d.saveTransaction(rules.EditTransaction{TxID: req.ID, Entry: count}, stored)
}

func (d *draft) setOpeningBalance(ctx context.Context, req cliproto.OpeningBalanceSetRequest) (draftedOperation, error) {
	id := rules.OpeningTxID(req.AccountID)
	opening := rules.OpeningBalance{Date: req.Date, PaymentAccountID: req.AccountID, Amount: *req.AmountMilli}
	stored, err := d.existingTransaction(ctx, id)
	switch {
	case err == nil:
		return draftedOperation{id: id}, d.saveTransaction(rules.EditTransaction{TxID: id, Entry: opening}, stored)
	case errors.Is(err, view.ErrNotFound):
		return draftedOperation{id: id}, d.saveTransaction(rules.NewTransaction{TxID: id, Entry: opening, CreatedAt: d.now})
	default:
		return draftedOperation{}, err
	}
}

func (d *draft) entry(in cliproto.TxInput, settled *int64) (rules.Entry, error) {
	if err := d.checkSelectable(in.SubcategoryID); err != nil {
		return nil, err
	}
	from, hasFrom := accountSettings.find(d.set, in.AccountID)
	currency := cmp.Or(valueOf(in.Currency), from.Currency, rules.HomeCurrency)
	switch in.Kind {
	case cliproto.TxKindExpense:
		return rules.Expense{
			Date: in.Date, Item: in.Item, MerchantID: in.MerchantID, Note: in.Note, SubcategoryID: in.SubcategoryID,
			PaymentAccountID: in.AccountID, PaymentMethod: rules.PaymentMethod(in.PaymentMethod), Amount: *in.AmountMilli, Currency: currency,
			HomeAmount: valueOf(in.HomeAmountMilli), SettledHomeAmount: settled, TagIDs: in.TagIDs,
		}, nil
	case cliproto.TxKindIncome:
		return rules.Income{
			Date: in.Date, Item: in.Item, MerchantID: in.MerchantID, Note: in.Note, SubcategoryID: in.SubcategoryID,
			PaymentAccountID: in.AccountID, Amount: *in.AmountMilli, Currency: currency, SettledHomeAmount: settled, TagIDs: in.TagIDs,
		}, nil
	}
	to, hasTo := accountSettings.find(d.set, in.ToAccountID)
	if hasFrom && hasTo {
		if err := checkTransferKind(in, from, to, d.opened[from.ID]); err != nil {
			return nil, err
		}
	}
	return rules.Transfer{
		Date: in.Date, Item: in.Item, Note: in.Note, FromAccountID: in.AccountID, ToAccountID: in.ToAccountID,
		Amount: *in.AmountMilli, ToAmount: valueOf(in.ToAmountMilli), TagIDs: in.TagIDs,
	}, nil
}

func checkTransferKind(in cliproto.TxInput, from, to rules.PaymentAccount, fromIsNew bool) error {
	rule, err := rules.TransferRule(from, to)
	if err != nil {
		return err
	}
	sale := rule.Mode == rules.ModeInvestSell
	switch {
	case in.Kind == cliproto.TxKindExchange && rule.Mode != rules.ModeExchange:
		return usageErrorf("兌換（exchange）必須在台幣帳戶和外幣帳戶之間")
	case in.Kind == cliproto.TxKindInvestmentSale && !sale:
		return usageErrorf("賣出（investment_sale）必須從投資帳戶轉到它的交割帳戶")
	case sale && in.ToAmountMilli == nil:
		return usageErrorf("賣出必須用 to_amount_milli 提供實收金額")
	case sale && fromIsNew:
		return usageErrorf("同一批新增的投資帳戶不能在同一批賣出，請分成 2 次提交")
	}
	return nil
}

type settingsTable[T any] struct {
	label string
	list  func(rules.Settings) []T
	id    func(T) string
	save  func(T) rules.Change
}

var (
	accountSettings = settingsTable[rules.PaymentAccount]{
		label: "付款帳戶",
		list:  func(s rules.Settings) []rules.PaymentAccount { return s.PaymentAccounts },
		id:    func(a rules.PaymentAccount) string { return a.ID },
		save:  func(a rules.PaymentAccount) rules.Change { return rules.SavePaymentAccount{Account: a} },
	}
	categorySettings = settingsTable[rules.Category]{
		label: "主類別",
		list:  func(s rules.Settings) []rules.Category { return s.Categories },
		id:    func(c rules.Category) string { return c.ID },
		save:  func(c rules.Category) rules.Change { return rules.SaveCategory{Category: c} },
	}
	subcategorySettings = settingsTable[rules.Subcategory]{
		label: "子類別",
		list:  func(s rules.Settings) []rules.Subcategory { return s.Subcategories },
		id:    func(s rules.Subcategory) string { return s.ID },
		save:  func(s rules.Subcategory) rules.Change { return rules.SaveSubcategory{Subcategory: s} },
	}
	merchantSettings = settingsTable[rules.Merchant]{
		label: "店家",
		list:  func(s rules.Settings) []rules.Merchant { return s.Merchants },
		id:    func(m rules.Merchant) string { return m.ID },
		save:  func(m rules.Merchant) rules.Change { return rules.SaveMerchant{Merchant: m} },
	}
	tagSettings = settingsTable[rules.Tag]{
		label: "標籤",
		list:  func(s rules.Settings) []rules.Tag { return s.Tags },
		id:    func(t rules.Tag) string { return t.ID },
		save:  func(t rules.Tag) rules.Change { return rules.SaveTag{Tag: t} },
	}
	recurringSettings = settingsTable[rules.RecurringRule]{
		label: "定期交易",
		list:  func(s rules.Settings) []rules.RecurringRule { return s.RecurringRules },
		id:    func(r rules.RecurringRule) string { return r.ID },
		save:  func(r rules.RecurringRule) rules.Change { return rules.SaveRecurringRule{Rule: r} },
	}
)

func (t settingsTable[T]) find(set rules.Settings, id string) (T, bool) {
	list := t.list(set)
	i := slices.IndexFunc(list, func(v T) bool { return t.id(v) == id })
	if i < 0 {
		var zero T
		return zero, false
	}
	return list[i], true
}

func addSetting[T any](d *draft, t settingsTable[T], given *string, build func(id string) (T, error)) (draftedOperation, error) {
	id, err := d.newID(t.label, given)
	if err != nil {
		return draftedOperation{}, err
	}
	if _, exists := t.find(d.set, id); exists {
		return draftedOperation{}, conflictError{fmt.Sprintf("%s ID %q 已存在", t.label, id)}
	}
	v, err := build(id)
	if err != nil {
		return draftedOperation{}, err
	}
	return draftedOperation{id: id}, d.saveSettings(t.save(v))
}

func existingSetting[T any](d *draft, t settingsTable[T], id string) (T, error) {
	var zero T
	if err := d.claim(t.label, id); err != nil {
		return zero, err
	}
	d.bound = true
	v, ok := t.find(d.set, id)
	if !ok {
		return zero, notFound(t.label, id)
	}
	return v, nil
}

func editSetting[T any](d *draft, t settingsTable[T], id string, edit func(*T) error) (draftedOperation, error) {
	v, err := existingSetting(d, t, id)
	if err != nil {
		return draftedOperation{}, err
	}
	if err := edit(&v); err != nil {
		return draftedOperation{}, err
	}
	return draftedOperation{id: id}, d.saveSettings(t.save(v))
}

func assign[T any](dst *T, given *T) {
	if given != nil {
		*dst = *given
	}
}

func valueOf[T any](p *T) T {
	var v T
	assign(&v, p)
	return v
}

func lastOrder[T any](list []T, order func(T) int) int {
	last := 0
	for _, v := range list {
		last = max(last, order(v))
	}
	return last
}

func defaultAccountIcon(kind rules.AccountKind) string {
	switch kind {
	case rules.AccountCash, rules.AccountICCard:
		return "wallet"
	case rules.AccountInvestment:
		return "trending-up"
	}
	return "landmark"
}

func (d *draft) addAccount(req cliproto.AccountAddRequest) (draftedOperation, error) {
	done, err := addSetting(d, accountSettings, req.ID, func(id string) (rules.PaymentAccount, error) {
		kind := rules.AccountKind(req.Kind)
		a := rules.PaymentAccount{
			ID: id, Name: strings.TrimSpace(req.Name), Kind: kind, Currency: cmp.Or(req.Currency, rules.HomeCurrency),
			SettlementAccountID: req.SettlementAccountID, Icon: cmp.Or(req.Icon, defaultAccountIcon(kind)),
			SortOrder: lastOrder(d.set.PaymentAccounts, func(a rules.PaymentAccount) int { return a.SortOrder }) + 1,
		}
		assign(&a.SortOrder, req.SortOrder)
		return a, nil
	})
	if err != nil {
		return done, err
	}
	d.opened[done.id] = true
	txID := rules.OpeningTxID(done.id)
	if err := d.claim(transactionLabel, txID); err != nil {
		return done, err
	}
	opening := rules.OpeningBalance{Date: cmp.Or(req.OpeningDate, rates.TodayAt(d.now)), PaymentAccountID: done.id, Amount: req.OpeningAmountMilli}
	return done, d.saveTransaction(rules.NewTransaction{TxID: txID, Entry: opening, CreatedAt: d.now})
}

func (d *draft) setAccountArchived(id string, archived bool) (draftedOperation, error) {
	return editSetting(d, accountSettings, id, func(a *rules.PaymentAccount) error {
		if settlement, ok := accountSettings.find(d.set, a.SettlementAccountID); ok && !archived && settlement.Archived {
			return &rules.InputError{Code: rules.CodeInvalidSettlementAccount, Message: fmt.Sprintf("交割帳戶「%s」已封存，要先取消封存它", settlement.Name)}
		}
		a.Archived = archived
		return nil
	})
}

func (d *draft) setCategoryArchived(id string, archived bool) (draftedOperation, error) {
	return editSetting(d, categorySettings, id, func(c *rules.Category) error {
		c.Archived = archived
		return nil
	})
}

func (d *draft) setSubcategoryArchived(id string, archived bool) (draftedOperation, error) {
	return editSetting(d, subcategorySettings, id, func(s *rules.Subcategory) error {
		s.Archived = archived
		return nil
	})
}

func (d *draft) addCategory(req cliproto.CategoryAddRequest) (draftedOperation, error) {
	return addSetting(d, categorySettings, req.ID, func(id string) (rules.Category, error) {
		kind := rules.Kind(req.Kind)
		c := rules.Category{ID: id, Kind: kind, Name: strings.TrimSpace(req.Name), Icon: cmp.Or(req.Icon, "ellipsis")}
		c.SortOrder = lastOrder(d.set.Categories, func(c rules.Category) int {
			if c.Kind != kind {
				return 0
			}
			return c.SortOrder
		}) + 1
		assign(&c.SortOrder, req.SortOrder)
		return c, nil
	})
}

func archivedCategory(c rules.Category) error {
	return &rules.InputError{Code: rules.CodeInvalidCategory, Message: fmt.Sprintf("主類別「%s」已封存，要先取消封存才能把子類別放進去", c.Name)}
}

func (d *draft) addSubcategory(req cliproto.SubcategoryAddRequest) (draftedOperation, error) {
	return addSetting(d, subcategorySettings, req.ID, func(id string) (rules.Subcategory, error) {
		sub, kind, err := parseNewSubcategory(req)
		if err != nil {
			return sub, err
		}
		cat, err := resolveCategory(d.set.Categories, strings.TrimSpace(req.Category), kind)
		if err != nil {
			return sub, err
		}
		d.bound = true
		if cat.Archived {
			return sub, archivedCategory(cat)
		}
		sub.ID, sub.CategoryID, sub.Kind, sub.SortOrder = id, cat.ID, cat.Kind, nextSortOrder(d.set.Subcategories, cat.ID)
		return sub, nil
	})
}

func (d *draft) editSubcategory(req cliproto.SubcategoryEditRequest) (draftedOperation, error) {
	return editSetting(d, subcategorySettings, req.ID, func(s *rules.Subcategory) error {
		if req.Category != nil {
			cat, err := resolveCategory(d.set.Categories, strings.TrimSpace(*req.Category), s.Kind)
			if err != nil {
				return err
			}
			if cat.ID != s.CategoryID {
				if cat.Archived {
					return archivedCategory(cat)
				}
				s.CategoryID, s.SortOrder = cat.ID, nextSortOrder(d.set.Subcategories, cat.ID)
			}
		}
		assign(&s.Name, req.Name)
		assign(&s.Icon, req.Icon)
		assign(&s.Swatch, req.Swatch)
		assign(&s.SortOrder, req.SortOrder)
		return nil
	})
}

func (d *draft) setBudget(req cliproto.BudgetSetRequest) error {
	b := rules.Budget{Total: *req.TotalMilli, ByCategory: map[string]int64{}}
	for _, c := range req.Categories {
		if c.LimitMilli != 0 {
			b.ByCategory[c.CategoryID] = c.LimitMilli
		}
	}
	return d.saveBudget(b)
}

func (d *draft) saveBudget(b rules.Budget) error {
	if err := d.claim("預算", "total"); err != nil {
		return err
	}
	return d.saveSettings(rules.SaveBudget{Budget: b})
}

func (d *draft) addRecurring(req cliproto.RecurringAddRequest) (draftedOperation, error) {
	done, err := addSetting(d, recurringSettings, req.ID, func(id string) (rules.RecurringRule, error) {
		return d.recurringRule(rules.RecurringRule{ID: id, Interval: 1, EndKind: rules.EndNever}, req.RecurringInput)
	})
	if err != nil || !req.BackfillPast {
		return done, err
	}
	rule, _ := recurringSettings.find(d.set, done.id)
	done.backfilled = rules.DueScheduledDates(rule, rates.TodayAt(d.now), nil)
	for _, date := range done.backfilled {
		e, err := rule.EntryOn(date)
		if err != nil {
			return done, err
		}
		txID, err := d.newID(transactionLabel, nil)
		if err != nil {
			return done, err
		}
		d.changes = append(d.changes, rules.NewTransaction{TxID: txID, Entry: e, CreatedAt: d.now, RecurringID: rule.ID, ScheduledDate: date})
	}
	return done, nil
}

func (d *draft) resumeRecurring(id string) (draftedOperation, error) {
	rule, err := existingSetting(d, recurringSettings, id)
	if err != nil {
		return draftedOperation{}, err
	}
	tomorrow := rates.TodayAt(d.now.Add(24 * time.Hour))
	return draftedOperation{id: id}, d.saveSettings(rules.ResumeRecurringRule{ID: id, ResumedFrom: max(tomorrow, rule.StartDate)})
}

func (d *draft) stopRecurring(id string) (draftedOperation, error) {
	if _, err := existingSetting(d, recurringSettings, id); err != nil {
		return draftedOperation{}, err
	}
	return draftedOperation{id: id}, d.saveSettings(rules.StopRecurringRule{ID: id})
}

func canGenerate(r rules.RecurringRule) bool {
	return len(rules.PreviewScheduledDates(r, "0001-01-01", 1, 9998)) > 0
}

func (d *draft) checkArchivedRecurring(old, next rules.RecurringRule) error {
	if !canGenerate(old) && canGenerate(next) {
		old = rules.RecurringRule{}
	}
	return cmp.Or(
		d.checkArchivedAccount(rules.CodeArchivedAccount, next.AccountID, old.AccountID),
		d.checkArchivedAccount(rules.CodeArchivedAccount, next.ToAccountID, old.ToAccountID),
		d.checkArchivedSubcategory(next.SubcategoryID, old.SubcategoryID),
	)
}

func (d *draft) recurringRule(old rules.RecurringRule, in cliproto.RecurringInput) (rules.RecurringRule, error) {
	r := old
	assign(&r.Kind, (*rules.Kind)(in.Kind))
	assign(&r.SubcategoryID, in.SubcategoryID)
	assign(&r.AccountID, in.AccountID)
	assign(&r.ToAccountID, in.ToAccountID)
	assign(&r.PaymentMethod, (*rules.PaymentMethod)(in.PaymentMethod))
	assign(&r.MerchantID, in.MerchantID)
	assign(&r.Item, in.Item)
	assign(&r.Note, in.Note)
	assign(&r.Amount, in.AmountMilli)
	assign(&r.Currency, in.Currency)
	assign(&r.Freq, (*rules.RecurringFreq)(in.Freq))
	assign(&r.Interval, in.Interval)
	assign(&r.YearMonth, in.YearMonth)
	assign(&r.YearDay, in.YearDay)
	assign(&r.StartDate, in.StartDate)
	assign(&r.EndKind, (*rules.RecurringEndKind)(in.EndKind))
	assign(&r.EndDate, in.EndDate)
	assign(&r.EndCount, in.EndCount)
	if in.TagIDs != nil {
		r.TagIDs = in.TagIDs
	}
	if in.Weekdays != nil {
		r.Weekdays = in.Weekdays
	}
	if in.MonthDays != nil {
		r.MonthDays = in.MonthDays
	}
	r.Item, r.Note = strings.TrimSpace(r.Item), strings.TrimSpace(r.Note)

	account, _ := accountSettings.find(d.set, r.AccountID)
	moved := r.AccountID != old.AccountID
	if in.Currency == nil && moved {
		r.Currency = cmp.Or(account.Currency, rules.HomeCurrency)
	}
	if in.PaymentMethod == nil && r.Kind == rules.KindExpense && (moved || r.Kind != old.Kind) {
		r.PaymentMethod = rules.FitMethod(account.Kind, r.PaymentMethod)
	}

	categorized, yearly := r.Kind != rules.KindTransfer, r.Freq == rules.FreqYearly
	for _, f := range []struct {
		name  string
		used  bool
		given bool
		clear func()
	}{
		{"subcategory_id", categorized, given(in.SubcategoryID), func() { r.SubcategoryID = "" }},
		{"merchant_id", categorized, given(in.MerchantID), func() { r.MerchantID = "" }},
		{"currency", categorized, given(in.Currency), func() { r.Currency = "" }},
		{"payment_method", r.Kind == rules.KindExpense, given(in.PaymentMethod), func() { r.PaymentMethod = "" }},
		{"to_account_id", !categorized, given(in.ToAccountID), func() { r.ToAccountID = "" }},
		{"weekdays", r.Freq == rules.FreqWeekly, len(in.Weekdays) > 0, func() { r.Weekdays = nil }},
		{"month_days", r.Freq == rules.FreqMonthly, len(in.MonthDays) > 0, func() { r.MonthDays = nil }},
		{"year_month", yearly, given(in.YearMonth), func() { r.YearMonth = 0 }},
		{"year_day", yearly, given(in.YearDay), func() { r.YearDay = 0 }},
		{"end_date", r.EndKind == rules.EndUntil, given(in.EndDate), func() { r.EndDate = "" }},
		{"end_count", r.EndKind == rules.EndCount, given(in.EndCount), func() { r.EndCount = 0 }},
	} {
		if f.used {
			continue
		}
		if f.given {
			return r, usageErrorf("kind=%s、freq=%s、end_kind=%s 的定期交易不使用 %s", r.Kind, r.Freq, r.EndKind, f.name)
		}
		f.clear()
	}
	if err := d.checkSelectable(r.SubcategoryID); err != nil {
		return r, err
	}
	return r, d.checkArchivedRecurring(old, r)
}

func given[T comparable](p *T) bool {
	var zero T
	return p != nil && *p != zero
}
