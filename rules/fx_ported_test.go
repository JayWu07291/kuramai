package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 舊 TS 換匯成本測試中，前面的檔案沒有移植到的部分。

func refundOf(date string, orig int64) rules.Income {
	return rules.Income{Date: date, Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "cash-jpy", Amount: orig, Currency: "JPY"}
}

// foreign-cash.test.ts「台幣換外幣、同幣別外幣帳戶之間的轉帳、台幣帳戶之間的轉帳都沒有匯兌損益」。
func TestOnlyExchangeBackHasFxGainLoss(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex0", "2027-03-07", 14500, 50000*yen))
	commit, _ := fxSend(t, l, nil,
		exchangeInto("in", "2027-03-08", 14500, 50000*yen),
		moveYen("move", "2027-03-09", 1000*yen),
		rules.NewTransaction{TxID: "home", Entry: rules.Transfer{Date: "2027-03-09", FromAccountID: "esun", ToAccountID: "post", Amount: 500}},
	)
	for _, p := range commit.Rows.Postings {
		if p.SubcategoryID != nil {
			t.Errorf("交易 %s 有記在子類別 %s 上的分錄，要沒有匯兌損益", p.TxID, *p.SubcategoryID)
		}
	}
}

// foreign-cash.test.ts「修改和刪除同幣別的轉帳」：轉帳改成 20,000 日圓；刪掉後原幣和台幣成本都回到轉出的帳戶。
func TestEditingAndDeletingASameCurrencyTransfer(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-05-05", 14500, 50000*yen),
		moveYen("move", "2027-05-06", 10000*yen),
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-05-07", "esun-jpy", 1000*yen)},
	)
	edited, el := fxSend(t, l, nil, rules.EditTransaction{TxID: "move", SeenVersion: 1,
		Entry: rules.Transfer{Date: "2027-05-06", Item: "存錢", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: 20000 * yen}})
	assertFxPostings(t, el, "move", []fxPosting{
		{account: "esun-jpy", amount: 5800, orig: 20000 * yen, rate: 29_000_000},
		{account: "cash-jpy", amount: -5800, orig: -20000 * yen, rate: 29_000_000},
	})
	assertAudit(t, auditOf(t, edited, "move"), map[string][2]string{"amount": {"1000000", "2000000"}})

	// 刪掉轉帳後，日圓都回到現金（JPY），台幣成本也跟著回去。換匯成本依幣別共用，日圓活存之後的付款仍是 290，不是連帶交易。
	deleted, _ := fxSend(t, l, nil, rules.DeleteTransaction{TxID: "move", SeenVersion: 1})
	if len(deleted.Rows.Transactions) != 1 || len(deleted.Rows.Postings) != 0 {
		t.Errorf("刪除只送轉帳的交易列，收到交易 %+v、分錄 %+v", deleted.Rows.Transactions, deleted.Rows.Postings)
	}
}

// foreign-cash.test.ts「刪除其中一個帳戶較早的兌換後，另一個帳戶之後的付款也重算」：從 283 改回 290。
func TestDeletingOneAccountsExchangeRevaluesTheOtherAccount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-04-01", 14500, 50000*yen),
		exchangeInto("ex2", "2027-04-02", 8100, 30000*yen),
		moveYen("move", "2027-04-03", 30000*yen),
		rules.NewTransaction{TxID: "fromB", Entry: fxLunch("2027-04-04", "esun-jpy", 1000*yen)},
	)
	commit, l := fxSend(t, l, nil, rules.DeleteTransaction{TxID: "ex2", SeenVersion: 1})
	if got := homeOf(t, l, "fromB"); got != 290 {
		t.Errorf("日圓活存的付款是 %d，要 290", got)
	}
	assertAudit(t, auditOf(t, commit, "fromB"), map[string][2]string{"homeAmount": {"283", "290"}})
}

// refundAfterExchange 是記憶體帳本：6/1 用 14,500 台幣換 50,000 日圓，6/2 退稅 1,000 日圓存進現金（JPY）。
func refundAfterExchange(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-06-01", 14500, 50000*yen),
		rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-06-02", 1000*yen)},
	)
	return l
}

// foreign-income.test.ts「修改較早的兌換後，之後的外幣收入重新計算，月收入跟著改」。
func TestEditingAnEarlierExchangeRevaluesTheLaterIncome(t *testing.T) {
	_, l := fxSend(t, refundAfterExchange(t), nil, rules.EditTransaction{TxID: "ex", Entry: exchangeIn("2027-06-01", 15000, 50000*yen), SeenVersion: 1})
	assertFxPostings(t, l, "refund", []fxPosting{
		{account: "cash-jpy", amount: 300, orig: 1000 * yen, rate: 30_000_000},
		{subcategory: "salary", amount: -300, orig: -1000 * yen, rate: 30_000_000},
	})
}

// foreign-income.test.ts「刪除較早的兌換後，之後的外幣收入改用市場匯率並標成估算」。
func TestDeletingAnEarlierExchangeEstimatesTheLaterIncome(t *testing.T) {
	_, l := fxSend(t, refundAfterExchange(t), jpyOn("2027-06-02", 21_340_000), rules.DeleteTransaction{TxID: "ex", SeenVersion: 1})
	assertFxPostings(t, l, "refund", []fxPosting{
		{account: "cash-jpy", amount: 213, orig: 1000 * yen, rate: 21_300_000, estimate: true},
		{subcategory: "salary", amount: -213, orig: -1000 * yen, rate: 21_300_000, estimate: true},
	})
}

// foreign-income.test.ts「之後才補記較早的兌換，估算的外幣收入改依換匯成本計算」。
func TestBackfillingAnEarlierExchangeRevaluesTheEstimatedIncome(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-06-02", 21_340_000), rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-06-02", 1000*yen)})
	_, l = fxSend(t, l, nil, exchangeInto("ex", "2027-06-01", 14500, 50000*yen))
	assertFxPostings(t, l, "refund", []fxPosting{
		{account: "cash-jpy", amount: 290, orig: 1000 * yen, rate: 29_000_000},
		{subcategory: "salary", amount: -290, orig: -1000 * yen, rate: 29_000_000},
	})
}

// foreign-income.test.ts「外幣收入讓之後的付款用的換匯成本不變」：收入在前、付款已記，補記收入後付款不是連帶交易。
func TestForeignIncomeDoesNotChangeTheLaterPayment(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-06-01", 14500, 50000*yen),
		payLunch("pay", "2027-06-05", 1000*yen),
	)
	commit, _ := fxSend(t, l, nil, rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-06-02", 3000*yen)})
	if len(commit.Rows.Transactions) != 1 {
		t.Errorf("送出了 %d 筆交易列，要只有新的收入", len(commit.Rows.Transactions))
	}
}

// foreign-deposit.test.ts「剩下的外幣換回台幣後，原幣餘額和台幣成本歸零，差額記成匯兌損益」：日圓活存 2,100 台幣換 10,000 日圓，換回 2,000。
func TestExchangingBackAYenDepositClearsItsCost(t *testing.T) {
	back := exchangeBack("2027-10-02", 10000*yen, 2000)
	back.FromAccountID = "esun-jpy"
	_, l := fxSend(t, fxLedger(t), nil, exchangeTo("ex", "2027-10-01", "esun-jpy", 2100, 10000*yen))
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: "back", Entry: back})
	assertFxPostings(t, l, "back", []fxPosting{
		{account: "post", amount: 2000},
		{account: "esun-jpy", amount: -2100, orig: -10000 * yen, rate: 21_000_000},
		{subcategory: rules.FxGainLossID, amount: 100},
	})
	if pool, _ := l.FxCost("JPY", "2027-10-02"); pool != (rules.FxPool{}) {
		t.Errorf("換回後的池是 %+v，要原幣餘額和台幣成本都是 0", pool)
	}
}
