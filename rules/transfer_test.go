package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const withdrawID = "9a4c1f7e-2b6d-4e8a-8c3f-6d1e0b5a7f92"

func withdrawEntry() rules.Transfer {
	return rules.Transfer{Date: "2026-11-08", Item: "ATM 提款", FromAccountID: "esun", ToAccountID: "cash", Amount: 3000}
}

// sendWithdraw 送出 ATM 從玉山領 3000 元到現金。
func sendWithdraw(t *testing.T) (rules.Commit, rules.Ledger) {
	t.Helper()
	return sendInput(t, emptyLedger(t), rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: withdrawID, Entry: withdrawEntry()}},
		Now:     time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	})
}

func TestNewTransferPostingsSumToZero(t *testing.T) {
	_, l := sendWithdraw(t)
	assertLedgerPostings(t, l, withdrawID, []posting{{account: "cash", amount: 3000}, {account: "esun", amount: -3000}})
	if got, _ := l.Transaction(withdrawID); got.Kind != "transfer" || got.PaymentMethod != nil {
		t.Errorf("交易列要是沒有付款方式的轉帳：%+v", got.TransactionRow)
	}
}

func TestNewTransferAuditRecordsAccountsAndAmount(t *testing.T) {
	commit, _ := sendWithdraw(t)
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

// transfers.test.ts「可以改金額和帳戶，分錄整組換掉」「寫入稽核紀錄，記下改了哪個帳戶」。
func TestEditedTransferReplacesPostingsAndAuditsTheChangedAccount(t *testing.T) {
	_, l := sendWithdraw(t)
	commit, l := send(t, l, rules.EditTransaction{TxID: withdrawID, SeenVersion: 1,
		Entry: rules.Transfer{Date: "2026-11-08", Item: "ATM 提款", FromAccountID: "post", ToAccountID: "cash", Amount: 5000}})
	assertLedgerPostings(t, l, withdrawID, []posting{{account: "cash", amount: 5000}, {account: "post", amount: -5000}})
	assertAudit(t, auditOf(t, commit, withdrawID), map[string][2]string{
		"fromAccountId": {`"esun"`, `"post"`},
		"amount":        {`3000`, `5000`},
	})
}

// postings.test.ts「快照：寫入後的快照，等於從 D1 讀回後的快照」：套用後的交易照原樣修改時，沒有任何欄位改變。
func TestStoredTransactionEditedUnchangedHasNoAuditRows(t *testing.T) {
	cases := []struct {
		name  string
		sent  func(*testing.T) (rules.Commit, rules.Ledger)
		id    string
		entry rules.Entry
	}{
		{"收入", sendSalary, salaryID, salaryEntry()},
		{"轉帳", sendWithdraw, withdrawID, withdrawEntry()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, l := c.sent(t)
			commit, _ := send(t, l, rules.EditTransaction{TxID: c.id, Entry: c.entry, SeenVersion: 1})
			if got := auditOf(t, commit, c.id); len(got) != 0 {
				t.Errorf("沒改的交易多了變更列 %v：讀回的快照和寫入的快照對不上", got)
			}
		})
	}
}
