package syncer

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
)

type Opening struct {
	Date       string `json:"date"`
	Amount     int64  `json:"amount"`
	OrigAmount int64  `json:"origAmount"`
	Version    int    `json:"version"`
}

const openingsPath = "openings"

type openingsBody struct {
	LedgerVersion int                `json:"ledgerVersion"`
	Accounts      []string           `json:"accounts"`
	Openings      map[string]Opening `json:"openings"`
}

func accountIDs(accounts []rules.PaymentAccount) []string {
	var ids []string
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	slices.Sort(ids)
	return ids
}

func (s *Sync) cachedOpenings(version int, ids []string) (map[string]Opening, bool) {
	e, found := s.cache.load(openingsPath)
	if !found || e.LedgerVersion != version {
		return nil, false
	}
	var b openingsBody
	if json.Unmarshal(e.Body, &b) != nil || !hasEvery(b.Accounts, ids) {
		return nil, false
	}
	if b.Openings == nil {
		b.Openings = map[string]Opening{}
	}
	return b.Openings, true
}

func hasEvery(have, want []string) bool {
	for _, id := range want {
		if !slices.Contains(have, id) {
			return false
		}
	}
	return true
}

func (s *Sync) openings(ctx context.Context, acc Accounts, began moment) (map[string]Opening, error) {
	ids := accountIDs(acc.PaymentAccounts)
	if s.cache.isConfirmed(openingsPath) {
		if o, ok := s.cachedOpenings(acc.LedgerVersion, ids); ok {
			return o, nil
		}
	}
	txIDs := make([]string, len(ids))
	for i, id := range ids {
		txIDs[i] = rules.OpeningTxID(id)
	}
	r, err := s.TransactionsByID(ctx, txIDs)
	if err != nil {
		return nil, err
	}
	if r.LedgerVersion != acc.LedgerVersion {
		return nil, errStaleLedger
	}
	openings := map[string]Opening{}
	for _, id := range ids {
		i := slices.IndexFunc(r.Transactions, func(t rules.StoredTransaction) bool { return t.ID == rules.OpeningTxID(id) })
		if i < 0 {
			continue
		}
		if o, ok := openingOf(r.Transactions[i]); ok {
			openings[id] = o
		}
	}
	body, err := json.Marshal(openingsBody{LedgerVersion: acc.LedgerVersion, Accounts: ids, Openings: openings})
	if err != nil {
		return nil, err
	}
	s.cache.store(began, map[string]entry{openingsPath: {Format: cacheFormat, LedgerVersion: acc.LedgerVersion, Body: body}})
	return openings, nil
}

func openingOf(t rules.StoredTransaction) (Opening, bool) {
	if t.DeletedAt != nil {
		return Opening{}, false
	}
	content, err := rules.Decode(t)
	if err != nil {
		return Opening{}, false
	}
	o, ok := content.(rules.OpeningBalance)
	if !ok {
		return Opening{}, false
	}
	return Opening{Date: o.Date, Amount: o.Amount, OrigAmount: o.OrigAmount, Version: t.Version}, true
}

func rewriteOpenings(fields map[string]json.RawMessage, c rules.Commit, after rules.Ledger) error {
	var accounts []string
	if err := json.Unmarshal(fields["accounts"], &accounts); err != nil {
		return err
	}
	return rewriteMap(fields, "openings", func(openings map[string]Opening) {
		for _, id := range accounts {
			txID := rules.OpeningTxID(id)
			if !slices.ContainsFunc(c.Rows.Transactions, func(r rules.TransactionRow) bool { return r.ID == txID }) {
				continue
			}
			t, _ := after.Transaction(txID)
			if o, ok := openingOf(t); ok {
				openings[id] = o
			} else {
				delete(openings, id)
			}
		}
	})
}

func rewriteMap[V any](fields map[string]json.RawMessage, name string, change func(map[string]V)) error {
	m := map[string]V{}
	if err := json.Unmarshal(fields[name], &m); err != nil {
		return err
	}
	if m == nil {
		m = map[string]V{}
	}
	change(m)
	var err error
	fields[name], err = json.Marshal(m)
	return err
}
