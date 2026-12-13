package rules

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
)

const FxGainLossID = "fx-gain-loss"

type Rate float64

func MulRate(orig int64, rate Rate) int64 {
	return int64(math.Round(float64(orig) * float64(rate)))
}

type Rates struct {
	Market      map[string]map[string]Rate
	Unavailable []RateDay
}

type RateDay struct {
	Currency string
	Date     string
}

func (r *Rates) SetMarket(currency, date string, rate Rate) {
	if r.Market == nil {
		r.Market = map[string]map[string]Rate{}
	}
	if r.Market[currency] == nil {
		r.Market[currency] = map[string]Rate{}
	}
	r.Market[currency][date] = rate
}

func (r Rates) lookup(d RateDay) *Rate {
	if rate, ok := r.Market[d.Currency][d.Date]; ok {
		return &rate
	}
	return nil
}

func (r Rates) unavailable(d RateDay) bool {
	return slices.Contains(r.Unavailable, d)
}

func foreign(currency string) bool { return currency != "" && currency != HomeCurrency }

func marketDayOf(e Entry, accounts map[string]PaymentAccount) (RateDay, bool) {
	var currency, date string
	switch e := e.(type) {
	case Expense:
		currency, date = e.Currency, e.Date
	case Income:
		currency, date = e.Currency, e.Date
	case Transfer:
		from, to := accounts[e.FromAccountID].Currency, accounts[e.ToAccountID].Currency
		if from == to {
			return RateDay{}, false
		}
		currency, date = from, e.Date
		if !foreign(currency) {
			currency = to
		}
	case CashCount:
		currency, date = accounts[e.PaymentAccountID].Currency, e.Date
	}
	if !foreign(currency) {
		return RateDay{}, false
	}
	return RateDay{Currency: currency, Date: date}, true
}

type missing struct {
	rates       map[RateDay]bool
	unavailable []RateDay
}

func (m *missing) optional(r Rates, d RateDay) *Rate {
	if rate := r.lookup(d); rate != nil {
		return rate
	}
	if !r.unavailable(d) {
		m.add(d, false)
	}
	return nil
}

func (m *missing) required(r Rates, d RateDay) *Rate {
	if rate := r.lookup(d); rate != nil {
		return rate
	}
	if r.unavailable(d) {
		if !slices.Contains(m.unavailable, d) {
			m.unavailable = append(m.unavailable, d)
		}
		return nil
	}
	m.add(d, true)
	return nil
}

func (m *missing) add(d RateDay, required bool) {
	if m.rates == nil {
		m.rates = map[RateDay]bool{}
	}
	m.rates[d] = m.rates[d] || required
}

func (m *missing) err() error {
	if len(m.unavailable) > 0 {
		return rateUnavailable(m.unavailable)
	}
	if len(m.rates) == 0 {
		return nil
	}
	days := slices.SortedFunc(maps.Keys(m.rates), func(a, b RateDay) int {
		return cmp.Or(strings.Compare(a.Currency, b.Currency), strings.Compare(a.Date, b.Date))
	})
	items := make([]MissingItem, len(days))
	for i, d := range days {
		items[i] = MissingItem{Kind: MissingMarketRate, ID: d.Currency, Date: d.Date, Required: m.rates[d]}
	}
	return &MissingError{Items: items}
}
