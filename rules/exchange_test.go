package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func exchangeTo(id, date, to string, home, orig int64) rules.Change {
	e := exchangeIn(date, home, orig)
	e.ToAccountID = to
	return rules.NewTransaction{TxID: id, Entry: e}
}

func exchangeBack(date string, orig, home int64) rules.Transfer {
	return rules.Transfer{Date: date, Item: "換回台幣", FromAccountID: "cash-jpy", ToAccountID: "post", Amount: orig, ToAmount: home}
}

func moveYen(id, date string, orig int64) rules.Change {
	return rules.NewTransaction{TxID: id, Entry: rules.Transfer{Date: date, Item: "存錢", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: orig}}
}

func TestExchangeIntoForeignRecordsTheTwdPaidOnBothSides(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-02-01", 14500*twd, 50000*yen))
	assertFxPostings(t, l, "ex", []fxPosting{
		{account: "cash-jpy", amount: 14500 * twd, orig: 50000 * yen, rate: 29_000_000},
		{account: "post", amount: -14500 * twd},
	})
}

func TestExchangeBackRecordsTheDifferenceFromTheFxCostAsFxGainLoss(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-01", 14500*twd, 50000*yen),
		payLunch("pay", "2027-03-02", 40000*yen),
	)
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "back", Entry: exchangeBack("2027-03-03", 10000*yen, 2700*twd)})
	assertFxPostings(t, l, "back", []fxPosting{
		{account: "post", amount: 2700 * twd},
		{account: "cash-jpy", amount: -2900 * twd, orig: -10000 * yen, rate: 29_000_000},
		{subcategory: rules.FxGainLossID, amount: 200 * twd},
	})
}

func TestExchangeBackForMoreThanTheFxCostIsANegativeGainLoss(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-03-06", 14500*twd, 50000*yen))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "back", Entry: exchangeBack("2027-03-07", 10000*yen, 3000*twd)})
	assertFxPostings(t, l, "back", []fxPosting{
		{account: "post", amount: 3000 * twd},
		{account: "cash-jpy", amount: -2900 * twd, orig: -10000 * yen, rate: 29_000_000},
		{subcategory: rules.FxGainLossID, amount: -100 * twd},
	})
}

func exchangedBack(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-10", 14500*twd, 50000*yen),
		rules.NewTransaction{TxID: "back", Entry: exchangeBack("2027-03-11", 10000*yen, 2800*twd)},
	)
	return l
}

func TestFxGainLossFollowsTheRevaluedFxCost(t *testing.T) {
	commit, l := fxSend(t, exchangedBack(t), nil, rules.EditTransaction{TxID: "ex", Entry: exchangeIn("2027-03-10", 15000*twd, 50000*yen), SeenVersion: 1})
	assertFxPostings(t, l, "back", []fxPosting{
		{account: "post", amount: 2800 * twd},
		{account: "cash-jpy", amount: -3000 * twd, orig: -10000 * yen, rate: 30_000_000},
		{subcategory: rules.FxGainLossID, amount: 200 * twd},
	})
	assertAudit(t, auditOf(t, commit, "back"), map[string][2]string{"homeAmount": {"2900000", "3000000"}})
}

func TestEditingTheItemOfAnExchangeBackRecordsOnlyTheItem(t *testing.T) {
	e := exchangeBack("2027-03-11", 10000*yen, 2800*twd)
	e.Item = "機場換回台幣"
	commit, _ := fxSend(t, exchangedBack(t), nil, rules.EditTransaction{TxID: "back", Entry: e, SeenVersion: 1})
	assertAudit(t, auditOf(t, commit, "back"), map[string][2]string{"item": {`"換回台幣"`, `"機場換回台幣"`}})
}

func TestNewExchangeAuditRecordsTheReceivedAmount(t *testing.T) {
	commit, _ := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-02-01", 14500*twd, 50000*yen))
	got := auditOf(t, commit, "ex")
	if got["amount"][1] != "14500000" || got["toAmount"][1] != "50000000" {
		t.Errorf("amount、toAmount 的新值是 %s、%s，要 14500000、50000000", got["amount"][1], got["toAmount"][1])
	}
}

func TestExchangeWithoutTheReceivedAmountIsRejected(t *testing.T) {
	err := assemble(fxLedger(t), exchangeInto("ex", "2027-02-01", 14500*twd, 0))
	assertInputError(t, err, rules.CodeInvalidToAmount, "轉出帳戶是 TWD、轉入帳戶是 JPY，兌換要帶換到的金額")
}

func TestSameCurrencyTransferWithAReceivedAmountIsRejected(t *testing.T) {
	cases := map[string]rules.Transfer{
		"台幣": {Date: "2027-02-01", FromAccountID: "esun", ToAccountID: "post", Amount: 100 * twd, ToAmount: 100 * twd},
		"日圓": {Date: "2027-02-01", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: 100 * yen, ToAmount: 100 * yen},
	}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			err := assemble(fxLedger(t), rules.NewTransaction{TxID: "tx", Entry: e})
			assertInputError(t, err, rules.CodeInvalidToAmount, "幣別相同的轉帳沒有換到的金額")
		})
	}
}

func TestExchangeBetweenTwoForeignCurrenciesIsRejected(t *testing.T) {
	e := rules.Transfer{Date: "2027-02-01", FromAccountID: "cash-jpy", ToAccountID: "cash-usd", Amount: 1000 * yen, ToAmount: 7 * usd}
	err := assemble(fxLedger(t), rules.NewTransaction{TxID: "tx", Entry: e})
	assertInputError(t, err, rules.CodeCurrencyMismatch, "")
}

func TestMovingYenBetweenAccountsUsesTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-01-01", 14500*twd, 50000*yen))
	_, l = fxSend(t, l, nil,
		moveYen("move", "2027-01-02", 30000*yen),
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-01-03", "esun-jpy", 1000*yen)},
	)
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 8700 * twd, orig: 30000 * yen, rate: 29_000_000},
		{account: "cash-jpy", amount: -8700 * twd, orig: -30000 * yen, rate: 29_000_000},
	})
	if got := homeOf(t, l, "pay"); got != 290*twd {
		t.Errorf("從日圓活存付的台幣金額是 %d，要 290000：轉帳不改變換匯成本", got)
	}
}

func TestYenAccountsShareOneFxCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("a", "2027-02-01", 14500*twd, 50000*yen),
		exchangeTo("b", "2027-02-02", "esun-jpy", 8100*twd, 30000*yen),
	)
	_, l = fxSend(t, l, nil, payLunch("pay", "2027-02-03", 1000*yen))
	if got := homeOf(t, l, "pay"); got != 282_500 {
		t.Errorf("台幣金額是 %d，要 282500", got)
	}
}

func TestEditingAnExchangeRevaluesTheOtherYenAccount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-03-01", 14500*twd, 50000*yen),
		moveYen("move", "2027-03-02", 30000*yen),
		rules.NewTransaction{TxID: "fromB", Entry: fxLunch("2027-03-03", "esun-jpy", 1000*yen)},
	)
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "ex", Entry: exchangeIn("2027-03-01", 15000*twd, 50000*yen), SeenVersion: 1})
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "esun-jpy", amount: 9000 * twd, orig: 30000 * yen, rate: 30_000_000},
		{account: "cash-jpy", amount: -9000 * twd, orig: -30000 * yen, rate: 30_000_000},
	})
	if got := homeOf(t, l, "fromB"); got != 300*twd {
		t.Errorf("日圓活存的付款是 %d，要 300000", got)
	}
	assertAudit(t, auditOf(t, commit, "move"), map[string][2]string{"homeAmount": {"8700000", "9000000"}})
}

func TestForeignTransferAmountsRoundToThousandths(t *testing.T) {
	s := fxSettings()
	s.PaymentAccounts = append(s.PaymentAccounts, rules.PaymentAccount{ID: "cash-usd-2", Name: "美元零錢", Currency: "USD", IsCash: true})
	_, l := fxSend(t, ledgerOf(t, s), nil,
		rules.NewTransaction{TxID: "ex", Entry: rules.Transfer{Date: "2027-05-03", FromAccountID: "post", ToAccountID: "cash-usd", Amount: 3250 * twd, ToAmount: 100 * usd}},
		rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-05-04", FromAccountID: "cash-usd", ToAccountID: "cash-usd-2", Amount: 10_505}},
	)
	assertFxPostings(t, l, "move", []fxPosting{
		{account: "cash-usd-2", amount: 341_413, orig: 10_505, rate: 3_250_004_760},
		{account: "cash-usd", amount: -341_413, orig: -10_505, rate: 3_250_004_760},
	})
}

func TestForeignIncomeUsesTheMarketRateAndChangesTheFxCost(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 14500*twd, 50000*yen))
	_, l = fxSend(t, l, jpyOn("2027-04-02", 21_340_000),
		rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-04-02", 1000*yen)},
		payLunch("pay", "2027-04-03", 1000*yen),
	)
	assertFxPostings(t, l, "refund", []fxPosting{
		{account: "cash-jpy", amount: 213_400, orig: 1000 * yen, rate: 21_340_000},
		{subcategory: "salary", amount: -213_400, orig: -1000 * yen, rate: 21_340_000},
	})
	if got := homeOf(t, l, "pay"); got != 288_498 {
		t.Errorf("收入之後的付款是 %d，要 288498", got)
	}
}

func TestForeignIncomeWithoutFxCostIsNotAnEstimate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-04-02", 21_340_000), rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-04-02", 1000*yen)})
	assertFxPostings(t, l, "refund", []fxPosting{
		{account: "cash-jpy", amount: 213_400, orig: 1000 * yen, rate: 21_340_000},
		{subcategory: "salary", amount: -213_400, orig: -1000 * yen, rate: 21_340_000},
	})
}

func paidByEPay(home int64) rules.Expense {
	return rules.Expense{Date: "2027-09-12", Item: "便利商店", SubcategoryID: "lunch", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodEPay, Amount: 1000 * yen, Currency: "JPY", HomeAmount: home}
}

func TestEPayInForeignCurrencyFromATwdBankRecordsTheActualTwdAmount(t *testing.T) {
	commit, l := fxSend(t, fxLedger(t), nil, rules.NewTransaction{TxID: "paid", Entry: paidByEPay(220 * twd)})
	assertFxPostings(t, l, "paid", []fxPosting{
		{subcategory: "lunch", amount: 220 * twd, orig: 1000 * yen, rate: 22_000_000},
		{account: "esun", amount: -220 * twd},
	})
	if got := auditOf(t, commit, "paid")["homeAmount"][1]; got != "220000" {
		t.Errorf("homeAmount 的新值是 %s，要 220000", got)
	}
}

func TestActualTwdAmountOnlyGoesWithEPayInForeignCurrencyFromATwdBank(t *testing.T) {
	cases := map[string]struct {
		entry   rules.Expense
		message string
	}{
		"沒帶": {rules.Expense{Date: "2027-09-12", SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay, Amount: 1000 * yen, Currency: "JPY"},
			"用電子支付付外幣時要帶 App 顯示的實際台幣金額"},
		"付台幣": {rules.Expense{Date: "2027-09-12", SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay, Amount: 220 * twd, Currency: "TWD", HomeAmount: 220 * twd},
			"只有從台幣銀行帳戶用電子支付付外幣時才帶實際台幣金額"},
		"從日圓活存付": {rules.Expense{Date: "2027-09-12", SubcategoryID: "lunch", PaymentAccountID: "esun-jpy", PaymentMethod: rules.MethodEPay, Amount: 1000 * yen, Currency: "JPY", HomeAmount: 210 * twd},
			"只有從台幣銀行帳戶用電子支付付外幣時才帶實際台幣金額"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := assemble(fxLedger(t), rules.NewTransaction{TxID: "paid", Entry: c.entry})
			assertInputError(t, err, rules.CodeInvalidHomeAmount, c.message)
		})
	}
}

func TestEditingTheActualTwdAmountChangesTheRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, rules.NewTransaction{TxID: "paid", Entry: paidByEPay(220 * twd)})
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "paid", Entry: paidByEPay(250 * twd), SeenVersion: 1})
	assertFxPostings(t, l, "paid", []fxPosting{
		{subcategory: "lunch", amount: 250 * twd, orig: 1000 * yen, rate: 25_000_000},
		{account: "esun", amount: -250 * twd},
	})
	assertAudit(t, auditOf(t, commit, "paid"), map[string][2]string{"homeAmount": {"220000", "250000"}})
}

func TestEPayFromAYenDepositIsValuedAtTheFxCost(t *testing.T) {
	e := fxLunch("2027-10-02", "esun-jpy", 1000*yen)
	e.PaymentMethod = rules.MethodEPay
	_, l := fxSend(t, fxLedger(t), nil, exchangeTo("ex", "2027-10-01", "esun-jpy", 2100*twd, 10000*yen))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "pay", Entry: e})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 210 * twd, orig: 1000 * yen, rate: 21_000_000},
		{account: "esun-jpy", amount: -210 * twd, orig: -1000 * yen, rate: 21_000_000},
	})
}
