package rules

import (
	"encoding/json"
	"fmt"
	"time"
)

const HomeCurrency = "TWD"

type Change interface {
	change()
}

type NewTransaction struct {
	TxID      string
	Entry     Entry
	CreatedAt time.Time
}

type EditTransaction struct {
	TxID        string
	Entry       Entry
	SeenVersion int
}

type DeleteTransaction struct {
	TxID        string
	SeenVersion int
}

func (NewTransaction) change()    {}
func (EditTransaction) change()   {}
func (DeleteTransaction) change() {}

type Commit struct {
	Targets []Target `json:"targets"`
	Rows    Rows     `json:"rows"`
}

type Target struct {
	TxID    string `json:"txId"`
	Version *int   `json:"version"`
}

type Rows struct {
	Transactions    []TransactionRow    `json:"transactions"`
	Postings        []PostingRow        `json:"postings"`
	AuditLog        []AuditRow          `json:"audit_log"`
	PaymentAccounts []PaymentAccountRow `json:"payment_accounts"`
	Categories      []CategoryRow       `json:"categories"`
	Subcategories   []SubcategoryRow    `json:"subcategories"`
	Tags            []TagRow            `json:"tags"`
	ItemPreferences []ItemPreferenceRow `json:"item_preferences"`
	Merchants       []MerchantRow       `json:"merchants"`
}

type TransactionRow struct {
	ID            string          `json:"id"`
	Kind          string          `json:"kind"`
	Date          string          `json:"date"`
	Item          string          `json:"item"`
	MerchantID    *string         `json:"merchant_id"`
	Note          *string         `json:"note"`
	PaymentMethod *PaymentMethod  `json:"payment_method"`
	CreatedAt     string          `json:"created_at"`
	UpdatedAt     string          `json:"updated_at"`
	DeletedAt     *string         `json:"deleted_at"`
	ActualAmount  *int64          `json:"actual_amount"`
	Input         json.RawMessage `json:"input"`
	PendingFill   bool            `json:"pending_fill"`
}

type PostingRow struct {
	TxID             string   `json:"tx_id"`
	PaymentAccountID *string  `json:"payment_account_id"`
	SubcategoryID    *string  `json:"subcategory_id"`
	Amount           int64    `json:"amount"`
	OrigCurrency     *string  `json:"orig_currency"`
	OrigAmount       *int64   `json:"orig_amount"`
	FxRate           *float64 `json:"fx_rate"`
	IsEstimate       bool     `json:"is_estimate"`
}

func (l Ledger) Assemble(in AssembleInput) (Commit, error) {
	if err := checkDuplicates(in.Changes); err != nil {
		return Commit{}, err
	}
	if err := l.checkTargets(in.Changes); err != nil {
		return Commit{}, err
	}
	commit := Commit{Targets: []Target{}, Rows: Rows{
		Transactions: []TransactionRow{}, Postings: []PostingRow{}, AuditLog: []AuditRow{},
		PaymentAccounts: []PaymentAccountRow{}, Categories: []CategoryRow{}, Subcategories: []SubcategoryRow{},
		Tags: []TagRow{}, ItemPreferences: []ItemPreferenceRow{}, Merchants: []MerchantRow{},
	}}
	stamp := in.Now.UTC().Format(time.RFC3339)
	rates := in.Rates
	set := l.settings
	settingsChanges := settings{commit: &commit, set: &set, at: stamp, seen: map[string]bool{}}
	work := l.clone()
	check := func() usable { return usable{Settings: set, openings: work.openingOf} }
	var steps []step
	for _, c := range in.Changes {
		var err error
		switch c := c.(type) {
		case NewTransaction:
			created := c.CreatedAt.UTC().Format(time.RFC3339)
			u := check()
			day, fresh := marketDayOf(c.Entry, accountsByID(set))
			if fresh {
				u.rate = rates.lookup(day)
			}
			var b built
			if b, err = checkNew(c, u); err == nil {
				work.txs[c.TxID] = StoredTransaction{TransactionRow: b.row(c.TxID, created, created)}
				steps = append(steps, step{op: opNew, id: c.TxID, created: created, day: day, fresh: fresh})
				settingsChanges.useMerchant(b)
			}
		case EditTransaction:
			before := l.txs[c.TxID]
			var e edited
			if e, err = checkEdit(before, c.Entry, check(), rates); err == nil {
				work.txs[c.TxID] = StoredTransaction{TransactionRow: e.b.row(c.TxID, before.CreatedAt, stamp), Version: before.Version}
				steps = append(steps, step{op: opEdit, id: c.TxID, before: before, old: e.old, day: e.day, fresh: e.fresh})
			}
		case DeleteTransaction:
			before := l.txs[c.TxID]
			if err = checkDelete(before); err == nil {
				row := before.TransactionRow
				row.UpdatedAt, row.DeletedAt = stamp, &stamp
				work.txs[c.TxID] = StoredTransaction{TransactionRow: row, Version: before.Version, Postings: before.Postings}
				steps = append(steps, step{op: opDelete, id: c.TxID, before: before})
			}
		case FillEstimate:
			before := l.txs[c.TxID]
			if err = checkNotDeleted(before); err == nil {
				steps = append(steps, step{op: opFill, id: c.TxID, before: before})
			}
		default:
			err = settingsChanges.apply(c)
		}
		if err != nil {
			return Commit{}, err
		}
	}
	commit.Rows.Merchants = settingsChanges.merchantRows()
	results, err := work.replayChanges(l, steps, set, rates)
	if err != nil {
		return Commit{}, err
	}
	result := map[string]built{}
	for _, r := range results {
		result[r.id] = r.b
	}
	auditFor := func(reason string) audit { return audit{reason, in.Actor, stamp} }
	sent := map[string]bool{}
	for _, s := range steps {
		sent[s.id] = true
		b := result[s.id]
		switch s.op {
		case opNew:
			commit.Targets = append(commit.Targets, Target{TxID: s.id, Version: nil})
			commit.Rows.Transactions = append(commit.Rows.Transactions, b.row(s.id, s.created, s.created))
			commit.Rows.Postings = append(commit.Rows.Postings, b.postingsOf(s.id)...)
			commit.Rows.AuditLog = append(commit.Rows.AuditLog, auditChanges(s.id, nil, b.finalSnapshot(commit, s.id), auditFor(reasonNew))...)
		case opEdit:
			old, err := s.before.snapshot(s.old, set.PaymentAccounts)
			if err != nil {
				return Commit{}, err
			}
			commit.Targets = append(commit.Targets, targetOf(s.before))
			commit.Rows.Transactions = append(commit.Rows.Transactions, b.row(s.id, s.before.CreatedAt, stamp))
			commit.Rows.Postings = append(commit.Rows.Postings, b.postingsOf(s.id)...)
			commit.Rows.AuditLog = append(commit.Rows.AuditLog, auditChanges(s.id, old, b.finalSnapshot(commit, s.id), auditFor(reasonEdit))...)
		case opDelete:
			deleteInto(&commit, s.before, auditFor(reasonDelete))
		case opFill:
			addRevalued(&commit, s.before, b, auditFor(reasonFill))
		}
	}
	for _, r := range results {
		if !sent[r.id] {
			addRevalued(&commit, l.txs[r.id], r.b, auditFor(reasonFxCost))
		}
	}
	return commit, nil
}

type stepOp int

const (
	opNew stepOp = iota
	opEdit
	opDelete
	opFill
)

type step struct {
	op      stepOp
	id      string
	created string
	before  StoredTransaction
	old     Entry
	day     RateDay
	fresh   bool
}

func (w Ledger) replayChanges(l Ledger, steps []step, set Settings, rates Rates) ([]walked, error) {
	accounts := accountsByID(set)
	sc := &scope{currencies: map[string]bool{}, accounts: map[string]bool{}}
	touch := func(e Entry) {
		for _, id := range accountsOf(e) {
			a := accounts[id]
			if a.Currency != "" && a.Currency != HomeCurrency {
				sc.currencies[a.Currency] = true
			}
			if a.IsCash {
				sc.accounts[id] = true
			}
		}
	}
	need := &missing{}
	adopt, target, fresh, filled := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]*float64{}
	for _, s := range steps {
		if s.op != opNew {
			old := s.old
			if old == nil {
				var err error
				if old, err = Decode(s.before); err != nil {
					return nil, err
				}
			}
			touch(old)
			if day, ok := marketDayOf(old, accounts); ok && s.op == opFill && s.before.PendingFill {
				if rate := need.required(rates, day); rate != nil {
					filled[s.id] = rate
				}
			}
		}
		if s.fresh {
			fresh[s.id] = true
			if rates.lookup(s.day) == nil && !rates.unavailable(s.day) {
				need.rate(s.day, false)
			}
		}
		if s.op == opNew || s.op == opEdit {
			e, err := Decode(w.txs[s.id])
			if err != nil {
				return nil, err
			}
			touch(e)
			target[s.id] = true
		}
		if s.op != opDelete {
			adopt[s.id] = true
		}
	}
	for c := range sc.currencies {
		if !l.currencies[c] {
			need.currency(c)
		}
	}
	for a := range sc.accounts {
		if !l.accounts[a] {
			need.account(a)
		}
	}
	if err := need.err(); err != nil {
		return nil, err
	}
	for _, a := range set.PaymentAccounts {
		if a.IsCash && sc.currencies[a.Currency] {
			sc.accounts[a.ID] = true
		}
	}
	entries := map[string]Entry{}
	var txs []replayTx
	for _, t := range w.live() {
		e, err := Decode(t)
		if err != nil {
			return nil, err
		}
		entries[t.ID] = e
		if !adopt[t.ID] && !sc.touches(e, accounts) {
			continue
		}
		rate := marketRateOf(t)
		if r, ok := filled[t.ID]; ok {
			rate = r
		}
		requireRate := !fresh[t.ID] && !l.txs[t.ID].PendingFill
		txs = append(txs, replayTx{row: t.TransactionRow, entry: e, adopt: adopt[t.ID], target: target[t.ID], rate: rate, requireRate: requireRate})
	}
	results, _, err := walk(txs, set, rates, openingsOf(entries), sc)
	return results, err
}

func (s *scope) touches(e Entry, accounts map[string]PaymentAccount) bool {
	for _, id := range accountsOf(e) {
		if a := accounts[id]; s.currencies[a.Currency] || s.accounts[id] {
			return true
		}
	}
	return false
}

func addRevalued(commit *Commit, before StoredTransaction, b built, a audit) {
	after := b.stored(before.ID, before.CreatedAt, before.UpdatedAt, before.Version)
	rated := !samePtr(marketRateOf(before), b.rate)
	if sameResult(before, after) && !rated {
		return
	}
	row := before.TransactionRow
	row.PendingFill = after.PendingFill
	if rated {
		row.Input = after.Input
	}
	commit.Rows.Transactions = append(commit.Rows.Transactions, row)
	commit.Rows.Postings = append(commit.Rows.Postings, b.postingsOf(before.ID)...)
	if Kind(before.Kind) == KindCashCount {
		commit.Rows.AuditLog = append(commit.Rows.AuditLog, recountAudit(before, after, a)...)
	}
	commit.Rows.AuditLog = append(commit.Rows.AuditLog, revaluedAudit(before, after, a)...)
}

func targetID(c Change) (id string, versioned bool) {
	switch c := c.(type) {
	case NewTransaction:
		return c.TxID, false
	case EditTransaction:
		return c.TxID, true
	case DeleteTransaction:
		return c.TxID, true
	case FillEstimate:
		return c.TxID, false
	}
	return "", false
}

func checkDuplicates(changes []Change) error {
	seen := map[string]bool{}
	for _, c := range changes {
		id, _ := targetID(c)
		if id == "" {
			continue
		}
		if seen[id] {
			return &DuplicateError{TxID: id}
		}
		seen[id] = true
	}
	return nil
}

func (l Ledger) checkTargets(changes []Change) error {
	var lack []MissingItem
	for _, c := range changes {
		if _, isNew := c.(NewTransaction); isNew {
			continue
		}
		if id, _ := targetID(c); id != "" {
			if _, ok := l.txs[id]; !ok {
				lack = append(lack, MissingItem{Kind: MissingTransaction, ID: id})
			}
		}
	}
	if len(lack) > 0 {
		return &MissingError{Items: lack}
	}
	for _, c := range changes {
		var seen int
		switch c := c.(type) {
		case EditTransaction:
			seen = c.SeenVersion
		case DeleteTransaction:
			seen = c.SeenVersion
		default:
			continue
		}
		id, _ := targetID(c)
		if theirs := l.txs[id]; theirs.Version != seen {
			return &ConflictError{TxID: id, Seen: seen, Current: theirs.Version, Theirs: theirs}
		}
	}
	return nil
}

func checkNew(c NewTransaction, u usable) (built, error) {
	if c.CreatedAt.IsZero() {
		return built{}, fmt.Errorf("新增的交易 %s 沒有建立時間（CreatedAt）", c.TxID)
	}
	if o, ok := c.Entry.(OpeningBalance); ok && c.TxID != OpeningTxID(o.PaymentAccountID) {
		return built{}, fmt.Errorf("期初餘額的 TxID 要是 OpeningTxID(%q)，收到 %s", o.PaymentAccountID, c.TxID)
	}
	return build(c.Entry, u)
}

type edited struct {
	b     built
	old   Entry
	day   RateDay
	fresh bool
}

func checkEdit(before StoredTransaction, entry Entry, u usable, rates Rates) (edited, error) {
	if err := checkNotDeleted(before); err != nil {
		return edited{}, err
	}
	if err := checkKindKept(Kind(before.Kind), entry); err != nil {
		return edited{}, err
	}
	old, err := Decode(before)
	if err != nil {
		return edited{}, err
	}
	if err := checkAccountKept(before.ID, old, entry); err != nil {
		return edited{}, err
	}
	u.kept = keptOf(old)
	accounts := accountsByID(u.Settings)
	oldDay, hadDay := marketDayOf(old, accounts)
	day, hasDay := marketDayOf(entry, accounts)
	fresh := hasDay && (!hadDay || oldDay != day)
	switch {
	case fresh:
		u.rate = rates.lookup(day)
	case hasDay:
		u.rate = marketRateOf(before)
	}
	b, err := build(entry, u)
	return edited{b: b, old: old, day: day, fresh: fresh}, err
}

func checkDelete(before StoredTransaction) error {
	if err := checkNotDeleted(before); err != nil {
		return err
	}
	if Kind(before.Kind) == KindOpeningBalance {
		return inputError(CodeNotDeletable, "期初餘額不能刪除，要歸零時把金額改成 0")
	}
	return nil
}

func deleteInto(commit *Commit, before StoredTransaction, a audit) {
	commit.Targets = append(commit.Targets, targetOf(before))
	row := before.TransactionRow
	row.UpdatedAt, row.DeletedAt = a.at, &a.at
	commit.Rows.Transactions = append(commit.Rows.Transactions, row)
	deletedAt := jsonOf(a.at)
	commit.Rows.AuditLog = append(commit.Rows.AuditLog, a.row(before.ID, "deletedAt", nil, &deletedAt))
}

func checkNotDeleted(t StoredTransaction) error {
	if t.DeletedAt != nil {
		return fmt.Errorf("交易 %s 已經刪除，不能再修改或刪除", t.ID)
	}
	return nil
}

func targetOf(t StoredTransaction) Target {
	version := t.Version
	return Target{TxID: t.ID, Version: &version}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func keptOf(old Entry) map[string]bool {
	ids := accountsOf(old)
	switch e := old.(type) {
	case Expense:
		ids = append(ids, e.SubcategoryID)
	case Income:
		ids = append(ids, e.SubcategoryID)
	}
	kept := map[string]bool{}
	for _, id := range ids {
		kept[id] = true
	}
	return kept
}

func accountsOf(e Entry) []string {
	switch e := e.(type) {
	case Expense:
		return []string{e.PaymentAccountID}
	case Income:
		return []string{e.PaymentAccountID}
	case Transfer:
		return []string{e.FromAccountID, e.ToAccountID}
	case CashCount:
		return []string{e.PaymentAccountID}
	case OpeningBalance:
		return []string{e.PaymentAccountID}
	}
	return nil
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
	if before == KindTransfer || after == KindTransfer {
		if before == KindExpense || after == KindExpense {
			return inputError(CodeKindChanged, "轉帳不能改成支出或收入，支出和收入也不能改成轉帳")
		}
	}
	return inputError(CodeKindChanged, "現金盤點和期初餘額不能改成別種交易，別種交易也不能改成它們")
}

func checkAccountKept(txID string, old, e Entry) error {
	switch e := e.(type) {
	case CashCount:
		if before, ok := old.(CashCount); ok && before.PaymentAccountID != e.PaymentAccountID {
			return inputError(CodeInvalidPaymentAccount, "現金盤點不能換到別的現金帳戶")
		}
	case OpeningBalance:
		if txID != OpeningTxID(e.PaymentAccountID) {
			return inputError(CodeInvalidPaymentAccount, "期初餘額不能換到別的付款帳戶")
		}
	}
	return nil
}
