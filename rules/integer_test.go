package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 整數運算（#211）：金額全部用整數算，iPhone 和 Windows 對同一份資料必定算出相同的台幣金額。
// 市場匯率和分錄的 fx_rate 是 1 單位外幣的台幣 × 10^8。

// 3 台幣換 2 日圓：付 1 日圓是 1.5 台幣，往遠離 0 的方向進位成 2。
func TestFxCostAmountRoundsHalfAwayFromZero(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 3, 2*yen))
	_, l = fxSend(t, l, nil, payLunch("a", "2027-04-02", 1*yen))
	if got := homeOf(t, l, "a"); got != 2 {
		t.Errorf("台幣金額是 %d，要 2", got)
	}
}

// 3 台幣換 2 日圓，先付 1 日圓（2 台幣）；付剩下的 1 日圓剛好用完，扣掉剩下的 1 台幣，池歸零。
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

// |原幣| × 台幣成本 = 200,000 × 9,007,199,254,740,993，超過 int64。結果是台幣成本的 2/3。
func TestFxCostAmountIsExactWhenTheProductExceedsInt64(t *testing.T) {
	const cost = 9_007_199_254_740_993
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", cost, 3000*yen))
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-04-02", 2000*yen))
	if got, want := homeOf(t, l, "pay"), int64(6_004_799_503_160_662); got != want {
		t.Errorf("台幣金額是 %d，要 %d", got, want)
	}
}

// 估算金額 = round(|原幣| × 匯率 ÷ 10^10)：1,234,500 × 21,345,678 ÷ 10^10 = 2635.12…；100 × 150,000,000 ÷ 10^10 = 1.5 進位成 2。
// fx_rate 是台幣金額 ÷ 原幣：2635 ÷ 12,345 = 0.21344674…；2 ÷ 1 = 2。
func TestEstimateUsesTheIntegerMarketRate(t *testing.T) {
	for _, c := range []struct {
		name         string
		orig, rate   int64
		want, fxRate int64
	}{
		{"捨去", 12345 * yen, 21_345_678, 2635, 21_344_674},
		{".5 往遠離 0 的方向進位", 1 * yen, 150_000_000, 2, 200_000_000},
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

// 10,000 台幣換 30,000 日圓，付 1,000 日圓是 333 台幣：fx_rate 是 333 ÷ 1,000 × 10^8，不是池的換匯成本 0.3333…。
func TestFxRateIsTheHomeAmountOverTheOriginalAmount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 10000, 30000*yen))
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-04-02", 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 333, orig: 1000 * yen, rate: 33_300_000},
		{account: "cash-jpy", amount: -333, orig: -1000 * yen, rate: 33_300_000},
	})
}

// onlyOneThousandYen 是記憶體帳本：3/31 用 300 台幣換 1,000 日圓。之後同一天付 2 筆 1,000 日圓時，
// 先算的用換匯成本 300，後算的是未補足，用市場匯率 0.21 估算成 210。
func onlyOneThousandYen(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-03-31", 300, 1000*yen))
	return l
}

// 同一次送出、同一天的 2 筆付款：建立時間比較早的先算，不依送出裡的順序。
func TestSameDayOrderFollowsTheCreatedAtPassedIn(t *testing.T) {
	early, late := fxNow.Add(-2*time.Hour), fxNow.Add(-time.Hour)
	_, l := fxSend(t, onlyOneThousandYen(t), jpyOn("2027-04-01", 21_000_000),
		rules.NewTransaction{TxID: "late", Entry: fxLunch("2027-04-01", "cash-jpy", 1000*yen), CreatedAt: late},
		rules.NewTransaction{TxID: "early", Entry: fxLunch("2027-04-01", "cash-jpy", 1000*yen), CreatedAt: early},
	)
	if got := homeOf(t, l, "early"); got != 300 {
		t.Errorf("先建立的付款是 %d 台幣，要 300（先算，用換匯成本）", got)
	}
	if got := homeOf(t, l, "late"); got != 210 {
		t.Errorf("後建立的付款是 %d 台幣，要 210（後算，用市場匯率）", got)
	}
	pay, _ := l.Transaction("early")
	if want := early.UTC().Format(time.RFC3339); pay.CreatedAt != want {
		t.Errorf("建立時間是 %s，要 %s", pay.CreatedAt, want)
	}
}

// 建立時間相同時依 id：「a-pay」排在「b-pay」前面，先算。
func TestSameCreatedAtOrdersById(t *testing.T) {
	_, l := fxSend(t, onlyOneThousandYen(t), jpyOn("2027-04-01", 21_000_000),
		rules.NewTransaction{TxID: "b-pay", Entry: fxLunch("2027-04-01", "cash-jpy", 1000*yen), CreatedAt: fxNow},
		rules.NewTransaction{TxID: "a-pay", Entry: fxLunch("2027-04-01", "cash-jpy", 1000*yen), CreatedAt: fxNow},
	)
	if got := homeOf(t, l, "a-pay"); got != 300 {
		t.Errorf("a-pay 是 %d 台幣，要 300（先算，用換匯成本）", got)
	}
}

func assertDecimals(t *testing.T, currencies []string, want int) {
	t.Helper()
	for _, currency := range currencies {
		if got := rules.DecimalsOf(currency); got != want {
			t.Errorf("%s 的小數位是 %d，要 %d", currency, got, want)
		}
	}
}

func TestTWDJPYAndKRWAmountBoxesHaveNoDecimals(t *testing.T) {
	assertDecimals(t, []string{"TWD", "JPY", "KRW"}, 0)
}

func TestOtherForeignAmountBoxesHaveTwoDecimals(t *testing.T) {
	assertDecimals(t, []string{"USD", "EUR", "CNY", "HKD", "GBP", "THB", "SGD"}, 2)
}
