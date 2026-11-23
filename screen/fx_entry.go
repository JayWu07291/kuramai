package screen

import (
	"math/big"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
)

var currencyNames = map[string]string{
	"TWD": "新台幣", "JPY": "日圓", "USD": "美元", "EUR": "歐元", "KRW": "韓元",
	"CNY": "人民幣", "HKD": "港幣", "GBP": "英鎊", "THB": "泰銖", "SGD": "新加坡幣",
}

type rateResult struct {
	rate   int64
	failed bool
}

type entryFx struct {
	pools  map[string]rules.FxPool
	online bool
	rates  map[rules.RateDay]rateResult
}

const (
	calculatedLater = "上線後計算"
	filledLater     = "存檔後補算台幣金額"
)

func (e *Entry) CurrencyLock() *rules.CurrencyLock {
	a, ok := e.account()
	if !ok || e.Kind == rules.KindTransfer {
		return nil
	}
	return rules.CurrencyLockOf(e.Kind, a)
}

func (e *Entry) Currencies() []Choice {
	if e.Kind == rules.KindTransfer || e.CurrencyLock() != nil {
		return nil
	}
	out := make([]Choice, len(rules.Currencies))
	for i, c := range rules.Currencies {
		out[i] = Choice{c, strings.TrimSpace(c + " " + currencyNames[c])}
	}
	return out
}

func (e *Entry) ChooseCurrency(code string) {
	e.currency = code
	e.fit()
}

func (e *Entry) ChooseToAccount(id string) {
	e.ToAccountID = id
	e.fit()
}

func (e *Entry) ChooseSecond(active bool) { e.SecondActive = active && e.HasSecond() }

func (e *Entry) HasSecond() bool {
	allowed, ok := e.allowed()
	return ok && allowed.Second != nil
}

func (e *Entry) SecondLabel() string {
	if e.Kind == rules.KindTransfer {
		return "換到的金額"
	}
	return "實際台幣金額"
}

func (e *Entry) fit() {
	e.fitCurrency()
	e.dropLastAmountOfAnotherCurrency()
	allowed, ok := e.allowed()
	switch {
	case !ok || allowed.Second == nil:
		e.Second, e.SecondActive = rules.AmountInput{}, false
	case e.Second.Currency != allowed.Second.Currency:
		e.Second = rules.AmountInput{Currency: allowed.Second.Currency}
	}
}

func (e *Entry) fitCurrency() {
	currency := e.currency
	if a, ok := e.paymentAccount(e.AccountID); ok && e.Kind == rules.KindTransfer {
		currency = a.Currency
	} else if lock := e.CurrencyLock(); lock != nil {
		currency = lock.Currency
	}
	if currency == "" || currency == e.Amount.Currency {
		return
	}
	e.Amount.Currency = currency
	if rules.DecimalsOf(currency) == 0 && strings.Contains(e.Amount.Expr, ".") {
		e.Amount.Expr = ""
	}
}

func (e *Entry) allowed() (rules.EntryAllowed, bool) {
	account, ok := e.paymentAccount(e.AccountID)
	if !ok {
		return rules.EntryAllowed{}, false
	}
	var allowed rules.EntryAllowed
	var err error
	if e.Kind == rules.KindTransfer {
		to, found := e.paymentAccount(e.ToAccountID)
		if !found {
			return rules.EntryAllowed{}, false
		}
		allowed, err = rules.TransferRule(account, to)
	} else {
		method := e.Method
		if e.Kind == rules.KindIncome {
			method = ""
		}
		allowed, err = rules.CategorizedRule(e.Kind, account, method, e.Amount.Currency)
	}
	return allowed, err == nil
}

func (e *Entry) secondAmount() int64 {
	allowed, ok := e.allowed()
	if !ok || allowed.Second == nil || allowed.Second.Currency != e.Second.Currency {
		return 0
	}
	settled := e.Second.Settle()
	if !settled.HasAmount || settled.Problem != "" {
		return 0
	}
	return settled.Amount
}

func (e *Entry) SecondAmount() string {
	amount := e.secondAmount()
	if amount == 0 {
		return ""
	}
	return e.SecondLabel() + " " + FormatAmount(amount, e.Second.Currency)
}

func (e *Entry) firstAmount() (int64, bool) {
	settled := e.Amount.Settle()
	return settled.Amount, settled.HasAmount && settled.Problem == "" && settled.Amount > 0
}

type conversion int

const (
	noConversion conversion = iota
	byEstimate
	byMarketRate
	byFxCost
)

func (e *Entry) conversion() conversion {
	allowed, ok := e.allowed()
	switch {
	case !ok:
		return noConversion
	case allowed.Mode == rules.ModeEstimate:
		return byEstimate
	case allowed.Mode == rules.ModeFxCost && e.Kind == rules.KindIncome:
		return byMarketRate
	case allowed.Mode == rules.ModeFxCost && e.Kind == rules.KindExpense:
		return byFxCost
	}
	return noConversion
}

func (e *Entry) Converted() string {
	amount, ok := e.firstAmount()
	c := e.conversion()
	switch {
	case !ok || c == noConversion:
		return ""
	case !e.fx.online:
		return calculatedLater
	case c == byEstimate:
		return e.atMarketRate(0, amount, "估算")
	case c == byMarketRate:
		return e.atMarketRate(0, amount, "市場匯率")
	}
	pool, known := e.fx.pools[e.Amount.Currency]
	switch {
	case !known:
		return "≈ NT$…・換匯成本"
	case pool.Balance >= amount:
		return approx(pool.CostOf(amount), "換匯成本")
	}
	covered, cost := max(pool.Balance, 0), int64(0)
	if covered > 0 {
		cost = pool.Cost
	}
	return e.atMarketRate(cost, amount-covered, "估算")
}

func (e *Entry) atMarketRate(home, orig int64, label string) string {
	r, known := e.fx.rates[e.rateDay()]
	switch {
	case !known:
		return "≈ NT$…・" + label
	case r.failed:
		return filledLater
	}
	return approx(home+estimate(orig, r.rate), label)
}

func approx(home int64, label string) string {
	return "≈ NT$" + groupThousands(big.NewInt(home).String()) + "・" + label
}

func estimate(orig, rate int64) int64 {
	n := new(big.Int).Mul(big.NewInt(orig), big.NewInt(rate))
	den := big.NewInt(100 * rules.RateScale)
	n.Add(n, new(big.Int).Rsh(den, 1))
	return n.Quo(n, den).Int64()
}

func (e *Entry) rateDay() rules.RateDay {
	return rules.RateDay{Currency: e.Amount.Currency, Date: e.Date}
}

func (e *Entry) needsRate() bool {
	switch e.conversion() {
	case byEstimate, byMarketRate:
		return true
	case byFxCost:
		amount, ok := e.firstAmount()
		pool, known := e.fx.pools[e.Amount.Currency]
		return ok && known && pool.Balance < amount
	}
	return false
}

func (e *Entry) RateWanted() (currency, date string, ok bool) {
	if !e.fx.online || !e.needsRate() {
		return "", "", false
	}
	if _, asked := e.fx.rates[e.rateDay()]; asked {
		return "", "", false
	}
	return e.Amount.Currency, e.Date, true
}

func (e *Entry) ExchangeRate() string {
	allowed, ok := e.allowed()
	from, hasFrom := e.firstAmount()
	to := e.secondAmount()
	if !ok || allowed.Mode != rules.ModeExchange || !hasFrom || to <= 0 {
		return ""
	}
	foreign, home, code := from, to, e.Amount.Currency
	if code == rules.HomeCurrency {
		foreign, home, code = to, from, e.Second.Currency
	}
	n := new(big.Int).Mul(big.NewInt(home), big.NewInt(100*rules.RateScale))
	n.Add(n, big.NewInt(foreign/2))
	rate := n.Quo(n, big.NewInt(foreign)).Int64()
	return "1 " + code + " = " + formatRate(rate) + " " + rules.HomeCurrency
}

func (e *Entry) FxGainLoss() string {
	if !e.Editing() || e.Kind != rules.KindTransfer {
		return ""
	}
	o := e.original
	amount, _ := e.firstAmount()
	unchanged := len(o.accountIDs) == 2 && e.AccountID == o.accountIDs[0] && e.ToAccountID == o.accountIDs[1] &&
		amount == o.amount && e.secondAmount() == o.second.amount
	gain := contribution(o.tx)
	if !unchanged || o.tx.PendingFill || gain == 0 {
		return ""
	}
	sign := "+"
	if gain < 0 {
		sign, gain = "−", -gain
	}
	return "匯兌損益 " + sign + "NT$" + groupThousands(big.NewInt(gain).String())
}

func (a *App) entryFx() {
	if a.Entry == nil {
		return
	}
	a.Entry.fx.pools, a.Entry.fx.online = a.accountsBase.FxPools, a.online
}

func (a *App) EntryRateRead(currency, date string, rate int64, err error) {
	if a.Entry == nil {
		return
	}
	if a.Entry.fx.rates == nil {
		a.Entry.fx.rates = map[rules.RateDay]rateResult{}
	}
	a.Entry.fx.rates[rules.RateDay{Currency: currency, Date: date}] = rateResult{rate: rate, failed: err != nil}
}
