package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 一筆用現金付的台幣午餐，和送出範例 api-examples/commit-request.json 是同一筆交易。
func lunchInput() rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{
			rules.NewTransaction{
				TxID: "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10",
				Entry: rules.Expense{
					Date:             "2026-11-11",
					Item:             "午餐",
					SubcategoryID:    "lunch",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Amount:           180,
					Currency:         "TWD",
				},
			},
		},
		// 讀取範例之前，11 月還沒有交易。
		History: ledgerHistory("2026-11"),
		Now:     time.Date(2026, 11, 11, 12, 30, 0, 0, time.UTC),
		Actor:   "iphone",
	}
}

func TestNewTWDExpensePostingsSumToZero(t *testing.T) {
	commit, err := rules.AssembleCommit(lunchInput())
	if err != nil {
		t.Fatal(err)
	}
	postings := commit.Rows.Postings
	if len(postings) != 2 {
		t.Fatalf("分錄有 %d 筆，要 2 筆", len(postings))
	}
	var sum int64
	for _, p := range postings {
		sum += p.Amount
	}
	if sum != 0 {
		t.Errorf("分錄加總是 %d，要 0", sum)
	}
}

func TestAssembledCommitMatchesCommitRequestExample(t *testing.T) {
	commit, err := rules.AssembleCommit(lunchInput())
	if err != nil {
		t.Fatal(err)
	}
	want := readExample(t, "commit-request.json")
	// commitId 和 ledgerVersion 由同步套件填入，不是規則套件的輸出。
	delete(want, "commitId")
	delete(want, "ledgerVersion")
	assertShape(t, asJSON(t, commit), want)
}

func TestNewExpenseIsInTargetsWithNullVersion(t *testing.T) {
	commit, err := rules.AssembleCommit(lunchInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.Targets) != 1 {
		t.Fatalf("targets 有 %d 筆，要 1 筆", len(commit.Targets))
	}
	got := commit.Targets[0]
	if got.TxID != "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10" {
		t.Errorf("targets 的 txId 是 %q，要新增的交易", got.TxID)
	}
	if got.Version != nil {
		t.Errorf("新增的交易 version 是 %d，要 null", *got.Version)
	}
}

// auditOf 把稽核紀錄的變更列整理成 欄位 → [舊值, 新值]，值是 JSON 字串，沒有值時是 "<nil>"。
func auditOf(t *testing.T, commit rules.Commit, txID string) map[string][2]string {
	t.Helper()
	out := map[string][2]string{}
	str := func(s *string) string {
		if s == nil {
			return "<nil>"
		}
		return *s
	}
	for _, r := range commit.Rows.AuditLog {
		if r.TxID != txID {
			continue
		}
		if _, dup := out[r.Field]; dup {
			t.Fatalf("欄位 %s 有兩列變更", r.Field)
		}
		out[r.Field] = [2]string{str(r.OldValue), str(r.NewValue)}
	}
	return out
}

func TestNewExpenseAuditRecordsEveryFieldWithNoOldValue(t *testing.T) {
	commit, err := rules.AssembleCommit(lunchInput())
	if err != nil {
		t.Fatal(err)
	}
	got := auditOf(t, commit, "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10")
	want := map[string][2]string{
		"kind":             {"<nil>", `"expense"`},
		"date":             {"<nil>", `"2026-11-11"`},
		"item":             {"<nil>", `"午餐"`},
		"merchantId":       {"<nil>", `null`},
		"note":             {"<nil>", `null`},
		"subcategoryId":    {"<nil>", `"lunch"`},
		"paymentAccountId": {"<nil>", `"cash"`},
		"paymentMethod":    {"<nil>", `"cash"`},
		"amount":           {"<nil>", `180`},
		"currency":         {"<nil>", `"TWD"`},
	}
	assertAudit(t, got, want)
	for _, r := range commit.Rows.AuditLog {
		if r.Reason != "新增" || r.Actor != "iphone" || r.CreatedAt != "2026-11-11T12:30:00Z" {
			t.Errorf("變更列 %s 的原因、裝置、時間是 %q %q %q", r.Field, r.Reason, r.Actor, r.CreatedAt)
		}
	}
}

func assertAudit(t *testing.T, got, want map[string][2]string) {
	t.Helper()
	for f, w := range want {
		if g, ok := got[f]; !ok {
			t.Errorf("缺少欄位 %s 的變更列", f)
		} else if g != w {
			t.Errorf("欄位 %s 的變更是 %v，要 %v", f, g, w)
		}
	}
	for f, g := range got {
		if _, ok := want[f]; !ok {
			t.Errorf("多了欄位 %s 的變更列 %v", f, g)
		}
	}
}

// 同一筆交易在一次送出中只能是 1 個修改的目標：Worker 擋下重複的目標交易。
func TestSameTransactionInTwoChangesIsAnError(t *testing.T) {
	lunch := storedExpense("a", "2026-11-03", "lunch", "cash", 100)
	_, err := rules.AssembleCommit(rules.CommitInput{
		Changes: []rules.Change{
			rules.EditTransaction{Before: lunch, Entry: expense("2026-11-03", "lunch", "cash", 130)},
			rules.DeleteTransaction{Before: lunch},
		},
		History: ledgerHistory(),
		Now:     time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor:   "iphone",
	})
	if err == nil {
		t.Error("同一筆交易出現在 2 個修改時要回傳錯誤")
	}
}
