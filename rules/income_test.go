package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const salaryID = "5b2e8c41-7d3a-4e9f-b6c0-1a8d2f7e9c53"

// 薪資 30000 元存進玉山（台幣銀行帳戶）。
func salaryInput() rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{rules.NewTransaction{
			TxID: salaryID,
			Entry: rules.Income{
				Date:             "2026-11-05",
				Item:             "十月薪資",
				SubcategoryID:    "salary",
				PaymentAccountID: "esun",
				Amount:           30000,
				Currency:         "TWD",
			},
		}},
		History: ledgerHistory("2026-11"),
		Now:     time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

func TestNewIncomePostingsSumToZero(t *testing.T) {
	commit, err := rules.AssembleCommit(salaryInput())
	if err != nil {
		t.Fatal(err)
	}
	assertPostings(t, commit, salaryID, []posting{{account: "esun", amount: 30000}, {subcategory: "salary", amount: -30000}})
}

func TestNewIncomeHasNoPaymentMethod(t *testing.T) {
	commit, err := rules.AssembleCommit(salaryInput())
	if err != nil {
		t.Fatal(err)
	}
	got := commit.Rows.Transactions[0]
	if got.Kind != "income" {
		t.Errorf("kind 是 %q，要 income", got.Kind)
	}
	if got.PaymentMethod != nil {
		t.Errorf("收入的 payment_method 要是 null，收到 %s", *got.PaymentMethod)
	}
}

// storedSalary 是讀到的薪資：存入玉山 30000 元，版本 1。
func storedSalary() rules.StoredTransaction {
	subcategory, account := "salary", "esun"
	return rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: salaryID, Kind: "income", Date: "2026-11-05", Item: "十月薪資", CreatedAt: "2026-11-05T09:00:00Z", UpdatedAt: "2026-11-05T09:00:00Z", Input: rules.InputOf(rules.Income{Date: "2026-11-05", Item: "十月薪資", SubcategoryID: subcategory, PaymentAccountID: account, Amount: 30000, Currency: "TWD"})},
		Version:        1,
		Postings: []rules.StoredPosting{
			{PaymentAccountID: &account, Amount: 30000},
			{SubcategoryID: &subcategory, Amount: -30000},
		},
	}
}

func TestEditedIncomeAuditRecordsOnlyChangedFields(t *testing.T) {
	h := ledgerHistory()
	h.MonthTransactions["2026-11"] = []rules.StoredTransaction{storedSalary()}
	commit, err := rules.AssembleCommit(rules.CommitInput{
		Changes: []rules.Change{rules.EditTransaction{Before: storedSalary(), Entry: rules.Income{
			Date: "2026-11-05", Item: "十月薪資", SubcategoryID: "salary", PaymentAccountID: "post", Amount: 31000, Currency: "TWD",
		}}},
		History: h,
		Now:     time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC),
		Actor:   "windows",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertPostings(t, commit, salaryID, []posting{{account: "post", amount: 31000}, {subcategory: "salary", amount: -31000}})
	assertAudit(t, auditOf(t, commit, salaryID), map[string][2]string{
		"paymentAccountId": {`"esun"`, `"post"`},
		"amount":           {`30000`, `31000`},
	})
}

// 舊 TS 允許支出改成收入（resolve-fields.test.ts「支出可以改成收入」）。付款方式從現金變成沒有。
func TestExpenseCanBeEditedIntoIncome(t *testing.T) {
	in := editedLunch(t)
	e := in.Changes[0].(rules.EditTransaction)
	e.Entry = rules.Income{Date: "2026-11-11", Item: "午餐", SubcategoryID: "dividend", PaymentAccountID: "cash", Amount: 180, Currency: "TWD"}
	in.Changes = []rules.Change{e}
	commit, err := rules.AssembleCommit(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := commit.Rows.Transactions[0]; got.Kind != "income" || got.PaymentMethod != nil {
		t.Errorf("交易列要是沒有付款方式的收入：%+v", got)
	}
	assertAudit(t, auditOf(t, commit, lunchID), map[string][2]string{
		"kind":          {`"expense"`, `"income"`},
		"subcategoryId": {`"lunch"`, `"dividend"`},
		"paymentMethod": {`"cash"`, `null`},
	})
}
