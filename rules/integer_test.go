package rules_test

import (
	"math"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

func TestFxCostAmountRoundsHalfAwayFromZero(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 3, 2*yen))
	_, l = fxSend(t, l, nil, payLunch("a", "2027-04-02", 1*yen))
	if got := homeOf(t, l, "a"); got != 2 {
		t.Errorf("台幣金額是 %d，要 2", got)
	}
}

func TestExhaustingThePoolTakesTheRemainingCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 3, 2*yen))
	_, l = fxSend(t, l, nil, payLunch("a", "2027-04-02", 1*yen))
	_, l = fxSend(t, l, nil, payLunch("b", "2027-04-03", 1*yen))
	if got := homeOf(t, l, "b"); got != 1 {
		t.Errorf("剛好用完的那筆是 %d 台幣，要 1", got)
	}
	pool, err := l.FxCost("JPY", "2027-04-03")
	if err != nil {
		t.Fatal(err)
	}
	if pool != (rules.FxPool{}) {
		t.Errorf("用完後的池是 %+v，要原幣餘額和台幣成本都是 0", pool)
	}
}

func TestFxCostAmountIsExactWhenTheProductExceedsInt64(t *testing.T) {
	const cost = 9_007_199_254_740_993
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", cost, 3000*yen))
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-04-02", 2000*yen))
	if got, want := homeOf(t, l, "pay"), int64(6_004_799_503_160_662); got != want {
		t.Errorf("台幣金額是 %d，要 %d", got, want)
	}
}

func TestEstimateIsTheAmountTimesTheFloatRateRoundedOnce(t *testing.T) {
	for _, c := range []struct {
		name   string
		orig   int64
		rate   rules.Rate
		want   int64
		fxRate rules.Rate
	}{
		{"49,000 JPY × 0.21567", 49000 * yen, 0.21567, int64(math.Round(49_000_000 * 0.21567)), 0.21567},
		{".5 往遠離 0 的方向進位", 1, 1.5, 2, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, l := fxSend(t, fxLedger(t), jpyOn("2027-01-03", c.rate), payByCard("pay", "2027-01-03", "JPY", c.orig))
			assertFxPostings(t, l, "pay", []fxPosting{
				{subcategory: "lunch", amount: c.want, orig: c.orig, rate: c.fxRate, estimate: true},
				{account: "esun", amount: -c.want, orig: -c.orig, rate: c.fxRate, estimate: true},
			})
		})
	}
}

func TestFxRateIsTheHomeAmountOverTheOriginalAmount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 10000*twd, 30000*yen))
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-04-02", 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 333_333, orig: 1000 * yen, rate: 0.333333},
		{account: "cash-jpy", amount: -333_333, orig: -1000 * yen, rate: 0.333333},
	})
}

func onlyOneThousandYen(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-03-31", 300*twd, 1000*yen))
	return l
}

func TestSameDayOrderFollowsTheCreatedAtPassedIn(t *testing.T) {
	early, late := fxNow.Add(-2*time.Hour), fxNow.Add(-time.Hour)
	_, l := fxSend(t, onlyOneThousandYen(t), jpyOn("2027-04-01", 0.21),
		rules.NewTransaction{TxID: "late", Entry: fxLunch("2027-04-01", "cash-jpy", 1000*yen), CreatedAt: late},
		rules.NewTransaction{TxID: "early", Entry: fxLunch("2027-04-01", "cash-jpy", 1000*yen), CreatedAt: early},
	)
	if got := homeOf(t, l, "early"); got != 300*twd {
		t.Errorf("先建立的付款是 %d，要 300000（先算，用換匯成本）", got)
	}
	if got := homeOf(t, l, "late"); got != 210*twd {
		t.Errorf("後建立的付款是 %d，要 210000（後算，用市場匯率）", got)
	}
	pay, _ := l.Transaction("early")
	if want := early.UTC().Format(time.RFC3339); pay.CreatedAt != want {
		t.Errorf("建立時間是 %s，要 %s", pay.CreatedAt, want)
	}
}

func TestSameCreatedAtOrdersById(t *testing.T) {
	_, l := fxSend(t, onlyOneThousandYen(t), jpyOn("2027-04-01", 0.21),
		rules.NewTransaction{TxID: "b-pay", Entry: fxLunch("2027-04-01", "cash-jpy", 1000*yen), CreatedAt: fxNow},
		rules.NewTransaction{TxID: "a-pay", Entry: fxLunch("2027-04-01", "cash-jpy", 1000*yen), CreatedAt: fxNow},
	)
	if got := homeOf(t, l, "a-pay"); got != 300*twd {
		t.Errorf("a-pay 是 %d，要 300000（先算，用換匯成本）", got)
	}
}
