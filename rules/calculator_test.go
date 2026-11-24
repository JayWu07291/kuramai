package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func typeKeys(keys ...rules.CalcKey) string {
	expr := ""
	for _, k := range keys {
		expr = rules.Press(expr, k)
	}
	return expr
}

func amount(n int64) rules.Settled { return rules.Settled{Amount: n, HasAmount: true} }

func assertSettled(t *testing.T, got, want rules.Settled) {
	t.Helper()
	if got != want {
		t.Errorf("得到 %+v，要 %+v", got, want)
	}
}

func TestSettleAddsNumbers(t *testing.T) {
	assertSettled(t, rules.Settle("87+87", "TWD"), amount(174))
}

func TestSettleMultipliesAndDividesBeforeAddingAndSubtracting(t *testing.T) {
	assertSettled(t, rules.Settle("2+3×4", "TWD"), amount(14))
	assertSettled(t, rules.Settle("100−20÷4", "TWD"), amount(95))
}

func TestSettleRoundsTWDToWholeDollars(t *testing.T) {
	assertSettled(t, rules.Settle("100÷3", "TWD"), amount(33))
	assertSettled(t, rules.Settle("12.5", "TWD"), amount(13))
}

func TestSettleWithoutInputHasNoAmountAndNoProblem(t *testing.T) {
	assertSettled(t, rules.Settle("", "TWD"), rules.Settled{})
}

func TestSettleUnfinishedExpressionHasNoAmountAndNoProblem(t *testing.T) {
	assertSettled(t, rules.Settle("87+", "TWD"), rules.Settled{})
}

func TestSettleDivisionByZeroCannotBeSubmitted(t *testing.T) {
	assertSettled(t, rules.Settle("5÷0", "TWD"), rules.Settled{Problem: "不能除以 0"})
	assertSettled(t, rules.Settle("5÷0+1", "TWD"), rules.Settled{Problem: "不能除以 0"})
}

func TestSettleResultMustBeAboveZero(t *testing.T) {
	for _, expr := range []string{"5−8", "3−3", "0", "0.4"} {
		t.Run(expr, func(t *testing.T) {
			if got := rules.Settle(expr, "TWD").Problem; got != "金額要大於 0" {
				t.Errorf("提示是 %q，要「金額要大於 0」", got)
			}
		})
	}
}

func TestPressAppendsDigits(t *testing.T) {
	if got := typeKeys("8", "7", "+", "8", "7"); got != "87+87" {
		t.Errorf("得到 %q", got)
	}
}

func TestPressingOperatorsInARowKeepsTheLastOne(t *testing.T) {
	if got := typeKeys("8", "+", "×"); got != "8×" {
		t.Errorf("得到 %q", got)
	}
}

func TestOperatorBeforeAnyDigitDoesNothing(t *testing.T) {
	if got := typeKeys("+", "×"); got != "" {
		t.Errorf("得到 %q", got)
	}
}

func TestBackDeletesTheLastCharacter(t *testing.T) {
	if got := typeKeys("8", "7", "+", "back"); got != "87" {
		t.Errorf("退格後是 %q，要 87", got)
	}
}

func TestACClearsTheExpression(t *testing.T) {
	if got := typeKeys("8", "7", "+", "5", "AC"); got != "" {
		t.Errorf("AC 後是 %q，要空的", got)
	}
}

func TestANumberHasOnlyOneDecimalPoint(t *testing.T) {
	for want, keys := range map[string][]rules.CalcKey{
		"5.5":    {"5", ".", "5", "."},
		"1.5+2.": {"1", ".", "5", "+", "2", ".", "."},
	} {
		if got := typeKeys(keys...); got != want {
			t.Errorf("%v 得到 %q，要 %q", keys, got, want)
		}
	}
}

func TestALeadingDecimalPointAddsZero(t *testing.T) {
	if got := typeKeys(".", "5"); got != "0.5" {
		t.Errorf("得到 %q，要 0.5", got)
	}
}

func TestANumberHasNoExtraLeadingZeros(t *testing.T) {
	for want, keys := range map[string][]rules.CalcKey{
		"7":   {"0", "0", "7"},
		"5":   {"00", "5"},
		"5+3": {"5", "+", "0", "3"},
	} {
		if got := typeKeys(keys...); got != want {
			t.Errorf("%v 得到 %q，要 %q", keys, got, want)
		}
	}
}

func TestANumberHasAtMostNineDigits(t *testing.T) {
	nine := []rules.CalcKey{"9", "9", "9", "9", "9", "9", "9", "9", "9"}
	if got := typeKeys(append(nine, "9")...); got != "999999999" {
		t.Errorf("得到 %q", got)
	}
	if got := typeKeys(append(nine, "+", "1")...); got != "999999999+1" {
		t.Errorf("得到 %q", got)
	}
}

func TestHasOperatorOnlyWhenTheExpressionHasAnOperator(t *testing.T) {
	if rules.HasOperator("87") || !rules.HasOperator("8−7") {
		t.Error("HasOperator 要只在算式有運算符號時是 true")
	}
}

func TestDropTrailingOperatorRemovesOnlyATrailingOperator(t *testing.T) {
	for expr, want := range map[string]string{"87÷": "87", "8÷7": "8÷7"} {
		if got := rules.DropTrailingOperator(expr); got != want {
			t.Errorf("%q 得到 %q，要 %q", expr, got, want)
		}
	}
}

func last(n int64) *int64 { return &n }

func TestPressingADigitReplacesTheLastAmount(t *testing.T) {
	got := rules.PressAmount(rules.AmountInput{Currency: "TWD", Last: last(177)}, "5")
	if got.Expr != "5" || got.Last != nil {
		t.Errorf("得到 %+v，要 5、沒有上次金額", got)
	}
}

func TestPressingAnOperatorContinuesFromTheLastAmount(t *testing.T) {
	got := rules.PressAmount(rules.AmountInput{Currency: "TWD", Last: last(177)}, "+")
	if got.Expr != "177+" || got.Last != nil {
		t.Errorf("得到 %+v，要 177+", got)
	}
}

func TestACAndBackClearTheLastAmount(t *testing.T) {
	for _, key := range []rules.CalcKey{"AC", "back"} {
		got := rules.PressAmount(rules.AmountInput{Currency: "TWD", Last: last(177)}, key)
		if got.Expr != "" || got.Last != nil {
			t.Errorf("按 %s 得到 %+v，要清空", key, got)
		}
	}
}

func TestPressAmountWithoutLastAmountIsPress(t *testing.T) {
	got := rules.PressAmount(rules.AmountInput{Currency: "TWD", Expr: "8"}, "7")
	if got.Expr != "87" || got.Last != nil {
		t.Errorf("得到 %+v", got)
	}
}

func TestAmountInputUsesTheLastAmountBeforeAnyInput(t *testing.T) {
	assertSettled(t, rules.AmountInput{Currency: "TWD", Last: last(177)}.Settle(), amount(177))
	assertSettled(t, rules.AmountInput{Currency: "TWD", Expr: "5"}.Settle(), amount(5))
	assertSettled(t, rules.AmountInput{Currency: "TWD"}.Settle(), rules.Settled{})
}

func TestForeignAmountsRoundToTwoDecimals(t *testing.T) {
	assertSettled(t, rules.Settle("12.5", "USD"), amount(1250))
	assertSettled(t, rules.Settle("100÷3", "USD"), amount(3333))
	assertSettled(t, rules.Settle("0.1+0.2", "USD"), amount(30))
	assertSettled(t, rules.AmountInput{Currency: "USD", Expr: "9.99"}.Settle(), amount(999))
}

func TestForeignAmountBelowOneCentCannotBeSubmitted(t *testing.T) {
	if got := rules.Settle("0.004", "USD").Problem; got != "金額要大於 0" {
		t.Errorf("提示是 %q", got)
	}
}

func TestSettleIsExact(t *testing.T) {
	assertSettled(t, rules.Settle("1.005", "USD"), amount(101))
	assertSettled(t, rules.Settle("10÷3×3", "TWD"), amount(10))
}

func TestYenAmountsRoundToWholeYenAndAreStoredInHundredths(t *testing.T) {
	assertSettled(t, rules.Settle("177.6", "JPY"), amount(17800))
}

func TestPressingAnOperatorContinuesFromAForeignLastAmount(t *testing.T) {
	got := rules.PressAmount(rules.AmountInput{Currency: "USD", Last: last(1250)}, "+")
	if got.Expr != "12.5+" || got.Last != nil {
		t.Errorf("得到 %+v，要 12.5+", got)
	}
}

func TestSettleTooLargeCannotBeSubmitted(t *testing.T) {
	if got := rules.Settle("999999999×999999999×999999999", "TWD"); got.Problem != "金額太大" || got.HasAmount {
		t.Errorf("得到 %+v，要「金額太大」、沒有金額", got)
	}
}

func pressAll(in rules.AmountInput, keys ...rules.CalcKey) rules.AmountInput {
	for _, k := range keys {
		in = rules.PressAmount(in, k)
	}
	return in
}

func TestAFieldThatAllowsNegativeStartsWithAMinus(t *testing.T) {
	in := pressAll(rules.AmountInput{Currency: "TWD", Negative: true}, "−")
	if in.Expr != "−" {
		t.Fatalf("得到 %q，要 −", in.Expr)
	}
	if in = pressAll(in, "+", "×", "5", "0", "0"); in.Expr != "−500" {
		t.Errorf("得到 %q，要 −500", in.Expr)
	}
}

func TestAFieldThatAllowsNegativeSettlesALeadingMinusAsANegativeAmount(t *testing.T) {
	in := pressAll(rules.AmountInput{Currency: "TWD", Negative: true}, "−", "5", "0", "0", "+", "2", "0", "0")
	assertSettled(t, in.Settle(), amount(-300))
}

func TestAFieldThatAllowsNegativeAcceptsZero(t *testing.T) {
	assertSettled(t, rules.AmountInput{Currency: "TWD", Negative: true, Expr: "0"}.Settle(), amount(0))
}

func TestAFieldWithoutNegativeIgnoresALeadingMinus(t *testing.T) {
	if got := pressAll(rules.AmountInput{Currency: "TWD"}, "−", "5"); got.Expr != "5" {
		t.Errorf("得到 %q，要 5", got.Expr)
	}
}

func TestANegativeLastAmountContinuesWithTheMinusKey(t *testing.T) {
	got := rules.PressAmount(rules.AmountInput{Currency: "TWD", Negative: true, Last: last(-500)}, "+")
	if got.Expr != "−500+" {
		t.Errorf("得到 %q，要 −500+", got.Expr)
	}
}

func TestSettleDoesNotPanicOnAMalformedExpression(t *testing.T) {
	for _, expr := range []string{"+5", "×5", "−", "5.5.5", "1-2", "5 5"} {
		t.Run(expr, func(t *testing.T) {
			if got := rules.Settle(expr, "TWD"); got.HasAmount {
				t.Errorf("得到 %+v，要沒有金額", got)
			}
		})
	}
}

func TestSettleALeadingMinusIsANegativeNumber(t *testing.T) {
	assertSettled(t, rules.Settle("−5×3", "TWD"), rules.Settled{Amount: -15, HasAmount: true, Problem: "金額要大於 0"})
}
