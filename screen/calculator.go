package screen

import (
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/JayWu07291/kuramai/rules"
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
	Currency string

	text    string
	exact   *big.Rat
	typing  bool
	pending CalcKey
	prev    *big.Rat
	dim     bool
	problem string
}

func showing(currency string, amount int64) Calculator {
	return Calculator{Currency: currency, text: unitsText(amount)}
}

func (c Calculator) Display() string {
	text := c.text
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

func (c Calculator) Operator() CalcKey { return c.pending }

func (c Calculator) OKText() string {
	if c.waiting() {
		return "="
	}
	return "OK"
}

func (c Calculator) Dim() bool { return c.dim }

func (c Calculator) Problem() string { return c.problem }

func (c Calculator) waiting() bool { return c.pending != "" }

func (c Calculator) blank() bool { return c.text == "" && !c.waiting() }

func (c Calculator) Blank() bool { return c.blank() }

func (c Calculator) value() *big.Rat {
	if c.exact != nil {
		return c.exact
	}
	v, ok := new(big.Rat).SetString(strings.TrimSuffix(c.text, "."))
	if !ok {
		return new(big.Rat)
	}
	return v
}

func (c Calculator) amount() int64 { return roundToUnits(c.value()).Int64() }

func (c *Calculator) Press(key CalcKey) {
	c.dim, c.problem = false, ""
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
	if !c.waiting() {
		return
	}
	result, ok := calculate(c.prev, c.pending, c.value())
	c.pending, c.prev = "", nil
	c.show(result, ok)
}

func (c *Calculator) operate(op CalcKey) {
	if c.waiting() && !c.typing {
		c.pending = op
		return
	}
	if c.waiting() {
		result, ok := calculate(c.prev, c.pending, c.value())
		if !c.show(result, ok) {
			return
		}
	}
	c.prev, c.pending, c.typing = c.value(), op, false
}

func (c *Calculator) show(result *big.Rat, ok bool) bool {
	problem := divideByZero
	if ok {
		if rounded := roundToUnits(result); rounded.IsInt64() {
			c.text, c.exact, c.typing = unitsText(rounded.Int64()), result, false
			return true
		}
		problem = tooLarge
	}
	c.reset(problem)
	return false
}

func (c *Calculator) reset(problem string) {
	*c = Calculator{Currency: c.Currency, problem: problem}
}

func (c *Calculator) typeText(text string) {
	c.text, c.exact, c.typing = text, nil, true
}

func (c *Calculator) back() {
	if c.blank() {
		return
	}
	text := c.text
	if c.waiting() && !c.typing {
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

func (c Calculator) typedSoFar() string {
	if !c.typing || c.text == "" {
		return "0"
	}
	return c.text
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
