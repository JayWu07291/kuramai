package syncer

import (
	"context"

	"github.com/JayWu07291/kuramai/rules"
)

func (s *Sync) FillEstimates(ctx context.Context) (filled int, err error) {
	r, err := s.EstimateTransactions(ctx)
	if err != nil {
		return 0, err
	}
	var changes []rules.Change
	for _, t := range r.Transactions {
		currency, ok := origCurrencyOf(t)
		if !t.PendingFill || !ok {
			continue
		}
		if _, err := s.MarketRate(ctx, currency, t.Date); err != nil {
			continue
		}
		changes = append(changes, rules.FillEstimate{TxID: t.ID})
	}
	if len(changes) == 0 {
		return 0, nil
	}
	if _, err := s.Send(ctx, Submission{ID: NewID(), Changes: changes}); err != nil {
		return 0, err
	}
	return len(changes), nil
}

func origCurrencyOf(t rules.StoredTransaction) (string, bool) {
	for _, p := range t.Postings {
		if p.OrigCurrency != nil && *p.OrigCurrency != rules.HomeCurrency {
			return *p.OrigCurrency, true
		}
	}
	return "", false
}
