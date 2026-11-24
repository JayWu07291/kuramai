package rules_test

import (
	"encoding/json"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestEditingTheNoteKeepsTheMarketRateOfTheInput(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.21), payByCard("first", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-01", 0.22), payByCard("second", "2027-05-01", "JPY", 1000*yen))
	e := cardLunch("2027-05-01", "JPY", 1000*yen)
	e.Note = "補備註"
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "second", Entry: e, SeenVersion: 1})
	if got := homeOf(t, l, "second"); got != 220*twd {
		t.Errorf("台幣金額是 %d，要 220000", got)
	}
	assertAudit(t, auditOf(t, commit, "second"), map[string][2]string{"note": {"null", `"補備註"`}})
}

func TestEstimatePostingFxRateIsTheHomeAmountOverTheOriginalAmount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.2134), payByCard("pay", "2027-05-01", "JPY", 1800*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 384_120, orig: 1800 * yen, rate: 0.2134, estimate: true},
		{account: "esun", amount: -384_120, orig: -1800 * yen, rate: 0.2134, estimate: true},
	})
}

func inputRate(t *testing.T, row rules.TransactionRow) *rules.Rate {
	t.Helper()
	var v struct {
		MarketRate *rules.Rate `json:"marketRate"`
	}
	if err := json.Unmarshal(row.Input, &v); err != nil {
		t.Fatal(err)
	}
	return v.MarketRate
}

func assertInputRate(t *testing.T, l rules.Ledger, txID string, want rules.Rate) {
	t.Helper()
	tx, _ := l.Transaction(txID)
	got := inputRate(t, tx.TransactionRow)
	switch {
	case want == 0 && got != nil:
		t.Errorf("%s 的市場匯率是 %v，要 null", txID, *got)
	case want != 0 && (got == nil || *got != want):
		t.Errorf("%s 的市場匯率是 %v，要 %v", txID, got, want)
	}
}

func TestFxCostPaymentStoresTheMarketRateTheCallerBrought(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-05-01", 14500*twd, 50000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 0.21), payLunch("pay", "2027-05-02", 1000*yen))
	if got := homeOf(t, l, "pay"); got != 290*twd {
		t.Errorf("台幣金額是 %d，要依換匯成本 290000", got)
	}
	assertInputRate(t, l, "pay", 0.21)
}

func TestChangingTheDateReplacesTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.21), payByCard("pay", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 0.22),
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-05-02", "JPY", 1000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 220*twd {
		t.Errorf("台幣金額是 %d，要 220000", got)
	}
	assertInputRate(t, l, "pay", 0.22)
}

func TestChangingTheAmountKeepsTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.21), payByCard("pay", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-01", 0.25),
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-05-01", "JPY", 2000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 420*twd {
		t.Errorf("台幣金額是 %d，要依 0.21 算成 420000", got)
	}
	assertInputRate(t, l, "pay", 0.21)
}

func TestANewerRateDoesNotChangeATransactionThatHasARate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.21), payByCard("pay", "2027-05-01", "JPY", 1000*yen))
	e := cardLunch("2027-05-01", "JPY", 1000*yen)
	e.Note = "一蘭"
	commit, l := fxSend(t, l, jpyOn("2027-05-01", 0.25), rules.EditTransaction{TxID: "pay", Entry: e, SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 210*twd {
		t.Errorf("台幣金額是 %d，要 210000", got)
	}
	if _, ok := auditOf(t, commit, "pay")["homeAmount"]; ok {
		t.Error("稽核紀錄有台幣金額的修改")
	}
}

func earlierExchangeThenPayment(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-05-01", 14500*twd, 50000*yen),
		payLunch("pay", "2027-05-03", 1000*yen),
	)
	assertInputRate(t, l, "pay", 0.0)
	return l
}

func TestDeletingAnExchangeListsTheCascadesMissingRateAsRequired(t *testing.T) {
	l := earlierExchangeThenPayment(t)
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "ex", SeenVersion: 1}}, Now: fxNow, Actor: "iphone"})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2027-05-03", Required: true})
}

func TestTheRateSuppliedForACascadeIsWrittenIntoItsInput(t *testing.T) {
	commit, l := fxSend(t, earlierExchangeThenPayment(t), jpyOn("2027-05-03", 0.2134), rules.DeleteTransaction{TxID: "ex", SeenVersion: 1})
	var row *rules.TransactionRow
	for i := range commit.Rows.Transactions {
		if commit.Rows.Transactions[i].ID == "pay" {
			row = &commit.Rows.Transactions[i]
		}
	}
	if row == nil {
		t.Fatal("送出沒有連帶交易 pay 的交易列")
	}
	if got := inputRate(t, *row); got == nil || *got != 0.2134 {
		t.Errorf("連帶交易的輸入裡的市場匯率是 %v，要 21340000", got)
	}
	if got := homeOf(t, l, "pay"); got != 213_400 {
		t.Errorf("付款的台幣金額是 %d，要 213400", got)
	}
}

func TestARequiredRateReportedUnavailableFailsTheAssembly(t *testing.T) {
	l := earlierExchangeThenPayment(t)
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "ex", SeenVersion: 1}}, Now: fxNow, Actor: "iphone",
		Rates: rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2027-05-03"}}}})
	assertInputError(t, err, rules.CodeMarketRateUnavailable, "")
}

func TestAnOptionalRateReportedUnavailableLeavesOnlyTheTransactionsNeedingItPending(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-05-01", 14500*twd, 50000*yen))
	in := rules.AssembleInput{
		Changes: []rules.Change{payByCard("card", "2027-05-03", "JPY", 1000*yen), payLunch("cash", "2027-05-03", 1000*yen)},
		Now:     fxNow, Actor: "iphone",
		Rates: rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2027-05-03"}}},
	}
	commit, err := l.Assemble(savedAt(in))
	if err != nil {
		t.Fatal(err)
	}
	l = l.Apply(commit, l.Version()+1)
	for id, want := range map[string]bool{"card": true, "cash": false} {
		if tx, _ := l.Transaction(id); tx.PendingFill != want {
			t.Errorf("%s 的待補算是 %v，要 %v", id, tx.PendingFill, want)
		}
		assertInputRate(t, l, id, 0.0)
	}
}

func TestANewTransactionsOptionalRateIsListedWithTheCurrencyAndTheAccount(t *testing.T) {
	_, err := partialLedger(t, "JPY", jpyCash.ID).Assemble(savedAt(rules.AssembleInput{Now: now, Actor: "iphone", Changes: []rules.Change{
		rules.NewTransaction{TxID: "ramen", Entry: fxLunch("2026-11-11", jpyCash.ID, 1200*yen)},
	}}))
	assertMissing(t, err,
		rules.MissingItem{Kind: rules.MissingCurrency, ID: "JPY"},
		rules.MissingItem{Kind: rules.MissingAccount, ID: jpyCash.ID},
		rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2026-11-11"},
	)
}

func TestReplayUsesTheMarketRateOfEachInput(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.21), payByCard("first", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-01", 0.22), payByCard("second", "2027-05-01", "JPY", 1000*yen))
	r, err := rules.Replay(l.Version(), l.Settings(), l.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int64{"first": 210 * twd, "second": 220 * twd} {
		if got := homeOf(t, r, id); got != want {
			t.Errorf("重放後 %s 的台幣金額是 %d，要 %d", id, got, want)
		}
	}
}

func TestChangingTheCurrencyReplacesTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.21), payByCard("pay", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, market{"USD": {"2027-05-01": 32.5}},
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-05-01", "USD", 10*usd), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 325*twd {
		t.Errorf("台幣金額是 %d，要 10 × 32.5 = 325000", got)
	}
	assertInputRate(t, l, "pay", 32.5)
}

func TestAFillWhoseRateIsReportedUnavailableFails(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-07-01", "JPY", 180*yen))
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.FillEstimate{TxID: "pay"}}, Now: fxNow, Actor: "iphone",
		Rates: rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2027-07-01"}}}})
	assertInputError(t, err, rules.CodeMarketRateUnavailable, "")
}

func TestAnEditThatMakesATransactionShortListsItsMissingRateAsRequired(t *testing.T) {
	l := earlierExchangeThenPayment(t)
	_, err := l.Assemble(rules.AssembleInput{Now: fxNow, Actor: "iphone", Changes: []rules.Change{
		rules.EditTransaction{TxID: "pay", Entry: fxLunch("2027-05-03", jpyCash.ID, 60000*yen), SeenVersion: 1},
	}})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2027-05-03", Required: true})
}

func TestReplayingAtTheStoredFloatRateGivesTheFirstResult(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.21567), payByCard("pay", "2027-05-01", "JPY", 49000*yen))
	first := homeOf(t, l, "pay")
	e := cardLunch("2027-05-01", "JPY", 49000*yen)
	e.Note = "一蘭"
	_, l = fxSend(t, l, nil, rules.EditTransaction{TxID: "pay", Entry: e, SeenVersion: 1})
	if got := homeOf(t, l, "pay"); first != 10_567_830 || got != first {
		t.Errorf("改寫後的台幣金額是 %d，第 1 次是 %d", got, first)
	}
	assertInputRate(t, l, "pay", 0.21567)
}

func TestFillingAtAFloatRateGivesTheSameResultAsANewTransaction(t *testing.T) {
	_, direct := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 0.21567), payByCard("pay", "2027-05-01", "JPY", 49000*yen))
	_, filled := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-05-01", "JPY", 49000*yen))
	_, filled = fxSend(t, filled, jpyOn("2027-05-01", 0.21567), rules.FillEstimate{TxID: "pay"})
	if got, want := homeOf(t, filled, "pay"), homeOf(t, direct, "pay"); got != want || want != 10_567_830 {
		t.Errorf("補算後的台幣金額是 %d，新增時算的是 %d，要 10567830", got, want)
	}
	assertInputRate(t, filled, "pay", 0.21567)
}
