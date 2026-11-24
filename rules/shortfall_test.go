package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

func TestALaterExchangeFillsTheEarlierShortfall(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payLunch("pay1", "2027-05-01", 49000*yen))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-02", 11000*twd, 50000*yen))
	_, l = fxSend(t, l, nil, payLunch("pay3", "2027-05-03", 1000*yen))
	assertFxPostings(t, l, "pay1", []fxPosting{
		{subcategory: "lunch", amount: 10780 * twd, orig: 49000 * yen, rate: 22_000_000},
		{account: "cash-jpy", amount: -10780 * twd, orig: -49000 * yen, rate: 22_000_000},
	})
	if got := homeOf(t, l, "pay3"); got != 220*twd {
		t.Errorf("5/3 的台幣金額是 %d，要 220000", got)
	}
}

func TestTheSameDayInflowSourceComesBeforeThePayment(t *testing.T) {
	orders := map[string][2]time.Duration{"先記付款": {0, time.Second}, "先記兌換": {time.Second, 0}}
	for name, o := range orders {
		t.Run(name, func(t *testing.T) {
			_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-02", 21_000_000),
				rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-02", "cash-jpy", 1000*yen), CreatedAt: fxNow.Add(o[0])},
				rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-05-02", 11000*twd, 50000*yen), CreatedAt: fxNow.Add(o[1])},
			)
			assertFxPostings(t, l, "pay", []fxPosting{
				{subcategory: "lunch", amount: 220 * twd, orig: 1000 * yen, rate: 22_000_000},
				{account: "cash-jpy", amount: -220 * twd, orig: -1000 * yen, rate: 22_000_000},
			})
		})
	}
}

func TestAFullyFilledShortfallIsNoLongerAnEstimate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payLunch("pay", "2027-05-01", 1000*yen))
	if pay, _ := l.Transaction("pay"); !pay.PendingFill {
		t.Fatal("沒有市場匯率的未補足要是待補算")
	}
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-02", 14500*twd, 50000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 290 * twd, orig: 1000 * yen, rate: 29_000_000},
		{account: "cash-jpy", amount: -290 * twd, orig: -1000 * yen, rate: 29_000_000},
	})
	if pay, _ := l.Transaction("pay"); pay.PendingFill {
		t.Error("補足後不再是待補算")
	}
}

func TestAPartlyFilledShortfallIsStillAnEstimate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payLunch("pay", "2027-05-01", 2000*yen))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-02", 300*twd, 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 510 * twd, orig: 2000 * yen, rate: 25_500_000, estimate: true},
		{account: "cash-jpy", amount: -510 * twd, orig: -2000 * yen, rate: 25_500_000, estimate: true},
	})
}

func TestAnInflowIsSplitExactlyBetweenTheFillAndThePool(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payLunch("pay", "2027-05-01", 1000*yen))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-02", 1000*twd, 3000*yen))
	if got := homeOf(t, l, "pay"); got != 333_333 {
		t.Errorf("補足的部分是 %d，要 333333", got)
	}
	if pool, _ := l.FxCost("JPY", "2027-05-02"); pool != (rules.FxPool{Balance: 2000 * yen, Cost: 666_667}) {
		t.Errorf("池是 %+v，要 2,000 日圓、666.667 台幣", pool)
	}
}

func TestAShortfallLeavesThePoolAtZero(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-05-01", 290*twd, 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 21_000_000), payLunch("pay", "2027-05-02", 2000*yen))
	if pool, _ := l.FxCost("JPY", "2027-05-02"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，要原幣餘額和台幣成本都是 0", pool)
	}
}

func TestTheEarliestShortfallIsFilledFirst(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), market{"JPY": {"2027-05-01": 21_000_000, "2027-05-03": 21_000_000}},
		payLunch("first", "2027-05-01", 1000*yen),
		payLunch("second", "2027-05-03", 1000*yen),
	)
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-06-01", 300*twd, 1000*yen))
	if got := homeOf(t, l, "first"); got != 300*twd {
		t.Errorf("5/1 的付款是 %d，要 300000", got)
	}
	if got := homeOf(t, l, "second"); got != 210*twd {
		t.Errorf("5/3 的付款是 %d，要 210000：還沒補足", got)
	}
}

func TestAPendingForeignIncomeFillsNoShortfall(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payLunch("pay", "2027-05-01", 1000*yen))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-05-02", 1000*yen)})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 210 * twd, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: "cash-jpy", amount: -210 * twd, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-02"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，待補算的外幣收入不進池", pool)
	}
}

func TestTheOpeningBalanceFillsBeforeOtherSameDayInflowSources(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2026-12-31", 21_000_000),
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2026-12-31", jpyBank.ID, 1000*yen)})
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-01-01", 4000*twd, 1000*yen))
	_, l = fxSend(t, l, nil, openingOf(jpyCash.ID, "2027-01-01", 1000*twd, 1000*yen))
	if got := homeOf(t, l, "pay"); got != 1000*twd {
		t.Errorf("付款是 %d，要 1000000：由期初餘額補足", got)
	}
}

func TestASameCurrencyTransferWithoutFxCostIsEstimatedAndLeavesThePool(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-05-01", 0, 0))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 21_000_000), moveYen("move", "2027-05-02", 1000*yen))
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 210 * twd, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: "cash-jpy", amount: -210 * twd, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-02"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，轉帳不進出池", pool)
	}
}

func TestTheNextInflowSourceRevaluesAnEstimatedSameCurrencyTransfer(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-05-01", 0, 0))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 21_000_000), moveYen("move", "2027-05-02", 1000*yen))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-03", 300*twd, 1000*yen))
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 300 * twd, orig: 1000 * yen, rate: 30_000_000},
		{account: "cash-jpy", amount: -300 * twd, orig: -1000 * yen, rate: 30_000_000},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-03"); pool != (rules.FxPool{Balance: 1000 * yen, Cost: 300 * twd}) {
		t.Errorf("池是 %+v，要只有兌換的 1,000 日圓、300 台幣", pool)
	}
}

func TestARevaluedSameCurrencyTransferIsNoLongerPending(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-05-01", 0, 0))
	_, l = fxSend(t, l, nil, moveYen("move", "2027-05-02", 1000*yen))
	if move, _ := l.Transaction("move"); !move.PendingFill {
		t.Fatal("沒有市場匯率、沒有換匯成本的轉帳要是待補算")
	}
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-03", 300*twd, 1000*yen))
	if move, _ := l.Transaction("move"); move.PendingFill {
		t.Error("流入來源改寫後不再是待補算")
	}
}

func TestACashCountShortageBeyondThePoolIsAShortfall(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), jpyOn("2027-05-01", 21_000_000),
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-01", jpyBank.ID, 1000*yen)},
		exchangeInto("ex", "2027-05-02", 300*twd, 1000*yen),
	)
	_, l = fxSend(t, l, jpyOn("2027-05-03", 21_000_000), countJPY("count", "2027-05-03", 0))
	assertFxPostings(t, l, "count", []fxPosting{
		{subcategory: rules.UnrecordedCashID, amount: 210 * twd, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: jpyCash.ID, amount: -210 * twd, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
}

func TestTheCashCountComesLastOnItsDay(t *testing.T) {
	orders := map[string][2]time.Duration{"先記付款": {0, time.Second}, "先記盤點": {time.Second, 0}}
	for name, o := range orders {
		t.Run(name, func(t *testing.T) {
			_, l := fxSend(t, fxCountLedger(t), nil, exchangeInto("ex", "2027-05-01", 3000*twd, 10000*yen))
			_, l = fxSend(t, l, nil,
				rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-02", "cash-jpy", 1000*yen), CreatedAt: fxNow.Add(o[0])},
				rules.NewTransaction{TxID: "count", Entry: rules.CashCount{Date: "2027-05-02", PaymentAccountID: jpyCash.ID, ActualAmount: 8000 * yen}, CreatedAt: fxNow.Add(o[1])},
			)
			if got := homeOf(t, l, "pay"); got != 300*twd {
				t.Errorf("付款是 %d，要 300000", got)
			}
			if got := homeOf(t, l, "count"); got != 300*twd {
				t.Errorf("盤點短少的 1,000 日圓是 %d，要 300000", got)
			}
		})
	}
}
