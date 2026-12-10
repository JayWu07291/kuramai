package rules

import (
	"fmt"
	"slices"
	"time"
)

const HomeCurrency = "TWD"

type Change interface {
	change()
}

type NewTransaction struct {
	TxID          string
	Entry         Entry
	CreatedAt     time.Time
	RecurringID   string
	ScheduledDate string
}

type EditTransaction struct {
	TxID  string
	Entry Entry
}

type DeleteTransaction struct {
	TxID string
}

func (NewTransaction) change()    {}
func (EditTransaction) change()   {}
func (DeleteTransaction) change() {}

type Commit struct {
	Rows Rows
}

type Rows struct {
	InsertTransactions []TransactionRow
	UpdateTransactions []TransactionRow
	TxTags             map[string][]string
	PaymentAccounts    []PaymentAccount
	Categories         []Category
	Subcategories      []Subcategory
	Tags               []Tag
	Merchants          []Merchant
	RecurringRules     []RecurringRule
	Budget             *Budget
}

type AssembleInput struct {
	Changes []Change
	Now     time.Time
	Rates   Rates
	Ctx     WriteContext
}

type changed struct {
	old    *TransactionRow
	now    TransactionRow
	insert bool
	tags   bool
}

type countJob struct {
	id      string
	entry   *CashCount
	old     *TransactionRow
	created string
	insert  bool
}

func (j countJob) at() position {
	if j.entry != nil {
		return position{date: j.entry.Date, rank: rankOf(KindCashCount), created: j.created, id: j.id}
	}
	return positionOf(*j.old)
}

func (j countJob) account() string {
	if j.entry != nil {
		return j.entry.PaymentAccountID
	}
	return j.old.AccountID
}

func (j countJob) key() BalanceKey {
	switch {
	case j.entry == nil:
		return BalanceKey{AccountID: j.old.AccountID, Date: j.old.Date, ExcludeTxID: j.id}
	case j.insert:
		return BalanceKey{AccountID: j.entry.PaymentAccountID, Date: j.entry.Date}
	}
	return BalanceKey{AccountID: j.entry.PaymentAccountID, Date: j.entry.Date, ExcludeTxID: j.id}
}

type assembly struct {
	l         Ledger
	v         view
	set       *Settings
	rates     Rates
	need      *missing
	stamp     string
	openings  map[string]string
	rows      []changed
	jobs      []countJob
	targets   map[string]bool
	generated []generation
}

func (l Ledger) Assemble(in AssembleInput) (Commit, error) {
	targets, err := checkDuplicates(in.Changes)
	if err != nil {
		return Commit{}, err
	}
	commit := Commit{Rows: Rows{TxTags: map[string][]string{}}}
	set := l.settings
	sc := settings{commit: &commit, set: &set, seen: map[string]bool{}}
	a := &assembly{
		l: l, v: view{l: l, ctx: in.Ctx}, set: &set, rates: in.Rates, need: &missing{},
		stamp: in.Now.UTC().Format(time.RFC3339), openings: map[string]string{}, targets: targets,
	}
	sc.openingDateOf = a.openingOf
	for _, c := range in.Changes {
		switch c := c.(type) {
		case NewTransaction:
			if o, ok := c.Entry.(OpeningBalance); ok {
				a.openings[o.PaymentAccountID] = o.Date
			}
		case EditTransaction:
			if o, ok := c.Entry.(OpeningBalance); ok {
				a.openings[o.PaymentAccountID] = o.Date
			}
		}
	}
	for _, c := range in.Changes {
		var err error
		switch c := c.(type) {
		case NewTransaction:
			err = a.add(c, &sc)
		case EditTransaction:
			err = a.edit(c)
		case DeleteTransaction:
			err = a.remove(c)
		case FillEstimate:
			err = a.fill(c)
		default:
			err = sc.apply(c)
		}
		if err != nil {
			return Commit{}, err
		}
	}
	for _, g := range a.generated {
		if err := sc.advance(g); err != nil {
			return Commit{}, err
		}
	}
	if err := a.checkSales(); err != nil {
		return Commit{}, err
	}
	if err := a.recountCashCounts(); err != nil {
		return Commit{}, err
	}
	if err := a.need.err(); err != nil {
		return Commit{}, err
	}
	if err := a.checkOpenings(); err != nil {
		return Commit{}, err
	}
	for _, r := range a.rows {
		if r.insert {
			commit.Rows.InsertTransactions = append(commit.Rows.InsertTransactions, r.now)
		} else {
			commit.Rows.UpdateTransactions = append(commit.Rows.UpdateTransactions, r.now)
		}
		if r.tags {
			commit.Rows.TxTags[r.now.ID] = slices.Clone(r.now.TagIDs)
		}
	}
	commit.Rows.Merchants = sc.merchantRows()
	commit.Rows.RecurringRules = sc.recurringRows()
	return commit, nil
}

func (a *assembly) usable() usable {
	return usable{Settings: *a.set}
}

func (a *assembly) accounts() map[string]PaymentAccount {
	return accountsByID(*a.set)
}

func (a *assembly) add(c NewTransaction, sc *settings) error {
	if c.CreatedAt.IsZero() {
		return fmt.Errorf("新增的交易 %s 沒有建立時間（CreatedAt）", c.TxID)
	}
	if o, ok := c.Entry.(OpeningBalance); ok && c.TxID != OpeningTxID(o.PaymentAccountID) {
		return fmt.Errorf("期初餘額的 TxID 要是 OpeningTxID(%q)，收到 %s", o.PaymentAccountID, c.TxID)
	}
	if (c.RecurringID == "") != (c.ScheduledDate == "") {
		return fmt.Errorf("新增的交易 %s 的 RecurringID 和 ScheduledDate 要一起給", c.TxID)
	}
	created := c.CreatedAt.UTC().Format(time.RFC3339)
	if cc, ok := c.Entry.(CashCount); ok {
		a.jobs = append(a.jobs, countJob{id: c.TxID, entry: &cc, created: created, insert: true})
		return nil
	}
	u := a.usable()
	if day, ok := marketDayOf(c.Entry, a.accounts()); ok {
		u.rate = a.need.optional(a.rates, day)
	}
	b, err := build(c.Entry, u)
	if err != nil {
		return err
	}
	row := b.row
	row.ID, row.CreatedAt, row.UpdatedAt = c.TxID, created, created
	row.RecurringID, row.ScheduledDate = optional(c.RecurringID), optional(c.ScheduledDate)
	if err := a.checkOpening(row); err != nil {
		return err
	}
	a.rows = append(a.rows, changed{now: row, insert: true, tags: true})
	if c.RecurringID != "" {
		a.generated = append(a.generated, generation{ruleID: c.RecurringID, scheduledDate: c.ScheduledDate})
	}
	if row.MerchantID != nil {
		sc.useMerchant(*row.MerchantID, b.last)
	}
	return nil
}

func (a *assembly) target(id string) (TransactionRow, error) {
	before, ok := a.v.target(id)
	if !ok {
		return TransactionRow{}, fmt.Errorf("找不到交易 %s", id)
	}
	if !before.live() {
		return TransactionRow{}, fmt.Errorf("交易 %s 已經刪除，不能再修改或刪除", id)
	}
	return before, nil
}

func (a *assembly) decode(row TransactionRow) (Entry, error) {
	return DecodeRow(row, a.accounts()[row.AccountID].Currency)
}

func (a *assembly) edit(c EditTransaction) error {
	before, err := a.target(c.TxID)
	if err != nil {
		return err
	}
	if err := checkKindKept(before.Kind, c.Entry); err != nil {
		return err
	}
	old, err := a.decode(before)
	if err != nil {
		return err
	}
	if err := checkAccountKept(before.ID, old, c.Entry); err != nil {
		return err
	}
	if cc, ok := c.Entry.(CashCount); ok {
		a.jobs = append(a.jobs, countJob{id: c.TxID, entry: &cc, old: &before, created: before.CreatedAt})
		return nil
	}
	u := a.usable()
	u.kept = keptOf(old)
	u.rate = a.keptRate(before, old, c.Entry)
	b, err := build(c.Entry, u)
	if err != nil {
		return err
	}
	row := b.row
	row.ID, row.CreatedAt, row.UpdatedAt = before.ID, before.CreatedAt, a.stamp
	row.RecurringID, row.ScheduledDate = before.RecurringID, before.ScheduledDate
	if err := a.checkOpening(row); err != nil {
		return err
	}
	a.rows = append(a.rows, changed{old: &before, now: row, tags: true})
	return nil
}

func (a *assembly) keptRate(before TransactionRow, old, now Entry) *Rate {
	accounts := a.accounts()
	day, ok := marketDayOf(now, accounts)
	if !ok {
		return nil
	}
	if oldDay, had := marketDayOf(old, accounts); had && oldDay == day {
		return before.MarketRate
	}
	return a.need.optional(a.rates, day)
}

func (a *assembly) remove(c DeleteTransaction) error {
	before, err := a.target(c.TxID)
	if err != nil {
		return err
	}
	if before.Kind == KindOpeningBalance {
		return inputError(CodeNotDeletable, "期初餘額不能刪除，要歸零時把金額改成 0")
	}
	row := before
	row.UpdatedAt, row.DeletedAt = a.stamp, &a.stamp
	a.rows = append(a.rows, changed{old: &before, now: row})
	return nil
}

func (a *assembly) fill(c FillEstimate) error {
	before, err := a.target(c.TxID)
	if err != nil {
		return err
	}
	if !before.PendingFill {
		return nil
	}
	e, err := a.decode(before)
	if err != nil {
		return err
	}
	day, ok := marketDayOf(e, a.accounts())
	if !ok {
		return nil
	}
	rate := a.need.required(a.rates, day)
	if rate == nil {
		return nil
	}
	var row TransactionRow
	if before.Kind == KindCashCount {
		row = countRow(before, before.OrigAmount+*before.ActualAmount, rate)
	} else {
		u := a.usable()
		u.replay, u.rate = true, rate
		b, err := build(e, u)
		if err != nil {
			return err
		}
		row = b.row
		row.ID, row.CreatedAt, row.DeletedAt = before.ID, before.CreatedAt, nil
		row.RecurringID, row.ScheduledDate, row.TagIDs = before.RecurringID, before.ScheduledDate, before.TagIDs
	}
	row.UpdatedAt = a.stamp
	a.rows = append(a.rows, changed{old: &before, now: row})
	return nil
}

func (a *assembly) openingOf(accountID string) string {
	if d, ok := a.openings[accountID]; ok {
		return d
	}
	return a.v.openingDate(accountID)
}

func (a *assembly) checkOpening(row TransactionRow) error {
	if row.Kind == KindOpeningBalance {
		return nil
	}
	for _, id := range row.accounts() {
		if opening := a.openingOf(id); opening != "" && row.Date < opening {
			return inputError(CodeBeforeOpeningDate, fmt.Sprintf("%s的開帳日是 %s，交易日不能比它早", a.accounts()[id].Name, opening))
		}
	}
	return nil
}

func (a *assembly) checkOpenings() error {
	for _, r := range a.rows {
		if r.now.Kind != KindOpeningBalance || !r.now.live() {
			continue
		}
		id := r.now.AccountID
		earliest := a.v.earliestLive(id)
		for _, other := range a.rows {
			if other.now.Kind != KindOpeningBalance && other.now.live() && slices.Contains(other.now.accounts(), id) && (earliest == "" || other.now.Date < earliest) {
				earliest = other.now.Date
			}
		}
		if earliest != "" && r.now.Date > earliest {
			return inputError(CodeOpeningAfterTransaction, fmt.Sprintf("%s最早的交易在 %s，開帳日不能比它晚", a.accounts()[id].Name, earliest))
		}
	}
	return nil
}

func checkDuplicates(changes []Change) (map[string]bool, error) {
	seen := map[string]bool{}
	for _, c := range changes {
		var id string
		switch c := c.(type) {
		case NewTransaction:
			id = c.TxID
		case EditTransaction:
			id = c.TxID
		case DeleteTransaction:
			id = c.TxID
		case FillEstimate:
			id = c.TxID
		default:
			continue
		}
		if seen[id] {
			return nil, fmt.Errorf("交易 %s 在這次送出中出現 2 次", id)
		}
		seen[id] = true
	}
	return seen, nil
}

func keptOf(old Entry) map[string]bool {
	kept := map[string]bool{}
	switch e := old.(type) {
	case Expense:
		kept[e.PaymentAccountID], kept[e.SubcategoryID] = true, true
	case Income:
		kept[e.PaymentAccountID], kept[e.SubcategoryID] = true, true
	case Transfer:
		kept[e.FromAccountID], kept[e.ToAccountID] = true, true
	case CashCount:
		kept[e.PaymentAccountID] = true
	}
	return kept
}

func checkKindKept(before Kind, e Entry) error {
	after := e.kind()
	if before == KindIncome {
		before = KindExpense
	}
	if after == KindIncome {
		after = KindExpense
	}
	if before == after {
		return nil
	}
	if (before == KindTransfer || after == KindTransfer) && (before == KindExpense || after == KindExpense) {
		return inputError(CodeKindChanged, "轉帳不能改成支出或收入，支出和收入也不能改成轉帳")
	}
	return inputError(CodeKindChanged, "盤點和期初餘額不能改成別種交易，別種交易也不能改成它們")
}

func checkAccountKept(txID string, old, e Entry) error {
	switch e := e.(type) {
	case CashCount:
		if before, ok := old.(CashCount); ok && before.PaymentAccountID != e.PaymentAccountID {
			return inputError(CodeInvalidPaymentAccount, "盤點不能換到別的付款帳戶")
		}
	case OpeningBalance:
		if txID != OpeningTxID(e.PaymentAccountID) {
			return inputError(CodeInvalidPaymentAccount, "期初餘額不能換到別的付款帳戶")
		}
	}
	return nil
}
