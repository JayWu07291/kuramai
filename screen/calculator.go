package screen

import (
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type CalcKey string

const (
	KeyPlus   CalcKey = "+"
	KeyMinus  CalcKey = "−"
	KeyTimes  CalcKey = "×"
	KeyDivide CalcKey = "÷"
	KeyDot    CalcKey = "."
	KeyEquals CalcKey = "="
	KeyClear  CalcKey = "AC"
	KeyBack   CalcKey = "back"
)

const (
	maxWholeDigits = 9
	maxDecimals    = 3
	divideByZero   = "除數不能為零"
	tooLarge       = "金額太大"
)

type Calculator struct {
	Currency *ui.Signal[string]

	text    *ui.Signal[string]
	exact   *big.Rat
	typing  bool
	pending *ui.Signal[CalcKey]
	prev    *big.Rat
	dim     *ui.Signal[bool]
	problem *ui.Signal[string]
}

func newCalculator(currency string) *Calculator {
	return &Calculator{
		Currency: ui.NewSignal(currency),
		text:     ui.NewSignal(""),
		pending:  ui.NewSignal(CalcKey("")),
		dim:      ui.NewSignal(false),
		problem:  ui.NewSignal(""),
	}
}

func showing(currency string, amount int64) *Calculator {
	c := newCalculator(currency)
	c.text.Set(unitsText(amount))
	return c
}

func (c *Calculator) setShowing(currency string, amount int64, dim bool) {
	c.Currency.Set(currency)
	c.text.Set(unitsText(amount))
	c.exact = nil
	c.typing = false
	c.pending.Set("")
	c.prev = nil
	c.dim.Set(dim)
	c.problem.Set("")
}

func (c *Calculator) clearTo(currency string) {
	c.Currency.Set(currency)
	c.reset("")
}

func (c *Calculator) Display() string {
	text := c.text.Get()
	if text == "" {
		return "0"
	}
	sign := ""
	if strings.HasPrefix(text, "-") {
		sign, text = "-", text[1:]
	}
	whole, decimals, dot := strings.Cut(text, ".")
	shown := sign + groupThousands(whole)
	if dot {
		shown += "." + decimals
	}
	return shown
}

func (c *Calculator) Operator() CalcKey { return c.pending.Get() }

func (c *Calculator) OKText() string {
	if c.waiting() {
		return "="
	}
	return "OK"
}

func (c *Calculator) Dim() bool { return c.dim.Get() }

func (c *Calculator) Problem() string { return c.problem.Get() }

func (c *Calculator) waiting() bool { return c.pending.Get() != "" }

func (c *Calculator) waitingPeek() bool { return c.pending.Peek() != "" }

func (c *Calculator) blank() bool { return c.text.Get() == "" && !c.waiting() }

func (c *Calculator) blankPeek() bool { return c.text.Peek() == "" && !c.waitingPeek() }

func (c *Calculator) Blank() bool { return c.blank() }

func (c *Calculator) value() *big.Rat {
	text := c.text.Get()
	if c.exact != nil {
		return c.exact
	}
	v, ok := new(big.Rat).SetString(strings.TrimSuffix(text, "."))
	if !ok {
		return new(big.Rat)
	}
	return v
}

func (c *Calculator) valuePeek() *big.Rat {
	text := c.text.Peek()
	if c.exact != nil {
		return c.exact
	}
	v, ok := new(big.Rat).SetString(strings.TrimSuffix(text, "."))
	if !ok {
		return new(big.Rat)
	}
	return v
}

func (c *Calculator) amount() int64 { return roundToUnits(c.value()).Int64() }

func (c *Calculator) Press(key CalcKey) {
	c.dim.Set(false)
	c.problem.Set("")
	switch key {
	case KeyClear:
		c.reset("")
	case KeyBack:
		c.back()
	case KeyEquals:
		c.equals()
	case KeyPlus, KeyMinus, KeyTimes, KeyDivide:
		c.operate(key)
	case KeyDot:
		c.dot()
	default:
		c.digits(string(key))
	}
}

func (c *Calculator) equals() {
	if !c.waitingPeek() {
		return
	}
	result, ok := calculate(c.prev, c.pending.Peek(), c.valuePeek())
	c.pending.Set("")
	c.prev = nil
	c.show(result, ok)
}

func (c *Calculator) operate(op CalcKey) {
	if c.waitingPeek() && !c.typing {
		c.pending.Set(op)
		return
	}
	if c.waitingPeek() {
		result, ok := calculate(c.prev, c.pending.Peek(), c.valuePeek())
		if !c.show(result, ok) {
			return
		}
	}
	c.prev = c.valuePeek()
	c.pending.Set(op)
	c.typing = false
}

func (c *Calculator) show(result *big.Rat, ok bool) bool {
	problem := divideByZero
	if ok {
		if rounded := roundToUnits(result); rounded.IsInt64() {
			c.exact = result
			c.typing = false
			c.text.Set(unitsText(rounded.Int64()))
			return true
		}
		problem = tooLarge
	}
	c.reset(problem)
	return false
}

func (c *Calculator) reset(problem string) {
	c.exact = nil
	c.typing = false
	c.prev = nil
	c.text.Set("")
	c.pending.Set("")
	c.dim.Set(false)
	c.problem.Set(problem)
}

func (c *Calculator) typeText(text string) {
	c.exact = nil
	c.typing = true
	c.text.Set(text)
}

func (c *Calculator) back() {
	if c.blankPeek() {
		return
	}
	text := c.text.Peek()
	if c.waitingPeek() && !c.typing {
		text = "0"
	} else if text != "" {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	if strings.Contains(text, ".") {
		text = strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
	}
	if text == "" || text == "-" || text == "-0" {
		text = "0"
	}
	c.typeText(text)
}

func (c *Calculator) dot() {
	current := c.typedSoFar()
	if strings.Contains(current, ".") {
		return
	}
	c.typeText(current + ".")
}

func (c *Calculator) digits(d string) {
	number := c.typedSoFar() + d
	negative := strings.HasPrefix(number, "-")
	number = strings.TrimPrefix(number, "-")
	for len(number) >= 2 && number[0] == '0' && number[1] != '.' {
		number = number[1:]
	}
	whole, decimals, _ := strings.Cut(number, ".")
	if len(whole) > maxWholeDigits || len(decimals) > maxDecimals {
		return
	}
	if negative {
		number = "-" + number
	}
	c.typeText(number)
}

func (c *Calculator) typedSoFar() string {
	text := c.text.Peek()
	if !c.typing || text == "" {
		return "0"
	}
	return text
}

func calculate(prev *big.Rat, op CalcKey, x *big.Rat) (*big.Rat, bool) {
	r := new(big.Rat)
	switch op {
	case KeyPlus:
		r.Add(prev, x)
	case KeyMinus:
		r.Sub(prev, x)
	case KeyTimes:
		r.Mul(prev, x)
	case KeyDivide:
		if x.Sign() == 0 {
			return nil, false
		}
		r.Quo(prev, x)
	}
	return r, true
}

func roundToUnits(value *big.Rat) *big.Int {
	scaled := new(big.Rat).Mul(value, big.NewRat(rules.AmountScale, 1))
	half := big.NewRat(1, 2)
	if scaled.Sign() < 0 {
		half.Neg(half)
	}
	scaled.Add(scaled, half)
	return new(big.Int).Quo(scaled.Num(), scaled.Denom())
}

func unitsText(amount int64) string {
	s := new(big.Rat).SetFrac64(amount, rules.AmountScale).FloatString(maxDecimals)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
