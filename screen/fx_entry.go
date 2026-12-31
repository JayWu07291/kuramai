package screen

import (
	"maps"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type rateResult struct {
	rate   rules.Rate
	failed bool
}

type entryFx struct {
	online *ui.Signal[bool]
	rates  *ui.Signal[map[rules.RateDay]rateResult]
}

func newEntryFx() entryFx {
	return entryFx{
		online: ui.NewSignal(false),
		rates:  ui.NewSignalFunc(map[rules.RateDay]rateResult(nil), nil),
	}
}

const (
	calculatedLater = "上線後計算"
	filledLater     = "存檔後補算台幣金額"
	settledNote     = "已核銷"
)

func (e *Entry) CurrencyLock() *rules.CurrencyLock {
	a, ok := e.account()
	kind := e.Kind.Get()
	if !ok || kind == rules.KindTransfer {
		return nil
	}
	return rules.CurrencyLockOf(kind, a)
}

func (e *Entry) Currencies() []Choice {
	if e.Kind.Get() == rules.KindTransfer || e.CurrencyLock() != nil {
		return nil
	}
	out := make([]Choice, len(rules.Currencies))
	for i, c := range rules.Currencies {
		out[i] = Choice{c, currencyLabel(c)}
	}
	return out
}

func (e *Entry) ChooseCurrency(code string) {
	if e.isSending() {
		return
	}
	e.currency = code
	e.fit()
}

func (e *Entry) ChooseToAccount(id string) {
	if e.isSending() {
		return
	}
	e.ToAccountID.Set(id)
	e.fit()
}

func (e *Entry) ChooseSecond(active bool) {
	if e.isSending() {
		return
	}
	e.SecondActive.Set(active && e.HasSecond())
}

func (e *Entry) HasSecond() bool {
	allowed, ok := e.allowed()
	return ok && allowed.Second != nil
}

func (e *Entry) SecondLabel() string {
	if e.Kind.Get() == rules.KindTransfer {
		return "換到的金額"
	}
	return paidLabel
}

const paidLabel = "實際扣款 NT$"

func (e *Entry) SecondCaption() string {
	if e.paid() {
		return paidLabel
	}
	return e.SecondLabel() + " " + e.Second.Currency.Get()
}

func (e *Entry) paid() bool {
	allowed, ok := e.allowed()
	return ok && allowed.Mode == rules.ModePaid
}

func (e *Entry) secondEntered() bool {
	return e.secondTyped || !e.Second.blankPeek() && !e.Second.dim.Peek()
}

func (e *Entry) dropHeldSecond() {
	if e.secondHeld {
		e.Second.clearTo("")
		e.secondTyped, e.secondHeld = false, false
	}
}

func (e *Entry) fillSecond() {
	if e.isSending() || !e.paid() || e.secondEntered() {
		return
	}
	secondCurr := e.Second.Currency.Peek()
	e.Second.clearTo(secondCurr)
	amount, ok := e.firstAmount()
	r, known := e.fx.rates.Peek()[e.rateDay()]
	if !ok || !known || r.failed {
		return
	}
	e.Second.setShowing(secondCurr, rules.MulRate(amount, r.rate), true)
}

func (e *Entry) fit() {
	e.fitCurrency()
	e.dropLastAmountOfAnotherCurrency()
	allowed, ok := e.allowed()
	switch {
	case !ok || allowed.Second == nil:
		e.SecondActive.Set(false)
		if !e.secondHeld {
			e.Second.clearTo("")
			e.secondTyped = false
		}
	case e.Second.Currency.Peek() != allowed.Second.Currency:
		e.Second.clearTo(allowed.Second.Currency)
		e.secondTyped, e.secondHeld = false, false
	default:
		e.secondHeld = false
	}
	e.fillSecond()
}

func (e *Entry) fitCurrency() {
	currency := e.currency
	if a, ok := e.paymentAccount(e.AccountID.Peek()); ok && e.Kind.Peek() == rules.KindTransfer {
		currency = a.Currency
	} else if lock := e.CurrencyLock(); lock != nil {
		currency = lock.Currency
	}
	if currency == "" || currency == e.Amount.Currency.Peek() {
		return
	}
	e.Amount.Currency.Set(currency)
}

func (e *Entry) allowed() (rules.EntryAllowed, bool) {
	account, ok := e.paymentAccount(e.AccountID.Get())
	if !ok {
		return rules.EntryAllowed{}, false
	}
	var allowed rules.EntryAllowed
	var err error
	kind := e.Kind.Get()
	if kind == rules.KindTransfer {
		to, found := e.paymentAccount(e.ToAccountID.Get())
		if !found {
			return rules.EntryAllowed{}, false
		}
		allowed, err = rules.TransferRule(account, to)
	} else {
		method := e.Method.Get()
		if kind == rules.KindIncome {
			method = ""
		}
		allowed, err = rules.CategorizedRule(kind, account, method, e.Amount.Currency.Get())
	}
	return allowed, err == nil
}

func (e *Entry) secondAmount() int64 {
	allowed, ok := e.allowed()
	if !ok || allowed.Second == nil || allowed.Second.Currency != e.Second.Currency.Get() {
		return 0
	}
	return e.Second.amount()
}

func (e *Entry) SecondAmount() string {
	amount := e.secondAmount()
	if amount == 0 {
		return ""
	}
	if e.paid() {
		return paidLabel + formatNumber(amount)
	}
	return e.SecondLabel() + " " + FormatAmount(amount, e.Second.Currency.Get())
}

func (e *Entry) firstAmount() (int64, bool) {
	amount := e.Amount.amount()
	return amount, amount != 0
}

type conversion int

const (
	noConversion conversion = iota
	byEstimate
	byMarketRate
)

func (e *Entry) conversion() conversion {
	allowed, ok := e.allowed()
	switch {
	case !ok:
		return noConversion
	case allowed.Mode == rules.ModeEstimate:
		return byEstimate
	case allowed.Mode == rules.ModeForeignAccount:
		return byMarketRate
	}
	return noConversion
}

func (e *Entry) settledHomePreview(amount int64) (int64, bool) {
	if !e.Editing() || e.original.settledHome == nil {
		return 0, false
	}
	o := e.original
	kept := e.Kind.Get() == o.tx.Kind && e.Date.Get() == o.tx.Date && e.AccountID.Get() == o.tx.AccountID &&
		e.Amount.Currency.Get() == o.tx.OrigCurrency && amount == o.amount
	if !kept || e.conversion() != byEstimate {
		return 0, false
	}
	return *o.settledHome, true
}

func (e *Entry) Converted() string {
	amount, ok := e.firstAmount()
	if settled, kept := e.settledHomePreview(amount); kept {
		return "NT$" + formatNumber(settled) + "・" + settledNote
	}
	c := e.conversion()
	switch {
	case !ok || c == noConversion || amount < 0 && c != byEstimate:
		return ""
	case !e.fx.online.Get():
		return calculatedLater
	case c == byEstimate:
		return e.atMarketRate(amount, "估算")
	default:
		return e.atMarketRate(amount, "市場匯率")
	}
}

func (e *Entry) atMarketRate(orig int64, label string) string {
	r, known := e.fx.rates.Get()[e.rateDay()]
	switch {
	case !known:
		return "≈ NT$…・" + label
	case r.failed:
		return filledLater
	}
	return approx(rules.MulRate(orig, r.rate), label)
}

func approx(home int64, label string) string {
	return "≈ NT$" + formatNumber(home) + "・" + label
}

func (e *Entry) rateDay() rules.RateDay {
	return rules.RateDay{Currency: e.Amount.Currency.Get(), Date: e.Date.Get()}
}

func (e *Entry) needsRate() bool {
	if _, settled := e.settledHomePreview(e.Amount.amount()); settled {
		return false
	}
	c := e.conversion()
	return c == byEstimate || c == byMarketRate || e.paid()
}

func (e *Entry) RateWanted() (currency, date string, ok bool) {
	if !e.fx.online.Get() || !e.needsRate() {
		return "", "", false
	}
	rd := e.rateDay()
	if _, asked := e.fx.rates.Get()[rd]; asked {
		return "", "", false
	}
	return rd.Currency, rd.Date, true
}

func (e *Entry) ExchangeRate() string {
	allowed, ok := e.allowed()
	from, hasFrom := e.firstAmount()
	to := e.secondAmount()
	if !ok || allowed.Mode != rules.ModeExchange || !hasFrom || from < 0 || to <= 0 {
		return ""
	}
	foreign, home, code := from, to, e.Amount.Currency.Get()
	if code == rules.HomeCurrency {
		foreign, home, code = to, from, e.Second.Currency.Get()
	}
	rate := rules.Rate(float64(home) / float64(foreign))
	return "1 " + code + " = " + formatRate(rate) + " " + rules.HomeCurrency
}

func (e *Entry) FxGainLoss() string {
	if !e.Editing() || e.Kind.Get() != rules.KindTransfer {
		return ""
	}
	o := e.original
	amount, _ := e.firstAmount()
	unchanged := len(o.accountIDs) == 2 && e.AccountID.Get() == o.accountIDs[0] && e.ToAccountID.Get() == o.accountIDs[1] &&
		amount == o.amount && e.secondAmount() == o.second.amount
	gain := contribution(o.tx)
	if !unchanged || o.tx.PendingFill || gain == 0 {
		return ""
	}
	sign := "+"
	if gain < 0 {
		sign, gain = "−", -gain
	}
	return "匯兌損益 " + sign + "NT$" + formatNumber(gain)
}

func (a *App) entryFx() {
	if e := a.EntryState.Entry.Peek(); e != nil {
		e.fx.online.Set(a.online.Peek())
	}
}

func (a *App) EntryRateRead(currency, date string, rate rules.Rate, err error) {
	e := a.EntryState.Entry.Peek()
	if e == nil {
		return
	}
	next := maps.Clone(e.fx.rates.Peek())
	if next == nil {
		next = map[rules.RateDay]rateResult{}
	}
	next[rules.RateDay{Currency: currency, Date: date}] = rateResult{rate: rate, failed: err != nil}
	e.fx.rates.Set(next)
	e.fillSecond()
}
