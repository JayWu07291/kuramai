package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func preOpeningLedger(t *testing.T, transferRates market) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), transferRates, moveYen("move", "2027-05-05", 1000*yen))
	_, l = fxSend(t, l, nil, openingOf(jpyCash.ID, "2027-05-10", 0, 0))
	_, l = fxSend(t, l, jpyOn("2027-05-06", 22_000_000), rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-06", jpyBank.ID, 1000*yen)})
	return l
}

func TestATransferFromBeforeTheOpeningDateEntersThePoolWhenTheNextInflowSourceRevaluesIt(t *testing.T) {
	l := preOpeningLedger(t, jpyOn("2027-05-05", 21_000_000))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-20", 300*twd, 1000*yen))
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 300 * twd, orig: 1000 * yen, rate: 30_000_000},
		{account: "cash-jpy", amount: -300 * twd, orig: -1000 * yen, rate: 30_000_000},
	})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 300 * twd, orig: 1000 * yen, rate: 30_000_000},
		{account: "esun-jpy", amount: -300 * twd, orig: -1000 * yen, rate: 30_000_000},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-20"); pool != (rules.FxPool{Balance: 1000 * yen, Cost: 300 * twd}) {
		t.Errorf("5/20 的池是 %+v，要 1,000 日圓、300 台幣", pool)
	}
}

func TestATransferFromBeforeTheOpeningDateIsEstimatedAndOutsideThePoolUntilRevalued(t *testing.T) {
	l := preOpeningLedger(t, jpyOn("2027-05-05", 21_000_000))
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 210 * twd, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: "cash-jpy", amount: -210 * twd, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 220 * twd, orig: 1000 * yen, rate: 22_000_000, estimate: true},
		{account: "esun-jpy", amount: -220 * twd, orig: -1000 * yen, rate: 22_000_000, estimate: true},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-10"); pool != (rules.FxPool{}) {
		t.Errorf("改寫前的池是 %+v，轉帳不進池", pool)
	}
}

func TestARevaluedTransferFromBeforeTheOpeningDateIsNoLongerPending(t *testing.T) {
	l := preOpeningLedger(t, nil)
	if move, _ := l.Transaction("move"); !move.PendingFill {
		t.Fatal("沒有市場匯率的轉帳要是待補算")
	}
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-20", 300*twd, 1000*yen))
	if move, _ := l.Transaction("move"); move.PendingFill {
		t.Error("流入來源改寫後不再是待補算")
	}
}

func TestFillingAPendingForeignIncomeRevaluesATransferFromBeforeTheOpeningDate(t *testing.T) {
	l := preOpeningLedger(t, jpyOn("2027-05-05", 21_000_000))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-05-20", 1000*yen)})
	if got, _ := l.Transaction("move"); !got.Postings[0].IsEstimate || got.Postings[0].Amount != 210*twd {
		t.Fatalf("補算前的轉帳是 %+v，要仍是 210000 的估算", got.Postings[0])
	}
	commit, l := fxSend(t, l, jpyOn("2027-05-20", 30_000_000), rules.FillEstimate{TxID: "refund"})
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 300 * twd, orig: 1000 * yen, rate: 30_000_000},
		{account: "cash-jpy", amount: -300 * twd, orig: -1000 * yen, rate: 30_000_000},
	})
	if got := homeOf(t, l, "pay"); got != 300*twd {
		t.Errorf("5/6 的付款是 %d，要 300000", got)
	}
	sent := map[string]bool{}
	for _, r := range commit.Rows.Transactions {
		sent[r.ID] = true
	}
	if !sent["move"] || !sent["pay"] {
		t.Errorf("送出的交易是 %v，轉帳和付款要是連帶交易", sent)
	}
}

func TestDeletingTheRevaluingInflowMakesATransferFromBeforeTheOpeningDateAnEstimateAgain(t *testing.T) {
	l := preOpeningLedger(t, jpyOn("2027-05-05", 21_000_000))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-20", 300*twd, 1000*yen))
	_, l = fxSend(t, l, nil, rules.DeleteTransaction{TxID: "ex", SeenVersion: 1})
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 210 * twd, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: "cash-jpy", amount: -210 * twd, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-20"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，估算的轉帳不進池", pool)
	}
}

func TestDeletingTheRevaluingInflowListsTheTransfersMissingRateAsRequired(t *testing.T) {
	l := preOpeningLedger(t, nil)
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-20", 300*twd, 1000*yen))
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "ex", SeenVersion: 1}}, Now: fxNow, Actor: "iphone"})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2027-05-05", Required: true})
}
