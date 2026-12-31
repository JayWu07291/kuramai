package reconcile

import (
	"cmp"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const maxCandidates = 10

type matcher struct {
	accountID  string
	windowDays int
	rows       []rules.TransactionRow
	days       map[string]int
}

func newMatcher(l LedgerState, windowDays int, reconciled map[string]bool) matcher {
	m := matcher{accountID: l.Account.ID, windowDays: windowDays, days: map[string]int{}}
	for _, row := range l.Rows {
		if row.DeletedAt == nil && matchable(row) && touches(row, l.Account.ID) && !reconciled[row.ID] {
			m.rows = append(m.rows, row)
		}
	}
	return m
}

func matchable(row rules.TransactionRow) bool {
	return row.Kind != rules.KindOpeningBalance && row.Kind != rules.KindCashCount
}

func touches(row rules.TransactionRow, accountID string) bool {
	return row.AccountID == accountID || row.ToAccountID != nil && *row.ToAccountID == accountID
}

func (m matcher) find(txID string) (rules.TransactionRow, bool) {
	i := slices.IndexFunc(m.rows, func(r rules.TransactionRow) bool { return r.ID == txID })
	if i < 0 {
		return rules.TransactionRow{}, false
	}
	return m.rows[i], true
}

func (m matcher) day(date string) int {
	day, ok := m.days[date]
	if !ok {
		if t, err := time.Parse(time.DateOnly, date); err == nil {
			day = int(t.Unix() / (24 * 60 * 60))
		}
		m.days[date] = day
	}
	return day
}

func (m matcher) daysApart(a, b string) int { return abs(m.day(a) - m.day(b)) }

func abs[T int | int64](v T) T {
	if v < 0 {
		return -v
	}
	return v
}

func (m matcher) inWindow(line SanitizedLine, row rules.TransactionRow) bool {
	return m.daysApart(line.Date, row.Date) <= m.windowDays
}

func (m matcher) exact(line SanitizedLine, used map[string]bool) []rules.TransactionRow {
	var out []rules.TransactionRow
	for _, row := range m.rows {
		if !used[row.ID] && (row.DeltaOn(m.accountID) == line.AmountMilli || m.sameForeign(line, row)) && m.inWindow(line, row) {
			out = append(out, row)
		}
	}
	return out
}

func (m matcher) exactIDs(line SanitizedLine, used map[string]bool) []string {
	out := []string{}
	for _, row := range m.exact(line, used) {
		out = append(out, row.ID)
	}
	return out
}

func foreignEvidence(line SanitizedLine) bool {
	return line.OrigCurrency != "" && line.OrigCurrency != line.Currency
}

func (m matcher) sameForeign(line SanitizedLine, row rules.TransactionRow) bool {
	delta := row.DeltaOn(m.accountID)
	return foreignEvidence(line) && sameOriginal(line, row) && (row.PendingFill || delta == 0 || (delta < 0) == (line.AmountMilli < 0))
}

func (m matcher) certain(line SanitizedLine, row rules.TransactionRow) bool {
	return row.DeltaOn(m.accountID) == line.AmountMilli && !row.IsEstimate && !row.PendingFill && (!foreignEvidence(line) || sameOriginal(line, row))
}

func sameOriginal(line SanitizedLine, row rules.TransactionRow) bool {
	return line.OrigAmountMilli != nil && row.OrigCurrency == line.OrigCurrency && abs(row.OrigAmount) == abs(*line.OrigAmountMilli)
}

func (m matcher) candidates(line SanitizedLine, used map[string]bool) []string {
	type ranked struct {
		row  rules.TransactionRow
		rank int
	}
	var found []ranked
	for _, row := range m.rows {
		delta := row.DeltaOn(m.accountID)
		if used[row.ID] || !m.inWindow(line, row) {
			continue
		}
		switch {
		case delta == line.AmountMilli:
			found = append(found, ranked{row, 0})
		case sameOriginal(line, row):
			found = append(found, ranked{row, 1})
		case (delta < 0) == (line.AmountMilli < 0) || row.PendingFill:
			found = append(found, ranked{row, 2})
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int {
		return cmp.Or(
			cmp.Compare(a.rank, b.rank),
			cmp.Compare(abs(a.row.DeltaOn(m.accountID)-line.AmountMilli), abs(b.row.DeltaOn(m.accountID)-line.AmountMilli)),
			cmp.Compare(m.daysApart(line.Date, a.row.Date), m.daysApart(line.Date, b.row.Date)),
			cmp.Compare(a.row.ID, b.row.ID),
		)
	})
	out := []string{}
	for _, f := range found {
		if len(out) < maxCandidates || f.rank <= 1 {
			out = append(out, f.row.ID)
		}
	}
	return out
}

func (m matcher) autoMatch(items []SessionItem) {
	used := usedTxIDs(items, func(it SessionItem) bool { return it.Status == StatusResolved })
	open := func(it SessionItem) bool {
		return it.Status == StatusMatchedAuto || it.Status == StatusPending && !it.Invalidated
	}
	claims := map[string]int{}
	unique := make([]*rules.TransactionRow, len(items))
	for i, it := range items {
		if it.Status == StatusResolved || it.Status == StatusIgnored {
			continue
		}
		exact := m.exact(it.Line, used)
		for _, row := range exact {
			claims[row.ID]++
		}
		if len(exact) == 1 && m.certain(it.Line, exact[0]) {
			unique[i] = &exact[0]
		}
	}
	for i := range items {
		it := &items[i]
		if !open(*it) {
			continue
		}
		if row := unique[i]; row != nil && claims[row.ID] == 1 {
			now := snapshotOf(*row, m.accountID)
			it.Status, it.CandidateTxIDs, it.ExactTxIDs = StatusMatchedAuto, []string{row.ID}, []string{row.ID}
			it.Resolution, it.Target, it.Expected = &Resolution{Action: ActionMatch, TxID: row.ID}, &now, &now
			continue
		}
		it.reopen(it.Status == StatusMatchedAuto)
	}
	m.refreshCandidates(items)
}

func (m matcher) refreshCandidates(items []SessionItem) {
	used := usedTxIDs(items, func(SessionItem) bool { return true })
	for i := range items {
		if items[i].Status == StatusPending {
			items[i].CandidateTxIDs, items[i].ExactTxIDs = m.candidates(items[i].Line, used), m.exactIDs(items[i].Line, used)
		}
	}
}

func (it *SessionItem) reopen(invalidated bool) {
	it.Status, it.Invalidated = StatusPending, invalidated
	it.Resolution, it.Target, it.Expected = nil, nil, nil
}

func snapshotOf(row rules.TransactionRow, accountID string) TxSnapshot {
	s := TxSnapshot{
		Kind: row.Kind, Date: row.Date, AccountDelta: row.DeltaOn(accountID), Currency: row.OrigCurrency, Amount: row.OrigAmount,
		IsEstimate: row.IsEstimate, PendingFill: row.PendingFill,
		ItemDigest: textDigest(row.Item), NoteDigest: textDigest(""), UpdatedAt: row.UpdatedAt,
	}
	if row.MerchantID != nil {
		s.MerchantID = *row.MerchantID
	}
	if row.Note != nil {
		s.NoteDigest = textDigest(*row.Note)
	}
	if row.SubcategoryID != nil {
		s.SubcategoryID = *row.SubcategoryID
	}
	if row.ToAccountID != nil {
		s.PeerAccountID = *row.ToAccountID
		if s.PeerAccountID == accountID {
			s.PeerAccountID = row.AccountID
		}
		s.PeerDelta = row.DeltaOn(s.PeerAccountID)
	}
	return s
}

func (s TxSnapshot) writtenAs(now TxSnapshot) bool {
	s.PendingFill, s.UpdatedAt = now.PendingFill, now.UpdatedAt
	return s == now
}

func usedTxIDs(items []SessionItem, include func(SessionItem) bool) map[string]bool {
	used := map[string]bool{}
	for _, it := range items {
		if include(it) && it.Resolution != nil && it.Resolution.TxID != "" {
			used[it.Resolution.TxID] = true
		}
	}
	return used
}
