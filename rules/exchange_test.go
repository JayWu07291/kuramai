package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// storedExchangeInto 和 storedExchangeIn 相同，換到的是 to 帳戶。
func storedExchangeInto(id, date, to string, twd, orig int64) rules.StoredTransaction {
	tx := storedExchangeIn(id, date, twd, orig)
	tx.Postings[0].PaymentAccountID = &to
	e := exchangeIn(date, twd, orig)
	e.ToAccountID = to
	tx.Input = rules.InputOf(e)
	return tx
}

// storedExchangeBack 是讀到的一筆日圓換回台幣：現金（JPY）依換匯成本扣 cost，郵局收 twd，差額記在匯兌損益。
func storedExchangeBack(id, date string, orig, cost, twd int64, rate float64) rules.StoredTransaction {
	to, from, gainLoss, jpy, out := "post", "cash-jpy", rules.FxGainLossID, "JPY", -orig
	return rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: id, Kind: "transfer", Date: date, Item: "換回台幣", CreatedAt: createdOn(date), UpdatedAt: createdOn(date), Input: rules.InputOf(exchangeBack(date, orig, twd))},
		Version:        1,
		Postings: []rules.StoredPosting{
			{PaymentAccountID: &to, Amount: twd},
			{PaymentAccountID: &from, Amount: -cost, OrigCurrency: &jpy, OrigAmount: &out, FxRate: &rate},
			{SubcategoryID: &gainLoss, Amount: cost - twd},
		},
	}
}

func exchangeBack(date string, orig, twd int64) rules.Transfer {
	return rules.Transfer{Date: date, Item: "換回台幣", FromAccountID: "cash-jpy", ToAccountID: "post", Amount: orig, ToAmount: twd}
}

// storedMove 是讀到的一筆現金（JPY）轉 orig 到日圓活存，台幣金額 home。
func storedMove(id, date string, orig, home int64, rate float64) rules.StoredTransaction {
	from, to, jpy, out := "cash-jpy", "esun-jpy", "JPY", -orig
	return rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: id, Kind: "transfer", Date: date, Item: "存錢", CreatedAt: createdOn(date), UpdatedAt: createdOn(date), Input: rules.InputOf(rules.Transfer{Date: date, Item: "存錢", FromAccountID: from, ToAccountID: to, Amount: orig})},
		Version:        1,
		Postings: []rules.StoredPosting{
			{PaymentAccountID: &to, Amount: home, OrigCurrency: &jpy, OrigAmount: &orig, FxRate: &rate},
			{PaymentAccountID: &from, Amount: -home, OrigCurrency: &jpy, OrigAmount: &out, FxRate: &rate},
		},
	}
}

// foreign-cash.test.ts「台幣帳戶 −實付台幣，外幣帳戶 +同樣的台幣金額，原幣金額記換到的外幣」。
func TestExchangeIntoForeignRecordsTheTwdPaidOnBothSides(t *testing.T) {
	commit := assemble(t, fxInput(nil, rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-02-01", 14500, 50000*yen)}))
	assertFxPostings(t, commit, "ex", []fxPosting{
		{account: "cash-jpy", amount: 14500, orig: 50000 * yen, rate: 0.29},
		{account: "post", amount: -14500},
	})
}

// foreign-cash.test.ts「把剩下的外幣換回台幣：外幣帳戶歸零，和換匯成本的差額記成匯兌損益，計入月支出」：
// 剩下 10,000 日圓的成本是 2,900，只換回 2,700。
func TestExchangeBackRecordsTheDifferenceFromTheFxCostAsFxGainLoss(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("ex", "2027-03-01", 14500, 50000*yen),
			storedFxLunch("pay", "2027-03-02", "cash-jpy", 11600, 40000*yen, 0.29, false),
		},
		rules.NewTransaction{TxID: "back", Entry: exchangeBack("2027-03-03", 10000*yen, 2700)},
	))
	assertFxPostings(t, commit, "back", []fxPosting{
		{account: "post", amount: 2700},
		{account: "cash-jpy", amount: -2900, orig: -10000 * yen, rate: 0.29},
		{subcategory: rules.FxGainLossID, amount: 200},
	})
}

// foreign-cash.test.ts「換多了是負的」。
func TestExchangeBackForMoreThanTheFxCostIsANegativeGainLoss(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex", "2027-03-06", 14500, 50000*yen)},
		rules.NewTransaction{TxID: "back", Entry: exchangeBack("2027-03-07", 10000*yen, 3000)},
	))
	assertFxPostings(t, commit, "back", []fxPosting{
		{account: "post", amount: 3000},
		{account: "cash-jpy", amount: -2900, orig: -10000 * yen, rate: 0.29},
		{subcategory: rules.FxGainLossID, amount: -100},
	})
}

// foreign-cash.test.ts「前面的兌換改了、換匯成本重算後，匯兌損益跟著更新」：10,000 日圓的成本變成 3,000，只換回 2,800。
func TestFxGainLossFollowsTheRevaluedFxCost(t *testing.T) {
	ex := storedExchangeIn("ex", "2027-03-10", 14500, 50000*yen)
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{ex, storedExchangeBack("back", "2027-03-11", 10000*yen, 2900, 2800, 0.29)},
		rules.EditTransaction{Before: ex, Entry: exchangeIn("2027-03-10", 15000, 50000*yen)},
	))
	assertFxPostings(t, commit, "back", []fxPosting{
		{account: "post", amount: 2800},
		{account: "cash-jpy", amount: -3000, orig: -10000 * yen, rate: 0.3},
		{subcategory: rules.FxGainLossID, amount: 200},
	})
	assertAudit(t, auditOf(t, commit, "back"), map[string][2]string{"homeAmount": {"2900", "3000"}})
}

// 只改換回台幣的品項：從讀到的分錄還原的快照（含換到的金額）和新的相同，只記品項。
func TestEditingTheItemOfAnExchangeBackRecordsOnlyTheItem(t *testing.T) {
	back := storedExchangeBack("back", "2027-03-11", 10000*yen, 2900, 2800, 0.29)
	e := exchangeBack("2027-03-11", 10000*yen, 2800)
	e.Item = "機場換回台幣"
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex", "2027-03-10", 14500, 50000*yen), back},
		rules.EditTransaction{Before: back, Entry: e},
	))
	assertAudit(t, auditOf(t, commit, "back"), map[string][2]string{"item": {`"換回台幣"`, `"機場換回台幣"`}})
}

// 兌換的稽核紀錄記換到的金額（toAmount）；幣別相同的轉帳沒有這個欄位。
func TestNewExchangeAuditRecordsTheReceivedAmount(t *testing.T) {
	commit := assemble(t, fxInput(nil, rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-02-01", 14500, 50000*yen)}))
	got := auditOf(t, commit, "ex")
	if got["amount"][1] != "14500" || got["toAmount"][1] != "5000000" {
		t.Errorf("amount、toAmount 的新值是 %s、%s，要 14500、5000000", got["amount"][1], got["toAmount"][1])
	}
}

// transfers.test.ts「兩個帳戶幣別不同時是兌換，沒帶換到的金額時拒絕，並說明兩邊的幣別」。
func TestExchangeWithoutTheReceivedAmountIsRejected(t *testing.T) {
	e := exchangeIn("2027-02-01", 14500, 0)
	_, err := rules.AssembleCommit(fxInput(nil, rules.NewTransaction{TxID: "ex", Entry: e}))
	assertInputError(t, err, rules.CodeInvalidToAmount, "轉出帳戶是 TWD、轉入帳戶是 JPY，兌換要帶換到的金額")
}

// foreign-cash.test.ts「幣別不同時必須帶換到的金額；幣別相同時不能帶」。
func TestSameCurrencyTransferWithAReceivedAmountIsRejected(t *testing.T) {
	cases := map[string]rules.Transfer{
		"台幣": {Date: "2027-02-01", FromAccountID: "esun", ToAccountID: "post", Amount: 100, ToAmount: 100},
		"日圓": {Date: "2027-02-01", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: 100, ToAmount: 100},
	}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := rules.AssembleCommit(fxInput(nil, rules.NewTransaction{TxID: "tx", Entry: e}))
			assertInputError(t, err, rules.CodeInvalidToAmount, "幣別相同的轉帳沒有換到的金額")
		})
	}
}

// foreign-cash.test.ts「兩個外幣帳戶之間不能直接兌換」。
func TestExchangeBetweenTwoForeignCurrenciesIsRejected(t *testing.T) {
	e := rules.Transfer{Date: "2027-02-01", FromAccountID: "cash-jpy", ToAccountID: "cash-usd", Amount: 1000 * yen, ToAmount: 7 * yen}
	_, err := rules.AssembleCommit(fxInput(nil, rules.NewTransaction{TxID: "tx", Entry: e}))
	assertInputError(t, err, rules.CodeCurrencyMismatch, "")
}

// foreign-deposit.test.ts「結購日圓、領 30,000 日圓到現金（JPY）後，兩個帳戶的換匯成本是同一個」：
// 同幣別的轉帳依當下的換匯成本換算，只有兩個帳戶的分錄，沒有匯兌損益。
func TestMovingYenBetweenAccountsUsesTheFxCost(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex", "2027-01-01", 14500, 50000*yen)},
		rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-01-02", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: 30000 * yen}},
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-01-03", "esun-jpy", 1000*yen)},
	))
	assertFxPostings(t, commit, "move", []fxPosting{
		{account: "esun-jpy", amount: 8700, orig: 30000 * yen, rate: 0.29},
		{account: "cash-jpy", amount: -8700, orig: -30000 * yen, rate: 0.29},
	})
	if got := homeOf(t, commit, "pay"); got != 290 {
		t.Errorf("從日圓活存付的台幣金額是 %d，要 290：轉帳不改變換匯成本", got)
	}
}

// foreign-cash.test.ts「兩個帳戶各自換匯時合起來算一個加權平均」：(14500 + 8100) ÷ 80000 × 1000 = 282.5。
func TestYenAccountsShareOneFxCost(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("a", "2027-02-01", 14500, 50000*yen),
			storedExchangeInto("b", "2027-02-02", "esun-jpy", 8100, 30000*yen),
		},
		payLunch("pay", "2027-02-03", 1000*yen),
	))
	if got := homeOf(t, commit, "pay"); got != 283 {
		t.Errorf("台幣金額是 %d，要 283", got)
	}
}

// foreign-cash.test.ts「修改其中一個帳戶較早的兌換後，兩個帳戶之後的付款都重算」：同幣別的轉帳和另一個帳戶的付款都成為連帶交易。
func TestEditingAnExchangeRevaluesTheOtherYenAccount(t *testing.T) {
	ex := storedExchangeIn("ex", "2027-03-01", 14500, 50000*yen)
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			ex, storedMove("move", "2027-03-02", 30000*yen, 8700, 0.29),
			storedFxLunch("fromB", "2027-03-03", "esun-jpy", 290, 1000*yen, 0.29, false),
		},
		rules.EditTransaction{Before: ex, Entry: exchangeIn("2027-03-01", 15000, 50000*yen)},
	))
	assertFxPostings(t, commit, "move", []fxPosting{
		{account: "esun-jpy", amount: 9000, orig: 30000 * yen, rate: 0.3},
		{account: "cash-jpy", amount: -9000, orig: -30000 * yen, rate: 0.3},
	})
	if got := homeOf(t, commit, "fromB"); got != 300 {
		t.Errorf("日圓活存的付款是 %d，要 300", got)
	}
	assertAudit(t, auditOf(t, commit, "move"), map[string][2]string{"homeAmount": {"8700", "9000"}})
}

// foreign-cash.test.ts「外幣的轉帳金額可以有兩位小數」：3,250 台幣換 100 美元，轉 10.5 美元是 341。
func TestForeignTransferAmountsHaveTwoDecimals(t *testing.T) {
	usd2 := rules.PaymentAccount{ID: "cash-usd-2", Name: "美元零錢", Currency: "USD", IsCash: true}
	in := fxInput(nil,
		rules.NewTransaction{TxID: "ex", Entry: rules.Transfer{Date: "2027-05-03", FromAccountID: "post", ToAccountID: "cash-usd", Amount: 3250, ToAmount: 100 * 100}},
		rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-05-04", FromAccountID: "cash-usd", ToAccountID: "cash-usd-2", Amount: 1050}},
	)
	in.History.PaymentAccounts = append(in.History.PaymentAccounts, usd2)
	assertFxPostings(t, assemble(t, in), "move", []fxPosting{
		{account: "cash-usd-2", amount: 341, orig: 1050, rate: 32.5},
		{account: "cash-usd", amount: -341, orig: -1050, rate: 32.5},
	})
}

// foreign-income.test.ts「台幣金額 = 原幣 × 當下的換匯成本，換匯成本不變，計入月收入」。
func TestForeignIncomeUsesTheCurrentFxCostAndKeepsIt(t *testing.T) {
	refund := rules.Income{Date: "2027-04-02", Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "cash-jpy", Amount: 1000 * yen, Currency: "JPY"}
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex", "2027-04-01", 14500, 50000*yen)},
		rules.NewTransaction{TxID: "refund", Entry: refund},
		payLunch("pay", "2027-04-03", 1000*yen),
	))
	assertFxPostings(t, commit, "refund", []fxPosting{
		{account: "cash-jpy", amount: 290, orig: 1000 * yen, rate: 0.29},
		{subcategory: "salary", amount: -290, orig: -1000 * yen, rate: 0.29},
	})
	if got := homeOf(t, commit, "pay"); got != 290 {
		t.Errorf("收入之後的付款是 %d，要 290：外幣收入不改變換匯成本", got)
	}
}

// foreign-income.test.ts「還沒有換匯成本時用交易日匯率估算，標成估算」。
func TestForeignIncomeWithoutFxCostIsEstimated(t *testing.T) {
	refund := rules.Income{Date: "2027-04-02", Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "cash-jpy", Amount: 1000 * yen, Currency: "JPY"}
	in := fxInput(nil, rules.NewTransaction{TxID: "refund", Entry: refund})
	in.Rates.Market["JPY"] = map[string]float64{"2027-04-02": 0.2134}
	assertFxPostings(t, assemble(t, in), "refund", []fxPosting{
		{account: "cash-jpy", amount: 213, orig: 1000 * yen, rate: 0.2134, estimate: true},
		{subcategory: "salary", amount: -213, orig: -1000 * yen, rate: 0.2134, estimate: true},
	})
}

// epay.test.ts「照實記原幣和台幣金額，匯率是台幣 ÷ 原幣，不是估算」：玉山用電子支付付 1,000 日圓，App 顯示扣 220 台幣。
func TestEPayInForeignCurrencyFromATwdBankRecordsTheActualTwdAmount(t *testing.T) {
	e := rules.Expense{Date: "2027-09-12", Item: "便利商店", SubcategoryID: "lunch", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodEPay, Amount: 1000 * yen, Currency: "JPY", HomeAmount: 220}
	commit := assemble(t, fxInput(nil, rules.NewTransaction{TxID: "paid", Entry: e}))
	assertFxPostings(t, commit, "paid", []fxPosting{
		{subcategory: "lunch", amount: 220, orig: 1000 * yen, rate: 0.22},
		{account: "esun", amount: -220},
	})
	if got := auditOf(t, commit, "paid")["homeAmount"][1]; got != "220" {
		t.Errorf("homeAmount 的新值是 %s，要 220", got)
	}
}

// epay.test.ts「沒帶實際台幣金額被拒絕」「電子支付付台幣不能帶實際台幣金額」，
// foreign-deposit.test.ts「電子支付不能帶實際台幣金額」（從外幣帳戶付是依換匯成本）。
func TestActualTwdAmountOnlyGoesWithEPayInForeignCurrencyFromATwdBank(t *testing.T) {
	cases := map[string]struct {
		entry   rules.Expense
		message string
	}{
		"沒帶": {rules.Expense{Date: "2027-09-12", SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay, Amount: 1000 * yen, Currency: "JPY"},
			"用電子支付付外幣時要帶 App 顯示的實際台幣金額"},
		"付台幣": {rules.Expense{Date: "2027-09-12", SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay, Amount: 220, Currency: "TWD", HomeAmount: 220},
			"只有從台幣銀行帳戶用電子支付付外幣時才帶實際台幣金額"},
		"從日圓活存付": {rules.Expense{Date: "2027-09-12", SubcategoryID: "lunch", PaymentAccountID: "esun-jpy", PaymentMethod: rules.MethodEPay, Amount: 1000 * yen, Currency: "JPY", HomeAmount: 210},
			"只有從台幣銀行帳戶用電子支付付外幣時才帶實際台幣金額"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := rules.AssembleCommit(fxInput(nil, rules.NewTransaction{TxID: "paid", Entry: c.entry}))
			assertInputError(t, err, rules.CodeInvalidHomeAmount, c.message)
		})
	}
}

// epay.test.ts「改實際台幣金額時匯率跟著改，月支出跟著調整」「稽核紀錄記下實際台幣金額的修改」。
func TestEditingTheActualTwdAmountChangesTheRate(t *testing.T) {
	sub, esun, jpy, orig, rate := "lunch", "esun", "JPY", int64(1000*yen), 0.22
	method := rules.MethodEPay
	before := rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: "paid", Kind: "expense", Date: "2027-09-12", Item: "便利商店", PaymentMethod: &method, CreatedAt: createdOn("2027-09-12"), UpdatedAt: createdOn("2027-09-12"), Input: rules.InputOf(rules.Expense{Date: "2027-09-12", Item: "便利商店", SubcategoryID: sub, PaymentAccountID: esun, PaymentMethod: method, Amount: orig, Currency: jpy, HomeAmount: 220})},
		Version:        1,
		Postings: []rules.StoredPosting{
			{SubcategoryID: &sub, Amount: 220, OrigCurrency: &jpy, OrigAmount: &orig, FxRate: &rate},
			{PaymentAccountID: &esun, Amount: -220},
		},
	}
	e := rules.Expense{Date: "2027-09-12", Item: "便利商店", SubcategoryID: "lunch", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodEPay, Amount: 1000 * yen, Currency: "JPY", HomeAmount: 250}
	commit := assemble(t, fxInput([]rules.StoredTransaction{before}, rules.EditTransaction{Before: before, Entry: e}))
	assertFxPostings(t, commit, "paid", []fxPosting{
		{subcategory: "lunch", amount: 250, orig: 1000 * yen, rate: 0.25},
		{account: "esun", amount: -250},
	})
	assertAudit(t, auditOf(t, commit, "paid"), map[string][2]string{"homeAmount": {"220", "250"}})
}

// foreign-deposit.test.ts「用電子支付付款：台幣金額 = 原幣 × 這筆交易之前的換匯成本，不標成估算」：2,100 台幣換 10,000 日圓。
func TestEPayFromAYenDepositIsValuedAtTheFxCost(t *testing.T) {
	e := fxLunch("2027-10-02", "esun-jpy", 1000*yen)
	e.PaymentMethod = rules.MethodEPay
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeInto("ex", "2027-10-01", "esun-jpy", 2100, 10000*yen)},
		rules.NewTransaction{TxID: "pay", Entry: e},
	))
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 210, orig: 1000 * yen, rate: 0.21},
		{account: "esun-jpy", amount: -210, orig: -1000 * yen, rate: 0.21},
	})
}
