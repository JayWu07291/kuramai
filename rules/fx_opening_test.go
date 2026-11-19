package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 外幣帳戶的期初餘額和現金盤點，移植自舊的 foreign-cash.test.ts（「切換日」「外幣現金帳戶的現金盤點」「同幣別的外幣帳戶」）。
// 金額照搬舊測試（日圓整數），這裡乘上 yen 換成百分之一單位。

// storedFxOpening 是讀到的外幣帳戶期初餘額：原幣 orig、台幣成本 twd。
func storedFxOpening(account, date string, twd, orig int64) rules.StoredTransaction {
	jpy, rate := "JPY", float64(twd)/(float64(orig)/100)
	return rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: rules.OpeningTxID(account), Kind: string(rules.KindOpeningBalance), Date: date, Item: "期初餘額", CreatedAt: createdOn(date), UpdatedAt: createdOn(date), Input: rules.InputOf(rules.OpeningBalance{Date: date, PaymentAccountID: account, Amount: twd, OrigAmount: orig})},
		Version:        1,
		Postings:       []rules.StoredPosting{{PaymentAccountID: &account, Amount: twd, OrigCurrency: &jpy, OrigAmount: &orig, FxRate: &rate}},
	}
}

// fxCountInput 是 fxHistory 加上每個付款帳戶的交易（現金盤點要它算帳上餘額），再加上「未記錄的現金支出」。
func fxCountInput(stored []rules.StoredTransaction, changes ...rules.Change) rules.CommitInput {
	in := fxInput(stored, changes...)
	in.History.Subcategories = append(in.History.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, IsSystem: true})
	in.History.AccountTransactions = map[string][]rules.StoredTransaction{}
	for _, a := range in.History.PaymentAccounts {
		in.History.AccountTransactions[a.ID] = []rules.StoredTransaction{}
	}
	for _, tx := range stored {
		seen := map[string]bool{}
		for _, p := range tx.Postings {
			if p.PaymentAccountID != nil && !seen[*p.PaymentAccountID] {
				seen[*p.PaymentAccountID] = true
				in.History.AccountTransactions[*p.PaymentAccountID] = append(in.History.AccountTransactions[*p.PaymentAccountID], tx)
			}
		}
	}
	return in
}

func countJPY(id, date string, actual int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: rules.CashCount{Date: date, PaymentAccountID: jpyCash.ID, ActualAmount: actual}}
}

// 外幣帳戶的期初餘額同時記原幣金額和台幣成本：2,900 台幣、10,000 日圓，匯率 0.29。
func TestForeignOpeningBalanceRecordsOrigAmountAndHomeCost(t *testing.T) {
	commit := assemble(t, fxInput(nil, openingOf(jpyCash.ID, "2027-01-01", 2900, 10000*yen)))
	p := commit.Rows.Postings[0]
	if len(commit.Rows.Postings) != 1 || p.Amount != 2900 || p.OrigAmount == nil || *p.OrigAmount != 10000*yen || p.FxRate == nil || *p.FxRate != 0.29 || p.IsEstimate {
		t.Errorf("分錄是 %+v，要現金（JPY）+2900、原幣 10,000 日圓、匯率 0.29", commit.Rows.Postings)
	}
}

// 期初餘額是換匯成本的起點：開帳日之後的付款依它的換匯成本計算。
func TestForeignOpeningBalanceStartsTheFxCost(t *testing.T) {
	opening := storedFxOpening(jpyCash.ID, "2027-01-01", 2900, 10000*yen)
	commit := assemble(t, fxInput([]rules.StoredTransaction{opening}, payLunch("lunch", "2027-01-02", 1000*yen)))
	if got := homeOf(t, commit, "lunch"); got != 290 {
		t.Errorf("付 1,000 日圓的台幣金額是 %d，要 290", got)
	}
}

// 期初餘額排在開帳日當天的最前面：同一天先建立的兌換也排在它後面。
func TestForeignOpeningBalanceIsFirstOnTheOpeningDate(t *testing.T) {
	exchange := storedExchangeIn("ex", "2027-01-01", 4000, 1000*yen)
	exchange.CreatedAt = "2027-01-01T00:00:00Z"
	opening := storedFxOpening(jpyCash.ID, "2027-01-01", 1000, 1000*yen)
	opening.CreatedAt = "2027-01-01T23:00:00Z"
	// 期初 1000 日圓 @1、兌換 1000 日圓 @4：付 1000 日圓時兩者都在前面，(1000 + 4000) ÷ 2000 × 1000。
	commit := assemble(t, fxInput([]rules.StoredTransaction{exchange, opening}, payLunch("lunch", "2027-01-01", 1000*yen)))
	if got := homeOf(t, commit, "lunch"); got != 2500 {
		t.Errorf("台幣金額是 %d，要 2500", got)
	}
}

// 開帳日之前的交易不算換匯成本：外幣現金付款的交易日不能早於帳戶的開帳日。
func TestForeignPaymentBeforeTheOpeningDateIsRejected(t *testing.T) {
	opening := storedFxOpening(jpyCash.ID, "2027-11-10", 2900, 10000*yen)
	_, err := rules.AssembleCommit(fxInput([]rules.StoredTransaction{opening}, payLunch("lunch", "2027-11-01", 100*yen)))
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
}

// 同幣別的轉帳轉入開帳日之後才設期初餘額的帳戶：轉帳早於轉入帳戶的開帳日時擋下。
func TestForeignTransferBeforeTheReceivingAccountsOpeningDateIsRejected(t *testing.T) {
	exchange := storedExchangeIn("ex", "2027-07-01", 14500, 50000*yen)
	opening := storedFxOpening(jpyBank.ID, "2027-07-10", 2000, 10000*yen)
	_, err := rules.AssembleCommit(fxInput([]rules.StoredTransaction{exchange, opening},
		rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-07-05", FromAccountID: jpyCash.ID, ToAccountID: jpyBank.ID, Amount: 1000 * yen}}))
	assertInputError(t, err, rules.CodeBeforeOpeningDate, "")
}

// 每個帳戶從自己的開帳日起加入這個幣別的換匯成本：(14500 + 2000) ÷ (50000 + 10000) × 1000。
func TestEachAccountJoinsTheFxCostFromItsOwnOpeningDate(t *testing.T) {
	exchange := storedExchangeIn("ex", "2027-07-01", 14500, 50000*yen)
	opening := storedFxOpening(jpyBank.ID, "2027-07-10", 2000, 10000*yen)
	commit := assemble(t, fxInput([]rules.StoredTransaction{exchange, opening},
		rules.NewTransaction{TxID: "lunch", Entry: fxLunch("2027-07-11", jpyBank.ID, 1000*yen)}))
	if got := homeOf(t, commit, "lunch"); got != 275 {
		t.Errorf("台幣金額是 %d，要 275", got)
	}
}

// 轉入帳戶之後才設的開帳日晚於轉帳時，轉出那邊照樣算出去，錢不會算兩次：(11600 + 2000) ÷ (40000 + 10000) × 1000。
func TestTransferBeforeALaterOpeningDateCountsOnlyTheSendingSide(t *testing.T) {
	exchange := storedExchangeIn("ex", "2027-08-01", 14500, 50000*yen)
	cash, bank, jpy := jpyCash.ID, jpyBank.ID, "JPY"
	out, in, rate := int64(-10000*yen), int64(10000*yen), 0.29
	move := rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: "move", Kind: "transfer", Date: "2027-08-05", Item: "", CreatedAt: createdOn("2027-08-05"), UpdatedAt: createdOn("2027-08-05"), Input: rules.InputOf(rules.Transfer{Date: "2027-08-05", FromAccountID: cash, ToAccountID: bank, Amount: in})},
		Version:        1,
		Postings: []rules.StoredPosting{
			{PaymentAccountID: &bank, Amount: 2900, OrigCurrency: &jpy, OrigAmount: &in, FxRate: &rate},
			{PaymentAccountID: &cash, Amount: -2900, OrigCurrency: &jpy, OrigAmount: &out, FxRate: &rate},
		},
	}
	opening := storedFxOpening(jpyBank.ID, "2027-08-10", 2000, 10000*yen)
	commit := assemble(t, fxInput([]rules.StoredTransaction{exchange, move, opening},
		rules.NewTransaction{TxID: "lunch", Entry: fxLunch("2027-08-11", jpyBank.ID, 1000*yen)}))
	if got := homeOf(t, commit, "lunch"); got != 272 {
		t.Errorf("台幣金額是 %d，要 272", got)
	}
}

// 外幣現金帳戶的現金盤點比的是原幣餘額，差額依換匯成本換算成台幣：少 1,000 日圓，0.29 × 1000 = 290。
func TestForeignCashCountDifferenceIsValuedAtTheFxCost(t *testing.T) {
	exchange := storedExchangeIn("ex", "2027-09-01", 14500, 50000*yen)
	commit := assemble(t, fxCountInput([]rules.StoredTransaction{exchange}, countJPY("count", "2027-09-02", 49000*yen)))
	assertFxPostings(t, commit, "count", []fxPosting{
		{subcategory: rules.UnrecordedCashID, amount: 290, orig: 1000 * yen, rate: 0.29},
		{account: jpyCash.ID, amount: -290, orig: -1000 * yen, rate: 0.29},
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

// 錢包比帳上多 500 日圓：差額 −500，台幣 −145。
func TestForeignCashCountSurplusIsNegative(t *testing.T) {
	exchange := storedExchangeIn("ex", "2027-09-03", 14500, 50000*yen)
	commit := assemble(t, fxCountInput([]rules.StoredTransaction{exchange}, countJPY("count", "2027-09-04", 50500*yen)))
	if got := homeOf(t, commit, "count"); got != -145 {
		t.Errorf("台幣差額是 %d，要 −145", got)
	}
}

// 盤點之後的付款依盤點後的換匯成本重算：盤點時只剩 1000 日圓，之後付的 1500 日圓不夠，改用市場匯率 1500 × 0.2134。
func TestPaymentAfterAForeignCashCountIsRevalued(t *testing.T) {
	stored := []rules.StoredTransaction{
		storedExchangeIn("ex1", "2027-09-05", 1000, 1000*yen),
		storedExchangeIn("ex2", "2027-09-06", 4000, 1000*yen),
		storedFxLunch("lunch", "2027-09-07", "cash-jpy", 3750, 1500*yen, 2.5, false),
	}
	in := fxCountInput(stored, countJPY("count", "2027-09-06", 1000*yen))
	in.Rates.Market["JPY"] = map[string]float64{"2027-09-07": 0.2134}
	commit := assemble(t, in)
	if got := homeOf(t, commit, "lunch"); got != 320 {
		t.Errorf("盤點後付款的台幣金額是 %d，要 320", got)
	}
}

// 修改外幣現金盤點的實際金額：差額依換匯成本重新換算。
func TestForeignRecountIsRevaluedAtTheFxCost(t *testing.T) {
	exchange := storedExchangeIn("ex", "2027-09-08", 14500, 50000*yen)
	sub, cash, jpy, rate := rules.UnrecordedCashID, jpyCash.ID, "JPY", 0.29
	diff, out, actual := int64(1000*yen), int64(-1000*yen), int64(49000*yen)
	count := rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: "count", Kind: "cash_count", Date: "2027-09-09", Item: "現金盤點", ActualAmount: &actual, CreatedAt: createdOn("2027-09-09"), UpdatedAt: createdOn("2027-09-09"), Input: rules.InputOf(rules.CashCount{Date: "2027-09-09", PaymentAccountID: cash, ActualAmount: actual})},
		Version:        1,
		Postings: []rules.StoredPosting{
			{SubcategoryID: &sub, Amount: 290, OrigCurrency: &jpy, OrigAmount: &diff, FxRate: &rate},
			{PaymentAccountID: &cash, Amount: -290, OrigCurrency: &jpy, OrigAmount: &out, FxRate: &rate},
		},
	}
	commit := assemble(t, fxCountInput([]rules.StoredTransaction{exchange, count},
		rules.EditTransaction{Before: count, Entry: rules.CashCount{Date: "2027-09-09", PaymentAccountID: cash, ActualAmount: 49500 * yen}}))
	if got := homeOf(t, commit, "count"); got != 145 {
		t.Errorf("台幣差額是 %d，要 145", got)
	}
	assertAudit(t, auditOf(t, commit, "count"), map[string][2]string{
		"actualAmount": {"4900000", "4950000"},
		"amount":       {"100000", "50000"},
		"homeAmount":   {"290", "145"},
	})
}

// 刪除盤點後，之後的付款依換匯成本重算：盤點把 2000 日圓扣到 1000，刪掉後付 1500 日圓又夠了，(1000 + 4000) ÷ 2000 × 1500。
func TestPaymentAfterADeletedForeignCashCountIsRevalued(t *testing.T) {
	sub, cash, jpy, rate := rules.UnrecordedCashID, jpyCash.ID, "JPY", 2.5
	diff, out, actual := int64(1000*yen), int64(-1000*yen), int64(1000*yen)
	count := rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: "count", Kind: "cash_count", Date: "2027-09-11", Item: "現金盤點", ActualAmount: &actual, CreatedAt: "2027-09-11T09:00:00Z", UpdatedAt: "2027-09-11T09:00:00Z", Input: rules.InputOf(rules.CashCount{Date: "2027-09-11", PaymentAccountID: cash, ActualAmount: actual})},
		Version:        1,
		Postings: []rules.StoredPosting{
			{SubcategoryID: &sub, Amount: 2500, OrigCurrency: &jpy, OrigAmount: &diff, FxRate: &rate},
			{PaymentAccountID: &cash, Amount: -2500, OrigCurrency: &jpy, OrigAmount: &out, FxRate: &rate},
		},
	}
	stored := []rules.StoredTransaction{
		storedExchangeIn("ex1", "2027-09-10", 1000, 1000*yen),
		storedExchangeIn("ex2", "2027-09-11", 4000, 1000*yen),
		count,
		storedFxLunch("lunch", "2027-09-12", "cash-jpy", 320, 1500*yen, 0.2134, true),
	}
	commit := assemble(t, fxCountInput(stored, rules.DeleteTransaction{Before: count}))
	assertFxPostings(t, commit, "lunch", []fxPosting{
		{subcategory: "lunch", amount: 3750, orig: 1500 * yen, rate: 2.5},
		{account: "cash-jpy", amount: -3750, orig: -1500 * yen, rate: 2.5},
	})
}

// 外幣存款帳戶沒有現金盤點。
func TestForeignBankAccountHasNoCashCount(t *testing.T) {
	_, err := rules.AssembleCommit(fxCountInput(nil, rules.NewTransaction{TxID: "count", Entry: rules.CashCount{Date: "2027-09-09", PaymentAccountID: jpyBank.ID}}))
	assertInputError(t, err, rules.CodeNotCashAccount, "")
}
