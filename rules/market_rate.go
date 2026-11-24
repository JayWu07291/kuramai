package rules

type Rates struct {
	Market      map[string]map[string]float64
	Unavailable []RateDay
}

type RateDay struct {
	Currency string
	Date     string
}

func (r Rates) lookup(d RateDay) *float64 {
	if rate, ok := r.Market[d.Currency][d.Date]; ok {
		return &rate
	}
	return nil
}

func (r Rates) unavailable(d RateDay) bool {
	for _, u := range r.Unavailable {
		if u == d {
			return true
		}
	}
	return false
}

func marketDayOf(e Entry, accounts map[string]PaymentAccount) (RateDay, bool) {
	foreign := func(c string) bool { return c != "" && c != HomeCurrency }
	var currency, date string
	switch e := e.(type) {
	case Expense:
		currency, date = e.Currency, e.Date
	case Income:
		currency, date = e.Currency, e.Date
	case Transfer:
		currency, date = accounts[e.FromAccountID].Currency, e.Date
		if !foreign(currency) {
			currency = accounts[e.ToAccountID].Currency
		}
	case CashCount:
		currency, date = accounts[e.PaymentAccountID].Currency, e.Date
	}
	if !foreign(currency) {
		return RateDay{}, false
	}
	return RateDay{Currency: currency, Date: date}, true
}
