package syncer

import (
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type Preview struct {
	commit rules.Commit
	after  rules.Ledger
	moves  []move
}

func NewPreview(settings rules.Settings, sub Submission) (Preview, error) {
	before := rules.NewLedger(0, settings)
	for _, a := range settings.PaymentAccounts {
		if !a.IsCash {
			continue
		}
		var err error
		if before, err = before.WithAccount(0, a.ID, nil); err != nil {
			return Preview{}, err
		}
	}
	commit, err := before.Assemble(rules.AssembleInput{Changes: sub.Changes, Now: time.Unix(0, 0)})
	if err != nil {
		return Preview{}, err
	}
	after := before.Apply(commit, 1)
	return Preview{commit: commit, after: after, moves: movesOf(commit, before, after)}, nil
}

func (p Preview) Month(m Month, month string) Month {
	if p.In(m) {
		return m
	}
	m.Transactions = monthAfter(slices.Clone(m.Transactions), month, p.commit, p.after)
	m.Summary = summaryAfter(slices.Clone(m.Summary), month, p.moves)
	return m
}

func (p Preview) In(m Month) bool {
	return slices.ContainsFunc(p.commit.Rows.Transactions, func(row rules.TransactionRow) bool {
		return slices.ContainsFunc(m.Transactions, func(t rules.StoredTransaction) bool { return t.ID == row.ID })
	})
}

func (p Preview) Touches(month string) bool {
	return slices.ContainsFunc(p.commit.Rows.Transactions, func(row rules.TransactionRow) bool { return monthOf(row.Date) == month })
}

func (p Preview) Accounts(a Accounts) Accounts {
	a.Balances = balancesAfter(slices.Clone(a.Balances), p.moves)
	return a
}
