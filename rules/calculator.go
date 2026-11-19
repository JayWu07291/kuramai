package rules

import (
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"
)

// 記帳頁的計算機：畫面上暫存算式，按 OK 時算出結果，只存結果。從 web/src/calculator.ts 移植，
// 2 台 APP 的計算機結果才會相同。減號用 U+2212「−」，和畫面上顯示的一樣。

// CalcKey 是計算機的一個鍵："0"～"9"、"00"、"."、運算符號（+ − × ÷）、"AC"、"back"（退格）。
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
	// maxDigits 是一個數字最多的位數，不算小數點。
	maxDigits   = 9
	operatorSet = "+−×÷"
)

func isOperator(s string) bool {
	return s != "" && utf8.RuneCountInString(s) == 1 && strings.Contains(operatorSet, s)
}

// lastRune 是 s 最後一個字（空字串時是空字串）。
func lastRune(s string) string {
	_, size := utf8.DecodeLastRuneInString(s)
	return s[len(s)-size:]
}

// HasOperator：算式裡有沒有運算符號。只有一個數字時，金額框不顯示算式。
func HasOperator(expr string) bool {
	return strings.ContainsAny(expr, operatorSet)
}

// DropTrailingOperator：算式還沒打完（結尾是運算符號）時，去掉結尾那個符號，先算前面那段。
func DropTrailingOperator(expr string) string {
	if isOperator(lastRune(expr)) {
		return strings.TrimSuffix(expr, lastRune(expr))
	}
	return expr
}

// lastNumber 是算式最後一個數字（還沒打數字時是空字串）。
func lastNumber(expr string) string {
	i := strings.LastIndexAny(expr, operatorSet)
	if i < 0 {
		return expr
	}
	_, size := utf8.DecodeRuneInString(expr[i:])
	return expr[i+size:]
}

// Press 是按一個鍵之後的算式。
func Press(expr string, key CalcKey) string {
	k := string(key)
	switch {
	case key == KeyClear:
		return ""
	case key == KeyBack:
		return strings.TrimSuffix(expr, lastRune(expr))
	case isOperator(k):
		if expr == "" {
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
	// 數字開頭不留多餘的 0：只有 0 的數字再按數字時，取代那個 0。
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

// evaluate 先乘除後加減，用精確的分數（big.Rat）算，不用 float64：2 台 APP 的結果才必定相同。除以 0 時 ok 是 false。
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

// Settled 是算式算出的結果。
type Settled struct {
	// Amount 是算出的金額，單位和儲存相同：台幣是元，外幣是百分之一單位。先四捨五入到金額框的小數位（DecimalsOf）。
	// HasAmount 是 false 時沒有金額：沒輸入、算式沒打完、不合法或太大。
	Amount    int64
	HasAmount bool
	// Problem 是不能送出的原因，顯示在金額框。沒打完的算式不算問題。
	Problem string
}

// storedDecimals 是儲存的小數位：台幣是元，外幣是百分之一單位。
func storedDecimals(currency string) int {
	if currency == HomeCurrency {
		return 0
	}
	return 2
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// Settle 算出算式的結果：四捨五入到幣別 currency 的金額框的小數位（.5 往正無限大進位，和 JavaScript 的 Math.round 相同），
// 再換成儲存的單位，並判斷能不能送出。結果必須大於 0。
func Settle(expr, currency string) Settled {
	tokens := tokenPattern.FindAllString(expr, -1)
	if len(tokens) == 0 || isOperator(tokens[len(tokens)-1]) {
		return Settled{}
	}
	value, ok := evaluate(tokens)
	if !ok {
		return Settled{Problem: "不能除以 0"}
	}
	decimals := DecimalsOf(currency)
	// floor(value × 10^decimals + 1/2)：Rat 的分母是正的，big.Int 的 Div 是向下取整。
	shifted := new(big.Rat).Add(new(big.Rat).Mul(value, new(big.Rat).SetInt(pow10(decimals))), big.NewRat(1, 2))
	rounded := new(big.Int).Div(shifted.Num(), shifted.Denom())
	rounded.Mul(rounded, pow10(storedDecimals(currency)-decimals))
	if !rounded.IsInt64() {
		return Settled{Problem: "金額太大"}
	}
	s := Settled{Amount: rounded.Int64(), HasAmount: true}
	if s.Amount <= 0 {
		s.Problem = "金額要大於 0"
	}
	return s
}

// AmountInput 是金額框的內容：幣別、輸入的算式，加上點常用品項帶入的上次金額。
// 上次金額只在還沒輸入時有效，顯示成淡色，直接按 OK 就用它記帳。Last 是 nil 表示沒有上次金額，單位和儲存相同。
type AmountInput struct {
	Currency string
	Expr     string
	Last     *int64
}

// lastExpr 是上次金額寫成算式：外幣的百分之一單位換回小數，不留結尾的 0（1,250 是 12.5）。
func (in AmountInput) lastExpr() string {
	r := new(big.Rat).SetFrac(big.NewInt(*in.Last), pow10(storedDecimals(in.Currency)))
	s := r.FloatString(storedDecimals(in.Currency))
	if strings.Contains(s, ".") {
		s = strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// PressAmount 是按一個鍵之後的金額框。有上次金額時：按數字從頭輸入、取代上次金額；
// 先按運算符號會接在上次金額後面算（177 按 + 變成 177+）；按 AC 或退格清掉上次金額。
func PressAmount(in AmountInput, key CalcKey) AmountInput {
	if in.Last != nil && in.Expr == "" {
		if key == KeyClear || key == KeyBack {
			return AmountInput{Currency: in.Currency}
		}
		if isOperator(string(key)) {
			return AmountInput{Currency: in.Currency, Expr: Press(in.lastExpr(), key)}
		}
	}
	return AmountInput{Currency: in.Currency, Expr: Press(in.Expr, key)}
}

// Settle 是金額框的金額：還沒輸入時用上次金額，否則算出算式。
func (in AmountInput) Settle() Settled {
	if in.Expr == "" && in.Last != nil {
		return Settle(in.lastExpr(), in.Currency)
	}
	return Settle(in.Expr, in.Currency)
}
