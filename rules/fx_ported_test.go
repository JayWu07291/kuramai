package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 舊 TS 換匯成本測試中，前面的檔案沒有移植到的部分。

func refundOf(date string, orig int64) rules.Income {
	return rules.Income{Date: date, Item: "退稅", SubcategoryID: "salary", PaymentAccountID: "cash-jpy", Amount: orig, Currency: "JPY"}
}

// storedRefund 是讀到的一筆存進現金（JPY）的外幣收入。
func storedRefund(id, date string, home, orig int64, rate float64, estimate bool) rules.StoredTransaction {
	sub, account, jpy, out := "salary", "cash-jpy", "JPY", -orig
	return rules.StoredTransaction{
		ID: id, Kind: "income", Date: date, Item: "退稅", Version: 1, CreatedAt: createdOn(date), UpdatedAt: createdOn(date),
		Postings: []rules.StoredPosting{
			{PaymentAccountID: &account, Amount: home, OrigCurrency: &jpy, OrigAmount: &orig, FxRate: &rate, IsEstimate: estimate},
			{SubcategoryID: &sub, Amount: -home, OrigCurrency: &jpy, OrigAmount: &out, FxRate: &rate, IsEstimate: estimate},
		},
	}
}

// foreign-cash.test.ts「台幣換外幣、同幣別外幣帳戶之間的轉帳、台幣帳戶之間的轉帳都沒有匯兌損益」。
func TestOnlyExchangeBackHasFxGainLoss(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeIn("ex0", "2027-03-07", 14500, 50000*yen)},
		rules.NewTransaction{TxID: "in", Entry: exchangeIn("2027-03-08", 14500, 50000*yen)},
		rules.NewTransaction{TxID: "move", Entry: rules.Transfer{Date: "2027-03-09", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: 1000 * yen}},
		rules.NewTransaction{TxID: "home", Entry: rules.Transfer{Date: "2027-03-09", FromAccountID: "esun", ToAccountID: "post", Amount: 500}},
	))
	for _, p := range commit.Rows.Postings {
		if p.SubcategoryID != nil {
			t.Errorf("交易 %s 有記在子類別 %s 上的分錄，要沒有匯兌損益", p.TxID, *p.SubcategoryID)
		}
	}
}

// foreign-cash.test.ts「修改和刪除同幣別的轉帳」：轉帳改成 20,000 日圓；刪掉後原幣和台幣成本都回到轉出的帳戶。
func TestEditingAndDeletingASameCurrencyTransfer(t *testing.T) {
	move := storedMove("move", "2027-05-06", 10000*yen, 2900, 0.29)
	stored := []rules.StoredTransaction{storedExchangeIn("ex", "2027-05-05", 14500, 50000*yen), move}
	edited := assemble(t, fxInput(stored, rules.EditTransaction{Before: move,
		Entry: rules.Transfer{Date: "2027-05-06", Item: "存錢", FromAccountID: "cash-jpy", ToAccountID: "esun-jpy", Amount: 20000 * yen}}))
	assertFxPostings(t, edited, "move", []fxPosting{
		{account: "esun-jpy", amount: 5800, orig: 20000 * yen, rate: 0.29},
		{account: "cash-jpy", amount: -5800, orig: -20000 * yen, rate: 0.29},
	})
	assertAudit(t, auditOf(t, edited, "move"), map[string][2]string{"amount": {"1000000", "2000000"}})

	// 刪掉轉帳後，日圓都回到現金（JPY），台幣成本也跟著回去。換匯成本依幣別共用，日圓活存之後的付款仍是 290，不是連帶交易。
	pay := storedFxLunch("pay", "2027-05-07", "esun-jpy", 290, 1000*yen, 0.29, false)
	deleted := assemble(t, fxInput(append(stored, pay), rules.DeleteTransaction{Before: move}))
	assertSummary(t, summaryOf(t, deleted), map[cell]int64{
		{month: "2027-05", account: "cash-jpy"}: 14500,
		{month: "2027-05", account: "esun-jpy"}: -290,
	})
}

// foreign-cash.test.ts「刪除其中一個帳戶較早的兌換後，另一個帳戶之後的付款也重算」：從 283 改回 290。
func TestDeletingOneAccountsExchangeRevaluesTheOtherAccount(t *testing.T) {
	ex2 := storedExchangeIn("ex2", "2027-04-02", 8100, 30000*yen)
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("ex1", "2027-04-01", 14500, 50000*yen), ex2,
			storedMove("move", "2027-04-03", 30000*yen, 8475, 0.2825),
			storedFxLunch("fromB", "2027-04-04", "esun-jpy", 283, 1000*yen, 0.2825, false),
		},
		rules.DeleteTransaction{Before: ex2},
	))
	if got := homeOf(t, commit, "fromB"); got != 290 {
		t.Errorf("日圓活存的付款是 %d，要 290", got)
	}
	assertAudit(t, auditOf(t, commit, "fromB"), map[string][2]string{"homeAmount": {"283", "290"}})
}

// foreign-income.test.ts「修改較早的兌換後，之後的外幣收入重新計算，月收入跟著改」。
func TestEditingAnEarlierExchangeRevaluesTheLaterIncome(t *testing.T) {
	ex := storedExchangeIn("ex", "2027-06-01", 14500, 50000*yen)
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{ex, storedRefund("refund", "2027-06-02", 290, 1000*yen, 0.29, false)},
		rules.EditTransaction{Before: ex, Entry: exchangeIn("2027-06-01", 15000, 50000*yen)},
	))
	assertFxPostings(t, commit, "refund", []fxPosting{
		{account: "cash-jpy", amount: 300, orig: 1000 * yen, rate: 0.3},
		{subcategory: "salary", amount: -300, orig: -1000 * yen, rate: 0.3},
	})
}

// foreign-income.test.ts「刪除較早的兌換後，之後的外幣收入改用市場匯率並標成估算」。
func TestDeletingAnEarlierExchangeEstimatesTheLaterIncome(t *testing.T) {
	ex := storedExchangeIn("ex", "2027-06-01", 14500, 50000*yen)
	in := fxInput(
		[]rules.StoredTransaction{ex, storedRefund("refund", "2027-06-02", 290, 1000*yen, 0.29, false)},
		rules.DeleteTransaction{Before: ex},
	)
	in.Rates.Market["JPY"] = map[string]float64{"2027-06-02": 0.2134}
	assertFxPostings(t, assemble(t, in), "refund", []fxPosting{
		{account: "cash-jpy", amount: 213, orig: 1000 * yen, rate: 0.2134, estimate: true},
		{subcategory: "salary", amount: -213, orig: -1000 * yen, rate: 0.2134, estimate: true},
	})
}

// foreign-income.test.ts「之後才補記較早的兌換，估算的外幣收入改依換匯成本計算」。
func TestBackfillingAnEarlierExchangeRevaluesTheEstimatedIncome(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedRefund("refund", "2027-06-02", 213, 1000*yen, 0.2134, true)},
		rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-06-01", 14500, 50000*yen)},
	))
	assertFxPostings(t, commit, "refund", []fxPosting{
		{account: "cash-jpy", amount: 290, orig: 1000 * yen, rate: 0.29},
		{subcategory: "salary", amount: -290, orig: -1000 * yen, rate: 0.29},
	})
}

// foreign-income.test.ts「外幣收入讓之後的付款用的換匯成本不變」：收入在前、付款已記，補記收入後付款不是連帶交易。
func TestForeignIncomeDoesNotChangeTheLaterPayment(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("ex", "2027-06-01", 14500, 50000*yen),
			storedFxLunch("pay", "2027-06-05", "cash-jpy", 290, 1000*yen, 0.29, false),
		},
		rules.NewTransaction{TxID: "refund", Entry: refundOf("2027-06-02", 3000*yen)},
	))
	if len(commit.Rows.Transactions) != 1 {
		t.Errorf("送出了 %d 筆交易列，要只有新的收入", len(commit.Rows.Transactions))
	}
}

// foreign-deposit.test.ts「剩下的外幣換回台幣後，原幣餘額和台幣成本歸零，差額記成匯兌損益」：日圓活存 2,100 台幣換 10,000 日圓，換回 2,000。
func TestExchangingBackAYenDepositClearsItsCost(t *testing.T) {
	back := exchangeBack("2027-10-02", 10000*yen, 2000)
	back.FromAccountID = "esun-jpy"
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{storedExchangeInto("ex", "2027-10-01", "esun-jpy", 2100, 10000*yen)},
		rules.NewTransaction{TxID: "back", Entry: back},
	))
	assertFxPostings(t, commit, "back", []fxPosting{
		{account: "post", amount: 2000},
		{account: "esun-jpy", amount: -2100, orig: -10000 * yen, rate: 0.21},
		{subcategory: rules.FxGainLossID, amount: 100},
	})
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-10", account: "esun-jpy"}:             0,
		{month: "2027-10", account: "post"}:                 -2100 + 2000,
		{month: "2027-10", subcategory: rules.FxGainLossID}: 100,
	})
}
