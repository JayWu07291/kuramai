package syncer

import (
	"context"
	"errors"

	"github.com/JayWu07291/kuramai/rules"
)

func (s *Sync) FillEstimates(ctx context.Context) (filled int, err error) {
	r, err := s.EstimateTransactions(ctx)
	if err != nil {
		return 0, err
	}
	var failed []error
	for _, t := range r.Transactions {
		currency, ok := origCurrencyOf(t)
		if !t.PendingFill || !ok {
			continue
		}
		if _, err := s.MarketRate(ctx, currency, t.Date); err != nil {
			continue
		}
		sub := Submission{ID: NewID(), Changes: []rules.Change{rules.FillEstimate{TxID: t.ID}}}
		if _, err := s.Send(ctx, sub); err != nil {
			failed = append(failed, err)
			continue
		}
		filled++
	}
	return filled, errors.Join(failed...)
}

func origCurrencyOf(t rules.StoredTransaction) (string, bool) {
	for _, p := range t.Postings {
		if p.OrigCurrency != nil && *p.OrigCurrency != rules.HomeCurrency {
			return *p.OrigCurrency, true
		}
	}
	return "", false
}
