package rules

const FxGainLossID = "fx-gain-loss"

const reasonFxCost = "換匯成本重算"

type fxValue struct {
	amount   int64
	rate     *int64
	estimate bool
}

type fxState struct{ balance, cost int64 }

func (s fxState) pay(orig int64) (covered, paid int64) {
	covered = min(orig, max(s.balance, 0))
	switch {
	case covered <= 0:
		return 0, 0
	case covered == s.balance:
		return covered, s.cost
	}
	return covered, int64(mulDivRound(uint64(covered), uint64(max(s.cost, 0)), uint64(s.balance)))
}

type setter func(postings []PostingRow, v fxValue)

func pair(leg int) setter {
	return func(postings []PostingRow, v fxValue) {
		for i := range postings {
			amount := v.amount
			if i != leg {
				amount = -amount
			}
			postings[i].Amount, postings[i].FxRate, postings[i].IsEstimate = amount, v.rate, v.estimate
		}
	}
}

type outflow struct {
	currency                           string
	orig, covered, paid, filled, short int64
	set                                setter
	waits, enters                      bool
}

func (o *outflow) value(rate *int64) fxValue {
	home := o.paid + o.filled
	if o.short > 0 && rate != nil {
		home += int64(mulDivRound(uint64(o.short), uint64(*rate), estimateDivisor))
	}
	return fxValue{amount: -home, rate: rateOf(home, o.orig), estimate: o.short > 0}
}

type inflow struct {
	currency   string
	orig, home int64
}

func revaluedAudit(before, after StoredTransaction, a audit) []AuditRow {
	old, okOld := firstForeign(before.Postings)
	now, okNow := firstForeign(after.Postings)
	if !okOld || !okNow {
		return nil
	}
	var rows []AuditRow
	if abs(old.Amount) != abs(now.Amount) {
		o, n := jsonOf(abs(old.Amount)), jsonOf(abs(now.Amount))
		rows = append(rows, a.row(before.ID, "homeAmount", &o, &n))
	}
	if old.IsEstimate != now.IsEstimate {
		o, n := jsonOf(old.IsEstimate), jsonOf(now.IsEstimate)
		rows = append(rows, a.row(before.ID, "isEstimate", &o, &n))
	}
	return rows
}

func firstForeign(postings []StoredPosting) (StoredPosting, bool) {
	for _, p := range postings {
		if p.OrigCurrency != nil {
			return p, true
		}
	}
	return StoredPosting{}, false
}
