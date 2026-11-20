package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 換匯成本的不足額、補足和流入來源（ADR-0011）：池夠付的部分用換匯成本，不夠的部分是未補足，
// 用交易日的市場匯率估算，不加進池。之後的流入來源先補足最早的未補足。

// P1：5/1 付 49,000 日圓（市場匯率 0.21），5/2 用 11,000 台幣換 50,000 日圓，5/3 付 1,000 日圓。
// 5/1 的 49,000 日圓由 5/2 的兌換補足：11000 × 49000 ÷ 50000 = 10,780。剩下的 1,000 日圓、220 台幣進池，5/3 是 220。
func TestALaterExchangeFillsTheEarlierShortfall(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payLunch("pay1", "2027-05-01", 49000*yen))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-02", 11000, 50000*yen))
	_, l = fxSend(t, l, nil, payLunch("pay3", "2027-05-03", 1000*yen))
	assertFxPostings(t, l, "pay1", []fxPosting{
		{subcategory: "lunch", amount: 10780, orig: 49000 * yen, rate: 22_000_000},
		{account: "cash-jpy", amount: -10780, orig: -49000 * yen, rate: 22_000_000},
	})
	if got := homeOf(t, l, "pay3"); got != 220 {
		t.Errorf("5/3 的台幣金額是 %d，要 220", got)
	}
}

// P2：同一天換 50,000 日圓也付 1,000 日圓。同一天先算流入來源，2 種記帳順序的結果都是 220，都不是估算。
func TestTheSameDayInflowSourceComesBeforeThePayment(t *testing.T) {
	orders := map[string][2]time.Duration{"先記付款": {0, time.Second}, "先記兌換": {time.Second, 0}}
	for name, o := range orders {
		t.Run(name, func(t *testing.T) {
			_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-02", 21_000_000),
				rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-02", "cash-jpy", 1000*yen), CreatedAt: fxNow.Add(o[0])},
				rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-05-02", 11000, 50000*yen), CreatedAt: fxNow.Add(o[1])},
			)
			assertFxPostings(t, l, "pay", []fxPosting{
				{subcategory: "lunch", amount: 220, orig: 1000 * yen, rate: 22_000_000},
				{account: "cash-jpy", amount: -220, orig: -1000 * yen, rate: 22_000_000},
			})
		})
	}
}

// 未補足被補足後，那筆流出不再是估算：記帳時沒有市場匯率（待補算），之後的兌換補足全部後，它不再是待補算。
func TestAFullyFilledShortfallIsNoLongerAnEstimate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payLunch("pay", "2027-05-01", 1000*yen))
	if pay, _ := l.Transaction("pay"); !pay.PendingFill {
		t.Fatal("沒有市場匯率的未補足要是待補算")
	}
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-02", 14500, 50000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 290, orig: 1000 * yen, rate: 29_000_000},
		{account: "cash-jpy", amount: -290, orig: -1000 * yen, rate: 29_000_000},
	})
	if pay, _ := l.Transaction("pay"); pay.PendingFill {
		t.Error("補足後不再是待補算")
	}
}

// 一筆流出只要還有一部分未補足，整筆標成估算：未補足 2,000 日圓，之後的兌換只換到 1,000 日圓。
// 補足的 1,000 日圓是 300，還沒補足的 1,000 日圓用市場匯率 0.21 是 210。
func TestAPartlyFilledShortfallIsStillAnEstimate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payLunch("pay", "2027-05-01", 2000*yen))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-02", 300, 1000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 510, orig: 2000 * yen, rate: 25_500_000, estimate: true},
		{account: "cash-jpy", amount: -510, orig: -2000 * yen, rate: 25_500_000, estimate: true},
	})
}

// 流入的台幣金額 = 補足的部分 + 加進池的部分：1,000 台幣換 3,000 日圓，補足 1,000 日圓是 333，
// 剩下的 2,000 日圓帶 667 台幣進池，加起來是 1,000，不因四捨五入少 1 元。
func TestAnInflowIsSplitExactlyBetweenTheFillAndThePool(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payLunch("pay", "2027-05-01", 1000*yen))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-02", 1000, 3000*yen))
	if got := homeOf(t, l, "pay"); got != 333 {
		t.Errorf("補足的部分是 %d，要 333", got)
	}
	if pool, _ := l.FxCost("JPY", "2027-05-02"); pool != (rules.FxPool{Balance: 2000 * yen, Cost: 667}) {
		t.Errorf("池是 %+v，要 2,000 日圓、667 台幣", pool)
	}
}

// 未補足不加進池：池是 0，不是負數；這個幣別所有帳戶的原幣餘額加總是 −1,000 日圓，負的部分是未補足。
func TestAShortfallLeavesThePoolAtZero(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-05-01", 290, 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 21_000_000), payLunch("pay", "2027-05-02", 2000*yen))
	if pool, _ := l.FxCost("JPY", "2027-05-02"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，要原幣餘額和台幣成本都是 0", pool)
	}
}

// 補足不看時間距離，最早的未補足先補：5/1 和 5/3 各缺 1,000 日圓，6/1 換到的 1,000 日圓補足 5/1 的。
func TestTheEarliestShortfallIsFilledFirst(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), market{"JPY": {"2027-05-01": 21_000_000, "2027-05-03": 21_000_000}},
		payLunch("first", "2027-05-01", 1000*yen),
		payLunch("second", "2027-05-03", 1000*yen),
	)
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-06-01", 300, 1000*yen))
	if got := homeOf(t, l, "first"); got != 300 {
		t.Errorf("5/1 的付款是 %d，要 300", got)
	}
	if got := homeOf(t, l, "second"); got != 210 {
		t.Errorf("5/3 的付款是 %d，要 210：還沒補足", got)
	}
}

// 待補算的外幣收入先不進池，也不補足別的交易：5/1 的付款缺 1,000 日圓，5/2 的退稅沒有市場匯率，付款仍是估算。
func TestAPendingForeignIncomeFillsNoShortfall(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payLunch("pay", "2027-05-01", 1000*yen))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-05-02", 1000*yen)})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 210, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: "cash-jpy", amount: -210, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-02"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，待補算的外幣收入不進池", pool)
	}
}

// 期初餘額在同一天的流入來源中最先算：12/31 日圓活存缺 1,000 日圓，1/1 先建立的兌換（4,000 台幣換 1,000 日圓）
// 仍排在現金（JPY）的期初餘額（1,000 台幣、1,000 日圓）之後，所以由期初餘額補足，付款是 1,000。
func TestTheOpeningBalanceFillsBeforeOtherSameDayInflowSources(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2026-12-31", 21_000_000),
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2026-12-31", jpyBank.ID, 1000*yen)})
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-01-01", 4000, 1000*yen))
	_, l = fxSend(t, l, nil, openingOf(jpyCash.ID, "2027-01-01", 1000, 1000*yen))
	if got := homeOf(t, l, "pay"); got != 1000 {
		t.Errorf("付款是 %d，要 1000：由期初餘額補足", got)
	}
}

// 同幣別帳戶之間的轉帳不進出池：還沒有換匯成本時用市場匯率 0.21，標成估算，池仍是 0。
func TestASameCurrencyTransferWithoutFxCostIsEstimatedAndLeavesThePool(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-05-01", 0, 0))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 21_000_000), moveYen("move", "2027-05-02", 1000*yen))
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 210, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: "cash-jpy", amount: -210, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-02"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，轉帳不進出池", pool)
	}
}

// 沒有換匯成本時的同幣別轉帳等流入補足：之後的第 1 筆流入來源用它的匯率改寫轉帳，轉帳不再是估算。
// 轉帳不消耗那筆流入的原幣：300 台幣換 1,000 日圓後，轉帳是 300，池是 1,000 日圓、300 台幣。
func TestTheNextInflowSourceRevaluesAnEstimatedSameCurrencyTransfer(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-05-01", 0, 0))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 21_000_000), moveYen("move", "2027-05-02", 1000*yen))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-03", 300, 1000*yen))
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 300, orig: 1000 * yen, rate: 30_000_000},
		{account: "cash-jpy", amount: -300, orig: -1000 * yen, rate: 30_000_000},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-03"); pool != (rules.FxPool{Balance: 1000 * yen, Cost: 300}) {
		t.Errorf("池是 %+v，要只有兌換的 1,000 日圓、300 台幣", pool)
	}
}

// 等流入補足的轉帳沒有市場匯率時是待補算；之後的流入來源改寫它後，不再是待補算。
func TestARevaluedSameCurrencyTransferIsNoLongerPending(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-05-01", 0, 0))
	_, l = fxSend(t, l, nil, moveYen("move", "2027-05-02", 1000*yen))
	if move, _ := l.Transaction("move"); !move.PendingFill {
		t.Fatal("沒有市場匯率、沒有換匯成本的轉帳要是待補算")
	}
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-03", 300, 1000*yen))
	if move, _ := l.Transaction("move"); move.PendingFill {
		t.Error("流入來源改寫後不再是待補算")
	}
}

// 估算的金額不加進池：轉出帳戶之後才補記開帳日、轉帳早於它時，只有轉入那邊算進池。
// 這時沒有換匯成本，轉帳用市場匯率估算，原幣不進池，之後從轉入帳戶的付款是未補足，仍是估算。
func TestAnEstimatedTransferFromBeforeTheOpeningDateDoesNotEnterThePool(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-05", 21_000_000), moveYen("move", "2027-05-05", 1000*yen))
	_, l = fxSend(t, l, nil, openingOf(jpyCash.ID, "2027-05-10", 0, 0))
	_, l = fxSend(t, l, jpyOn("2027-05-06", 22_000_000), rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-06", jpyBank.ID, 1000*yen)})
	if pool, _ := l.FxCost("JPY", "2027-05-05"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，估算的轉帳不進池", pool)
	}
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 220, orig: 1000 * yen, rate: 22_000_000, estimate: true},
		{account: "esun-jpy", amount: -220, orig: -1000 * yen, rate: 22_000_000, estimate: true},
	})
}

// 現金盤點的短少照流出的規則算：日圓活存先缺 1,000 日圓，兌換到現金（JPY）的 1,000 日圓補足它，池是 0。
// 之後盤點現金（JPY）是 0，短少的 1,000 日圓池付不出，是未補足，用市場匯率 0.21，標成估算。
func TestACashCountShortageBeyondThePoolIsAShortfall(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), jpyOn("2027-05-01", 21_000_000),
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-01", jpyBank.ID, 1000*yen)},
		exchangeInto("ex", "2027-05-02", 300, 1000*yen),
	)
	_, l = fxSend(t, l, jpyOn("2027-05-03", 21_000_000), countJPY("count", "2027-05-03", 0))
	assertFxPostings(t, l, "count", []fxPosting{
		{subcategory: rules.UnrecordedCashID, amount: 210, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: jpyCash.ID, amount: -210, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
}

// 現金盤點排在當天的最後：同一天的付款和盤點，2 種記帳順序的結果相同。
func TestTheCashCountComesLastOnItsDay(t *testing.T) {
	orders := map[string][2]time.Duration{"先記付款": {0, time.Second}, "先記盤點": {time.Second, 0}}
	for name, o := range orders {
		t.Run(name, func(t *testing.T) {
			_, l := fxSend(t, fxCountLedger(t), nil, exchangeInto("ex", "2027-05-01", 3000, 10000*yen))
			_, l = fxSend(t, l, nil,
				rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-02", "cash-jpy", 1000*yen), CreatedAt: fxNow.Add(o[0])},
				rules.NewTransaction{TxID: "count", Entry: rules.CashCount{Date: "2027-05-02", PaymentAccountID: jpyCash.ID, ActualAmount: 8000 * yen}, CreatedAt: fxNow.Add(o[1])},
			)
			if got := homeOf(t, l, "pay"); got != 300 {
				t.Errorf("付款是 %d，要 300", got)
			}
			if got := homeOf(t, l, "count"); got != 300 {
				t.Errorf("盤點短少的 1,000 日圓是 %d，要 300", got)
			}
		})
	}
}
