package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 連帶交易（ADR-0008）：使用者沒有改它，但同一個幣別裡較早的交易改了，它的換匯成本跟著重算。

// estimatedLunch 是 2027-07-05 用現金（JPY）付 1,000 日圓的午餐，當時沒有換匯成本，依市場匯率 0.2134 估算成 213。
func estimatedLunch() rules.StoredTransaction {
	return storedFxLunch("pay", "2027-07-05", "cash-jpy", 213, 1000*yen, 0.2134, true)
}

// exchangeIn 是用郵局的 twd 台幣換 orig（百分之一日圓）到現金（JPY）。
func exchangeIn(date string, twd, orig int64) rules.Transfer {
	return rules.Transfer{Date: date, Item: "換匯", FromAccountID: "post", ToAccountID: "cash-jpy", Amount: twd, ToAmount: orig}
}

// foreign-cash.test.ts「補記一筆更早的兌換後，原本用市場匯率估算的付款改用換匯成本」。
func TestBackfillingAnEarlierExchangeRevaluesTheLaterPayment(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{estimatedLunch()},
		rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-07-01", 14500, 50000*yen)},
	))
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 290, orig: 1000 * yen, rate: 0.29},
		{account: "cash-jpy", amount: -290, orig: -1000 * yen, rate: 0.29},
	})
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-07", subcategory: "lunch"}: 290,
		{month: "2027-07", account: "cash-jpy"}:  14500 - 290,
		{month: "2027-07", account: "post"}:      -14500,
	})
}

// 連帶交易不是目標交易：不在 targets，交易列照讀到的內容送出（修改時間不變），Worker 才不會改它的版本。
func TestCascadedTransactionsAreNotTargets(t *testing.T) {
	stored := estimatedLunch()
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{stored},
		rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-07-01", 14500, 50000*yen)},
	))
	if want := []rules.Target{{TxID: "ex"}}; !reflect.DeepEqual(commit.Targets, want) {
		t.Errorf("targets 是 %+v，要只有新增的兌換", commit.Targets)
	}
	var row *rules.TransactionRow
	for i := range commit.Rows.Transactions {
		if commit.Rows.Transactions[i].ID == "pay" {
			row = &commit.Rows.Transactions[i]
		}
	}
	want := rules.TransactionRow{
		ID: "pay", Kind: "expense", Date: stored.Date, Item: stored.Item, PaymentMethod: stored.PaymentMethod,
		CreatedAt: stored.CreatedAt, UpdatedAt: stored.UpdatedAt,
	}
	if row == nil || !reflect.DeepEqual(*row, want) {
		t.Errorf("連帶交易的交易列是 %+v，要 %+v", row, want)
	}
}

// foreign-cash.test.ts「換匯成本重算只改了估算標記時也寫稽核紀錄」：連帶交易的稽核紀錄記台幣金額和估算標記的變化。
func TestCascadedTransactionAuditRecordsTheRevaluation(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{estimatedLunch()},
		rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-07-01", 14500, 50000*yen)},
	))
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{
		"homeAmount": {"213", "290"},
		"isEstimate": {"true", "false"},
	})
	for _, r := range commit.Rows.AuditLog {
		if r.TxID == "pay" && r.Reason != "換匯成本重算" {
			t.Errorf("連帶交易的稽核紀錄的原因是 %q，要「換匯成本重算」", r.Reason)
		}
	}
}

// foreign-cash.test.ts「修改較早的兌換後，之後的付款重新計算，月份彙總和稽核紀錄也跟著改」：換匯成本從 0.29 改成 0.3。
func TestEditingAnEarlierExchangeRevaluesTheLaterPayment(t *testing.T) {
	ex := storedExchangeIn("ex", "2027-06-01", 14500, 50000*yen)
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{ex, storedFxLunch("pay", "2027-06-05", "cash-jpy", 290, 1000*yen, 0.29, false)},
		rules.EditTransaction{Before: ex, Entry: exchangeIn("2027-06-01", 15000, 50000*yen)},
	))
	if got := homeOf(t, commit, "pay"); got != 300 {
		t.Errorf("付款的台幣金額是 %d，要 300", got)
	}
	assertAudit(t, auditOf(t, commit, "ex"), map[string][2]string{"amount": {"14500", "15000"}})
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"homeAmount": {"290", "300"}})
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2027-06", subcategory: "lunch"}: 300,
		{month: "2027-06", account: "cash-jpy"}:  15000 - 300,
		{month: "2027-06", account: "post"}:      -15000,
	})
}

// foreign-cash.test.ts「刪除較早的兌換後，之後的付款改用市場匯率並標成估算」。
func TestDeletingAnEarlierExchangeEstimatesTheLaterPayment(t *testing.T) {
	ex := storedExchangeIn("ex", "2027-06-06", 14500, 50000*yen)
	in := fxInput(
		[]rules.StoredTransaction{ex, storedFxLunch("pay", "2027-06-07", "cash-jpy", 290, 1000*yen, 0.29, false)},
		rules.DeleteTransaction{Before: ex},
	)
	in.Rates.Market["JPY"] = map[string]float64{"2027-06-07": 0.2134}
	commit := assemble(t, in)
	assertFxPostings(t, commit, "pay", []fxPosting{
		{subcategory: "lunch", amount: 213, orig: 1000 * yen, rate: 0.2134, estimate: true},
		{account: "cash-jpy", amount: -213, orig: -1000 * yen, rate: 0.2134, estimate: true},
	})
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"homeAmount": {"290", "213"}, "isEstimate": {"false", "true"}})
}

// foreign-cash.test.ts「刪除較早的付款後，之後的付款依新的換匯成本重算」：
// 原本剩 2,000 日圓、成本 667，加上 2,000 日圓、成本 2,000，付 1,000 日圓是 667；刪掉第一筆付款後是 (1000 + 2000) ÷ 5000 × 1000。
func TestDeletingAnEarlierPaymentRevaluesTheLaterPayment(t *testing.T) {
	first := storedFxLunch("first", "2027-07-07", "cash-jpy", 333, 1000*yen, 1000.0/3000, false)
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("ex1", "2027-07-06", 1000, 3000*yen), first,
			storedExchangeIn("ex2", "2027-07-08", 2000, 2000*yen),
			storedFxLunch("second", "2027-07-09", "cash-jpy", 667, 1000*yen, 2667.0/4000, false),
		},
		rules.DeleteTransaction{Before: first},
	))
	if got := homeOf(t, commit, "second"); got != 600 {
		t.Errorf("第二筆付款的台幣金額是 %d，要 600", got)
	}
}

// foreign-cash.test.ts「把付款改到更晚的交易日，也照新的順序重算」：(1000 + 4000) ÷ 3000 × 1000。
func TestMovingAPaymentLaterRevaluesItInTheNewOrder(t *testing.T) {
	payment := storedFxLunch("pay", "2027-08-02", "cash-jpy", 1000, 1000*yen, 1, false)
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("ex1", "2027-08-01", 1000, 1000*yen), payment,
			storedExchangeIn("ex2", "2027-08-03", 4000, 2000*yen),
		},
		rules.EditTransaction{Before: payment, Entry: fxLunch("2027-08-04", "cash-jpy", 1000*yen)},
	))
	if got := homeOf(t, commit, "pay"); got != 1667 {
		t.Errorf("台幣金額是 %d，要 1667", got)
	}
	if len(commit.Rows.Transactions) != 1 {
		t.Errorf("送出了 %d 筆交易列，要只有改日期的付款：兌換的台幣金額固定，不會成為連帶交易", len(commit.Rows.Transactions))
	}
}

// 結果沒變的交易不送：新增一筆比較晚的付款，之前的付款不受影響。
func TestUnaffectedEarlierTransactionsAreNotSent(t *testing.T) {
	commit := assemble(t, fxInput(
		[]rules.StoredTransaction{
			storedExchangeIn("ex", "2027-04-01", 14500, 50000*yen),
			storedFxLunch("earlier", "2027-04-02", "cash-jpy", 290, 1000*yen, 0.29, false),
		},
		payLunch("pay", "2027-04-03", 1000*yen),
	))
	if len(commit.Rows.Transactions) != 1 || commit.Rows.Transactions[0].ID != "pay" {
		t.Errorf("送出的交易列是 %+v，要只有新的付款", commit.Rows.Transactions)
	}
}

// 連帶交易的交易日在別的月份時，那個月份的月彙總也要重算，history 缺少那個月份時回傳錯誤。
func TestMissingMonthOfACascadedTransactionIsAnError(t *testing.T) {
	in := fxInput(
		[]rules.StoredTransaction{storedFxLunch("pay", "2027-08-05", "cash-jpy", 213, 1000*yen, 0.2134, true)},
		rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-07-01", 14500, 50000*yen)},
	)
	delete(in.History.MonthTransactions, "2027-08")
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("history 缺少連帶交易的 8 月時要回傳錯誤")
	}
}

// 同一次送出的多筆新交易依修改的順序排：離線時先換匯再付款，一起送出時付款仍用換匯成本，和交易 id 的大小無關。
func TestNewTransactionsInOneCommitKeepTheirOrder(t *testing.T) {
	in := fxInput(nil,
		rules.NewTransaction{TxID: "zz-exchange", Entry: exchangeIn("2027-01-01", 3000, 10000*yen)},
		payLunch("aa-lunch", "2027-01-01", 1000*yen),
	)
	in.Rates.Market["JPY"] = map[string]float64{"2027-01-01": 0.2134}
	commit := assemble(t, in)
	if got := homeOf(t, commit, "aa-lunch"); got != 300 {
		t.Errorf("付款的台幣金額是 %d，要 300（依換匯成本）", got)
	}
	created := map[string]string{}
	for _, r := range commit.Rows.Transactions {
		created[r.ID] = r.CreatedAt
	}
	if created["zz-exchange"] >= created["aa-lunch"] {
		t.Errorf("建立時間是 %v，後記的付款要比較晚：之後讀回重算時才排得一樣", created)
	}
}
