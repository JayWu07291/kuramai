package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func refundOf(date string, orig int64) rules.Income {
	return rules.Income{Date: date, Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "cash-jpy", Amount: orig, Currency: "JPY"}
}

func TestOnlyExchangeBackHasFxGainLoss(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex0", "2027-03-07", 14500*twd, 50000*yen))
	commit, _ := fxSend(t, l, nil,
		exchangeInto("in", "2027-03-08", 14500*twd, 50000*yen),
		moveYen("move", "2027-03-09", 1000*yen),
		rules.NewTransaction{TxID: "home", Entry: rules.Transfer{Date: "2027-03-09", FromAccountID: "esun", ToAccountID: "post", Amount: 500 * twd}},
	)
	for _, p := range commit.Rows.Postings {
		if p.SubcategoryID != nil {
			t.Errorf("交易 %s 有記在子類別 %s 上的分錄，要沒有匯兌損益", p.TxID, *p.SubcategoryID)
		}
	}
}

func TestEditingAndDeletingASameCurrencyTransfer(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-05-05", 14500*twd, 50000*yen),
		moveYen("move", "2027-05-06", 10000*yen),
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-07", "esun-jpy", 1000*yen)},
	)
	edited, el := fxSend(t, l, nil, rules.EditTransaction{TxID: "move", SeenVersion: 1,
		Entry: rules.Transfer{Date: "2027-05-06", Item: "存錢", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: 20000 * yen}})
	assertFxPostings(t, el, "move", []fxPosting{
		{account: "esun-jpy", amount: 5800 * twd, orig: 20000 * yen, rate: 0.29},
		{account: "cash-jpy", amount: -5800 * twd, orig: -20000 * yen, rate: 0.29},
	})
	assertAudit(t, auditOf(t, edited, "move"), map[string][2]string{"amount": {"10000000", "20000000"}})

	deleted, _ := fxSend(t, l, nil, rules.DeleteTransaction{TxID: "move", SeenVersion: 1})
	if len(deleted.Rows.Transactions) != 1 || len(deleted.Rows.Postings) != 0 {
		t.Errorf("刪除只送轉帳的交易列，收到交易 %+v、分錄 %+v", deleted.Rows.Transactions, deleted.Rows.Postings)
	}
}

func TestDeletingOneAccountsExchangeRevaluesTheOtherAccount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-04-01", 14500*twd, 50000*yen),
		exchangeInto("ex2", "2027-04-02", 8100*twd, 30000*yen),
		moveYen("move", "2027-04-03", 30000*yen),
		rules.NewTransaction{TxID: "fromB", Entry: fxLunch("2027-04-04", "esun-jpy", 1000*yen)},
	)
	commit, l := fxSend(t, l, nil, rules.DeleteTransaction{TxID: "ex2", SeenVersion: 1})
	if got := homeOf(t, l, "fromB"); got != 290*twd {
		t.Errorf("日圓活存的付款是 %d，要 290000", got)
	}
	assertAudit(t, auditOf(t, commit, "fromB"), map[string][2]string{"homeAmount": {"282500", "290000"}})
}

func TestForeignIncomeIsNotRevaluedWhenAnEarlierExchangeChanges(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-06-02", 0.2134),
		exchangeInto("ex", "2027-06-01", 14500*twd, 50000*yen),
		rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-06-02", 1000*yen)},
	)
	for name, c := range map[string]rules.Change{
		"修改": rules.EditTransaction{TxID: "ex", Entry: exchangeIn("2027-06-01", 15000*twd, 50000*yen), SeenVersion: 1},
		"刪除": rules.DeleteTransaction{TxID: "ex", SeenVersion: 1},
	} {
		t.Run(name, func(t *testing.T) {
			commit, l := fxSend(t, l, nil, c)
			if len(commit.Rows.Transactions) != 1 {
				t.Errorf("送出了 %d 筆交易列，要只有兌換", len(commit.Rows.Transactions))
			}
			if got := abs(homeOf(t, l, "refund")); got != 213_400 {
				t.Errorf("退稅的台幣金額是 %d，要 213400", got)
			}
		})
	}
}

func TestBackfilledForeignIncomeRevaluesTheLaterPayment(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-06-01", 14500*twd, 50000*yen),
		payLunch("pay", "2027-06-05", 1000*yen),
	)
	commit, l := fxSend(t, l, jpyOn("2027-06-02", 0.2134), rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-06-02", 3000*yen)})
	if len(commit.Rows.Transactions) != 2 {
		t.Errorf("送出了 %d 筆交易列，要新的收入和連帶的付款", len(commit.Rows.Transactions))
	}
	if got := homeOf(t, l, "pay"); got != 285_664 {
		t.Errorf("付款的台幣金額是 %d，要 285664", got)
	}
}

func TestMovingAForeignIncomeToATwdBankTakesItOutOfThePool(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-06-02", 0.2134),
		exchangeInto("ex", "2027-06-01", 14500*twd, 50000*yen),
		rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-06-02", 3000*yen)},
		payLunch("pay", "2027-06-05", 1000*yen),
	)
	moved := refundOf("2027-06-02", 3000*yen)
	moved.PaymentAccountID = "esun"
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "refund", Entry: moved, SeenVersion: 1})
	assertFxPostings(t, l, "refund", []fxPosting{
		{account: "esun", amount: 640_200, orig: 3000 * yen, rate: 0.2134, estimate: true},
		{subcategory: "salary", amount: -640_200, orig: -3000 * yen, rate: 0.2134, estimate: true},
	})
	if got := homeOf(t, l, "pay"); got != 290*twd {
		t.Errorf("之後的付款是 %d，要 290000：收入不在日圓的池裡", got)
	}
	if len(commit.Rows.Transactions) != 2 {
		t.Errorf("送出了 %d 筆交易列，要修改的收入和連帶的付款", len(commit.Rows.Transactions))
	}
	if pool, _ := l.FxCost("JPY", "2027-06-02"); pool.Balance != 50000*yen {
		t.Errorf("日圓的池是 %+v，要原幣餘額 50000000", pool)
	}
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func TestExchangingBackAYenDepositClearsItsCost(t *testing.T) {
	back := exchangeBack("2027-10-02", 10000*yen, 2000*twd)
	back.FromAccountID = "esun-jpy"
	_, l := fxSend(t, fxLedger(t), nil, exchangeTo("ex", "2027-10-01", "esun-jpy", 2100*twd, 10000*yen))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "back", Entry: back})
	assertFxPostings(t, l, "back", []fxPosting{
		{account: "post", amount: 2000 * twd},
		{account: "esun-jpy", amount: -2100 * twd, orig: -10000 * yen, rate: 0.21},
		{subcategory: rules.FxGainLossID, amount: 100 * twd},
	})
	if pool, _ := l.FxCost("JPY", "2027-10-02"); pool != (rules.FxPool{}) {
		t.Errorf("換回後的池是 %+v，要原幣餘額和台幣成本都是 0", pool)
	}
}
