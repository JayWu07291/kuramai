package syncer

import (
	"context"
	"errors"

	"github.com/JayWu07291/kuramai/rules"
)

type CashCountTrial struct {
	TxID        string
	SeenVersion int
	Count       rules.CashCount
}

type CashCountResult struct {
	BookBalance    int64
	Difference     int64
	HomeDifference *int64
}

const trialTxID = "cash-count-trial"

func (s *Sync) TryCashCount(ctx context.Context, trial CashCountTrial) (CashCountResult, error) {
	for range maxStale {
		r, err := s.tryCountOnce(ctx, trial)
		var read *rules.LedgerVersionError
		if !errors.Is(err, errStaleLedger) && !errors.As(err, &read) {
			return r, err
		}
		s.dropLedger()
	}
	return CashCountResult{}, errStaleLedger
}

func (s *Sync) tryCountOnce(ctx context.Context, trial CashCountTrial) (CashCountResult, error) {
	began, dropped := s.cache.now(), s.droppedLedgers()
	l, err := s.readLedger(ctx, began.latest, settingsPaths)
	if err != nil {
		return CashCountResult{}, err
	}
	var change rules.Change = rules.NewTransaction{TxID: trialTxID, Entry: trial.Count, CreatedAt: s.cfg.Now()}
	txID := trialTxID
	if trial.TxID != "" {
		change, txID = rules.EditTransaction{TxID: trial.TxID, Entry: trial.Count, SeenVersion: trial.SeenVersion}, trial.TxID
	}
	l, commit, err := s.assemble(ctx, l, []rules.Change{change})
	var input *rules.InputError
	unrated := errors.As(err, &input) && input.Code == rules.CodeMarketRateUnavailable
	if err != nil && !unrated {
		return CashCountResult{}, err
	}
	book, err := s.bookBalance(ctx, &l, trial)
	if err != nil {
		return CashCountResult{}, err
	}
	s.keepLedger(l, dropped)
	r := CashCountResult{BookBalance: book, Difference: book - trial.Count.ActualAmount}
	if !unrated && !pendingFill(commit, txID) {
		home := homeDifferenceOf(commit, txID)
		r.HomeDifference = &home
	}
	return r, nil
}

func (s *Sync) bookBalance(ctx context.Context, l *rules.Ledger, trial CashCountTrial) (int64, error) {
	c := trial.Count
	book, err := l.BookBalance(c.PaymentAccountID, c.Date, trial.TxID)
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		return book, err
	}
	var rates rules.Rates
	if *l, err = s.fill(ctx, *l, missing.Items, &rates); err != nil {
		return 0, err
	}
	return l.BookBalance(c.PaymentAccountID, c.Date, trial.TxID)
}

func pendingFill(c rules.Commit, txID string) bool {
	for _, t := range c.Rows.Transactions {
		if t.ID == txID {
			return t.PendingFill
		}
	}
	return false
}

func homeDifferenceOf(c rules.Commit, txID string) int64 {
	var home int64
	for _, p := range c.Rows.Postings {
		if p.TxID == txID && p.SubcategoryID != nil {
			home += p.Amount
		}
	}
	return home
}
