package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const salaryID = "5b2e8c41-7d3a-4e9f-b6c0-1a8d2f7e9c53"

func salaryEntry() rules.Income {
	return rules.Income{Date: "2026-11-05", Item: "十月薪資", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 30000, Currency: "TWD"}
}

// sendSalary 送出薪資 30000 元存進玉山（台幣銀行帳戶）。
func sendSalary(t *testing.T) (rules.Commit, rules.Ledger) {
	t.Helper()
	return sendInput(t, emptyLedger(t), rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: salaryID, Entry: salaryEntry()}},
		Now:     time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	})
}

func TestNewIncomePostingsSumToZero(t *testing.T) {
	_, l := sendSalary(t)
	assertLedgerPostings(t, l, salaryID, []posting{{account: "esun", amount: 30000}, {subcategory: "salary", amount: -30000}})
}

func TestNewIncomeHasNoPaymentMethod(t *testing.T) {
	_, l := sendSalary(t)
	got, _ := l.Transaction(salaryID)
	if got.Kind != "income" {
		t.Errorf("kind 是 %q，要 income", got.Kind)
	}
	if got.PaymentMethod != nil {
		t.Errorf("收入的 payment_method 要是 null，收到 %s", *got.PaymentMethod)
	}
}

func TestEditedIncomeAuditRecordsOnlyChangedFields(t *testing.T) {
	_, l := sendSalary(t)
	e := salaryEntry()
	e.PaymentAccountID, e.Amount = "post", 31000
	commit, l := send(t, l, rules.EditTransaction{TxID: salaryID, Entry: e, SeenVersion: 1})
	assertLedgerPostings(t, l, salaryID, []posting{{account: "post", amount: 31000}, {subcategory: "salary", amount: -31000}})
	assertAudit(t, auditOf(t, commit, salaryID), map[string][2]string{
		"paymentAccountId": {`"esun"`, `"post"`},
		"amount":           {`30000`, `31000`},
	})
}

// 舊 TS 允許支出改成收入（resolve-fields.test.ts「支出可以改成收入」）。付款方式從現金變成沒有。
func TestExpenseCanBeEditedIntoIncome(t *testing.T) {
	_, l := sendLunch(t)
	commit, l := send(t, l, rules.EditTransaction{TxID: lunchID, SeenVersion: 1,
		Entry: rules.Income{Date: "2026-11-11", Item: "午餐", SubcategoryID: "dividend", PaymentAccountID: "cash", Amount: 180, Currency: "TWD"}})
	if got, _ := l.Transaction(lunchID); got.Kind != "income" || got.PaymentMethod != nil {
		t.Errorf("交易列要是沒有付款方式的收入：%+v", got.TransactionRow)
	}
	assertAudit(t, auditOf(t, commit, lunchID), map[string][2]string{
		"kind":          {`"expense"`, `"income"`},
		"subcategoryId": {`"lunch"`, `"dividend"`},
		"paymentMethod": {`"cash"`, `null`},
	})
}
