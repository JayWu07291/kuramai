package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const withdrawID = "9a4c1f7e-2b6d-4e8a-8c3f-6d1e0b5a7f92"

// ATM 從玉山領 3000 元到現金。
func withdrawInput() rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{rules.NewTransaction{
			TxID:  withdrawID,
			Entry: rules.Transfer{Date: "2026-11-08", Item: "ATM 提款", FromAccountID: "esun", ToAccountID: "cash", Amount: 3000},
		}},
		History: ledgerHistory("2026-11"),
		Now:     time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

func TestNewTransferPostingsSumToZero(t *testing.T) {
	commit, err := rules.AssembleCommit(withdrawInput())
	if err != nil {
		t.Fatal(err)
	}
	assertPostings(t, commit, withdrawID, []posting{{account: "cash", amount: 3000}, {account: "esun", amount: -3000}})
	if got := commit.Rows.Transactions[0]; got.Kind != "transfer" || got.PaymentMethod != nil {
		t.Errorf("交易列要是沒有付款方式的轉帳：%+v", got)
	}
}

func TestNewTransferAuditRecordsAccountsAndAmount(t *testing.T) {
	commit, err := rules.AssembleCommit(withdrawInput())
	if err != nil {
		t.Fatal(err)
	}
	assertAudit(t, auditOf(t, commit, withdrawID), map[string][2]string{
		"kind":          {"<nil>", `"transfer"`},
		"date":          {"<nil>", `"2026-11-08"`},
		"item":          {"<nil>", `"ATM 提款"`},
		"note":          {"<nil>", `null`},
		"fromAccountId": {"<nil>", `"esun"`},
		"toAccountId":   {"<nil>", `"cash"`},
		"amount":        {"<nil>", `3000`},
	})
}

// 轉帳只在付款帳戶之間移動，不碰子類別：月支出、月收入的格不受影響。
func TestTransferTouchesOnlyPaymentAccountCells(t *testing.T) {
	commit, err := rules.AssembleCommit(withdrawInput())
	if err != nil {
		t.Fatal(err)
	}
	assertSummary(t, summaryOf(t, commit), map[cell]int64{
		{month: "2026-11", account: "cash"}: 3000,
		{month: "2026-11", account: "esun"}: -3000,
	})
}

// storedWithdraw 是讀到的 ATM 提款，版本 1。
func storedWithdraw() rules.StoredTransaction {
	from, to := "esun", "cash"
	return rules.StoredTransaction{
		ID: withdrawID, Kind: "transfer", Date: "2026-11-08", Item: "ATM 提款", Version: 1,
		CreatedAt: "2026-11-08T10:00:00Z", UpdatedAt: "2026-11-08T10:00:00Z",
		Postings: []rules.StoredPosting{
			{PaymentAccountID: &to, Amount: 3000},
			{PaymentAccountID: &from, Amount: -3000},
		},
	}
}

func editWithdraw(entry rules.Entry) rules.CommitInput {
	h := ledgerHistory()
	h.MonthTransactions["2026-11"] = []rules.StoredTransaction{storedWithdraw()}
	return rules.CommitInput{
		Changes: []rules.Change{rules.EditTransaction{Before: storedWithdraw(), Entry: entry}},
		History: h,
		Now:     time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC),
		Actor:   "windows",
	}
}

// transfers.test.ts「可以改金額和帳戶，分錄整組換掉」「寫入稽核紀錄，記下改了哪個帳戶」。
func TestEditedTransferReplacesPostingsAndAuditsTheChangedAccount(t *testing.T) {
	commit, err := rules.AssembleCommit(editWithdraw(
		rules.Transfer{Date: "2026-11-08", Item: "ATM 提款", FromAccountID: "post", ToAccountID: "cash", Amount: 5000},
	))
	if err != nil {
		t.Fatal(err)
	}
	assertPostings(t, commit, withdrawID, []posting{{account: "cash", amount: 5000}, {account: "post", amount: -5000}})
	assertAudit(t, auditOf(t, commit, withdrawID), map[string][2]string{
		"fromAccountId": {`"esun"`, `"post"`},
		"amount":        {`3000`, `5000`},
	})
}

// postings.test.ts「快照：寫入後的快照，等於從 D1 讀回後的快照」：讀回的交易照原樣修改時，沒有任何欄位改變。
func TestStoredTransactionEditedUnchangedHasNoAuditRows(t *testing.T) {
	cases := []struct {
		name   string
		before rules.StoredTransaction
		entry  rules.Entry
	}{
		{"收入", storedSalary(), rules.Income{Date: "2026-11-05", Item: "十月薪資", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 30000, Currency: "TWD"}},
		{"轉帳", storedWithdraw(), rules.Transfer{Date: "2026-11-08", Item: "ATM 提款", FromAccountID: "esun", ToAccountID: "cash", Amount: 3000}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := ledgerHistory()
			h.MonthTransactions["2026-11"] = []rules.StoredTransaction{c.before}
			commit, err := rules.AssembleCommit(rules.CommitInput{
				Changes: []rules.Change{rules.EditTransaction{Before: c.before, Entry: c.entry}},
				History: h,
				Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
				Actor:   "iphone",
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := auditOf(t, commit, c.before.ID); len(got) != 0 {
				t.Errorf("沒改的交易多了變更列 %v：讀回的快照和寫入的快照對不上", got)
			}
		})
	}
}
