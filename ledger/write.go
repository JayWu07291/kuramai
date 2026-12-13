package ledger

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

const commitRetries = 3

var errVersionMismatch = errors.New("ledger_version 已被其他寫入更新")

type plan struct {
	version int64
	stmts   []sqlite.Statement
	txIDs   []string
}

func (s *Store) Commit(ctx context.Context, changes []rules.Change, now time.Time, rates rules.Rates) (view.CommitResult, error) {
	return s.CommitSequence(ctx, [][]rules.Change{changes}, now, rates)
}

func (s *Store) CommitAtVersion(ctx context.Context, changes []rules.Change, now time.Time, rates rules.Rates, expectedVersion int64) (view.CommitResult, error) {
	p, err := s.plan(ctx, [][]rules.Change{changes}, now, rates)
	if err != nil {
		return view.CommitResult{}, err
	}
	if p.version != expectedVersion {
		return view.CommitResult{}, fmt.Errorf("帳本版本是 %d，預期 %d：%w", p.version, expectedVersion, view.ErrVersionConflict)
	}
	if len(p.stmts) == 0 {
		return view.CommitResult{LedgerVersion: p.version}, nil
	}
	if s.beforeWrite != nil {
		s.beforeWrite()
	}
	if err := s.write(ctx, p); err != nil {
		if errors.Is(err, errVersionMismatch) {
			return view.CommitResult{}, fmt.Errorf("%w：%w", view.ErrVersionConflict, err)
		}
		return view.CommitResult{}, err
	}
	return view.CommitResult{LedgerVersion: p.version + 1, TxIDs: p.txIDs}, nil
}

func (s *Store) CommitSequence(ctx context.Context, batches [][]rules.Change, now time.Time, rates rules.Rates) (view.CommitResult, error) {
	for attempt := 0; ; attempt++ {
		p, err := s.plan(ctx, batches, now, rates)
		if err != nil {
			return view.CommitResult{}, err
		}
		if len(p.stmts) == 0 {
			return view.CommitResult{LedgerVersion: p.version}, nil
		}
		if s.beforeWrite != nil {
			s.beforeWrite()
		}
		err = s.write(ctx, p)
		if errors.Is(err, errVersionMismatch) && attempt < commitRetries {
			continue
		}
		if err != nil {
			return view.CommitResult{}, err
		}
		return view.CommitResult{LedgerVersion: p.version + 1, TxIDs: p.txIDs}, nil
	}
}

func (s *Store) write(ctx context.Context, p plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	db, err := s.conn()
	if err != nil {
		return err
	}
	stmts := append([]sqlite.Statement{{SQL: "INSERT INTO ledger_cas_guard (id, expected_version) VALUES (1, ?)", Args: []any{p.version}}}, p.stmts...)
	_, err = db.Transaction(ctx, stmts)
	var sqlErr *sqlite.Error
	if errors.As(err, &sqlErr) && strings.Contains(sqlErr.Message, "LEDGER_VERSION_MISMATCH") {
		return fmt.Errorf("%w：%w", errVersionMismatch, err)
	}
	return err
}

func (s *Store) plan(ctx context.Context, batches [][]rules.Change, now time.Time, rates rules.Rates) (plan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.conn()
	if err != nil {
		return plan{}, err
	}
	v, err := scalar(ctx, db, ledgerVersionSQL)
	if err != nil {
		return plan{}, err
	}
	p := plan{version: integer(v)}
	set, err := loadSettings(ctx, db)
	if err != nil {
		return plan{}, err
	}
	l := rules.NewLedger(p.version, set)
	src := newSource(db)
	seen := map[string]bool{}
	for _, batch := range batches {
		wctx, err := src.context(ctx, l.Settings(), batch)
		if err != nil {
			return plan{}, err
		}
		c, err := l.Assemble(rules.AssembleInput{Changes: batch, Now: now, Rates: rates, Ctx: wctx})
		if err != nil {
			return plan{}, err
		}
		settings, err := settingsStatements(c.Rows)
		if err != nil {
			return plan{}, err
		}
		p.stmts = append(append(p.stmts, settings...), rowStatements(c.Rows)...)
		if err := src.remember(ctx, c.Rows); err != nil {
			return plan{}, err
		}
		for _, r := range slices.Concat(c.Rows.InsertTransactions, c.Rows.UpdateTransactions) {
			if !seen[r.ID] {
				seen[r.ID] = true
				p.txIDs = append(p.txIDs, r.ID)
			}
		}
		l = l.Apply(c, p.version)
	}
	return p, nil
}

func (s *Store) NeededCashCountRates(ctx context.Context, changes []rules.Change) ([]view.PendingRateKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.conn()
	if err != nil {
		return nil, err
	}
	set, err := loadSettings(ctx, db)
	if err != nil {
		return nil, err
	}
	wctx, err := newSource(db).context(ctx, set, changes)
	if err != nil {
		return nil, err
	}
	keys := map[view.PendingRateKey]bool{}
	for _, counts := range wctx.LaterCashCounts {
		for _, c := range counts {
			if _, changed := wctx.Targets[c.ID]; !changed && c.OrigCurrency != rules.HomeCurrency && c.MarketRate == nil {
				keys[view.PendingRateKey{Date: c.Date, Currency: c.OrigCurrency}] = true
			}
		}
	}
	return slices.SortedFunc(maps.Keys(keys), func(a, b view.PendingRateKey) int {
		return cmp.Or(strings.Compare(a.Date, b.Date), strings.Compare(a.Currency, b.Currency))
	}), nil
}

type source struct {
	q       querier
	overlay map[string]rules.TransactionRow
	base    map[string]*rules.TransactionRow
}

func newSource(q querier) *source {
	return &source{q: q, overlay: map[string]rules.TransactionRow{}, base: map[string]*rules.TransactionRow{}}
}

func (src *source) remember(ctx context.Context, r rules.Rows) error {
	for _, row := range r.UpdateTransactions {
		if _, known := src.base[row.ID]; known {
			continue
		}
		if _, inserted := src.overlay[row.ID]; inserted {
			continue
		}
		rows, err := loadTxs(ctx, src.q, "id = ?", row.ID)
		if err != nil {
			return err
		}
		if len(rows) == 1 {
			src.base[row.ID] = &rows[0]
		}
	}
	for _, row := range slices.Concat(r.InsertTransactions, r.UpdateTransactions) {
		if tags, ok := r.TxTags[row.ID]; ok {
			row.TagIDs = slices.Clone(tags)
		}
		if _, known := src.base[row.ID]; !known {
			src.base[row.ID] = nil
		}
		src.overlay[row.ID] = row
	}
	return nil
}

func (src *source) merged(rows []rules.TransactionRow, keep func(rules.TransactionRow) bool) []rules.TransactionRow {
	var out []rules.TransactionRow
	for _, r := range rows {
		if _, over := src.overlay[r.ID]; !over {
			out = append(out, r)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(src.overlay)) {
		if r := src.overlay[id]; r.DeletedAt == nil && keep(r) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b rules.TransactionRow) int { return positionOf(a).compare(positionOf(b)) })
	return out
}

type touch struct {
	accounts []string
	date     string
}

func entryTouch(e rules.Entry) (touch, bool) {
	switch e := e.(type) {
	case rules.Expense:
		return touch{[]string{e.PaymentAccountID}, e.Date}, true
	case rules.Income:
		return touch{[]string{e.PaymentAccountID}, e.Date}, true
	case rules.Transfer:
		return touch{[]string{e.FromAccountID, e.ToAccountID}, e.Date}, true
	case rules.CashCount:
		return touch{[]string{e.PaymentAccountID}, e.Date}, true
	case rules.OpeningBalance:
		return touch{[]string{e.PaymentAccountID}, e.Date}, true
	}
	return touch{}, false
}

func rowTouch(r rules.TransactionRow) touch {
	t := touch{accounts: []string{r.AccountID}, date: r.Date}
	if r.ToAccountID != nil {
		t.accounts = append(t.accounts, *r.ToAccountID)
	}
	return t
}

func (src *source) context(ctx context.Context, set rules.Settings, changes []rules.Change) (rules.WriteContext, error) {
	wctx := rules.WriteContext{
		Targets: map[string]rules.TransactionRow{}, OpeningDates: map[string]string{}, EarliestLiveDates: map[string]string{},
		BalancesBefore: map[rules.BalanceKey]int64{}, LaterCashCounts: map[string][]rules.TransactionRow{}, LaterSales: map[string][]rules.TransactionRow{},
	}
	accounts := map[string]rules.PaymentAccount{}
	for _, a := range set.PaymentAccounts {
		accounts[a.ID] = a
	}
	var targetIDs []string
	type entryChange struct {
		id      string
		entry   rules.Entry
		insert  bool
		created string
	}
	var entries []entryChange
	for _, c := range changes {
		switch c := c.(type) {
		case rules.NewTransaction:
			entries = append(entries, entryChange{c.TxID, c.Entry, true, c.CreatedAt.UTC().Format(time.RFC3339)})
		case rules.EditTransaction:
			entries = append(entries, entryChange{id: c.TxID, entry: c.Entry})
			targetIDs = append(targetIDs, c.TxID)
		case rules.DeleteTransaction:
			targetIDs = append(targetIDs, c.TxID)
		case rules.FillEstimate:
			targetIDs = append(targetIDs, c.TxID)
		}
	}
	if err := src.targets(ctx, targetIDs, wctx.Targets); err != nil {
		return wctx, err
	}
	from := map[string]string{}
	mark := func(t touch) {
		for _, id := range t.accounts {
			if d, ok := from[id]; id != "" && (!ok || t.date < d) {
				from[id] = t.date
			}
		}
	}
	for _, e := range entries {
		if t, ok := entryTouch(e.entry); ok {
			mark(t)
		}
	}
	for _, t := range wctx.Targets {
		mark(rowTouch(t))
	}
	if err := src.openings(ctx, wctx.OpeningDates); err != nil {
		return wctx, err
	}
	for _, e := range entries {
		if o, ok := e.entry.(rules.OpeningBalance); ok {
			if err := src.earliest(ctx, o.PaymentAccountID, wctx.EarliestLiveDates); err != nil {
				return wctx, err
			}
		}
	}
	dayEnd := func(k rules.BalanceKey) position {
		return position{date: k.Date, rank: rankOf(rules.KindCashCount) + 1}
	}
	cutoff := func(date, created, id string) position {
		return position{date: date, rank: rankOf(rules.KindCashCount), created: created, id: id}
	}
	var keys []rules.BalanceKey
	positions := map[rules.BalanceKey]position{}
	need := func(k rules.BalanceKey, at position) {
		if _, ok := positions[k]; !ok {
			keys, positions[k] = append(keys, k), at
		}
	}
	for _, id := range slices.Sorted(maps.Keys(from)) {
		date := from[id]
		later, err := loadTxs(ctx, src.q, "deleted_at IS NULL AND kind = 'cash_count' AND account_id = ? AND date >= ?", id, date)
		if err != nil {
			return wctx, err
		}
		later = src.merged(later, func(r rules.TransactionRow) bool {
			return r.Kind == rules.KindCashCount && r.AccountID == id && r.Date >= date
		})
		if len(later) > 0 {
			wctx.LaterCashCounts[id] = later
		}
		for _, c := range later {
			need(rules.BalanceKey{AccountID: id, Date: c.Date, ExcludeTxID: c.ID}, cutoff(c.Date, c.CreatedAt, c.ID))
		}
		if accounts[id].Kind != rules.AccountInvestment {
			continue
		}
		sales, err := loadTxs(ctx, src.q, "deleted_at IS NULL AND kind = 'transfer' AND account_id = ? AND date >= ?", id, date)
		if err != nil {
			return wctx, err
		}
		sales = src.merged(sales, func(r rules.TransactionRow) bool {
			return r.Kind == rules.KindTransfer && r.AccountID == id && r.Date >= date
		})
		if len(sales) > 0 {
			wctx.LaterSales[id] = sales
		}
		for _, sale := range sales {
			k := rules.BalanceKey{AccountID: id, Date: sale.Date, ExcludeTxID: sale.ID}
			need(k, dayEnd(k))
		}
	}
	for _, e := range entries {
		exclude := e.id
		if e.insert {
			exclude = ""
		}
		switch en := e.entry.(type) {
		case rules.CashCount:
			created := e.created
			if !e.insert {
				created = wctx.Targets[e.id].CreatedAt
			}
			need(rules.BalanceKey{AccountID: en.PaymentAccountID, Date: en.Date, ExcludeTxID: e.id}, cutoff(en.Date, created, e.id))
		case rules.Transfer:
			if accounts[en.FromAccountID].Kind == rules.AccountInvestment {
				k := rules.BalanceKey{AccountID: en.FromAccountID, Date: en.Date, ExcludeTxID: exclude}
				need(k, dayEnd(k))
			}
		}
	}
	for _, k := range keys {
		b, err := src.balance(ctx, k, positions[k])
		if err != nil {
			return wctx, err
		}
		wctx.BalancesBefore[k] = b
	}
	return wctx, nil
}

func (src *source) targets(ctx context.Context, ids []string, out map[string]rules.TransactionRow) error {
	var missing []string
	for _, id := range ids {
		if r, ok := src.overlay[id]; ok {
			out[id] = r
		} else {
			missing = append(missing, id)
		}
	}
	for chunk := range slices.Chunk(missing, 500) {
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := loadTxs(ctx, src.q, "id IN ("+placeholders(len(chunk))+")", args...)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out[r.ID] = r
		}
	}
	return nil
}

func (src *source) openings(ctx context.Context, out map[string]string) error {
	rows, err := src.q.Query(ctx, "SELECT account_id, date FROM transactions WHERE kind = 'opening_balance' AND deleted_at IS NULL")
	if err != nil {
		return err
	}
	for _, v := range rows.Values {
		out[text(v[0])] = text(v[1])
	}
	for _, r := range src.overlay {
		if r.Kind != rules.KindOpeningBalance {
			continue
		}
		if r.DeletedAt == nil {
			out[r.AccountID] = r.Date
		} else {
			delete(out, r.AccountID)
		}
	}
	return nil
}

func (src *source) earliest(ctx context.Context, accountID string, out map[string]string) error {
	rows, err := src.q.Query(ctx, `SELECT tx_id, date FROM v_account_ledger
WHERE payment_account_id = ? AND kind != 'opening_balance' ORDER BY date LIMIT ?`, accountID, int64(len(src.overlay)+1))
	if err != nil {
		return err
	}
	earliest := ""
	for _, v := range rows.Values {
		if _, over := src.overlay[text(v[0])]; !over {
			earliest = text(v[1])
			break
		}
	}
	for _, r := range src.overlay {
		if r.DeletedAt == nil && r.Kind != rules.KindOpeningBalance && slices.Contains(rowTouch(r).accounts, accountID) && (earliest == "" || r.Date < earliest) {
			earliest = r.Date
		}
	}
	if earliest != "" {
		out[accountID] = earliest
	}
	return nil
}

type position struct {
	date    string
	rank    int
	created string
	id      string
}

func rankOf(k rules.Kind) int {
	switch k {
	case rules.KindOpeningBalance:
		return 0
	case rules.KindCashCount:
		return 2
	}
	return 1
}

func positionOf(r rules.TransactionRow) position {
	return position{date: r.Date, rank: rankOf(r.Kind), created: r.CreatedAt, id: r.ID}
}

func (p position) compare(q position) int {
	return cmp.Or(strings.Compare(p.date, q.date), cmp.Compare(p.rank, q.rank), strings.Compare(p.created, q.created), strings.Compare(p.id, q.id))
}

func (src *source) balance(ctx context.Context, k rules.BalanceKey, at position) (int64, error) {
	sql := "SELECT COALESCE(SUM(delta), 0) FROM v_account_ledger WHERE payment_account_id = ? AND tx_id != ? AND date <= ?"
	args := []any{k.AccountID, k.ExcludeTxID, k.Date}
	if at.rank == rankOf(rules.KindCashCount) {
		sql = `SELECT COALESCE(SUM(delta), 0) FROM v_account_ledger WHERE payment_account_id = ? AND tx_id != ?
AND (date < ? OR (date = ? AND (kind != 'cash_count' OR created_at < ? OR (created_at = ? AND tx_id < ?))))`
		args = []any{k.AccountID, k.ExcludeTxID, k.Date, k.Date, at.created, at.created, at.id}
	}
	v, err := scalar(ctx, src.q, sql, args...)
	if err != nil {
		return 0, err
	}
	b := integer(v)
	for id, now := range src.overlay {
		if id == k.ExcludeTxID {
			continue
		}
		if now.DeletedAt == nil && positionOf(now).compare(at) < 0 {
			b += now.DeltaOn(k.AccountID)
		}
		if old := src.base[id]; old != nil && old.DeletedAt == nil && positionOf(*old).compare(at) < 0 {
			b -= old.DeltaOn(k.AccountID)
		}
	}
	return b, nil
}
