package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func fxCountLedger(t *testing.T) rules.Ledger {
	t.Helper()
	s := fxSettings()
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, IsSystem: true})
	return ledgerOf(t, s)
}

func countJPY(id, date string, actual int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: rules.CashCount{Date: date, PaymentAccountID: jpyCash.ID, ActualAmount: actual}}
}

func TestForeignOpeningBalanceRecordsOrigAmountAndHomeCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-01-01", 2900*twd, 10000*yen))
	tx, _ := l.Transaction(rules.OpeningTxID(jpyCash.ID))
	p := tx.Postings[0]
	if len(tx.Postings) != 1 || p.Amount != 2900*twd || p.OrigAmount == nil || *p.OrigAmount != 10000*yen || p.FxRate == nil || *p.FxRate != 29_000_000 || p.IsEstimate {
		t.Errorf("分錄是 %+v，要現金（JPY）+2900000、原幣 10,000 日圓、匯率 0.29", tx.Postings)
	}
	if pool, _ := l.FxCost("JPY", "2027-01-01"); pool != (rules.FxPool{Balance: 10000 * yen, Cost: 2900 * twd}) {
		t.Errorf("開帳日的池是 %+v，要 10,000 日圓、2,900 台幣", pool)
	}
}

func TestForeignOpeningBalanceStartsTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-01-01", 2900*twd, 10000*yen))
	_, l = fxSend(t, l, nil, payLunch("lunch", "2027-01-02", 1000*yen))
	if got := homeOf(t, l, "lunch"); got != 290*twd {
		t.Errorf("付 1,000 日圓的台幣金額是 %d，要 290000", got)
	}
}

func TestForeignOpeningBalanceIsFirstOnTheOpeningDate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-01-01", 4000*twd, 1000*yen))
	_, l = fxSend(t, l, nil, openingOf(jpyCash.ID, "2027-01-01", 1000*twd, 1000*yen))
	_, l = fxSend(t, l, nil, payLunch("lunch", "2027-01-01", 1000*yen))
	if got := homeOf(t, l, "lunch"); got != 2500*twd {
		t.Errorf("台幣金額是 %d，要 2500000", got)
	}
}

func TestForeignPaymentBeforeTheOpeningDateIsRejected(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-11-10", 2900*twd, 10000*yen))
	assertInputError(t, assemble(l, payLunch("lunch", "2027-11-01", 100*yen)), rules.CodeBeforeOpeningDate, "")
}

func TestForeignTransferBeforeTheReceivingAccountsOpeningDateIsRejected(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-07-01", 14500*twd, 50000*yen),
		openingOf(jpyBank.ID, "2027-07-10", 2000*twd, 10000*yen),
	)
	err := assemble(l, rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-07-05", FromAccountID: jpyCash.ID, ToAccountID: jpyBank.ID, Amount: 1000 * yen}})
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
}

func TestEachAccountJoinsTheFxCostFromItsOwnOpeningDate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-07-01", 14500*twd, 50000*yen),
		openingOf(jpyBank.ID, "2027-07-10", 2000*twd, 10000*yen),
	)
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "lunch", Entry: fxLunch("2027-07-11", jpyBank.ID, 1000*yen)})
	if got := homeOf(t, l, "lunch"); got != 275*twd {
		t.Errorf("台幣金額是 %d，要 275000", got)
	}
}

func TestTransferBeforeALaterOpeningDateCountsOnlyTheSendingSide(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-08-01", 14500*twd, 50000*yen),
		rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-08-05", FromAccountID: jpyCash.ID, ToAccountID: jpyBank.ID, Amount: 10000 * yen}},
	)
	_, l = fxSend(t, l, nil, openingOf(jpyBank.ID, "2027-08-10", 2000*twd, 10000*yen))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "lunch", Entry: fxLunch("2027-08-11", jpyBank.ID, 1000*yen)})
	if got := homeOf(t, l, "lunch"); got != 272*twd {
		t.Errorf("台幣金額是 %d，要 272000", got)
	}
}

func TestForeignCashCountDifferenceIsValuedAtTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), nil, exchangeInto("ex", "2027-09-01", 14500*twd, 50000*yen))
	commit, l := fxSend(t, l, nil, countJPY("count", "2027-09-02", 49000*yen))
	assertFxPostings(t, l, "count", []fxPosting{
		{subcategory: rules.UnrecordedCashID, amount: 290 * twd, orig: 1000 * yen, rate: 29_000_000},
		{account: jpyCash.ID, amount: -290 * twd, orig: -1000 * yen, rate: 29_000_000},
	})
	assertAudit(t, auditOf(t, commit, "count"), map[string][2]string{
		"kind":             {"<nil>", `"cash_count"`},
		"date":             {"<nil>", `"2027-09-02"`},
		"paymentAccountId": {"<nil>", `"cash-jpy"`},
		"actualAmount":     {"<nil>", "49000000"},
		"bookBalance":      {"<nil>", "50000000"},
		"amount":           {"<nil>", "1000000"},
		"homeAmount":       {"<nil>", "290000"},
	})
}

func TestForeignCashCountSurplusUsesTheMarketRateAndEntersThePool(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), nil, exchangeInto("ex", "2027-09-03", 14500*twd, 50000*yen))
	_, l = fxSend(t, l, jpyOn("2027-09-04", 21_340_000), countJPY("count", "2027-09-04", 50500*yen))
	assertFxPostings(t, l, "count", []fxPosting{
		{subcategory: rules.UnrecordedCashID, amount: -106_700, orig: -500 * yen, rate: 21_340_000},
		{account: jpyCash.ID, amount: 106_700, orig: 500 * yen, rate: 21_340_000},
	})
	if pool, _ := l.FxCost("JPY", "2027-09-04"); pool != (rules.FxPool{Balance: 50500 * yen, Cost: 14_606_700}) {
		t.Errorf("盤點後的池是 %+v，要 50,500 日圓、14,606.7 台幣", pool)
	}
}

func TestPaymentAfterAForeignCashCountIsRevalued(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), nil,
		exchangeInto("ex1", "2027-09-05", 1000*twd, 1000*yen),
		exchangeInto("ex2", "2027-09-06", 4000*twd, 1000*yen),
		payLunch("lunch", "2027-09-07", 1500*yen),
	)
	if got := homeOf(t, l, "lunch"); got != 3750*twd {
		t.Fatalf("盤點前付款的台幣金額是 %d，要 3750000", got)
	}
	_, l = fxSend(t, l, jpyOn("2027-09-07", 21_340_000), countJPY("count", "2027-09-06", 1000*yen))
	if got := homeOf(t, l, "lunch"); got != 2_606_700 {
		t.Errorf("盤點後付款的台幣金額是 %d，要 2606700", got)
	}
}

func TestForeignRecountIsRevaluedAtTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), nil, exchangeInto("ex", "2027-09-08", 14500*twd, 50000*yen))
	_, l = fxSend(t, l, nil, countJPY("count", "2027-09-09", 49000*yen))
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "count", Entry: rules.CashCount{Date: "2027-09-09", PaymentAccountID: jpyCash.ID, ActualAmount: 49500 * yen}, SeenVersion: 1})
	if got := homeOf(t, l, "count"); got != 145*twd {
		t.Errorf("台幣差額是 %d，要 145000", got)
	}
	assertAudit(t, auditOf(t, commit, "count"), map[string][2]string{
		"actualAmount": {"49000000", "49500000"},
		"amount":       {"1000000", "500000"},
		"homeAmount":   {"290000", "145000"},
	})
}

func TestPaymentAfterADeletedForeignCashCountIsRevalued(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), jpyOn("2027-09-12", 21_340_000),
		exchangeInto("ex1", "2027-09-10", 1000*twd, 1000*yen),
		exchangeInto("ex2", "2027-09-11", 4000*twd, 1000*yen),
		countJPY("count", "2027-09-11", 1000*yen),
		payLunch("lunch", "2027-09-12", 1500*yen),
	)
	if got := homeOf(t, l, "lunch"); got != 2_606_700 {
		t.Fatalf("刪除盤點前付款的台幣金額是 %d，要 2606700", got)
	}
	_, l = fxSend(t, l, nil, rules.DeleteTransaction{TxID: "count", SeenVersion: 1})
	assertFxPostings(t, l, "lunch", []fxPosting{
		{subcategory: "lunch", amount: 3750 * twd, orig: 1500 * yen, rate: 250_000_000},
		{account: "cash-jpy", amount: -3750 * twd, orig: -1500 * yen, rate: 250_000_000},
	})
}

func TestForeignBankAccountHasNoCashCount(t *testing.T) {
	err := assemble(fxCountLedger(t), rules.NewTransaction{TxID: "count", Entry: rules.CashCount{Date: "2027-09-09", PaymentAccountID: jpyBank.ID}})
	assertInputError(t, err, rules.CodeNotCashAccount, "")
}
