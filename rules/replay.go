package rules

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
)

func Replay(version int64, s Settings, txs []TransactionRow) (Ledger, error) {
	l := NewLedger(version, s)
	accounts := accountsByID(s)
	ordered := slices.Clone(txs)
	slices.SortStableFunc(ordered, func(a, b TransactionRow) int { return TxPositionOf(a).Compare(TxPositionOf(b)) })
	books := map[string]int64{}
	for _, t := range ordered {
		if !t.live() {
			l.txs[t.ID] = t
			continue
		}
		e, err := DecodeRow(t, accounts[t.AccountID].Currency)
		if err != nil {
			return Ledger{}, err
		}
		b, err := build(e, usable{Settings: s, replay: true, rate: t.MarketRate, book: books[t.AccountID]})
		if err != nil {
			return Ledger{}, fmt.Errorf("重放交易 %s：%w", t.ID, err)
		}
		row := b.row
		row.ID, row.CreatedAt, row.UpdatedAt, row.DeletedAt = t.ID, t.CreatedAt, t.UpdatedAt, t.DeletedAt
		row.RecurringID, row.ScheduledDate = t.RecurringID, t.ScheduledDate
		for _, id := range row.accounts() {
			books[id] += row.DeltaOn(id)
		}
		l.txs[t.ID] = row
	}
	return l, nil
}

func Diff(a, b Ledger) []string {
	ids := map[string]bool{}
	for id := range a.txs {
		ids[id] = true
	}
	for id := range b.txs {
		ids[id] = true
	}
	var out []string
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		x, okA := a.txs[id]
		y, okB := b.txs[id]
		if !okA || !okB || !sameRow(x, y) {
			out = append(out, id)
		}
	}
	return out
}

func sameRow(x, y TransactionRow) bool {
	if !slices.Equal(x.TagIDs, y.TagIDs) {
		return false
	}
	x.TagIDs, y.TagIDs = nil, nil
	return reflect.DeepEqual(x, y)
}
