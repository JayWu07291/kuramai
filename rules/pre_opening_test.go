package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 轉出帳戶早於開帳日、沒有換匯成本的同幣別轉帳等流入補足（#225、ADR-0011）。
// 共同的情況：5/5 從現金（JPY）轉 1,000 日圓到日圓活存，之後補記現金（JPY）的開帳日 5/10，5/6 從日圓活存付 1,000 日圓。

// preOpeningLedger 是上面的情況。transferRates 是送出轉帳時呼叫方帶的市場匯率，可以是 nil（轉帳是待補算）。
func preOpeningLedger(t *testing.T, transferRates market) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), transferRates, moveYen("move", "2027-05-05", 1000*yen))
	_, l = fxSend(t, l, nil, openingOf(jpyCash.ID, "2027-05-10", 0, 0))
	_, l = fxSend(t, l, jpyOn("2027-05-06", 22_000_000), rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-06", jpyBank.ID, 1000*yen)})
	return l
}

// issue 的例子：5/20 用 300 台幣換 1,000 日圓。兌換用自己的匯率改寫轉帳，轉帳是 300，不是估算。
// 改寫後轉帳是流入來源，在兌換之前算：補足 5/6 的付款，付款是 300。之後才算兌換，池是 1,000 日圓、300 台幣。
func TestATransferFromBeforeTheOpeningDateEntersThePoolWhenTheNextInflowSourceRevaluesIt(t *testing.T) {
	l := preOpeningLedger(t, jpyOn("2027-05-05", 21_000_000))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-20", 300, 1000*yen))
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 300, orig: 1000 * yen, rate: 30_000_000},
		{account: "cash-jpy", amount: -300, orig: -1000 * yen, rate: 30_000_000},
	})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 300, orig: 1000 * yen, rate: 30_000_000},
		{account: "esun-jpy", amount: -300, orig: -1000 * yen, rate: 30_000_000},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-20"); pool != (rules.FxPool{Balance: 1000 * yen, Cost: 300}) {
		t.Errorf("5/20 的池是 %+v，要 1,000 日圓、300 台幣", pool)
	}
}

// 改寫前，轉帳用市場匯率 0.21 估算，原幣不進池。之後從日圓活存的付款是未補足，用市場匯率 0.22 估算。
func TestATransferFromBeforeTheOpeningDateIsEstimatedAndOutsideThePoolUntilRevalued(t *testing.T) {
	l := preOpeningLedger(t, jpyOn("2027-05-05", 21_000_000))
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 210, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: "cash-jpy", amount: -210, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 220, orig: 1000 * yen, rate: 22_000_000, estimate: true},
		{account: "esun-jpy", amount: -220, orig: -1000 * yen, rate: 22_000_000, estimate: true},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-10"); pool != (rules.FxPool{}) {
		t.Errorf("改寫前的池是 %+v，轉帳不進池", pool)
	}
}

// 沒有市場匯率時，轉帳是待補算；流入來源改寫後，不再是待補算。
func TestARevaluedTransferFromBeforeTheOpeningDateIsNoLongerPending(t *testing.T) {
	l := preOpeningLedger(t, nil)
	if move, _ := l.Transaction("move"); !move.PendingFill {
		t.Fatal("沒有市場匯率的轉帳要是待補算")
	}
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-20", 300, 1000*yen))
	if move, _ := l.Transaction("move"); move.PendingFill {
		t.Error("流入來源改寫後不再是待補算")
	}
}

// 待補算的外幣收入不是流入來源，不改寫轉帳：5/20 的退稅沒有市場匯率，轉帳仍是 210 的估算。
// 補算退稅（0.3，300）後才改寫：轉帳是 300，它補足的 5/6 付款也是 300，兩筆都是連帶交易。
func TestFillingAPendingForeignIncomeRevaluesATransferFromBeforeTheOpeningDate(t *testing.T) {
	l := preOpeningLedger(t, jpyOn("2027-05-05", 21_000_000))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-05-20", 1000*yen)})
	if got, _ := l.Transaction("move"); !got.Postings[0].IsEstimate || got.Postings[0].Amount != 210 {
		t.Fatalf("補算前的轉帳是 %+v，要仍是 210 的估算", got.Postings[0])
	}
	commit, l := fxSend(t, l, jpyOn("2027-05-20", 30_000_000), rules.FillEstimate{TxID: "refund"})
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 300, orig: 1000 * yen, rate: 30_000_000},
		{account: "cash-jpy", amount: -300, orig: -1000 * yen, rate: 30_000_000},
	})
	if got := homeOf(t, l, "pay"); got != 300 {
		t.Errorf("5/6 的付款是 %d，要 300", got)
	}
	sent := map[string]bool{}
	for _, r := range commit.Rows.Transactions {
		sent[r.ID] = true
	}
	if !sent["move"] || !sent["pay"] {
		t.Errorf("送出的交易是 %v，轉帳和付款要是連帶交易", sent)
	}
}

// 刪除改寫它的兌換後，轉帳變回 210 的估算，原幣不進池。
func TestDeletingTheRevaluingInflowMakesATransferFromBeforeTheOpeningDateAnEstimateAgain(t *testing.T) {
	l := preOpeningLedger(t, jpyOn("2027-05-05", 21_000_000))
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-20", 300, 1000*yen))
	_, l = fxSend(t, l, nil, rules.DeleteTransaction{TxID: "ex", SeenVersion: 1})
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 210, orig: 1000 * yen, rate: 21_000_000, estimate: true},
		{account: "cash-jpy", amount: -210, orig: -1000 * yen, rate: 21_000_000, estimate: true},
	})
	if pool, _ := l.FxCost("JPY", "2027-05-20"); pool != (rules.FxPool{}) {
		t.Errorf("池是 %+v，估算的轉帳不進池", pool)
	}
}

// 轉帳送出時沒有市場匯率、被兌換改寫後有了金額：刪除兌換時，組裝回「缺少」，轉帳的（幣別, 交易日）標成必要。
func TestDeletingTheRevaluingInflowListsTheTransfersMissingRateAsRequired(t *testing.T) {
	l := preOpeningLedger(t, nil)
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-05-20", 300, 1000*yen))
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "ex", SeenVersion: 1}}, Now: fxNow, Actor: "iphone"})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2027-05-05", Required: true})
}
