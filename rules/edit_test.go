package rules_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const lunchID = "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10"

// storedLunch 是讀取範例 api-examples/transactions-200.json 中的午餐：版本 1，現金付 180 元。
func storedLunch(t *testing.T) rules.StoredTransaction {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "api-examples", "transactions-200.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Transactions []rules.StoredTransaction `json:"transactions"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	return list.Transactions[0]
}

// lunchMonth 是讀取範例的 11 月：只有午餐。
func lunchMonth(t *testing.T) rules.History {
	h := ledgerHistory()
	h.MonthTransactions["2026-11"] = []rules.StoredTransaction{storedLunch(t)}
	return h
}

// editedLunch 把午餐改成在 2026-11-12 刷卡吃 250 元的晚餐。
func editedLunch(t *testing.T) rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{rules.EditTransaction{
			Before: storedLunch(t),
			Entry: rules.Expense{
				Date:             "2026-11-12",
				Item:             "晚餐",
				SubcategoryID:    "dinner",
				PaymentAccountID: "esun",
				PaymentMethod:    rules.MethodCard,
				Amount:           250,
				Currency:         "TWD",
			},
		}},
		History: lunchMonth(t),
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor:   "windows",
	}
}

func TestEditedExpenseIsInTargetsWithTheVersionReadBefore(t *testing.T) {
	commit, err := rules.AssembleCommit(editedLunch(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.Targets) != 1 || commit.Targets[0].TxID != lunchID {
		t.Fatalf("targets 是 %+v，要只有午餐", commit.Targets)
	}
	if v := commit.Targets[0].Version; v == nil || *v != 1 {
		t.Errorf("targets 的 version 要是讀取時的 1，收到 %v", v)
	}
}

func TestEditedExpenseKeepsCreatedAtAndUpdatesUpdatedAt(t *testing.T) {
	commit, err := rules.AssembleCommit(editedLunch(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.Rows.Transactions) != 1 {
		t.Fatalf("交易列有 %d 筆，要 1 筆", len(commit.Rows.Transactions))
	}
	got := commit.Rows.Transactions[0]
	if got.ID != lunchID || got.Item != "晚餐" || got.Date != "2026-11-12" || got.PaymentMethod == nil || *got.PaymentMethod != rules.MethodCard {
		t.Errorf("交易列沒有寫入修改後的欄位：%+v", got)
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
	commit, err := rules.AssembleCommit(editedLunch(t))
	if err != nil {
		t.Fatal(err)
	}
	type posting struct {
		account, subcategory string
		amount               int64
	}
	var got []posting
	for _, p := range commit.Rows.Postings {
		if p.TxID != lunchID {
			t.Errorf("分錄的 tx_id 是 %s，要午餐", p.TxID)
		}
		g := posting{amount: p.Amount}
		if p.PaymentAccountID != nil {
			g.account = *p.PaymentAccountID
		}
		if p.SubcategoryID != nil {
			g.subcategory = *p.SubcategoryID
		}
		got = append(got, g)
	}
	want := []posting{{subcategory: "dinner", amount: 250}, {account: "esun", amount: -250}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("分錄是 %+v，要整組換成 %+v（舊的 lunch、cash 不留）", got, want)
	}
}

func TestEditedExpenseAuditRecordsOnlyChangedFields(t *testing.T) {
	commit, err := rules.AssembleCommit(editedLunch(t))
	if err != nil {
		t.Fatal(err)
	}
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

func TestDeletedTransactionCannotBeEdited(t *testing.T) {
	in := editedLunch(t)
	e := in.Changes[0].(rules.EditTransaction)
	deletedAt := "2026-11-11T13:00:00Z"
	e.Before.DeletedAt = &deletedAt
	in.Changes = []rules.Change{e}
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("修改已刪除的交易要回傳錯誤")
	}
}

// 外幣支出才有 homeAmount。改成台幣後，新的快照沒有 homeAmount，變更列記成 null。
func TestEditingForeignExpenseToTWDAuditsHomeAmountAsRemoved(t *testing.T) {
	in := editedLunch(t)
	e := in.Changes[0].(rules.EditTransaction)
	jpy, origAmount, rate := "JPY", int64(800), 0.215
	e.Before.Postings[0].Amount, e.Before.Postings[1].Amount = 172, -172
	for i := range e.Before.Postings {
		e.Before.Postings[i].OrigCurrency, e.Before.Postings[i].OrigAmount, e.Before.Postings[i].FxRate = &jpy, &origAmount, &rate
	}
	in.Changes = []rules.Change{e}
	commit, err := rules.AssembleCommit(in)
	if err != nil {
		t.Fatal(err)
	}
	got := auditOf(t, commit, lunchID)
	for field, want := range map[string][2]string{
		"amount":     {`800`, `250`},
		"currency":   {`"JPY"`, `"TWD"`},
		"homeAmount": {`172`, `null`},
	} {
		if got[field] != want {
			t.Errorf("欄位 %s 的變更是 %v，要 %v", field, got[field], want)
		}
	}
}

// 現金盤點和期初餘額由 #164 移植，在那之前不能用一般的修改改它們。
func TestOtherKindsCannotBeEditedForNow(t *testing.T) {
	in := editedLunch(t)
	e := in.Changes[0].(rules.EditTransaction)
	e.Before.Kind = "cash_count"
	in.Changes = []rules.Change{e}
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("修改現金盤點要回傳錯誤：它的快照還沒移植（#164）")
	}
}

func deletedLunch(t *testing.T) rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{rules.DeleteTransaction{Before: storedLunch(t)}},
		History: lunchMonth(t),
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

func TestDeletedTransactionIsInTargetsWithTheVersionReadBefore(t *testing.T) {
	commit, err := rules.AssembleCommit(deletedLunch(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.Targets) != 1 || commit.Targets[0].TxID != lunchID {
		t.Fatalf("targets 是 %+v，要只有午餐", commit.Targets)
	}
	if v := commit.Targets[0].Version; v == nil || *v != 1 {
		t.Errorf("targets 的 version 要是讀取時的 1，收到 %v", v)
	}
}

func TestDeletingKeepsTheTransactionRowAndSetsDeletedAt(t *testing.T) {
	commit, err := rules.AssembleCommit(deletedLunch(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.Rows.Transactions) != 1 {
		t.Fatalf("交易列有 %d 筆，要 1 筆", len(commit.Rows.Transactions))
	}
	got := commit.Rows.Transactions[0]
	if got.ID != lunchID || got.Kind != "expense" || got.Item != "午餐" || got.Date != "2026-11-11" ||
		got.PaymentMethod == nil || *got.PaymentMethod != rules.MethodCash || got.CreatedAt != "2026-11-11T12:30:00Z" {
		t.Errorf("軟刪除的交易列要保留原本的內容：%+v", got)
	}
	if got.DeletedAt == nil || *got.DeletedAt != "2026-11-12T09:00:00Z" || got.UpdatedAt != "2026-11-12T09:00:00Z" {
		t.Errorf("deleted_at 和 updated_at 要是刪除的時間：%+v", got)
	}
	if len(commit.Rows.Postings) != 0 {
		t.Errorf("刪除不送分錄（分錄留在 D1），收到 %d 筆", len(commit.Rows.Postings))
	}
}

func TestDeletingAuditsOneDeletedAtRow(t *testing.T) {
	commit, err := rules.AssembleCommit(deletedLunch(t))
	if err != nil {
		t.Fatal(err)
	}
	assertAudit(t, auditOf(t, commit, lunchID), map[string][2]string{
		"deletedAt": {"<nil>", `"2026-11-12T09:00:00Z"`},
	})
	if r := commit.Rows.AuditLog[0]; r.Reason != "刪除" || r.Actor != "iphone" || r.CreatedAt != "2026-11-12T09:00:00Z" {
		t.Errorf("刪除的變更列的原因、裝置、時間是 %q %q %q", r.Reason, r.Actor, r.CreatedAt)
	}
}

func TestDeletedTransactionCannotBeDeletedAgain(t *testing.T) {
	in := deletedLunch(t)
	d := in.Changes[0].(rules.DeleteTransaction)
	deletedAt := "2026-11-11T13:00:00Z"
	d.Before.DeletedAt = &deletedAt
	in.Changes = []rules.Change{d}
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("刪除已刪除的交易要回傳錯誤")
	}
}

// 409 範例的晚餐已被另一台裝置刪除：讀進 StoredTransaction 後 DeletedAt 有值，不能再修改。
func TestTransactionDeletedOnAnotherDeviceCannotBeEdited(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "api-examples", "commit-409.json"))
	if err != nil {
		t.Fatal(err)
	}
	var conflict struct {
		Transactions []rules.StoredTransaction `json:"transactions"`
	}
	if err := json.Unmarshal(data, &conflict); err != nil {
		t.Fatal(err)
	}
	dinner := conflict.Transactions[1]
	if dinner.DeletedAt == nil {
		t.Fatal("409 範例的晚餐要有 deleted_at")
	}
	in := editedLunch(t)
	e := in.Changes[0].(rules.EditTransaction)
	e.Before = dinner
	in.Changes = []rules.Change{e}
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("修改另一台裝置已刪除的交易要回傳錯誤")
	}
}
