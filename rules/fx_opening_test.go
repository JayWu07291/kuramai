package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 外幣帳戶的期初餘額和現金盤點，移植自舊的 foreign-cash.test.ts（「切換日」「外幣現金帳戶的現金盤點」「同幣別的外幣帳戶」）。
// 金額照搬舊測試（日圓整數），這裡乘上 yen 換成百分之一單位。

// fxCountLedger 是 fxLedger 再加上「未記錄的現金支出」的記憶體帳本。
func fxCountLedger(t *testing.T) rules.Ledger {
	t.Helper()
	s := fxSettings()
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, IsSystem: true})
	return ledgerOf(t, s)
}

func countJPY(id, date string, actual int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: rules.CashCount{Date: date, PaymentAccountID: jpyCash.ID, ActualAmount: actual}}
}

// 外幣帳戶的期初餘額同時記原幣金額和台幣成本：2,900 台幣、10,000 日圓，匯率 0.29。
func TestForeignOpeningBalanceRecordsOrigAmountAndHomeCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-01-01", 2900, 10000*yen))
	tx, _ := l.Transaction(rules.OpeningTxID(jpyCash.ID))
	p := tx.Postings[0]
	if len(tx.Postings) != 1 || p.Amount != 2900 || p.OrigAmount == nil || *p.OrigAmount != 10000*yen || p.FxRate == nil || *p.FxRate != 29_000_000 || p.IsEstimate {
		t.Errorf("分錄是 %+v，要現金（JPY）+2900、原幣 10,000 日圓、匯率 0.29", tx.Postings)
	}
	if pool, _ := l.FxCost("JPY", "2027-01-01"); pool != (rules.FxPool{Balance: 10000 * yen, Cost: 2900}) {
		t.Errorf("開帳日的池是 %+v，要 10,000 日圓、2,900 台幣", pool)
	}
}

// 期初餘額是換匯成本的起點：開帳日之後的付款依它的換匯成本計算。
func TestForeignOpeningBalanceStartsTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-01-01", 2900, 10000*yen))
	_, l = fxSend(t, l, nil, payLunch("lunch", "2027-01-02", 1000*yen))
	if got := homeOf(t, l, "lunch"); got != 290 {
		t.Errorf("付 1,000 日圓的台幣金額是 %d，要 290", got)
	}
}

// 期初餘額排在開帳日當天的最前面：同一天先建立的兌換也排在它後面。
func TestForeignOpeningBalanceIsFirstOnTheOpeningDate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-01-01", 4000, 1000*yen))
	_, l = fxSend(t, l, nil, openingOf(jpyCash.ID, "2027-01-01", 1000, 1000*yen))
	// 期初 1000 日圓 @1、兌換 1000 日圓 @4：付 1000 日圓時兩者都在前面，(1000 + 4000) ÷ 2000 × 1000。
	_, l = fxSend(t, l, nil, payLunch("lunch", "2027-01-01", 1000*yen))
	if got := homeOf(t, l, "lunch"); got != 2500 {
		t.Errorf("台幣金額是 %d，要 2500", got)
	}
}

// 開帳日之前的交易不算換匯成本：外幣現金付款的交易日不能早於帳戶的開帳日。
func TestForeignPaymentBeforeTheOpeningDateIsRejected(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, openingOf(jpyCash.ID, "2027-11-10", 2900, 10000*yen))
	assertInputError(t, assemble(l, payLunch("lunch", "2027-11-01", 100*yen)), rules.CodeBeforeOpeningDate, "")
}

// 同幣別的轉帳轉入開帳日之後才設期初餘額的帳戶：轉帳早於轉入帳戶的開帳日時擋下。
func TestForeignTransferBeforeTheReceivingAccountsOpeningDateIsRejected(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-07-01", 14500, 50000*yen),
		openingOf(jpyBank.ID, "2027-07-10", 2000, 10000*yen),
	)
	err := assemble(l, rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-07-05", FromAccountID: jpyCash.ID, ToAccountID: jpyBank.ID, Amount: 1000 * yen}})
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
}

// 每個帳戶從自己的開帳日起加入這個幣別的換匯成本：(14500 + 2000) ÷ (50000 + 10000) × 1000。
func TestEachAccountJoinsTheFxCostFromItsOwnOpeningDate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-07-01", 14500, 50000*yen),
		openingOf(jpyBank.ID, "2027-07-10", 2000, 10000*yen),
	)
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "lunch", Entry: fxLunch("2027-07-11", jpyBank.ID, 1000*yen)})
	if got := homeOf(t, l, "lunch"); got != 275 {
		t.Errorf("台幣金額是 %d，要 275", got)
	}
}

// 轉入帳戶之後才設的開帳日晚於轉帳時，轉出那邊照樣算出去，錢不會算兩次：(11600 + 2000) ÷ (40000 + 10000) × 1000。
func TestTransferBeforeALaterOpeningDateCountsOnlyTheSendingSide(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-08-01", 14500, 50000*yen),
		rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-08-05", FromAccountID: jpyCash.ID, ToAccountID: jpyBank.ID, Amount: 10000 * yen}},
	)
	_, l = fxSend(t, l, nil, openingOf(jpyBank.ID, "2027-08-10", 2000, 10000*yen))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "lunch", Entry: fxLunch("2027-08-11", jpyBank.ID, 1000*yen)})
	if got := homeOf(t, l, "lunch"); got != 272 {
		t.Errorf("台幣金額是 %d，要 272", got)
	}
}

// 外幣現金帳戶的現金盤點比的是原幣餘額，差額依換匯成本換算成台幣：少 1,000 日圓，0.29 × 1000 = 290。
func TestForeignCashCountDifferenceIsValuedAtTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), nil, exchangeInto("ex", "2027-09-01", 14500, 50000*yen))
	commit, l := fxSend(t, l, nil, countJPY("count", "2027-09-02", 49000*yen))
	assertFxPostings(t, l, "count", []fxPosting{
		{subcategory: rules.UnrecordedCashID, amount: 290, orig: 1000 * yen, rate: 29_000_000},
		{account: jpyCash.ID, amount: -290, orig: -1000 * yen, rate: 29_000_000},
	})
	assertAudit(t, auditOf(t, commit, "count"), map[string][2]string{
		"kind":             {"<nil>", `"cash_count"`},
		"date":             {"<nil>", `"2027-09-02"`},
		"paymentAccountId": {"<nil>", `"cash-jpy"`},
		"actualAmount":     {"<nil>", "4900000"},
		"bookBalance":      {"<nil>", "5000000"},
		"amount":           {"<nil>", "100000"},
		"homeAmount":       {"<nil>", "290"},
	})
}

// 錢包比帳上多 500 日圓：差額 −500 是流入來源，用交易日的市場匯率 500 × 0.2134 = 107，不是估算，並進池。
func TestForeignCashCountSurplusUsesTheMarketRateAndEntersThePool(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), nil, exchangeInto("ex", "2027-09-03", 14500, 50000*yen))
	_, l = fxSend(t, l, jpyOn("2027-09-04", 21_340_000), countJPY("count", "2027-09-04", 50500*yen))
	assertFxPostings(t, l, "count", []fxPosting{
		{subcategory: rules.UnrecordedCashID, amount: -107, orig: -500 * yen, rate: 21_400_000},
		{account: jpyCash.ID, amount: 107, orig: 500 * yen, rate: 21_400_000},
	})
	if pool, _ := l.FxCost("JPY", "2027-09-04"); pool != (rules.FxPool{Balance: 50500 * yen, Cost: 14607}) {
		t.Errorf("盤點後的池是 %+v，要 50,500 日圓、14,607 台幣", pool)
	}
}

// 盤點之後的付款依盤點後的換匯成本重算：盤點短少 1,000 日圓（依換匯成本 2,500），池剩 1,000 日圓、2,500 台幣。
// 之後付的 1,500 日圓：池付 1,000 日圓是 2,500，不夠的 500 日圓用市場匯率 500 × 0.2134 = 107，共 2,607。
func TestPaymentAfterAForeignCashCountIsRevalued(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), nil,
		exchangeInto("ex1", "2027-09-05", 1000, 1000*yen),
		exchangeInto("ex2", "2027-09-06", 4000, 1000*yen),
		payLunch("lunch", "2027-09-07", 1500*yen),
	)
	if got := homeOf(t, l, "lunch"); got != 3750 {
		t.Fatalf("盤點前付款的台幣金額是 %d，要 3750", got)
	}
	_, l = fxSend(t, l, jpyOn("2027-09-07", 21_340_000), countJPY("count", "2027-09-06", 1000*yen))
	if got := homeOf(t, l, "lunch"); got != 2607 {
		t.Errorf("盤點後付款的台幣金額是 %d，要 2607", got)
	}
}

// 修改外幣現金盤點的實際金額：差額依換匯成本重新換算。
func TestForeignRecountIsRevaluedAtTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), nil, exchangeInto("ex", "2027-09-08", 14500, 50000*yen))
	_, l = fxSend(t, l, nil, countJPY("count", "2027-09-09", 49000*yen))
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "count", Entry: rules.CashCount{Date: "2027-09-09", PaymentAccountID: jpyCash.ID, ActualAmount: 49500 * yen}, SeenVersion: 1})
	if got := homeOf(t, l, "count"); got != 145 {
		t.Errorf("台幣差額是 %d，要 145", got)
	}
	assertAudit(t, auditOf(t, commit, "count"), map[string][2]string{
		"actualAmount": {"4900000", "4950000"},
		"amount":       {"100000", "50000"},
		"homeAmount":   {"290", "145"},
	})
}

// 刪除盤點後，之後的付款依換匯成本重算：盤點把 2000 日圓扣到 1000，付 1500 日圓是 2,607（見上一個測試）；刪掉後又夠了，(1000 + 4000) ÷ 2000 × 1500。
func TestPaymentAfterADeletedForeignCashCountIsRevalued(t *testing.T) {
	_, l := fxSend(t, fxCountLedger(t), jpyOn("2027-09-12", 21_340_000),
		exchangeInto("ex1", "2027-09-10", 1000, 1000*yen),
		exchangeInto("ex2", "2027-09-11", 4000, 1000*yen),
		countJPY("count", "2027-09-11", 1000*yen),
		payLunch("lunch", "2027-09-12", 1500*yen),
	)
	if got := homeOf(t, l, "lunch"); got != 2607 {
		t.Fatalf("刪除盤點前付款的台幣金額是 %d，要 2607", got)
	}
	_, l = fxSend(t, l, nil, rules.DeleteTransaction{TxID: "count", SeenVersion: 1})
	assertFxPostings(t, l, "lunch", []fxPosting{
		{subcategory: "lunch", amount: 3750, orig: 1500 * yen, rate: 250_000_000},
		{account: "cash-jpy", amount: -3750, orig: -1500 * yen, rate: 250_000_000},
	})
}

// 外幣存款帳戶沒有現金盤點。
func TestForeignBankAccountHasNoCashCount(t *testing.T) {
	err := assemble(fxCountLedger(t), rules.NewTransaction{TxID: "count", Entry: rules.CashCount{Date: "2027-09-09", PaymentAccountID: jpyBank.ID}})
	assertInputError(t, err, rules.CodeNotCashAccount, "")
}
