package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
)

const fxCostsPath = "fx-costs"

const lastDate = "9999-12-31"

var ledgerPaths = []string{categoriesPath, paymentAccountsPath, merchantsPath, tagsPath}

type fxCostsBody struct {
	LedgerVersion int                     `json:"ledgerVersion"`
	Pools         map[string]rules.FxPool `json:"pools"`
}

func (s *Sync) CachedAccounts() (Accounts, bool) {
	acc, ok := cached(s, accountsPaths, decodeAccounts)
	if !ok {
		return acc, false
	}
	if e, found := s.cache.load(fxCostsPath); found {
		var b fxCostsBody
		if json.Unmarshal(e.Body, &b) == nil {
			acc.FxPools = b.Pools
		}
	}
	return acc, true
}

func (s *Sync) ReadAccounts(ctx context.Context) (Accounts, error) {
	for round := 0; ; round++ {
		began, dropped := s.cache.now(), s.droppedLedgers()
		acc, err := read(ctx, s, accountsPaths, decodeAccounts)
		if err != nil {
			return Accounts{}, err
		}
		acc.FxPools, err = s.fxPools(ctx, acc, began, dropped)
		if errors.Is(err, errStaleLedger) && round < maxRounds {
			continue
		}
		if err != nil {
			return Accounts{}, err
		}
		return acc, nil
	}
}

func foreignCurrencies(accounts []rules.PaymentAccount) []string {
	var out []string
	for _, a := range accounts {
		if a.Currency != rules.HomeCurrency && !slices.Contains(out, a.Currency) {
			out = append(out, a.Currency)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Sync) fxPools(ctx context.Context, acc Accounts, began moment, dropped int) (map[string]rules.FxPool, error) {
	currencies := foreignCurrencies(acc.PaymentAccounts)
	if len(currencies) == 0 {
		return nil, nil
	}
	if e, ok := s.cache.loadCurrent(fxCostsPath); ok && e.LedgerVersion == acc.LedgerVersion {
		var b fxCostsBody
		if json.Unmarshal(e.Body, &b) == nil && hasAll(b.Pools, currencies) {
			return b.Pools, nil
		}
	}
	l, err := s.ledgerAt(ctx, acc.LedgerVersion)
	if err != nil {
		return nil, err
	}
	pools := map[string]rules.FxPool{}
	for _, c := range currencies {
		pool, err := l.FxCost(c, lastDate)
		var missing *rules.MissingError
		if errors.As(err, &missing) {
			var r Read
			if r, err = s.FxTransactions(ctx, c); err != nil {
				return nil, err
			}
			if l, err = l.WithCurrency(r.LedgerVersion, c, r.Transactions); err != nil {
				var stale *rules.LedgerVersionError
				if errors.As(err, &stale) {
					return nil, errStaleLedger
				}
				return nil, err
			}
			pool, err = l.FxCost(c, lastDate)
		}
		if err != nil {
			return nil, err
		}
		pools[c] = pool
	}
	s.keepLedger(l, dropped)
	body, err := json.Marshal(fxCostsBody{LedgerVersion: acc.LedgerVersion, Pools: pools})
	if err != nil {
		return nil, err
	}
	s.cache.store(began, map[string]entry{fxCostsPath: {Format: cacheFormat, LedgerVersion: acc.LedgerVersion, Body: body}})
	return pools, nil
}

func hasAll(pools map[string]rules.FxPool, currencies []string) bool {
	for _, c := range currencies {
		if _, ok := pools[c]; !ok {
			return false
		}
	}
	return true
}

func (s *Sync) ledgerAt(ctx context.Context, version int) (rules.Ledger, error) {
	s.ledgerMu.Lock()
	kept := s.ledger
	s.ledgerMu.Unlock()
	if kept != nil && kept.Version() == version {
		return *kept, nil
	}
	entries, oneVersion, err := s.readEntries(ctx, ledgerPaths)
	if err != nil {
		return rules.Ledger{}, err
	}
	if !oneVersion || entries[0].LedgerVersion != version {
		return rules.Ledger{}, errStaleLedger
	}
	settings, err := decodeSettings(bodiesOf(entries))
	if err != nil {
		return rules.Ledger{}, err
	}
	return rules.NewLedger(version, settings), nil
}

func rewritePools(fields map[string]json.RawMessage, after rules.Ledger) error {
	var pools map[string]rules.FxPool
	if err := json.Unmarshal(fields["pools"], &pools); err != nil {
		return err
	}
	for c := range pools {
		pool, err := after.FxCost(c, lastDate)
		var missing *rules.MissingError
		if errors.As(err, &missing) {
			continue
		}
		if err != nil {
			return err
		}
		pools[c] = pool
	}
	var err error
	fields["pools"], err = json.Marshal(pools)
	return err
}
