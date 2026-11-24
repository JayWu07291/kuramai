package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func estimatedLunch(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-07-05", 21_340_000), payLunch("pay", "2027-07-05", 1000*yen))
	return l
}

func TestBackfillingAnEarlierExchangeRevaluesTheLaterPayment(t *testing.T) {
	_, l := fxSend(t, estimatedLunch(t), nil, exchangeInto("ex", "2027-07-01", 14500*twd, 50000*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 290 * twd, orig: 1000 * yen, rate: 29_000_000},
		{account: "cash-jpy", amount: -290 * twd, orig: -1000 * yen, rate: 29_000_000},
	})
}

func TestCascadedTransactionsAreNotTargets(t *testing.T) {
	l := estimatedLunch(t)
	stored, _ := l.Transaction("pay")
	commit, _ := fxSend(t, l, nil, exchangeInto("ex", "2027-07-01", 14500*twd, 50000*yen))
	if want := []rules.Target{{TxID: "ex"}}; !reflect.DeepEqual(commit.Targets, want) {
		t.Errorf("targets 是 %+v，要只有新增的兌換", commit.Targets)
	}
	var row *rules.TransactionRow
	for i := range commit.Rows.Transactions {
		if commit.Rows.Transactions[i].ID == "pay" {
			row = &commit.Rows.Transactions[i]
		}
	}
	if row == nil || !reflect.DeepEqual(*row, stored.TransactionRow) {
		t.Errorf("連帶交易的交易列是 %+v，要 %+v", row, stored.TransactionRow)
	}
}

func TestCascadedTransactionAuditRecordsTheRevaluation(t *testing.T) {
	commit, _ := fxSend(t, estimatedLunch(t), nil, exchangeInto("ex", "2027-07-01", 14500*twd, 50000*yen))
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{
		"homeAmount": {"213400", "290000"},
		"isEstimate": {"true", "false"},
	})
	for _, r := range commit.Rows.AuditLog {
		if r.TxID == "pay" && r.Reason != "換匯成本重算" {
			t.Errorf("連帶交易的稽核紀錄的原因是 %q，要「換匯成本重算」", r.Reason)
		}
	}
}

func TestEditingAnEarlierExchangeRevaluesTheLaterPayment(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-06-01", 14500*twd, 50000*yen),
		payLunch("pay", "2027-06-05", 1000*yen),
	)
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "ex", Entry: exchangeIn("2027-06-01", 15000*twd, 50000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 300*twd {
		t.Errorf("付款的台幣金額是 %d，要 300000", got)
	}
	assertAudit(t, auditOf(t, commit, "ex"), map[string][2]string{"amount": {"14500000", "15000000"}})
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"homeAmount": {"290000", "300000"}})
}

func TestDeletingAnEarlierExchangeEstimatesTheLaterPayment(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-06-06", 14500*twd, 50000*yen),
		payLunch("pay", "2027-06-07", 1000*yen),
	)
	commit, l := fxSend(t, l, jpyOn("2027-06-07", 21_340_000), rules.DeleteTransaction{TxID: "ex", SeenVersion: 1})
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 213_400, orig: 1000 * yen, rate: 21_340_000, estimate: true},
		{account: "cash-jpy", amount: -213_400, orig: -1000 * yen, rate: 21_340_000, estimate: true},
	})
	assertAudit(t, auditOf(t, commit, "pay"), map[string][2]string{"homeAmount": {"290000", "213400"}, "isEstimate": {"false", "true"}})
}

func TestDeletingAnEarlierPaymentRevaluesTheLaterPayment(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-07-06", 1000*twd, 3000*yen),
		payLunch("first", "2027-07-07", 1000*yen),
		exchangeInto("ex2", "2027-07-08", 2000*twd, 2000*yen),
		payLunch("second", "2027-07-09", 1000*yen),
	)
	if got := homeOf(t, l, "second"); got != 666_667 {
		t.Fatalf("刪除前第二筆付款是 %d，要 666667", got)
	}
	_, l = fxSend(t, l, nil, rules.DeleteTransaction{TxID: "first", SeenVersion: 1})
	if got := homeOf(t, l, "second"); got != 600*twd {
		t.Errorf("第二筆付款的台幣金額是 %d，要 600000", got)
	}
}

func TestMovingAPaymentLaterRevaluesItInTheNewOrder(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex1", "2027-08-01", 1000*twd, 1000*yen),
		payLunch("pay", "2027-08-02", 1000*yen),
		exchangeInto("ex2", "2027-08-03", 4000*twd, 2000*yen),
	)
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "pay", Entry: fxLunch("2027-08-04", "cash-jpy", 1000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 1_666_667 {
		t.Errorf("台幣金額是 %d，要 1666667", got)
	}
	if len(commit.Rows.Transactions) != 1 {
		t.Errorf("送出了 %d 筆交易列，要只有改日期的付款：兌換的台幣金額固定，不會成為連帶交易", len(commit.Rows.Transactions))
	}
}

func TestUnaffectedEarlierTransactionsAreNotSent(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-04-01", 14500*twd, 50000*yen),
		payLunch("earlier", "2027-04-02", 1000*yen),
	)
	commit, _ := fxSend(t, l, nil, payLunch("pay", "2027-04-03", 1000*yen))
	if len(commit.Rows.Transactions) != 1 || commit.Rows.Transactions[0].ID != "pay" {
		t.Errorf("送出的交易列是 %+v，要只有新的付款", commit.Rows.Transactions)
	}
}
