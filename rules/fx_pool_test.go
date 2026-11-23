package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestAnAccountsTWDCostIsItsOriginalBalanceTimesTheFxCost(t *testing.T) {
	pool := rules.FxPool{Balance: 8000000, Cost: 22600}
	for orig, want := range map[int64]int64{5000000: 14125, 3000000: 8475, 0: 0} {
		if got := pool.CostOf(orig); got != want {
			t.Errorf("原幣 %d 的台幣成本 %d，要 %d", orig, got, want)
		}
	}
}

func TestATWDCostOfHalfADollarRoundsAwayFromZero(t *testing.T) {
	pool := rules.FxPool{Balance: 200, Cost: 1}
	for orig, want := range map[int64]int64{100: 1, -100: -1} {
		if got := pool.CostOf(orig); got != want {
			t.Errorf("原幣 %d 的台幣成本 %d，要 %d", orig, got, want)
		}
	}
}

func TestAPoolsRateIsTWDPerForeignUnitInRateScale(t *testing.T) {
	if got, ok := (rules.FxPool{Balance: 8000000, Cost: 22600}).Rate(); !ok || got != 28250000 {
		t.Errorf("換匯成本 %d（%v），要 0.2825 × 10^8", got, ok)
	}
}

func TestAnEmptyPoolHasNoRate(t *testing.T) {
	if got, ok := (rules.FxPool{}).Rate(); ok {
		t.Errorf("空的池有換匯成本 %d", got)
	}
}
