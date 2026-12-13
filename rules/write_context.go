package rules

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type BalanceKey struct {
	AccountID   string
	Date        string
	ExcludeTxID string
}

type WriteContext struct {
	Targets           map[string]TransactionRow
	OpeningDates      map[string]string
	EarliestLiveDates map[string]string
	BalancesBefore    map[BalanceKey]int64
	LaterCashCounts   map[string][]TransactionRow
	LaterSales        map[string][]TransactionRow
}

func (c WriteContext) empty() bool {
	return c.Targets == nil && c.OpeningDates == nil && c.EarliestLiveDates == nil && c.BalancesBefore == nil && c.LaterCashCounts == nil && c.LaterSales == nil
}

type TxPosition struct {
	Date      string
	Rank      int
	CreatedAt string
	ID        string
}

func KindRank(k Kind) int {
	switch k {
	case KindOpeningBalance:
		return 0
	case KindCashCount:
		return 2
	}
	return 1
}

func TxPositionAt(date string, kind Kind, createdAt, id string) TxPosition {
	return TxPosition{Date: date, Rank: KindRank(kind), CreatedAt: createdAt, ID: id}
}

func TxPositionOf(r TransactionRow) TxPosition {
	return TxPositionAt(r.Date, r.Kind, r.CreatedAt, r.ID)
}

func DayEndPosition(date string) TxPosition {
	return TxPosition{Date: date, Rank: KindRank(KindCashCount) + 1}
}

func (p TxPosition) Compare(q TxPosition) int {
	return cmp.Or(strings.Compare(p.Date, q.Date), cmp.Compare(p.Rank, q.Rank), strings.Compare(p.CreatedAt, q.CreatedAt), strings.Compare(p.ID, q.ID))
}

func (p TxPosition) Before(q TxPosition) bool { return p.Compare(q) < 0 }

func CompareTransactions(a, b TransactionRow) int {
	return TxPositionOf(a).Compare(TxPositionOf(b))
}

func DeltaBefore(old *TransactionRow, now TransactionRow, accountID string, at TxPosition) int64 {
	var delta int64
	if now.live() && TxPositionOf(now).Before(at) {
		delta += now.DeltaOn(accountID)
	}
	if old != nil && old.live() && TxPositionOf(*old).Before(at) {
		delta -= old.DeltaOn(accountID)
	}
	return delta
}

type view struct {
	l   Ledger
	ctx WriteContext
}

func (v view) memory() bool { return v.ctx.empty() }

func (v view) target(id string) (TransactionRow, bool) {
	if !v.memory() {
		t, ok := v.ctx.Targets[id]
		return t, ok
	}
	t, ok := v.l.txs[id]
	return t, ok
}

func (v view) openingDate(accountID string) string {
	if !v.memory() {
		return v.ctx.OpeningDates[accountID]
	}
	if t, ok := v.l.txs[OpeningTxID(accountID)]; ok && t.live() {
		return t.Date
	}
	return ""
}

func (v view) earliestLive(accountID string) string {
	if !v.memory() {
		return v.ctx.EarliestLiveDates[accountID]
	}
	earliest := ""
	for _, t := range v.l.txs {
		if t.live() && t.Kind != KindOpeningBalance && slices.Contains(t.accounts(), accountID) && (earliest == "" || t.Date < earliest) {
			earliest = t.Date
		}
	}
	return earliest
}

func (v view) balance(k BalanceKey, at TxPosition) (int64, error) {
	if !v.memory() {
		b, ok := v.ctx.BalancesBefore[k]
		if !ok {
			return 0, fmt.Errorf("寫入上下文缺少帳上餘額：帳戶 %s、日期 %s、排除 %q", k.AccountID, k.Date, k.ExcludeTxID)
		}
		return b, nil
	}
	var b int64
	for _, t := range v.l.txs {
		if t.live() && t.ID != k.ExcludeTxID && TxPositionOf(t).Before(at) {
			b += t.DeltaOn(k.AccountID)
		}
	}
	return b, nil
}

func (v view) laterCashCounts(accountID, from string) []TransactionRow {
	var out []TransactionRow
	if !v.memory() {
		for _, t := range v.ctx.LaterCashCounts[accountID] {
			if t.Date >= from {
				out = append(out, t)
			}
		}
		return out
	}
	for _, t := range v.l.txs {
		if t.live() && t.Kind == KindCashCount && t.AccountID == accountID && t.Date >= from {
			out = append(out, t)
		}
	}
	return out
}

func (v view) laterSales(accountID, from string) []TransactionRow {
	var out []TransactionRow
	if !v.memory() {
		for _, t := range v.ctx.LaterSales[accountID] {
			if t.Date >= from {
				out = append(out, t)
			}
		}
		return out
	}
	for _, t := range v.l.txs {
		if t.live() && t.Kind == KindTransfer && t.AccountID == accountID && t.Date >= from {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, CompareTransactions)
	return out
}

func (a *assembly) pendingDelta(accountID, self string, at TxPosition) int64 {
	var s int64
	for _, r := range a.rows {
		if r.now.ID == self {
			continue
		}
		s += DeltaBefore(r.old, r.now, accountID, at)
	}
	return s
}

func (a *assembly) recountCashCounts() error {
	affected := map[string]string{}
	touch := func(r TransactionRow) {
		for _, id := range r.accounts() {
			if d, ok := affected[id]; !ok || r.Date < d {
				affected[id] = r.Date
			}
		}
	}
	for _, r := range a.rows {
		touch(r.now)
		if r.old != nil {
			touch(*r.old)
		}
	}
	for _, j := range a.jobs {
		touch(TransactionRow{AccountID: j.entry.PaymentAccountID, Date: j.entry.Date})
		if j.old != nil {
			touch(*j.old)
		}
	}
	jobs := slices.Clone(a.jobs)
	for _, id := range sortedKeys(affected) {
		for _, t := range a.v.laterCashCounts(id, affected[id]) {
			if a.targets[t.ID] || slices.ContainsFunc(jobs, func(j countJob) bool { return j.id == t.ID }) {
				continue
			}
			old := t
			jobs = append(jobs, countJob{id: t.ID, old: &old})
		}
	}
	slices.SortStableFunc(jobs, func(x, y countJob) int { return x.at().Compare(y.at()) })
	for i, j := range jobs {
		at := j.at()
		base, err := a.v.balance(j.key(), at)
		if err != nil {
			return err
		}
		book := base + a.pendingDelta(j.account(), j.id, at) - movedLater(jobs[i+1:], j.account(), at)
		if j.entry == nil {
			a.recount(*j.old, book)
			continue
		}
		if err := a.countEntry(j, book); err != nil {
			return err
		}
	}
	return nil
}

func movedLater(waiting []countJob, accountID string, at TxPosition) int64 {
	var s int64
	for _, k := range waiting {
		if k.entry != nil && k.old != nil && k.old.live() && TxPositionOf(*k.old).Before(at) {
			s += k.old.DeltaOn(accountID)
		}
	}
	return s
}

func (a *assembly) countEntry(j countJob, book int64) error {
	u := a.usable()
	u.book = book
	if j.old != nil {
		u.kept = map[string]bool{j.old.AccountID: true}
		old, err := a.decode(*j.old)
		if err != nil {
			return err
		}
		u.rate = a.keptRate(*j.old, old, *j.entry)
	} else if day, ok := marketDayOf(*j.entry, a.accounts()); ok {
		u.rate = a.need.optional(a.rates, day)
	}
	b, err := build(*j.entry, u)
	if err != nil {
		return err
	}
	row := b.row
	row.ID, row.CreatedAt, row.UpdatedAt = j.id, j.created, a.stamp
	if j.insert {
		row.UpdatedAt = j.created
	}
	if j.old != nil {
		row.RecurringID, row.ScheduledDate = j.old.RecurringID, j.old.ScheduledDate
	}
	if err := a.checkOpening(row); err != nil {
		return err
	}
	a.rows = append(a.rows, changed{old: j.old, now: row, insert: j.insert, tags: true})
	return nil
}

func (a *assembly) recount(old TransactionRow, book int64) {
	if book-*old.ActualAmount == old.OrigAmount {
		return
	}
	rate := old.MarketRate
	if rate == nil && foreign(old.OrigCurrency) {
		rate = a.need.required(a.rates, RateDay{Currency: old.OrigCurrency, Date: old.Date})
	}
	row := countRow(old, book, rate)
	row.UpdatedAt = a.stamp
	a.rows = append(a.rows, changed{old: &old, now: row})
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
