package rules_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

const lunchID = "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10"

// dinnerEntry 是午餐改成的內容：2026-11-12 刷卡吃 250 元的晚餐。
func dinnerEntry() rules.Expense {
	return rules.Expense{
		Date:             "2026-11-12",
		Item:             "晚餐",
		SubcategoryID:    "dinner",
		PaymentAccountID: "esun",
		PaymentMethod:    rules.MethodCard,
		Amount:           250,
		Currency:         "TWD",
	}
}

// editedLunch 送出午餐（版本 1），再在 windows 上把它改成晚餐。
func editedLunch(t *testing.T) (rules.Commit, rules.Ledger) {
	t.Helper()
	_, l := sendLunch(t)
	return sendInput(t, l, rules.AssembleInput{
		Changes: []rules.Change{rules.EditTransaction{TxID: lunchID, Entry: dinnerEntry(), SeenVersion: 1}},
		Now:     now,
		Actor:   "windows",
	})
}

func TestEditedExpenseIsInTargetsWithTheVersionReadBefore(t *testing.T) {
	commit, _ := editedLunch(t)
	if len(commit.Targets) != 1 || commit.Targets[0].TxID != lunchID {
		t.Fatalf("targets 是 %+v，要只有午餐", commit.Targets)
	}
	if v := commit.Targets[0].Version; v == nil || *v != 1 {
		t.Errorf("targets 的 version 要是讀取時的 1，收到 %v", v)
	}
}

func TestEditedExpenseKeepsCreatedAtAndUpdatesUpdatedAt(t *testing.T) {
	_, l := editedLunch(t)
	got, ok := l.Transaction(lunchID)
	if !ok {
		t.Fatal("記憶體帳本沒有午餐")
	}
	if got.Item != "晚餐" || got.Date != "2026-11-12" || got.PaymentMethod == nil || *got.PaymentMethod != rules.MethodCard {
		t.Errorf("交易列沒有寫入修改後的欄位：%+v", got.TransactionRow)
	}
	if got.CreatedAt != "2026-11-11T12:30:00Z" {
		t.Errorf("created_at 要沿用原本的值，收到 %s", got.CreatedAt)
	}
	if got.UpdatedAt != "2026-11-12T09:00:00Z" {
		t.Errorf("updated_at 要是修改的時間，收到 %s", got.UpdatedAt)
	}
	if got.DeletedAt != nil {
		t.Errorf("修改的交易 deleted_at 要是 null，收到 %s", *got.DeletedAt)
	}
}

func TestEditedExpensePostingsReplaceTheOldGroup(t *testing.T) {
	_, l := editedLunch(t)
	assertLedgerPostings(t, l, lunchID, []posting{{subcategory: "dinner", amount: 250}, {account: "esun", amount: -250}})
	if balance, _ := l.BookBalance("cash", "2026-11-30", ""); balance != 0 {
		t.Errorf("舊的現金分錄要整組換掉，現金的帳上餘額是 %d", balance)
	}
}

func TestEditedExpenseAuditRecordsOnlyChangedFields(t *testing.T) {
	commit, _ := editedLunch(t)
	assertAudit(t, auditOf(t, commit, lunchID), map[string][2]string{
		"date":             {`"2026-11-11"`, `"2026-11-12"`},
		"item":             {`"午餐"`, `"晚餐"`},
		"subcategoryId":    {`"lunch"`, `"dinner"`},
		"paymentAccountId": {`"cash"`, `"esun"`},
		"paymentMethod":    {`"cash"`, `"card"`},
		"amount":           {`180`, `250`},
	})
	for _, r := range commit.Rows.AuditLog {
		if r.Reason != "修改" || r.Actor != "windows" || r.CreatedAt != "2026-11-12T09:00:00Z" {
			t.Errorf("變更列 %s 的原因、裝置、時間是 %q %q %q", r.Field, r.Reason, r.Actor, r.CreatedAt)
		}
	}
}

// deletedLunch 送出午餐，再刪除它。
func deletedLunch(t *testing.T) (rules.Commit, rules.Ledger) {
	t.Helper()
	_, l := sendLunch(t)
	return send(t, l, rules.DeleteTransaction{TxID: lunchID, SeenVersion: 1})
}

func TestDeletedTransactionCannotBeEdited(t *testing.T) {
	_, l := deletedLunch(t)
	if err := assemble(l, rules.EditTransaction{TxID: lunchID, Entry: dinnerEntry(), SeenVersion: 2}); err == nil {
		t.Error("修改已刪除的交易要回傳錯誤")
	}
}

// 外幣支出才有 homeAmount。改成台幣後，新的快照沒有 homeAmount，變更列記成 null。
func TestEditingForeignExpenseToTWDAuditsHomeAmountAsRemoved(t *testing.T) {
	// 玉山刷 800 日圓，交易日的市場匯率 0.215：台幣 172 元。
	_, l := sendInput(t, emptyLedger(t), rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: lunchID, Entry: cardLunch("2026-11-11", "JPY", 80000)}},
		Now:     now,
		Rates:   rules.Rates{Market: map[string]map[string]int64{"JPY": {"2026-11-11": 21_500_000}}},
	})
	commit, _ := send(t, l, rules.EditTransaction{TxID: lunchID, Entry: dinnerEntry(), SeenVersion: 1})
	got := auditOf(t, commit, lunchID)
	for field, want := range map[string][2]string{
		"amount":     {`80000`, `250`},
		"currency":   {`"JPY"`, `"TWD"`},
		"homeAmount": {`172`, `null`},
	} {
		if got[field] != want {
			t.Errorf("欄位 %s 的變更是 %v，要 %v", field, got[field], want)
		}
	}
}

func TestDeletedTransactionIsInTargetsWithTheVersionReadBefore(t *testing.T) {
	commit, _ := deletedLunch(t)
	if len(commit.Targets) != 1 || commit.Targets[0].TxID != lunchID {
		t.Fatalf("targets 是 %+v，要只有午餐", commit.Targets)
	}
	if v := commit.Targets[0].Version; v == nil || *v != 1 {
		t.Errorf("targets 的 version 要是讀取時的 1，收到 %v", v)
	}
}

func TestDeletingKeepsTheTransactionRowAndSetsDeletedAt(t *testing.T) {
	commit, l := deletedLunch(t)
	got, _ := l.Transaction(lunchID)
	if got.Kind != "expense" || got.Item != "午餐" || got.Date != "2026-11-11" ||
		got.PaymentMethod == nil || *got.PaymentMethod != rules.MethodCash || got.CreatedAt != "2026-11-11T12:30:00Z" {
		t.Errorf("軟刪除的交易列要保留原本的內容：%+v", got.TransactionRow)
	}
	if got.DeletedAt == nil || *got.DeletedAt != "2026-11-12T09:00:00Z" || got.UpdatedAt != "2026-11-12T09:00:00Z" {
		t.Errorf("deleted_at 和 updated_at 要是刪除的時間：%+v", got.TransactionRow)
	}
	if len(commit.Rows.Postings) != 0 {
		t.Errorf("刪除不送分錄（分錄留在 D1），收到 %d 筆", len(commit.Rows.Postings))
	}
	if balance, _ := l.BookBalance("cash", "2026-11-30", ""); balance != 0 {
		t.Errorf("刪除的交易不算進帳上餘額，現金是 %d", balance)
	}
}

func TestDeletingAuditsOneDeletedAtRow(t *testing.T) {
	commit, _ := deletedLunch(t)
	assertAudit(t, auditOf(t, commit, lunchID), map[string][2]string{
		"deletedAt": {"<nil>", `"2026-11-12T09:00:00Z"`},
	})
	if r := commit.Rows.AuditLog[0]; r.Reason != "刪除" || r.Actor != "iphone" || r.CreatedAt != "2026-11-12T09:00:00Z" {
		t.Errorf("刪除的變更列的原因、裝置、時間是 %q %q %q", r.Reason, r.Actor, r.CreatedAt)
	}
}

func TestDeletedTransactionCannotBeDeletedAgain(t *testing.T) {
	_, l := deletedLunch(t)
	if err := assemble(l, rules.DeleteTransaction{TxID: lunchID, SeenVersion: 2}); err == nil {
		t.Error("刪除已刪除的交易要回傳錯誤")
	}
}

// 409 範例的晚餐已被另一台裝置刪除：依 id 讀進記憶體帳本後 DeletedAt 有值，不能再修改。
func TestTransactionDeletedOnAnotherDeviceCannotBeEdited(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "api-examples", "commit-409.json"))
	if err != nil {
		t.Fatal(err)
	}
	var conflict struct {
		LedgerVersion int                       `json:"ledgerVersion"`
		Transactions  []rules.StoredTransaction `json:"transactions"`
	}
	if err := json.Unmarshal(data, &conflict); err != nil {
		t.Fatal(err)
	}
	dinner := conflict.Transactions[1]
	if dinner.DeletedAt == nil {
		t.Fatal("409 範例的晚餐要有 deleted_at")
	}
	l, err := ledgerOf(t, testSettings()).WithTransactions(0, []rules.StoredTransaction{dinner})
	if err != nil {
		t.Fatal(err)
	}
	if err := assemble(l, rules.EditTransaction{TxID: dinner.ID, Entry: dinnerEntry(), SeenVersion: dinner.Version}); err == nil {
		t.Error("修改另一台裝置已刪除的交易要回傳錯誤")
	}
}

// assertLedgerPostings 檢查記憶體帳本中交易 txID 的分錄，依順序比對。
func assertLedgerPostings(t *testing.T, l rules.Ledger, txID string, want []posting) {
	t.Helper()
	tx, ok := l.Transaction(txID)
	if !ok {
		t.Fatalf("記憶體帳本沒有交易 %s", txID)
	}
	var got []posting
	for _, p := range tx.Postings {
		g := posting{amount: p.Amount}
		if p.PaymentAccountID != nil {
			g.account = *p.PaymentAccountID
		}
		if p.SubcategoryID != nil {
			g.subcategory = *p.SubcategoryID
		}
		got = append(got, g)
	}
	if len(got) != len(want) {
		t.Fatalf("分錄是 %+v，要 %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("分錄是 %+v，要 %+v", got, want)
			return
		}
	}
}
