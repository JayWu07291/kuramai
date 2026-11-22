package syncer

import (
	"errors"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type Preview struct {
	commit        rules.Commit
	before, after rules.Ledger
	moves         []move
}

func NewPreview(settings rules.Settings, sub Submission, seen ...rules.StoredTransaction) (Preview, error) {
	before := rules.NewLedger(0, settings)
	for _, t := range seen {
		var err error
		if before, err = withFxCostOf(t, before); err != nil {
			return Preview{}, err
		}
	}
	before, err := before.WithTransactions(0, seen)
	if err != nil {
		return Preview{}, err
	}
	before, commit, err := assembleAlone(before, sub.Changes)
	if err != nil {
		return Preview{}, err
	}
	after := before.Apply(commit, 1)
	return Preview{commit: commit, before: before, after: after, moves: movesOf(commit, before, after)}, nil
}

func assembleAlone(l rules.Ledger, changes []rules.Change) (rules.Ledger, rules.Commit, error) {
	in := rules.AssembleInput{Changes: changes, Now: time.Unix(0, 0)}
	for round := 0; ; round++ {
		commit, err := l.Assemble(in)
		var missing *rules.MissingError
		if !errors.As(err, &missing) || round == maxRounds {
			return l, commit, err
		}
		for _, it := range missing.Items {
			switch it.Kind {
			case rules.MissingCurrency:
				l, err = l.WithCurrency(0, it.ID, nil)
			case rules.MissingAccount:
				l, err = l.WithAccount(0, it.ID, nil)
			case rules.MissingMarketRate:
				in.Rates.Unavailable, err = append(in.Rates.Unavailable, rules.RateDay{Currency: it.ID, Date: it.Date}), nil
			default:
				return l, commit, missing
			}
			if err != nil {
				return l, commit, err
			}
		}
	}
}

const (
	beforeEveryTransaction = "0001-01-01"
	ampleSupply            = 1_000_000
)

func withFxCostOf(t rules.StoredTransaction, l rules.Ledger) (rules.Ledger, error) {
	if t.PendingFill {
		return l, nil
	}
	for _, p := range t.Postings {
		if p.PaymentAccountID == nil || p.OrigAmount == nil || *p.OrigAmount == 0 {
			continue
		}
		account := *p.PaymentAccountID
		if !slices.ContainsFunc(l.Settings().PaymentAccounts, func(a rules.PaymentAccount) bool {
			return a.ID == account && a.Currency != rules.HomeCurrency
		}) {
			continue
		}
		l, commit, err := assembleAlone(l, []rules.Change{rules.NewTransaction{
			TxID: rules.OpeningTxID(account), CreatedAt: time.Unix(0, 0),
			Entry: rules.OpeningBalance{
				Date: beforeEveryTransaction, PaymentAccountID: account, Amount: abs(p.Amount) * ampleSupply, OrigAmount: abs(*p.OrigAmount) * ampleSupply,
			},
		}})
		if err != nil {
			return l, err
		}
		return l.Apply(commit, 0), nil
	}
	return l, nil
}

func abs(n int64) int64 {
	return max(n, -n)
}

func (p Preview) Month(m Month, month string) Month {
	if !p.continues(m, month) {
		return m
	}
	m.Transactions = monthAfter(slices.Clone(m.Transactions), month, p.commit, p.after)
	m.Summary = summaryAfter(slices.Clone(m.Summary), month, p.moves)
	return m
}

func (p Preview) AppliedTo(m Month, month string) bool {
	return p.Touches(month) && !p.continues(m, month)
}

func (p Preview) continues(m Month, month string) bool {
	for _, row := range p.commit.Rows.Transactions {
		old, existed := p.before.Transaction(row.ID)
		i := slices.IndexFunc(m.Transactions, func(t rules.StoredTransaction) bool { return t.ID == row.ID })
		if existed && monthOf(old.Date) == month {
			if i < 0 || m.Transactions[i].Version != old.Version {
				return false
			}
		} else if i >= 0 {
			return false
		}
	}
	return true
}

func (p Preview) Has(id string) bool {
	return slices.ContainsFunc(p.commit.Rows.Transactions, func(row rules.TransactionRow) bool { return row.ID == id })
}

func (p Preview) Touches(month string) bool {
	return slices.ContainsFunc(p.commit.Rows.Transactions, func(row rules.TransactionRow) bool {
		old, existed := p.before.Transaction(row.ID)
		return monthOf(row.Date) == month || existed && monthOf(old.Date) == month
	})
}

func (p Preview) Accounts(a Accounts) Accounts {
	a.Balances = balancesAfter(slices.Clone(a.Balances), p.moves)
	return a
}
