package rules

import (
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"
)

type CalcKey string

const (
	KeyPlus   CalcKey = "+"
	KeyMinus  CalcKey = "−"
	KeyTimes  CalcKey = "×"
	KeyDivide CalcKey = "÷"
	KeyDot    CalcKey = "."
	KeyClear  CalcKey = "AC"
	KeyBack   CalcKey = "back"
)

const (
	maxDigits   = 9
	operatorSet = "+−×÷"
)

func isOperator(s string) bool {
	return s != "" && utf8.RuneCountInString(s) == 1 && strings.Contains(operatorSet, s)
}

func lastRune(s string) string {
	_, size := utf8.DecodeLastRuneInString(s)
	return s[len(s)-size:]
}

func HasOperator(expr string) bool {
	return strings.ContainsAny(expr, operatorSet)
}

func DropTrailingOperator(expr string) string {
	if isOperator(lastRune(expr)) {
		return strings.TrimSuffix(expr, lastRune(expr))
	}
	return expr
}

func lastNumber(expr string) string {
	i := strings.LastIndexAny(expr, operatorSet)
	if i < 0 {
		return expr
	}
	_, size := utf8.DecodeRuneInString(expr[i:])
	return expr[i+size:]
}

func Press(expr string, key CalcKey) string {
	k := string(key)
	switch {
	case key == KeyClear:
		return ""
	case key == KeyBack:
		return strings.TrimSuffix(expr, lastRune(expr))
	case isOperator(k):
		if DropTrailingOperator(expr) == "" {
			return expr
		}
		return DropTrailingOperator(expr) + k
	}
	current := lastNumber(expr)
	if key == KeyDot {
		if strings.Contains(current, ".") {
			return expr
		}
		if current == "" {
			return expr + "0."
		}
		return expr + "."
	}
	head := expr[:len(expr)-len(current)]
	number := current + k
	for len(number) >= 2 && number[0] == '0' && number[1] >= '0' && number[1] <= '9' {
		number = number[1:]
	}
	if len(strings.Replace(number, ".", "", 1)) > maxDigits {
		return expr
	}
	return head + number
}

var tokenPattern = regexp.MustCompile(`\d+(?:\.\d*)?|[+−×÷]`)

func wellFormed(expr string, tokens []string) bool {
	if strings.Join(tokens, "") != expr {
		return false
	}
	for i, tok := range tokens {
		if isOperator(tok) != (i%2 == 1) {
			return false
		}
	}
	return true
}

func evaluate(tokens []string) (value *big.Rat, ok bool) {
	num := func(s string) *big.Rat {
		n, _ := new(big.Rat).SetString(strings.TrimSuffix(s, "."))
		return n
	}
	value = new(big.Rat)
	current := num(tokens[0])
	negative := false
	add := func() {
		if negative {
			value.Sub(value, current)
		} else {
			value.Add(value, current)
		}
	}
	for i := 1; i+1 < len(tokens); i += 2 {
		op, n := tokens[i], num(tokens[i+1])
		switch op {
		case "×":
			current.Mul(current, n)
		case "÷":
			if n.Sign() == 0 {
				return nil, false
			}
			current.Quo(current, n)
		default:
			add()
			negative = op == "−"
			current = n
		}
	}
	add()
	return value, true
}

const problemNotAboveZero = "金額要大於 0"

type Settled struct {
	Amount    int64
	HasAmount bool
	Problem   string
}

func storedDecimals(currency string) int {
	if currency == HomeCurrency {
		return 0
	}
	return 2
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

func Settle(expr, currency string) Settled {
	if strings.HasPrefix(expr, string(KeyMinus)) {
		expr = "0" + expr
	}
	tokens := tokenPattern.FindAllString(expr, -1)
	if len(tokens) == 0 || !wellFormed(expr, tokens) || isOperator(tokens[len(tokens)-1]) {
		return Settled{}
	}
	value, ok := evaluate(tokens)
	if !ok {
		return Settled{Problem: "不能除以 0"}
	}
	decimals := DecimalsOf(currency)
	shifted := new(big.Rat).Add(new(big.Rat).Mul(value, new(big.Rat).SetInt(pow10(decimals))), big.NewRat(1, 2))
	rounded := new(big.Int).Div(shifted.Num(), shifted.Denom())
	rounded.Mul(rounded, pow10(storedDecimals(currency)-decimals))
	if !rounded.IsInt64() {
		return Settled{Problem: "金額太大"}
	}
	s := Settled{Amount: rounded.Int64(), HasAmount: true}
	if s.Amount <= 0 {
		s.Problem = problemNotAboveZero
	}
	return s
}

type AmountInput struct {
	Currency string
	Expr     string
	Last     *int64
	Negative bool
}

func (in AmountInput) lastExpr() string {
	r := new(big.Rat).SetFrac(big.NewInt(*in.Last), pow10(storedDecimals(in.Currency)))
	s := r.FloatString(storedDecimals(in.Currency))
	if strings.Contains(s, ".") {
		s = strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
	}
	return strings.Replace(s, "-", string(KeyMinus), 1)
}

func PressAmount(in AmountInput, key CalcKey) AmountInput {
	out := AmountInput{Currency: in.Currency, Negative: in.Negative}
	untouched := in.Last != nil && in.Expr == ""
	switch {
	case untouched && (key == KeyClear || key == KeyBack):
	case untouched && isOperator(string(key)):
		out.Expr = Press(in.lastExpr(), key)
	case in.Negative && in.Expr == "" && key == KeyMinus:
		out.Expr = string(KeyMinus)
	default:
		out.Expr = Press(in.Expr, key)
	}
	return out
}

func (in AmountInput) Settle() Settled {
	expr := in.Expr
	if expr == "" && in.Last != nil {
		expr = in.lastExpr()
	}
	s := Settle(expr, in.Currency)
	if in.Negative && s.HasAmount && s.Problem == problemNotAboveZero {
		s.Problem = ""
	}
	return s
}
