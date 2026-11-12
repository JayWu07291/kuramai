package rules

import (
	"math"
	"regexp"
	"strconv"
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

// evaluate 先乘除後加減。除以 0 時 ok 是 false。
func evaluate(tokens []string) (value float64, ok bool) {
	num := func(s string) float64 {
		n, _ := strconv.ParseFloat(strings.TrimSuffix(s, "."), 64)
		return n
	}
	var terms []float64
	sign := 1.0
	current := num(tokens[0])
	for i := 1; i+1 < len(tokens); i += 2 {
		op, n := tokens[i], num(tokens[i+1])
		switch op {
		case "×":
			current *= n
		case "÷":
			if n == 0 {
				return 0, false
			}
			current /= n
		default:
			terms = append(terms, sign*current)
			sign = 1
			if op == "−" {
				sign = -1
			}
			current = n
		}
	}
	terms = append(terms, sign*current)
	for _, t := range terms {
		value += t
	}
	return value, true
}

// Settled 是算式算出的結果。
type Settled struct {
	// Amount 是算出的金額（台幣四捨五入到元，外幣到兩位小數）。HasAmount 是 false 時沒有金額：
	// 沒輸入、算式沒打完或不合法。
	Amount    float64
	HasAmount bool
	// Problem 是不能送出的原因，顯示在金額框。沒打完的算式不算問題。
	Problem string
}

// jsRound 和 JavaScript 的 Math.round 相同：.5 往正無限大進位。
func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

// Settle 算出算式的結果，四捨五入到 decimals 位小數（台幣 0、外幣 2），並判斷能不能送出。結果必須大於 0。
func Settle(expr string, decimals int) Settled {
	tokens := tokenPattern.FindAllString(expr, -1)
	if len(tokens) == 0 || isOperator(tokens[len(tokens)-1]) {
		return Settled{}
	}
	value, ok := evaluate(tokens)
	if !ok {
		return Settled{Problem: "不能除以 0"}
	}
	scale := math.Pow(10, float64(decimals))
	// 先消掉浮點誤差（和舊 TS 的 toFixed(6) 相同），0.1+0.2 才會是 0.3、1.005 才會進位。
	scaled, _ := strconv.ParseFloat(strconv.FormatFloat(value*scale, 'f', 6, 64), 64)
	amount := jsRound(scaled) / scale
	s := Settled{Amount: amount, HasAmount: true}
	if amount <= 0 {
		s.Problem = "金額要大於 0"
	}
	return s
}

// AmountInput 是金額框的內容：輸入的算式，加上點常用品項帶入的上次金額。
// 上次金額只在還沒輸入時有效，顯示成淡色，直接按 OK 就用它記帳。Last 是 nil 表示沒有上次金額。
type AmountInput struct {
	Expr string
	Last *float64
}

// PressAmount 是按一個鍵之後的金額框。有上次金額時：按數字從頭輸入、取代上次金額；
// 先按運算符號會接在上次金額後面算（177 按 + 變成 177+）；按 AC 或退格清掉上次金額。
func PressAmount(in AmountInput, key CalcKey) AmountInput {
	if in.Last != nil && in.Expr == "" {
		if key == KeyClear || key == KeyBack {
			return AmountInput{}
		}
		if isOperator(string(key)) {
			return AmountInput{Expr: Press(strconv.FormatFloat(*in.Last, 'f', -1, 64), key)}
		}
	}
	return AmountInput{Expr: Press(in.Expr, key)}
}

// Settle 是金額框的金額：還沒輸入時用上次金額，否則算出算式。
func (in AmountInput) Settle(decimals int) Settled {
	if in.Expr == "" && in.Last != nil {
		return Settle(strconv.FormatFloat(*in.Last, 'f', -1, 64), decimals)
	}
	return Settle(in.Expr, decimals)
}
