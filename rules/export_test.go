package rules

import (
	"encoding/json"
	"maps"
	"slices"
)

func InputOf(e Entry) json.RawMessage {
	return withMarketRate(encodeInput(e), nil)
}

func (l Ledger) Transaction(id string) (StoredTransaction, bool) {
	t, ok := l.txs[id]
	return t, ok
}

func (l Ledger) Transactions() []StoredTransaction {
	out := make([]StoredTransaction, 0, len(l.txs))
	for _, id := range slices.Sorted(maps.Keys(l.txs)) {
		out = append(out, l.txs[id])
	}
	return out
}

func (l Ledger) Settings() Settings {
	return l.settings
}
